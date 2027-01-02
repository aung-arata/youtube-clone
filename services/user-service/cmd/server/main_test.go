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

	"github.com/aung-arata/youtube-clone/services/user-service/internal/database"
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

func TestRoutes_AccessRules(t *testing.T) {
	r := newRouter(nil)
	other := token(t, 2, "user")
	runSteps(t, r, []step{
		{"signed out creates user", "POST", "/users", `{}`, "", 401},
		{"user creates user", "POST", "/users", `{}`, other, 403},
		{"signed out creates plan", "POST", "/plans", `{}`, "", 401},
		{"user creates plan", "POST", "/plans", `{}`, other, 403},
		{"user edits plan", "PUT", "/plans/1", `{}`, other, 403},
		{"user deletes plan", "DELETE", "/plans/1", "", other, 403},
		{"user upgrades own plan", "PUT", "/users/2/plan", `{"plan_id":4}`, other, 403},
		{"other reads plan", "GET", "/users/1/plan", "", other, 403},
		{"other reads subscriptions", "GET", "/users/1/subscriptions", "", other, 403},
		{"other subscribes", "POST", "/users/1/subscriptions", `{"channel_name":"c"}`, other, 403},
		{"other unsubscribes", "DELETE", "/users/1/subscriptions/c", "", other, 403},
	})
}

func TestUsers_EmailIsOnlyShownToItsOwner(t *testing.T) {
	r := newRouter(newTestDB(t))
	if rr := call(r, "POST", "/auth/signup", `{"username":"ann","email":"ann@example.com","password":"secret1"}`, ""); rr.Code != 201 {
		t.Fatalf("signup: got %d %s", rr.Code, rr.Body)
	}
	for _, c := range []struct {
		name, token string
		visible     bool
	}{
		{"signed out", "", false},
		{"other user", token(t, 2, "user"), false},
		{"owner", token(t, 1, "user"), true},
		{"admin", token(t, 3, "admin"), true},
	} {
		rr := call(r, "GET", "/users/1", "", c.token)
		if rr.Code != 200 || strings.Contains(rr.Body.String(), "ann@example.com") != c.visible {
			t.Errorf("%s: got %d %s, want email visible: %v", c.name, rr.Code, rr.Body, c.visible)
		}
	}
	admin := token(t, 3, "admin")
	runSteps(t, r, []step{
		{"admin sets plan", "PUT", "/users/1/plan", `{"plan_id":2}`, admin, 200},
		{"owner reads plan", "GET", "/users/1/plan", "", token(t, 1, "user"), 200},
		{"owner subscribes", "POST", "/users/1/subscriptions", `{"channel_name":"c"}`, token(t, 1, "user"), 201},
	})
}

func TestUsers_OnlyTheOwnerCanUpdateTheProfile(t *testing.T) {
	r := newRouter(newTestDB(t))
	for _, name := range []string{"ann", "bob"} {
		body := fmt.Sprintf(`{"username":%q,"email":"%s@example.com","password":"secret1"}`, name, name)
		if rr := call(r, "POST", "/auth/signup", body, ""); rr.Code != 201 {
			t.Fatalf("signup: got %d %s", rr.Code, rr.Body)
		}
	}
	update := `{"username":"anna","email":"anna@example.com","avatar":""}`
	owner := token(t, 1, "user")
	runSteps(t, r, []step{
		{"signed out", "PUT", "/users/1", update, "", 401},
		{"other", "PUT", "/users/1", update, token(t, 2, "user"), 403},
		{"owner", "PUT", "/users/1", update, owner, 200},
		{"email already taken", "PUT", "/users/1", `{"username":"anna","email":"bob@example.com"}`, owner, 409},
	})
	if rr := call(r, "GET", "/users/1", "", owner); !strings.Contains(rr.Body.String(), `"username":"anna"`) {
		t.Errorf("profile was not saved: %s", rr.Body)
	}
}
