package main

import (
	"database/sql"
	"net/http"
	"strings"
	"sync"
	"testing"

	"github.com/aung-arata/youtube-clone/services/video-service/internal/database"
)

func addVideo(t *testing.T, db *sql.DB, visibility string, likes, dislikes int) {
	t.Helper()
	if _, err := db.Exec(`
		INSERT INTO videos (user_id, title, description, url, thumbnail, channel_name, channel_avatar, category, duration, visibility, processing_status, likes, dislikes)
		VALUES (1, 't', '', 'u', '', 'c', '', '', '', $1, 'ready', $2, $3)`, visibility, likes, dislikes); err != nil {
		t.Fatal(err)
	}
}

func wantBody(t *testing.T, r http.Handler, name, method, path, token, want string) {
	t.Helper()
	rr := call(r, method, path, "", token)
	if got := strings.TrimSpace(rr.Body.String()); rr.Code != 200 || got != want {
		t.Errorf("%s: got %d %s, want 200 %s", name, rr.Code, got, want)
	}
}

func TestReactions_OnePerUser(t *testing.T) {
	db := newTestDB(t)
	r := testRouter(t, db)
	addVideo(t, db, "public", 10, 3) // counts from before reactions were stored per user
	ann, bob := token(t, 1, "user"), token(t, 2, "user")

	for _, s := range []struct{ name, method, path, token, want string }{
		{"like", "POST", "/videos/1/like", ann, `{"likes":11,"dislikes":3,"my_reaction":"like"}`},
		{"like again", "POST", "/videos/1/like", ann, `{"likes":11,"dislikes":3,"my_reaction":"like"}`},
		{"second user", "POST", "/videos/1/like", bob, `{"likes":12,"dislikes":3,"my_reaction":"like"}`},
		{"switch to dislike", "POST", "/videos/1/dislike", ann, `{"likes":11,"dislikes":4,"my_reaction":"dislike"}`},
		{"take back", "DELETE", "/videos/1/reaction", ann, `{"likes":11,"dislikes":3,"my_reaction":""}`},
		{"take back again", "DELETE", "/videos/1/reaction", ann, `{"likes":11,"dislikes":3,"my_reaction":""}`},
	} {
		wantBody(t, r, s.name, s.method, s.path, s.token, s.want)
	}

	for _, c := range []struct {
		name, token string
		liked       bool
	}{{"bob", bob, true}, {"ann", ann, false}, {"signed out", "", false}} {
		body := call(r, "GET", "/videos/1", "", c.token).Body.String()
		if strings.Contains(body, `"my_reaction":"like"`) != c.liked || !strings.Contains(body, `"likes":11`) {
			t.Errorf("%s: got %s, want own like shown: %v", c.name, body, c.liked)
		}
	}
}

func TestReactions_WhoCanReact(t *testing.T) {
	db := newTestDB(t)
	r := testRouter(t, db)
	addVideo(t, db, "private", 0, 0)
	addVideo(t, db, "unlisted", 0, 0)
	owner, other := token(t, 1, "user"), token(t, 2, "user")
	runSteps(t, r, []step{
		{"signed out likes", "POST", "/videos/2/like", "", "", 401},
		{"signed out dislikes", "POST", "/videos/2/dislike", "", "", 401},
		{"signed out takes back", "DELETE", "/videos/2/reaction", "", "", 401},
		{"unlisted", "POST", "/videos/2/like", "", other, 200},
		{"private, other", "POST", "/videos/1/like", "", other, 404},
		{"private, owner", "POST", "/videos/1/like", "", owner, 200},
		{"missing", "POST", "/videos/99/like", "", owner, 404},
		{"bad ID", "POST", "/videos/x/like", "", owner, 400},
	})
}

func TestReactions_ParallelRequests(t *testing.T) {
	db := newTestDB(t)
	r := testRouter(t, db)
	addVideo(t, db, "public", 0, 0)

	// Five users click like, dislike and like again at the same time, many times.
	var wg sync.WaitGroup
	for user := 1; user <= 5; user++ {
		tok := token(t, user, "user")
		for i := 0; i < 30; i++ {
			path := []string{"/videos/1/like", "/videos/1/dislike"}[i%2]
			wg.Go(func() {
				if rr := call(r, "POST", path, "", tok); rr.Code != 200 {
					t.Errorf("got %d %s", rr.Code, rr.Body)
				}
			})
		}
	}
	wg.Wait()

	var likes, dislikes, storedLikes, storedDislikes int
	if err := db.QueryRow(`
		SELECT likes, dislikes,
		       (SELECT COUNT(*) FROM video_reactions WHERE reaction = 'like'),
		       (SELECT COUNT(*) FROM video_reactions WHERE reaction = 'dislike')
		FROM videos`).Scan(&likes, &dislikes, &storedLikes, &storedDislikes); err != nil {
		t.Fatal(err)
	}
	if likes != storedLikes || dislikes != storedDislikes || likes+dislikes != 5 {
		t.Errorf("counters are %d/%d, stored reactions %d/%d, want them equal and 5 in total", likes, dislikes, storedLikes, storedDislikes)
	}

	if _, err := db.Exec(`INSERT INTO video_reactions (video_id, user_id, reaction) VALUES (1, 1, 'like')`); err == nil {
		t.Error("the database accepted a second reaction from the same user")
	}
}

// A database that was set up before this table existed gets it on the next
// start and keeps its counts.
func TestReactions_ExistingDatabaseIsUpgraded(t *testing.T) {
	db := newTestDB(t)
	addVideo(t, db, "public", 42, 7)
	if _, err := db.Exec(`DROP TABLE video_reactions; DELETE FROM schema_migrations WHERE version = 6`); err != nil {
		t.Fatal(err)
	}
	upgraded, err := database.InitDB()
	if err != nil {
		t.Fatal(err)
	}
	defer upgraded.Close()
	wantBody(t, testRouter(t, upgraded), "like after upgrade", "POST", "/videos/1/like", token(t, 1, "user"),
		`{"likes":43,"dislikes":7,"my_reaction":"like"}`)
}
