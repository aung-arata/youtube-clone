package handlers

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"path/filepath"
	"strconv"
	"time"

	"github.com/aung-arata/youtube-clone/services/user-service/internal/avatar"
	"github.com/aung-arata/youtube-clone/services/user-service/internal/models"
	"github.com/gorilla/mux"
)

type AvatarHandler struct {
	db  *sql.DB
	dir string
}

func NewAvatarHandler(db *sql.DB, dir string) *AvatarHandler {
	return &AvatarHandler{db: db, dir: dir}
}

// UploadAvatar stores the picture in the form field "avatar" as the user's
// avatar. The route only lets users through to their own ID.
//
// Every user has one file, named after their ID, which a new upload overwrites.
// So there are no old files to clean up, and videos that were uploaded with the
// old avatar address show the new picture instead of a broken one.
func (h *AvatarHandler) UploadAvatar(w http.ResponseWriter, r *http.Request) {
	userID, err := strconv.Atoi(mux.Vars(r)["id"])
	if err != nil {
		http.Error(w, "Invalid user ID", http.StatusBadRequest)
		return
	}

	tooLarge := fmt.Sprintf("The picture must be %d MB or smaller", avatar.MaxFileSize>>20)
	// Some room on top of the file for the rest of the form.
	r.Body = http.MaxBytesReader(w, r.Body, avatar.MaxFileSize+64<<10)
	file, header, err := r.FormFile("avatar")
	if err != nil {
		var limit *http.MaxBytesError
		if errors.As(err, &limit) {
			http.Error(w, tooLarge, http.StatusRequestEntityTooLarge)
			return
		}
		http.Error(w, "A picture is required in the form field avatar", http.StatusBadRequest)
		return
	}
	defer r.MultipartForm.RemoveAll()
	defer file.Close()
	if header.Size > avatar.MaxFileSize {
		http.Error(w, tooLarge, http.StatusRequestEntityTooLarge)
		return
	}
	data, err := io.ReadAll(file)
	if err != nil {
		http.Error(w, "Error reading the picture", http.StatusBadRequest)
		return
	}

	picture, err := avatar.Convert(data)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}

	var exists bool
	if err := h.db.QueryRowContext(r.Context(), `SELECT EXISTS(SELECT 1 FROM users WHERE id = $1)`, userID).Scan(&exists); err != nil {
		http.Error(w, "Database error", http.StatusInternalServerError)
		return
	}
	if !exists {
		http.Error(w, "User not found", http.StatusNotFound)
		return
	}
	name := fmt.Sprintf("%d.jpg", userID)
	if err := avatar.Save(h.dir, name, picture); err != nil {
		log.Printf("failed to save avatar of user %d: %v", userID, err)
		http.Error(w, "Error saving the picture", http.StatusInternalServerError)
		return
	}

	// The number makes browsers load the new picture.
	url := fmt.Sprintf("/uploads/avatars/%s?v=%d", name, time.Now().UnixMilli())
	var u models.User
	if err := h.db.QueryRowContext(r.Context(), `
		UPDATE users SET avatar = $1, updated_at = CURRENT_TIMESTAMP
		WHERE id = $2
		RETURNING id, username, email, avatar, role, plan_id, created_at, updated_at
	`, url, userID).Scan(&u.ID, &u.Username, &u.Email, &u.Avatar, &u.Role, &u.PlanID, &u.CreatedAt, &u.UpdatedAt); err != nil {
		http.Error(w, "Database error", http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(u)
}

// ServeAvatar serves a stored avatar. The route only accepts digits as the ID,
// so there are no listings and no way out of the directory.
func (h *AvatarHandler) ServeAvatar(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "image/jpeg")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	http.ServeFile(w, r, filepath.Join(h.dir, mux.Vars(r)["id"]+".jpg"))
}
