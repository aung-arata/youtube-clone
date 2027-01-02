package handlers

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/aung-arata/youtube-clone/services/video-service/internal/middleware"
	"github.com/aung-arata/youtube-clone/services/video-service/internal/migrations"
	"github.com/aung-arata/youtube-clone/services/video-service/internal/models"
	"github.com/aung-arata/youtube-clone/services/video-service/internal/storage"
	"github.com/aung-arata/youtube-clone/services/video-service/internal/transcoding"
	_ "github.com/lib/pq"
)

// These tests need a real PostgreSQL and FFmpeg. Point TEST_DATABASE_URL at an
// empty database to run them, for example
// postgres://postgres:postgres@localhost:5432/postgres?sslmode=disable

// newTestDB returns a connection to a fresh, fully migrated schema.
func newTestDB(t *testing.T) *sql.DB {
	t.Helper()
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("TEST_DATABASE_URL is not set")
	}

	admin, err := sql.Open("postgres", dsn)
	if err != nil {
		t.Fatal(err)
	}
	schema := fmt.Sprintf("test_%d", time.Now().UnixNano())
	if _, err := admin.Exec("CREATE SCHEMA " + schema); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		admin.Exec("DROP SCHEMA " + schema + " CASCADE")
		admin.Close()
	})

	u, err := url.Parse(dsn)
	if err != nil {
		t.Fatal(err)
	}
	q := u.Query()
	q.Set("search_path", schema)
	u.RawQuery = q.Encode()
	db, err := sql.Open("postgres", u.String())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })

	manager := migrations.NewMigrationManager(db)
	for _, m := range migrations.GetAllMigrations() {
		manager.Register(m)
	}
	if err := manager.MigrateUp(); err != nil {
		t.Fatalf("migrations failed on an empty database: %v", err)
	}
	return db
}

// makeClip writes a short test clip and returns its path.
func makeClip(t *testing.T, seconds string) string {
	t.Helper()
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("ffmpeg is not installed")
	}
	path := filepath.Join(t.TempDir(), "clip.mp4")
	out, err := exec.Command("ffmpeg", "-v", "error", "-f", "lavfi", "-i",
		"testsrc=duration="+seconds+":size=160x90:rate=5", "-pix_fmt", "yuv420p", "-y", path).CombinedOutput()
	if err != nil {
		t.Fatalf("could not create test clip: %v\n%s", err, out)
	}
	return path
}

func waitForStatus(t *testing.T, db *sql.DB, videoID int, want string) {
	t.Helper()
	var got string
	for deadline := time.Now().Add(30 * time.Second); time.Now().Before(deadline); time.Sleep(50 * time.Millisecond) {
		if err := db.QueryRow(`SELECT processing_status FROM videos WHERE id = $1`, videoID).Scan(&got); err != nil {
			t.Fatal(err)
		}
		if got == want {
			return
		}
	}
	t.Fatalf("video %d: processing_status is %q, want %q", videoID, got, want)
}

func uploadClip(t *testing.T, h *UploadHandler, clip string) *httptest.ResponseRecorder {
	t.Helper()
	data, err := os.ReadFile(clip)
	if err != nil {
		t.Fatal(err)
	}
	var body bytes.Buffer
	form := multipart.NewWriter(&body)
	form.WriteField("title", "Test clip")
	form.WriteField("channel_name", "tester")
	part, _ := form.CreateFormFile("video", "clip.mp4")
	part.Write(data)
	form.Close()

	req := httptest.NewRequest(http.MethodPost, "/upload/video", &body)
	req.Header.Set("Content-Type", form.FormDataContentType())
	req = req.WithContext(context.WithValue(req.Context(), middleware.UserIDKey, 7))
	rr := httptest.NewRecorder()
	h.UploadVideo(rr, req)
	return rr
}

// The video has to become ready and appear in the public list without anyone
// calling the status endpoint. The clip is shorter than the three second mark
// the thumbnail is taken from.
func TestUpload_BecomesReadyWithoutPolling(t *testing.T) {
	db := newTestDB(t)
	clip := makeClip(t, "1")
	uploads, transcoded := t.TempDir(), t.TempDir()

	files, err := storage.NewFileStorage(uploads)
	if err != nil {
		t.Fatal(err)
	}
	svc := transcoding.NewTranscodingService(db, transcoded, 2, uploads)
	defer svc.Shutdown()

	rr := uploadClip(t, NewUploadHandler(db, files, svc, uploads), clip)
	if rr.Code != http.StatusCreated {
		t.Fatalf("upload: got %d %s, want 201", rr.Code, rr.Body)
	}
	var video models.Video
	if err := json.Unmarshal(rr.Body.Bytes(), &video); err != nil {
		t.Fatal(err)
	}
	waitForStatus(t, db, video.ID, "ready")

	if _, err := os.Stat(filepath.Join(uploads, strings.TrimPrefix(video.Thumbnail, "/uploads/"))); err != nil {
		t.Errorf("thumbnail was not written: %v", err)
	}
	for _, quality := range []string{"360p", "480p", "720p", "1080p"} {
		if _, err := os.Stat(filepath.Join(transcoded, fmt.Sprintf("video_%d_%s.mp4", video.ID, quality))); err != nil {
			t.Errorf("%s was not written: %v", quality, err)
		}
	}

	list := httptest.NewRecorder()
	NewVideoHandler(db).GetVideos(list, httptest.NewRequest(http.MethodGet, "/videos", nil))
	var videos []models.Video
	if err := json.Unmarshal(list.Body.Bytes(), &videos); err != nil {
		t.Fatal(err)
	}
	if len(videos) != 1 || videos[0].ID != video.ID {
		t.Errorf("uploaded video is not in the public list: %s", list.Body)
	}
}

func TestUpload_FailedTranscodingMarksVideoFailed(t *testing.T) {
	db := newTestDB(t)
	clip := makeClip(t, "1")
	uploads := t.TempDir()

	files, err := storage.NewFileStorage(uploads)
	if err != nil {
		t.Fatal(err)
	}
	svc := transcoding.NewTranscodingService(db, filepath.Join(uploads, "missing"), 2, uploads)
	defer svc.Shutdown()

	rr := uploadClip(t, NewUploadHandler(db, files, svc, uploads), clip)
	var video models.Video
	if err := json.Unmarshal(rr.Body.Bytes(), &video); err != nil {
		t.Fatalf("upload: got %d %s", rr.Code, rr.Body)
	}
	waitForStatus(t, db, video.ID, "failed")
}

func TestUpload_RemovesRecordWhenQueueingFails(t *testing.T) {
	db := newTestDB(t)
	clip := makeClip(t, "1")
	uploads := t.TempDir()

	files, err := storage.NewFileStorage(uploads)
	if err != nil {
		t.Fatal(err)
	}
	svc := transcoding.NewTranscodingService(db, t.TempDir(), 1, uploads)
	defer svc.Shutdown()
	if _, err := db.Exec(`DROP TABLE transcoding_jobs`); err != nil {
		t.Fatal(err)
	}

	if rr := uploadClip(t, NewUploadHandler(db, files, svc, uploads), clip); rr.Code != http.StatusInternalServerError {
		t.Fatalf("got %d, want 500", rr.Code)
	}
	var count int
	if err := db.QueryRow(`SELECT COUNT(*) FROM videos`).Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != 0 {
		t.Errorf("%d video records left behind after a failed upload", count)
	}
}

func TestResumeUnfinished(t *testing.T) {
	db := newTestDB(t)
	clip := makeClip(t, "1")
	uploads, transcoded := t.TempDir(), t.TempDir()
	if err := os.MkdirAll(filepath.Join(uploads, "videos"), 0750); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(clip)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(uploads, "videos", "clip.mp4"), data, 0640); err != nil {
		t.Fatal(err)
	}

	addVideo := func(jobs map[string]string) int {
		var id int
		if err := db.QueryRow(`INSERT INTO videos (title, url, channel_name) VALUES ('t', '/uploads/videos/clip.mp4', 'c') RETURNING id`).Scan(&id); err != nil {
			t.Fatal(err)
		}
		for quality, status := range jobs {
			if _, err := db.Exec(`INSERT INTO transcoding_jobs (video_id, target_quality, status) VALUES ($1, $2, $3)`, id, quality, status); err != nil {
				t.Fatal(err)
			}
		}
		return id
	}
	interrupted := addVideo(map[string]string{"360p": "completed", "480p": "processing", "720p": "pending"})
	finished := addVideo(map[string]string{"360p": "completed", "480p": "completed"})

	svc := transcoding.NewTranscodingService(db, transcoded, 2, uploads)
	defer svc.Shutdown()
	if err := svc.ResumeUnfinished(); err != nil {
		t.Fatal(err)
	}
	waitForStatus(t, db, finished, "ready")
	waitForStatus(t, db, interrupted, "ready")
}

// A job is only resumed if its video points at a file in the upload directory.
func TestResumeUnfinished_RejectsPathsOutsideUploads(t *testing.T) {
	db := newTestDB(t)
	root := t.TempDir()
	uploads := filepath.Join(root, "uploads")

	// A stand-in for FFmpeg that records each call and succeeds.
	calls := filepath.Join(root, "calls")
	fake := filepath.Join(root, "ffmpeg")
	if err := os.WriteFile(fake, []byte("#!/bin/sh\necho \"$@\" >> '"+calls+"'\n"), 0755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("FFMPEG_PATH", fake)

	addVideo := func(videoURL string) int {
		var id int
		if err := db.QueryRow(`INSERT INTO videos (title, url, channel_name) VALUES ('t', $1, 'c') RETURNING id`, videoURL).Scan(&id); err != nil {
			t.Fatal(err)
		}
		if _, err := db.Exec(`INSERT INTO transcoding_jobs (video_id, target_quality, status) VALUES ($1, '360p', 'pending')`, id); err != nil {
			t.Fatal(err)
		}
		return id
	}
	var outside []int
	for _, videoURL := range []string{
		"/uploads/../secret.mp4",
		"/uploads/../uploads-old/clip.mp4", // shares a prefix with the upload directory
		"/uploads/videos/../../../etc/passwd",
		"/uploads/",
		"/etc/passwd",
		"videos/clip.mp4",
		"https://example.com/clip.mp4",
	} {
		outside = append(outside, addVideo(videoURL))
	}
	inside := addVideo("/uploads/videos/clip.mp4")

	svc := transcoding.NewTranscodingService(db, t.TempDir(), 1, uploads)
	defer svc.Shutdown()
	if err := svc.ResumeUnfinished(); err != nil {
		t.Fatal(err)
	}
	waitForStatus(t, db, inside, "ready")
	for _, id := range outside {
		waitForStatus(t, db, id, "failed")
	}

	got, err := os.ReadFile(calls)
	if err != nil {
		t.Fatal(err)
	}
	want := filepath.Join(uploads, "videos", "clip.mp4")
	if strings.Count(string(got), "\n") != 1 || !strings.Contains(string(got), "-i "+want+" ") {
		t.Errorf("FFmpeg calls:\n%s\nwant a single one, for %s", got, want)
	}
}

func TestQueueTranscoding_RejectsPathsOutsideUploads(t *testing.T) {
	root := t.TempDir()
	uploads := filepath.Join(root, "uploads")
	svc := transcoding.NewTranscodingService(nil, t.TempDir(), 1, uploads)
	defer svc.Shutdown()
	for _, path := range []string{
		filepath.Join(root, "secret.mp4"),
		filepath.Join(root, "uploads-old", "clip.mp4"),
		uploads + "/../secret.mp4",
		uploads,
	} {
		if err := svc.QueueTranscoding(1, path, []string{"360p"}); err == nil {
			t.Errorf("%s was queued", path)
		}
	}
}

// Stopping the service in the middle of a job must leave the job to be resumed.
func TestShutdown_KeepsInterruptedJobPending(t *testing.T) {
	db := newTestDB(t)
	uploads := t.TempDir()

	// A stand-in for FFmpeg that runs until it is killed.
	fake := filepath.Join(t.TempDir(), "ffmpeg")
	if err := os.WriteFile(fake, []byte("#!/bin/sh\nexec sleep 60\n"), 0755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("FFMPEG_PATH", fake)

	var id int
	if err := db.QueryRow(`INSERT INTO videos (title, url, channel_name) VALUES ('t', '/uploads/videos/clip.mp4', 'c') RETURNING id`).Scan(&id); err != nil {
		t.Fatal(err)
	}
	svc := transcoding.NewTranscodingService(db, t.TempDir(), 1, uploads)
	if err := svc.QueueTranscoding(id, filepath.Join(uploads, "videos", "clip.mp4"), []string{"360p"}); err != nil {
		t.Fatal(err)
	}
	status := ""
	for deadline := time.Now().Add(10 * time.Second); status != "processing" && time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
		if err := db.QueryRow(`SELECT status FROM transcoding_jobs WHERE video_id = $1`, id).Scan(&status); err != nil {
			t.Fatal(err)
		}
	}
	svc.Shutdown()

	if err := db.QueryRow(`SELECT status FROM transcoding_jobs WHERE video_id = $1`, id).Scan(&status); err != nil {
		t.Fatal(err)
	}
	if status != "pending" {
		t.Errorf("job status after shutdown is %q, want pending", status)
	}
}
