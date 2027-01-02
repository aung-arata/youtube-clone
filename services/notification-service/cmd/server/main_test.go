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

	"github.com/aung-arata/youtube-clone/services/notification-service/internal/database"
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

func TestRoutes_NotificationsArePrivate(t *testing.T) {
	r := newRouter(nil)
	other := token(t, 2, "user")
	runSteps(t, r, []step{
		{"signed out reads", "GET", "/users/1/notifications", "", "", 401},
		{"signed out counts", "GET", "/users/1/notifications/unread-count", "", "", 401},
		{"other reads", "GET", "/users/1/notifications", "", other, 403},
		{"other counts", "GET", "/users/1/notifications/unread-count", "", other, 403},
		{"other marks all read", "POST", "/users/1/notifications/mark-all-read", "", other, 403},
		{"signed out marks one read", "POST", "/notifications/1/mark-read", "", "", 401},
		{"user creates one", "POST", "/notifications", `{}`, other, 403},
	})
}

func TestNotifications_OnlyTheRecipientCanMarkThemRead(t *testing.T) {
	r := newRouter(newTestDB(t))
	recipient, other, admin := token(t, 1, "user"), token(t, 2, "user"), token(t, 3, "admin")
	runSteps(t, r, []step{
		{"admin creates", "POST", "/notifications", `{"user_id":1,"type":"t","title":"t","message":"m"}`, admin, 201},
		{"other marks read", "POST", "/notifications/1/mark-read", "", other, 404},
		{"recipient marks read", "POST", "/notifications/1/mark-read", "", recipient, 200},
		{"recipient reads", "GET", "/users/1/notifications", "", recipient, 200},
	})
}
