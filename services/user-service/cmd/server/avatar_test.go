package main

import (
	"bytes"
	"encoding/json"
	"image"
	"image/png"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
)

func testPicture(t *testing.T) []byte {
	t.Helper()
	var b bytes.Buffer
	if err := png.Encode(&b, image.NewRGBA(image.Rect(0, 0, 40, 30))); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func uploadAvatar(t *testing.T, r http.Handler, path, token, field, filename string, content []byte) *httptest.ResponseRecorder {
	t.Helper()
	var body bytes.Buffer
	form := multipart.NewWriter(&body)
	part, err := form.CreateFormFile(field, filename)
	if err != nil {
		t.Fatal(err)
	}
	part.Write(content)
	form.Close()
	req := httptest.NewRequest("POST", path, &body)
	req.Header.Set("Content-Type", form.FormDataContentType())
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	rr := httptest.NewRecorder()
	r.ServeHTTP(rr, req)
	return rr
}

func TestAvatar_Upload(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("AVATAR_DIR", dir)
	r := newRouter(newTestDB(t))
	if rr := call(r, "POST", "/auth/signup", `{"username":"ann","email":"ann@example.com","password":"secret1"}`, ""); rr.Code != 201 {
		t.Fatalf("signup: got %d %s", rr.Code, rr.Body)
	}
	ann, bob := token(t, 1, "user"), token(t, 2, "user")
	good := testPicture(t)

	for _, c := range []struct {
		name, path, token, field, filename string
		content                            []byte
		want                               int
	}{
		{"signed out", "/users/1/avatar", "", "avatar", "a.png", good, 401},
		{"someone else", "/users/1/avatar", bob, "avatar", "a.png", good, 403},
		{"user that doesn't exist", "/users/2/avatar", bob, "avatar", "a.png", good, 404},
		{"wrong field", "/users/1/avatar", ann, "file", "a.png", good, 400},
		{"script with a picture's name", "/users/1/avatar", ann, "avatar", "a.png", []byte("<script>"), 400},
		{"just over the limit", "/users/1/avatar", ann, "avatar", "a.png", make([]byte, 5<<20+1), 413},
		{"far over the limit", "/users/1/avatar", ann, "avatar", "a.png", make([]byte, 6<<20), 413},
	} {
		if rr := uploadAvatar(t, r, c.path, c.token, c.field, c.filename, c.content); rr.Code != c.want {
			t.Errorf("%s: got %d %s, want %d", c.name, rr.Code, rr.Body, c.want)
		}
	}
	if entries, _ := os.ReadDir(dir); len(entries) != 0 {
		t.Errorf("refused uploads left %d files behind", len(entries))
	}

	// The name from the upload is never used.
	var addresses []string
	for _, name := range []string{"../../evil.html", "a.png"} {
		rr := uploadAvatar(t, r, "/users/1/avatar", ann, "avatar", name, good)
		var user struct{ Avatar string }
		if err := json.Unmarshal(rr.Body.Bytes(), &user); err != nil || rr.Code != 200 {
			t.Fatalf("upload: got %d %s", rr.Code, rr.Body)
		}
		if !strings.HasPrefix(user.Avatar, "/uploads/avatars/1.jpg?v=") {
			t.Errorf("avatar address is %q", user.Avatar)
		}
		addresses = append(addresses, user.Avatar)
	}
	if entries, _ := os.ReadDir(dir); len(entries) != 1 {
		t.Errorf("got %d files after two uploads, want 1", len(entries))
	}
	if body := call(r, "GET", "/users/1", "", "").Body.String(); !strings.Contains(body, addresses[1]) {
		t.Errorf("profile doesn't have the new avatar: %s", body)
	}

	// The first address keeps working, because older videos still use it.
	for _, address := range addresses {
		rr := call(r, "GET", address, "", "")
		if rr.Code != 200 || rr.Header().Get("Content-Type") != "image/jpeg" || rr.Header().Get("X-Content-Type-Options") != "nosniff" {
			t.Errorf("GET %s: got %d %v", address, rr.Code, rr.Header())
		}
	}
	runSteps(t, r, []step{
		{"no picture", "GET", "/uploads/avatars/2.jpg", "", "", 404},
		{"listing", "GET", "/uploads/avatars/", "", "", 404},
		{"other names", "GET", "/uploads/avatars/main.jpg", "", "", 404},
	})
}
