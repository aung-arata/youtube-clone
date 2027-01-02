package main

import (
	"database/sql"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/gorilla/mux"

	"github.com/aung-arata/youtube-clone/services/video-service/internal/database"
	"github.com/aung-arata/youtube-clone/services/video-service/internal/handlers"
	"github.com/aung-arata/youtube-clone/services/video-service/internal/transcoding"
)

// jwtSecret mirrors how the auth package picks its secret, so that the tests
// also pass with JWT_SECRET set in the environment.
func jwtSecret() []byte {
	if secret := os.Getenv("JWT_SECRET"); secret != "" {
		return []byte(secret)
	}
	return []byte("youtube-clone-secret-key-change-in-production")
}

func token(t *testing.T, userID int, role string) string {
	t.Helper()
	signed, err := jwt.NewWithClaims(jwt.SigningMethodHS256, jwt.MapClaims{
		"user_id":  userID,
		"username": fmt.Sprintf("user%d", userID),
		"role":     role,
		"exp":      time.Now().Add(time.Hour).Unix(),
	}).SignedString(jwtSecret())
	if err != nil {
		t.Fatal(err)
	}
	return signed
}

func call(r http.Handler, method, path, body, token string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	rr := httptest.NewRecorder()
	r.ServeHTTP(rr, req)
	return rr
}

type step struct {
	name, method, path, body, token string
	want                            int
}

func runSteps(t *testing.T, r *mux.Router, steps []step) {
	t.Helper()
	for _, s := range steps {
		if rr := call(r, s.method, s.path, s.body, s.token); rr.Code != s.want {
			t.Errorf("%s: %s %s: got %d %s, want %d", s.name, s.method, s.path, rr.Code, strings.TrimSpace(rr.Body.String()), s.want)
		}
	}
}

// newTestDB starts the service's own database setup on a new, empty database.
// It needs a real PostgreSQL: point TEST_DATABASE_URL at one to run these
// tests, for example postgres://postgres:postgres@localhost:5432/postgres?sslmode=disable
func newTestDB(t *testing.T) *sql.DB {
	t.Helper()
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("TEST_DATABASE_URL is not set")
	}
	u, err := url.Parse(dsn)
	if err != nil {
		t.Fatal(err)
	}
	admin, err := sql.Open("postgres", dsn)
	if err != nil {
		t.Fatal(err)
	}
	name := fmt.Sprintf("test_%d", time.Now().UnixNano())
	if _, err := admin.Exec("CREATE DATABASE " + name); err != nil {
		t.Fatal(err)
	}
	password, _ := u.User.Password()
	t.Setenv("DB_HOST", u.Hostname())
	t.Setenv("DB_PORT", u.Port())
	t.Setenv("DB_USER", u.User.Username())
	t.Setenv("DB_PASSWORD", password)
	t.Setenv("DB_NAME", name)

	db, err := database.InitDB()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		db.Close()
		admin.Exec("DROP DATABASE " + name)
		admin.Close()
	})
	return db
}

func testRouter(t *testing.T, db *sql.DB) *mux.Router {
	t.Helper()
	uploads := t.TempDir()
	if err := os.MkdirAll(filepath.Join(uploads, "videos"), 0750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(uploads, "videos", "clip.mp4"), []byte("data"), 0640); err != nil {
		t.Fatal(err)
	}
	return newRouter(db, handlers.NewUploadHandler(db, nil, nil, uploads), uploads)
}

func TestRoutes_WritingNeedsLogin(t *testing.T) {
	r := testRouter(t, nil)
	other := token(t, 2, "user")
	runSteps(t, r, []step{
		{"add video", "POST", "/videos", `{"title":"t","url":"u","channel_name":"c"}`, "", 401},
		{"create playlist", "POST", "/users/1/playlists", `{"name":"p"}`, "", 401},
		{"create playlist for someone else", "POST", "/users/1/playlists", `{"name":"p"}`, other, 403},
		{"edit playlist", "PUT", "/playlists/1", `{"name":"p"}`, "", 401},
		{"delete playlist", "DELETE", "/playlists/1", "", "", 401},
		{"add to playlist", "POST", "/playlists/1/videos", `{"video_id":1}`, "", 401},
		{"remove from playlist", "DELETE", "/playlists/1/videos/1", "", "", 401},
	})
}

func TestUploads_ServesFilesButNoListings(t *testing.T) {
	runSteps(t, testRouter(t, nil), []step{
		{"file", "GET", "/uploads/videos/clip.mp4", "", "", 200},
		{"directory", "GET", "/uploads/videos/", "", "", 404},
		{"root", "GET", "/uploads/", "", "", 404},
	})
}

func TestPlaylists_OnlyTheOwnerCanChangeThem(t *testing.T) {
	r := testRouter(t, newTestDB(t))
	owner, other := token(t, 1, "user"), token(t, 2, "user")
	runSteps(t, r, []step{
		{"add video", "POST", "/videos", `{"title":"t","url":"u","channel_name":"c"}`, owner, 201},
		{"create", "POST", "/users/1/playlists", `{"name":"p"}`, owner, 201},
		{"other edits", "PUT", "/playlists/1", `{"name":"x"}`, other, 403},
		{"other adds", "POST", "/playlists/1/videos", `{"video_id":1}`, other, 403},
		{"other deletes", "DELETE", "/playlists/1", "", other, 403},
		{"owner adds", "POST", "/playlists/1/videos", `{"video_id":1}`, owner, 201},
		{"other removes", "DELETE", "/playlists/1/videos/1", "", other, 403},
		{"anyone reads", "GET", "/playlists/1", "", "", 200},
		{"owner removes", "DELETE", "/playlists/1/videos/1", "", owner, 204},
		{"owner edits", "PUT", "/playlists/1", `{"name":"x"}`, owner, 200},
		{"owner deletes", "DELETE", "/playlists/1", "", owner, 204},
		{"missing", "DELETE", "/playlists/1", "", owner, 404},
	})
}

func TestVideos_PrivateOnesAreHiddenFromOthers(t *testing.T) {
	db := newTestDB(t)
	r := testRouter(t, db)
	owner, other, admin := token(t, 1, "user"), token(t, 2, "user"), token(t, 3, "admin")
	if _, err := db.Exec(`
		INSERT INTO videos (user_id, title, description, url, thumbnail, channel_name, channel_avatar, category, duration, visibility, processing_status)
		VALUES (1, 'secret title', '', '/uploads/videos/a.mp4', '', 'c', '', 'Music', '', 'private', 'ready'),
		       (1, 'unlisted title', '', '/uploads/videos/b.mp4', '', 'c', '', 'Music', '', 'unlisted', 'ready');
		INSERT INTO playlists (user_id, name, description) VALUES (1, 'p', '');
		INSERT INTO playlist_videos (playlist_id, video_id) VALUES (1, 1), (1, 2)`); err != nil {
		t.Fatal(err)
	}
	var steps []step
	for _, path := range []string{"/videos/1", "/videos/1/analytics", "/videos/1/recommendations"} {
		steps = append(steps,
			step{"signed out", "GET", path, "", "", 404},
			step{"other", "GET", path, "", other, 404},
			step{"owner", "GET", path, "", owner, 200},
			step{"admin", "GET", path, "", admin, 200})
	}
	steps = append(steps,
		step{"signed out adds view", "POST", "/videos/1/views", "", "", 404},
		step{"other adds view", "POST", "/videos/1/views", "", other, 404},
		step{"owner adds view", "POST", "/videos/1/views", "", owner, 200},
		step{"admin adds view", "POST", "/videos/1/views", "", admin, 200},
		step{"view of unlisted by link", "POST", "/videos/2/views", "", "", 200})
	runSteps(t, r, append(steps, step{"unlisted by link", "GET", "/videos/2", "", "", 200}))

	var views int
	if err := db.QueryRow(`SELECT views FROM videos WHERE id = 1`).Scan(&views); err != nil || views != 2 {
		t.Errorf("private video has %d views (%v), want 2", views, err)
	}

	for _, c := range []struct {
		name, token string
		visible     bool
	}{{"signed out", "", false}, {"other", other, false}, {"owner", owner, true}} {
		body := call(r, "GET", "/playlists/1", "", c.token).Body.String()
		if strings.Contains(body, "secret title") != c.visible || !strings.Contains(body, "unlisted title") {
			t.Errorf("playlist for %s: %s, want private video visible: %v", c.name, body, c.visible)
		}
	}
}

func TestUploadStatus_OnlyForTheOwner(t *testing.T) {
	db := newTestDB(t)
	svc := transcoding.NewTranscodingService(db, t.TempDir(), 1, t.TempDir())
	t.Cleanup(svc.Shutdown)
	uploads := t.TempDir()
	r := newRouter(db, handlers.NewUploadHandler(db, nil, svc, uploads), uploads)
	// The startup schema doesn't create this table yet.
	if _, err := db.Exec(`CREATE TABLE IF NOT EXISTS transcoding_jobs (
		id SERIAL PRIMARY KEY, video_id INTEGER NOT NULL, target_quality VARCHAR(10) NOT NULL,
		status VARCHAR(20) DEFAULT 'pending', progress INTEGER DEFAULT 0, error_message TEXT,
		started_at TIMESTAMP, completed_at TIMESTAMP, created_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP)`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO videos (user_id, title, url, channel_name, visibility, processing_status) VALUES
		(1, 't', 'u', 'c', 'private', 'processing'), (1, 't', 'u', 'c', 'public', 'processing')`); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"/upload/video/1/status", "/upload/video/2/status"} {
		runSteps(t, r, []step{
			{"signed out", "GET", path, "", "", 401},
			{"other", "GET", path, "", token(t, 2, "user"), 404},
			{"owner", "GET", path, "", token(t, 1, "user"), 200},
			{"admin", "GET", path, "", token(t, 3, "admin"), 200},
		})
	}
	runSteps(t, r, []step{{"missing", "GET", "/upload/video/9/status", "", token(t, 2, "user"), 404}})
}
