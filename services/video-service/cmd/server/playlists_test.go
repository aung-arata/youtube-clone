package main

import (
	"fmt"
	"strings"
	"sync"
	"testing"
)

func TestPlaylists_AddingVideos(t *testing.T) {
	db := newTestDB(t)
	r := testRouter(t, db)
	owner, other := token(t, 1, "user"), token(t, 2, "user")
	if _, err := db.Exec(`
		INSERT INTO videos (user_id, title, description, url, thumbnail, channel_name, channel_avatar, category, duration, visibility, processing_status)
		VALUES (2, 'public', '', 'u', '', 'c', '', '', '', 'public', 'ready'),
		       (2, 'private', '', 'u', '', 'c', '', '', '', 'private', 'ready')`); err != nil {
		t.Fatal(err)
	}
	runSteps(t, r, []step{
		{"create", "POST", "/users/1/playlists", `{"name":"  mine  "}`, owner, 201},
		{"create other's", "POST", "/users/2/playlists", `{"name":"theirs"}`, other, 201},
		{"longest name", "POST", "/users/1/playlists", `{"name":"` + strings.Repeat("က", 255) + `"}`, owner, 201},
		{"name too long", "POST", "/users/1/playlists", `{"name":"` + strings.Repeat("က", 256) + `"}`, owner, 400},
		{"rename too long", "PUT", "/playlists/1", `{"name":"` + strings.Repeat("a", 256) + `"}`, owner, 400},
		{"add", "POST", "/playlists/1/videos", `{"video_id":1}`, owner, 201},
		{"add again", "POST", "/playlists/1/videos", `{"video_id":1}`, owner, 409},
		{"add missing video", "POST", "/playlists/1/videos", `{"video_id":99}`, owner, 404},
		{"add someone's private video", "POST", "/playlists/1/videos", `{"video_id":2}`, owner, 404},
		{"add own private video", "POST", "/playlists/2/videos", `{"video_id":2}`, other, 201},
		{"which playlists, signed out", "GET", "/videos/1/playlists", "", "", 401},
	})
	if body := call(r, "GET", "/playlists/1", "", owner).Body.String(); !strings.Contains(body, `"name":"mine"`) {
		t.Errorf("name was not trimmed: %s", body)
	}
	for _, c := range []struct{ name, path, token, want string }{
		{"owner", "/videos/1/playlists", owner, `{"playlist_ids":[1]}`},
		{"other sees only their own", "/videos/1/playlists", other, `{"playlist_ids":[]}`},
		{"other's private video", "/videos/2/playlists", other, `{"playlist_ids":[2]}`},
	} {
		if body := strings.TrimSpace(call(r, "GET", c.path, "", c.token).Body.String()); body != c.want {
			t.Errorf("%s: got %s, want %s", c.name, body, c.want)
		}
	}
}

func TestPlaylists_SameVideoAddedInParallel(t *testing.T) {
	db := newTestDB(t)
	r := testRouter(t, db)
	owner := token(t, 1, "user")
	runSteps(t, r, []step{
		{"add video", "POST", "/videos", `{"title":"t","url":"u","channel_name":"c"}`, owner, 201},
		{"create", "POST", "/users/1/playlists", `{"name":"p"}`, owner, 201},
	})
	codes := make([]int, 20)
	var wg sync.WaitGroup
	for i := range codes {
		wg.Go(func() { codes[i] = call(r, "POST", "/playlists/1/videos", `{"video_id":1}`, owner).Code })
	}
	wg.Wait()
	created := strings.Count(fmt.Sprint(codes), "201")
	if conflicts := strings.Count(fmt.Sprint(codes), "409"); created != 1 || conflicts != 19 {
		t.Errorf("got %v, want one 201 and 409 for the rest", codes)
	}
}
