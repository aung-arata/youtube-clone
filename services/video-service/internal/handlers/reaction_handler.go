package handlers

import (
	"context"
	"database/sql"
	"encoding/json"
	"net/http"
	"strconv"

	"github.com/aung-arata/youtube-clone/services/video-service/internal/middleware"
	"github.com/gorilla/mux"
)

type reactionResult struct {
	Likes      int    `json:"likes"`
	Dislikes   int    `json:"dislikes"`
	MyReaction string `json:"my_reaction"`
}

// LikeVideo records the caller's like. It replaces their dislike, and liking
// twice counts once.
func (h *VideoHandler) LikeVideo(w http.ResponseWriter, r *http.Request) {
	h.react(w, r, "like")
}

// DislikeVideo records the caller's dislike. It replaces their like, and
// disliking twice counts once.
func (h *VideoHandler) DislikeVideo(w http.ResponseWriter, r *http.Request) {
	h.react(w, r, "dislike")
}

// RemoveReaction takes back the caller's like or dislike, if there is one.
func (h *VideoHandler) RemoveReaction(w http.ResponseWriter, r *http.Request) {
	h.react(w, r, "")
}

func (h *VideoHandler) react(w http.ResponseWriter, r *http.Request, reaction string) {
	userID, ok := middleware.UserID(r.Context())
	if !ok {
		http.Error(w, "Unauthorized", http.StatusUnauthorized)
		return
	}
	id, err := strconv.Atoi(mux.Vars(r)["id"])
	if err != nil {
		http.Error(w, "Invalid video ID", http.StatusBadRequest)
		return
	}

	result, err := h.setReaction(r.Context(), id, userID, middleware.IsAdmin(r.Context()), reaction)
	if err == sql.ErrNoRows {
		http.Error(w, "Video not found", http.StatusNotFound)
		return
	} else if err != nil {
		http.Error(w, "Database error", http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(result)
}

// setReaction stores the user's reaction, or removes it when reaction is empty,
// and moves the counters on the video by the difference. The counters can be
// higher than the number of rows in video_reactions: they include clicks from
// before that table existed. It returns sql.ErrNoRows when the user can't see
// the video.
func (h *VideoHandler) setReaction(ctx context.Context, videoID, userID int, isAdmin bool, reaction string) (reactionResult, error) {
	result := reactionResult{MyReaction: reaction}
	tx, err := h.db.BeginTx(ctx, nil)
	if err != nil {
		return result, err
	}
	defer tx.Rollback()

	// The lock makes parallel reactions to the same video wait for each other,
	// so each one sees the row the previous one left.
	var locked int
	if err := tx.QueryRowContext(ctx, `
		SELECT id FROM videos
		WHERE id = $1 AND (visibility <> 'private' OR user_id = $2 OR $3)
		FOR UPDATE
	`, videoID, userID, isAdmin).Scan(&locked); err != nil {
		return result, err
	}

	var previous string
	err = tx.QueryRowContext(ctx,
		`SELECT reaction FROM video_reactions WHERE video_id = $1 AND user_id = $2`, videoID, userID).Scan(&previous)
	if err != nil && err != sql.ErrNoRows {
		return result, err
	}

	if reaction == "" {
		_, err = tx.ExecContext(ctx, `DELETE FROM video_reactions WHERE video_id = $1 AND user_id = $2`, videoID, userID)
	} else {
		_, err = tx.ExecContext(ctx, `
			INSERT INTO video_reactions (video_id, user_id, reaction) VALUES ($1, $2, $3)
			ON CONFLICT (video_id, user_id) DO UPDATE SET reaction = EXCLUDED.reaction
		`, videoID, userID, reaction)
	}
	if err != nil {
		return result, err
	}

	change := func(kind string) int {
		n := 0
		if reaction == kind {
			n++
		}
		if previous == kind {
			n--
		}
		return n
	}
	if err := tx.QueryRowContext(ctx, `
		UPDATE videos SET likes = COALESCE(likes, 0) + $2, dislikes = COALESCE(dislikes, 0) + $3
		WHERE id = $1
		RETURNING likes, dislikes
	`, videoID, change("like"), change("dislike")).Scan(&result.Likes, &result.Dislikes); err != nil {
		return result, err
	}
	return result, tx.Commit()
}
