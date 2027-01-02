package main

import (
	"database/sql"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/gorilla/mux"

	"github.com/aung-arata/youtube-clone/services/history-service/internal/database"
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

func TestRoutes_HistoryIsPrivate(t *testing.T) {
	r := newRouter(nil)
	other := token(t, 2, "user")
	runSteps(t, r, []step{
		{"signed out reads", "GET", "/users/1/history", "", "", 401},
		{"signed out writes", "POST", "/users/1/history", `{"video_id":1}`, "", 401},
		{"other reads", "GET", "/users/1/history", "", other, 403},
		{"other writes", "POST", "/users/1/history", `{"video_id":1}`, other, 403},
		{"bad id", "GET", "/users/abc/history", "", other, 400},
	})
}

func TestHistory_PassesTheCallersTokenToTheVideoService(t *testing.T) {
	r := newRouter(newTestDB(t))
	owner := token(t, 1, "user")
	videoService := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		if req.Header.Get("Authorization") != "Bearer "+owner {
			http.Error(w, "Video not found", http.StatusNotFound)
			return
		}
		w.Write([]byte(`{"id":5,"title":"my private video"}`))
	}))
	defer videoService.Close()
	t.Setenv("VIDEO_SERVICE_URL", videoService.URL)

	runSteps(t, r, []step{{"owner writes", "POST", "/users/1/history", `{"video_id":5}`, owner, 201}})
	if rr := call(r, "GET", "/users/1/history", "", owner); !strings.Contains(rr.Body.String(), "my private video") {
		t.Errorf("private video missing from its owner's history: %d %s", rr.Code, rr.Body)
	}
}
