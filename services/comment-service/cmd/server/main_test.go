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

	"github.com/aung-arata/youtube-clone/services/comment-service/internal/database"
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

func TestRoutes_WritingNeedsLogin(t *testing.T) {
	r := newRouter(nil)
	runSteps(t, r, []step{
		{"comment", "POST", "/videos/1/comments", `{"content":"hi","user_id":1}`, "", 401},
		{"reply", "POST", "/videos/1/comments/1/replies", `{"content":"hi","user_id":1}`, "", 401},
		{"edit", "PUT", "/comments/1", `{"content":"hi"}`, "", 401},
		{"delete", "DELETE", "/comments/1", "", "", 401},
		{"bad token", "DELETE", "/comments/1", "", "nonsense", 401},
	})
}

func TestComments_OnlyTheAuthorCanChangeThem(t *testing.T) {
	r := newRouter(newTestDB(t))
	author, other, admin := token(t, 1, "user"), token(t, 2, "user"), token(t, 3, "admin")

	// The author comes from the token, not from the body.
	rr := call(r, "POST", "/videos/1/comments", `{"content":"hi","user_id":2,"username":"someone else"}`, author)
	if rr.Code != 201 || !strings.Contains(rr.Body.String(), `"user_id":1,"username":"user1"`) {
		t.Fatalf("create: got %d %s", rr.Code, rr.Body)
	}
	runSteps(t, r, []step{
		{"anyone reads", "GET", "/videos/1/comments", "", "", 200},
		{"other edits", "PUT", "/comments/1", `{"content":"changed"}`, other, 403},
		{"admin edits", "PUT", "/comments/1", `{"content":"changed"}`, admin, 403},
		{"other deletes", "DELETE", "/comments/1", "", other, 403},
		{"author edits", "PUT", "/comments/1", `{"content":"changed"}`, author, 200},
		{"other replies", "POST", "/videos/1/comments/1/replies", `{"content":"yo"}`, other, 201},
		{"author deletes own comment", "DELETE", "/comments/1", "", author, 204},
		{"missing comment", "DELETE", "/comments/1", "", author, 404},
		{"second comment", "POST", "/videos/1/comments", `{"content":"spam"}`, author, 201},
		{"admin removes it", "DELETE", "/comments/3", "", admin, 204},
	})
}
