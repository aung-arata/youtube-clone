package transcoding

import (
	"context"
	"database/sql"
	"fmt"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// QualityPreset defines video quality presets
type QualityPreset struct {
	Name      string
	Width     int
	Height    int
	Bitrate   int    // in kbps
	AudioRate int    // in kbps
	CRF       int    // Constant Rate Factor (0-51, lower is better quality)
	Preset    string // FFmpeg preset (ultrafast, superfast, veryfast, faster, fast, medium, slow, slower, veryslow)
}

// Predefined quality presets
var QualityPresets = map[string]QualityPreset{
	"240p": {
		Name:      "240p",
		Width:     426,
		Height:    240,
		Bitrate:   400,
		AudioRate: 64,
		CRF:       28,
		Preset:    "medium",
	},
	"360p": {
		Name:      "360p",
		Width:     640,
		Height:    360,
		Bitrate:   800,
		AudioRate: 96,
		CRF:       27,
		Preset:    "medium",
	},
	"480p": {
		Name:      "480p",
		Width:     854,
		Height:    480,
		Bitrate:   1500,
		AudioRate: 128,
		CRF:       26,
		Preset:    "medium",
	},
	"720p": {
		Name:      "720p",
		Width:     1280,
		Height:    720,
		Bitrate:   3000,
		AudioRate: 128,
		CRF:       24,
		Preset:    "medium",
	},
	"1080p": {
		Name:      "1080p",
		Width:     1920,
		Height:    1080,
		Bitrate:   6000,
		AudioRate: 192,
		CRF:       22,
		Preset:    "medium",
	},
	"1440p": {
		Name:      "1440p",
		Width:     2560,
		Height:    1440,
		Bitrate:   10000,
		AudioRate: 256,
		CRF:       20,
		Preset:    "medium",
	},
	"4K": {
		Name:      "4K",
		Width:     3840,
		Height:    2160,
		Bitrate:   20000,
		AudioRate: 320,
		CRF:       18,
		Preset:    "medium",
	},
}

// TranscodingJob represents a video transcoding job
type TranscodingJob struct {
	ID            int
	VideoID       int
	TargetQuality string
	Status        string // pending, processing, completed, failed
	Progress      int    // 0-100
	ErrorMessage  string
	SourcePath    string
	OutputPath    string
	StartedAt     *time.Time
	CompletedAt   *time.Time
	CreatedAt     time.Time
}

// VideoQuality represents a transcoded video quality variant
type VideoQuality struct {
	ID        int       `json:"id"`
	VideoID   int       `json:"video_id"`
	Quality   string    `json:"quality"`
	URL       string    `json:"url"`
	Bitrate   int       `json:"bitrate"`
	Width     int       `json:"width"`
	Height    int       `json:"height"`
	Format    string    `json:"format"`
	FileSize  int64     `json:"file_size"`
	Status    string    `json:"status"`
	CreatedAt time.Time `json:"created_at"`
}

// TranscodingService handles video transcoding operations
type TranscodingService struct {
	db              *sql.DB
	outputDir       string
	allowedInputDir string
	ffmpegPath      string
	maxConcurrent   int
	jobQueue        chan *TranscodingJob
	wg              sync.WaitGroup
	ctx             context.Context
	cancel          context.CancelFunc
}

// NewTranscodingService creates a new transcoding service
func NewTranscodingService(db *sql.DB, outputDir string, maxConcurrent int, allowedInputDir string) *TranscodingService {
	ctx, cancel := context.WithCancel(context.Background())

	// Find FFmpeg path
	ffmpegPath := "ffmpeg"
	if path := os.Getenv("FFMPEG_PATH"); path != "" {
		ffmpegPath = path
	}

	service := &TranscodingService{
		db:              db,
		outputDir:       outputDir,
		allowedInputDir: filepath.Clean(allowedInputDir),
		ffmpegPath:      ffmpegPath,
		maxConcurrent:   maxConcurrent,
		jobQueue:        make(chan *TranscodingJob, 100),
		ctx:             ctx,
		cancel:          cancel,
	}

	// Start worker goroutines
	for i := 0; i < maxConcurrent; i++ {
		service.wg.Add(1)
		go service.worker(i)
	}

	return service
}

// worker processes transcoding jobs from the queue
func (s *TranscodingService) worker(id int) {
	defer s.wg.Done()
	for {
		select {
		case job := <-s.jobQueue:
			log.Printf("Worker %d: Processing job %d (video %d, quality %s)", id, job.ID, job.VideoID, job.TargetQuality)
			s.processJob(job)
		case <-s.ctx.Done():
			log.Printf("Worker %d: Shutting down", id)
			return
		}
	}
}

// ExtractThumbnail extracts a frame from the video at the given second offset
// and saves it as a JPEG. Clips shorter than the offset fall back to their
// first frame. Returns the output path or error.
func (s *TranscodingService) ExtractThumbnail(sourcePath, outputDir string, videoID int, atSecond float64) (string, error) {
	outPath := filepath.Join(outputDir, fmt.Sprintf("thumb_%d.jpg", videoID))
	args := []string{
		"-ss", fmt.Sprintf("%.2f", atSecond),
		"-i", sourcePath,
		"-frames:v", "1",
		"-q:v", "2",
		"-y",
		outPath,
	}
	cmd := exec.Command(s.ffmpegPath, args...)
	if out, err := cmd.CombinedOutput(); err != nil {
		return "", fmt.Errorf("thumbnail extraction failed: %v\n%s", err, out)
	}
	// FFmpeg exits successfully without writing a file when the offset is past
	// the end of the clip.
	if _, err := os.Stat(outPath); err != nil {
		if atSecond > 0 {
			return s.ExtractThumbnail(sourcePath, outputDir, videoID, 0)
		}
		return "", fmt.Errorf("thumbnail extraction produced no image: %w", err)
	}
	return outPath, nil
}

// checkSourcePath returns the cleaned path, or an error if it isn't a file path
// inside the upload directory. Nothing may reach FFmpeg without this check.
func (s *TranscodingService) checkSourcePath(path string) (string, error) {
	cleaned := filepath.Clean(path)
	rel, err := filepath.Rel(s.allowedInputDir, cleaned)
	if err != nil || rel == "." || !filepath.IsLocal(rel) {
		return "", fmt.Errorf("invalid source path: outside of allowed upload directory")
	}
	return cleaned, nil
}

// QueueTranscoding adds a video to the transcoding queue for specified qualities
func (s *TranscodingService) QueueTranscoding(videoID int, sourcePath string, qualities []string) error {
	sourcePath, err := s.checkSourcePath(sourcePath)
	if err != nil {
		return err
	}

	for _, quality := range qualities {
		preset, ok := QualityPresets[quality]
		if !ok {
			log.Printf("Unknown quality preset: %s", quality)
			continue
		}

		// Create job record in database
		outputPath := s.outputPath(videoID, quality)

		query := `
			INSERT INTO transcoding_jobs (video_id, target_quality, status)
			VALUES ($1, $2, 'pending')
			ON CONFLICT (video_id, target_quality) DO UPDATE SET status = 'pending'
			RETURNING id
		`
		var jobID int
		err := s.db.QueryRow(query, videoID, quality).Scan(&jobID)
		if err != nil {
			return fmt.Errorf("failed to create transcoding job: %w", err)
		}

		// Create video quality record
		qualityQuery := `
			INSERT INTO video_qualities (video_id, quality, url, bitrate, width, height, format, status)
			VALUES ($1, $2, $3, $4, $5, $6, 'mp4', 'pending')
			ON CONFLICT (video_id, quality) DO UPDATE SET status = 'pending'
		`
		_, err = s.db.Exec(qualityQuery, videoID, quality, outputPath, preset.Bitrate, preset.Width, preset.Height)
		if err != nil {
			return fmt.Errorf("failed to create video quality record: %w", err)
		}

		job := &TranscodingJob{
			ID:            jobID,
			VideoID:       videoID,
			TargetQuality: quality,
			Status:        "pending",
			SourcePath:    sourcePath,
			OutputPath:    outputPath,
		}

		// Add to queue
		s.jobQueue <- job
	}

	return nil
}

// outputPath returns where the transcoded file for a video and quality is stored.
func (s *TranscodingService) outputPath(videoID int, quality string) string {
	return filepath.Join(s.outputDir, fmt.Sprintf("video_%d_%s.mp4", videoID, quality))
}

// ResumeUnfinished puts jobs that were pending or running when the service last
// stopped back on the queue, and corrects videos whose jobs had all finished
// but whose status was never updated. The queue lives in memory, so without
// this a restart would leave those videos unfinished for good.
func (s *TranscodingService) ResumeUnfinished() error {
	rows, err := s.db.Query(`
		SELECT j.id, j.video_id, j.target_quality, v.url
		FROM transcoding_jobs j
		INNER JOIN videos v ON v.id = j.video_id
		WHERE j.status IN ('pending', 'processing')
		ORDER BY j.id
	`)
	if err != nil {
		return fmt.Errorf("failed to load unfinished jobs: %w", err)
	}
	defer rows.Close()

	var jobs, rejected []*TranscodingJob
	for rows.Next() {
		var job TranscodingJob
		var videoURL string
		if err := rows.Scan(&job.ID, &job.VideoID, &job.TargetQuality, &videoURL); err != nil {
			return fmt.Errorf("failed to read unfinished job: %w", err)
		}
		job.Status = "pending"
		job.OutputPath = s.outputPath(job.VideoID, job.TargetQuality)

		relPath, isUpload := strings.CutPrefix(videoURL, "/uploads/")
		sourcePath, err := s.checkSourcePath(filepath.Join(s.allowedInputDir, relPath))
		if !isUpload || err != nil {
			rejected = append(rejected, &job)
			continue
		}
		job.SourcePath = sourcePath
		jobs = append(jobs, &job)
	}
	if err := rows.Err(); err != nil {
		return fmt.Errorf("failed to read unfinished jobs: %w", err)
	}

	// A job whose video doesn't point at an uploaded file can never run.
	for _, job := range rejected {
		log.Printf("Not resuming job %d: the URL of video %d is not an uploaded file", job.ID, job.VideoID)
		s.updateJobStatus(job.ID, "failed", 0, "Source is not an uploaded file")
		s.updateQualityStatus(job.VideoID, job.TargetQuality, "failed")
	}

	videoIDs, err := s.videosWithStaleStatus()
	if err != nil {
		return err
	}
	for _, videoID := range videoIDs {
		s.refreshVideoStatus(videoID)
	}

	if len(jobs) == 0 {
		return nil
	}
	log.Printf("Resuming %d unfinished transcoding jobs", len(jobs))

	// There can be more jobs than the queue holds, so don't block startup.
	s.wg.Add(1)
	go func() {
		defer s.wg.Done()
		for _, job := range jobs {
			select {
			case s.jobQueue <- job:
			case <-s.ctx.Done():
				return
			}
		}
	}()
	return nil
}

// videosWithStaleStatus returns videos still marked as unfinished although none
// of their jobs is waiting or running.
func (s *TranscodingService) videosWithStaleStatus() ([]int, error) {
	rows, err := s.db.Query(`
		SELECT v.id
		FROM videos v
		INNER JOIN transcoding_jobs j ON j.video_id = v.id
		WHERE v.processing_status IN ('pending', 'processing')
		GROUP BY v.id
		HAVING bool_and(j.status IN ('completed', 'failed'))
	`)
	if err != nil {
		return nil, fmt.Errorf("failed to load videos with a stale status: %w", err)
	}
	defer rows.Close()

	var ids []int
	for rows.Next() {
		var id int
		if err := rows.Scan(&id); err != nil {
			return nil, fmt.Errorf("failed to read video with a stale status: %w", err)
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

// refreshVideoStatus derives a video's processing_status from its jobs, so that
// a video becomes ready without anyone polling the status endpoint.
func (s *TranscodingService) refreshVideoStatus(videoID int) {
	if err := s.updateVideoStatus(videoID); err != nil {
		log.Printf("Failed to update status of video %d: %v", videoID, err)
	}
}

func (s *TranscodingService) updateVideoStatus(videoID int) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()

	// Lock the video before reading its jobs. Workers finish jobs of the same
	// video at the same time, and the last one to get the lock has to see every
	// job, or it would overwrite "ready" with an older "processing".
	var current string
	if err := tx.QueryRow(`SELECT processing_status FROM videos WHERE id = $1 FOR UPDATE`, videoID).Scan(&current); err != nil {
		if err == sql.ErrNoRows {
			return nil // deleted while its jobs were running
		}
		return err
	}

	var status string
	if err := tx.QueryRow(`
		SELECT CASE
			WHEN bool_or(status = 'failed') THEN 'failed'
			WHEN bool_and(status = 'completed') THEN 'ready'
			ELSE 'processing'
		END
		FROM transcoding_jobs
		WHERE video_id = $1
	`, videoID).Scan(&status); err != nil {
		return err
	}

	if status != current {
		if _, err := tx.Exec(`UPDATE videos SET processing_status = $1, updated_at = NOW() WHERE id = $2`, status, videoID); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// processJob handles the actual transcoding
func (s *TranscodingService) processJob(job *TranscodingJob) {
	// Update job status to processing
	now := time.Now()
	job.StartedAt = &now
	s.updateJobStatus(job.ID, "processing", 0, "")

	preset, ok := QualityPresets[job.TargetQuality]
	if !ok {
		s.updateJobStatus(job.ID, "failed", 0, "Unknown quality preset")
		s.refreshVideoStatus(job.VideoID)
		return
	}

	// Build FFmpeg command
	args := []string{
		"-i", job.SourcePath,
		"-vf", fmt.Sprintf("scale=%d:%d", preset.Width, preset.Height),
		"-c:v", "libx264",
		"-preset", preset.Preset,
		"-crf", fmt.Sprintf("%d", preset.CRF),
		"-b:v", fmt.Sprintf("%dk", preset.Bitrate),
		"-c:a", "aac",
		"-b:a", fmt.Sprintf("%dk", preset.AudioRate),
		"-movflags", "+faststart",
		"-y", // Overwrite output file
		job.OutputPath,
	}

	cmd := exec.CommandContext(s.ctx, s.ffmpegPath, args...)

	// Run the command
	output, err := cmd.CombinedOutput()
	if err != nil {
		if s.ctx.Err() != nil {
			// The service is stopping, so the job was interrupted and did not
			// fail. ResumeUnfinished picks it up on the next start.
			s.updateJobStatus(job.ID, "pending", 0, "")
			return
		}
		errMsg := fmt.Sprintf("FFmpeg error: %v\nOutput: %s", err, string(output))
		s.updateJobStatus(job.ID, "failed", 0, errMsg)
		s.updateQualityStatus(job.VideoID, job.TargetQuality, "failed")
		s.refreshVideoStatus(job.VideoID)
		log.Printf("Transcoding failed for video %d quality %s: %s", job.VideoID, job.TargetQuality, errMsg)
		return
	}

	// Get file size
	fileInfo, err := os.Stat(job.OutputPath)
	var fileSize int64
	if err == nil {
		fileSize = fileInfo.Size()
	}

	// Update quality record with file size
	s.updateQualityFileSize(job.VideoID, job.TargetQuality, fileSize)
	s.updateQualityStatus(job.VideoID, job.TargetQuality, "ready")

	// Mark job as completed
	completedAt := time.Now()
	job.CompletedAt = &completedAt
	s.updateJobStatus(job.ID, "completed", 100, "")
	s.refreshVideoStatus(job.VideoID)

	log.Printf("Transcoding completed for video %d quality %s", job.VideoID, job.TargetQuality)
}

// updateJobStatus updates a job's status in the database
func (s *TranscodingService) updateJobStatus(jobID int, status string, progress int, errorMsg string) {
	var query string
	var args []interface{}

	if status == "processing" {
		query = `UPDATE transcoding_jobs SET status = $1, progress = $2, started_at = NOW() WHERE id = $3`
		args = []interface{}{status, progress, jobID}
	} else if status == "completed" {
		query = `UPDATE transcoding_jobs SET status = $1, progress = $2, completed_at = NOW() WHERE id = $3`
		args = []interface{}{status, progress, jobID}
	} else if status == "failed" {
		query = `UPDATE transcoding_jobs SET status = $1, progress = $2, error_message = $3 WHERE id = $4`
		args = []interface{}{status, progress, errorMsg, jobID}
	} else {
		query = `UPDATE transcoding_jobs SET status = $1, progress = $2 WHERE id = $3`
		args = []interface{}{status, progress, jobID}
	}

	_, err := s.db.Exec(query, args...)
	if err != nil {
		log.Printf("Failed to update job status: %v", err)
	}
}

// updateQualityStatus updates a video quality's status
func (s *TranscodingService) updateQualityStatus(videoID int, quality, status string) {
	query := `UPDATE video_qualities SET status = $1 WHERE video_id = $2 AND quality = $3`
	_, err := s.db.Exec(query, status, videoID, quality)
	if err != nil {
		log.Printf("Failed to update quality status: %v", err)
	}
}

// updateQualityFileSize updates the file size for a video quality
func (s *TranscodingService) updateQualityFileSize(videoID int, quality string, fileSize int64) {
	query := `UPDATE video_qualities SET file_size = $1 WHERE video_id = $2 AND quality = $3`
	_, err := s.db.Exec(query, fileSize, videoID, quality)
	if err != nil {
		log.Printf("Failed to update quality file size: %v", err)
	}
}

// GetVideoQualities returns all available qualities for a video
func (s *TranscodingService) GetVideoQualities(videoID int) ([]VideoQuality, error) {
	query := `
		SELECT id, video_id, quality, url, bitrate, width, height, format, COALESCE(file_size, 0), status, created_at
		FROM video_qualities
		WHERE video_id = $1 AND status = 'ready'
		ORDER BY height DESC
	`

	rows, err := s.db.Query(query, videoID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var qualities []VideoQuality
	for rows.Next() {
		var q VideoQuality
		err := rows.Scan(&q.ID, &q.VideoID, &q.Quality, &q.URL, &q.Bitrate, &q.Width, &q.Height, &q.Format, &q.FileSize, &q.Status, &q.CreatedAt)
		if err != nil {
			return nil, err
		}
		qualities = append(qualities, q)
	}

	return qualities, rows.Err()
}

// GetTranscodingStatus returns the transcoding status for a video
func (s *TranscodingService) GetTranscodingStatus(videoID int) ([]TranscodingJob, error) {
	query := `
		SELECT id, video_id, target_quality, status, progress, COALESCE(error_message, ''), started_at, completed_at, created_at
		FROM transcoding_jobs
		WHERE video_id = $1
		ORDER BY created_at DESC
	`

	rows, err := s.db.Query(query, videoID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var jobs []TranscodingJob
	for rows.Next() {
		var j TranscodingJob
		var startedAt, completedAt sql.NullTime
		err := rows.Scan(&j.ID, &j.VideoID, &j.TargetQuality, &j.Status, &j.Progress, &j.ErrorMessage, &startedAt, &completedAt, &j.CreatedAt)
		if err != nil {
			return nil, err
		}
		if startedAt.Valid {
			j.StartedAt = &startedAt.Time
		}
		if completedAt.Valid {
			j.CompletedAt = &completedAt.Time
		}
		jobs = append(jobs, j)
	}

	return jobs, rows.Err()
}

// Shutdown gracefully shuts down the transcoding service
func (s *TranscodingService) Shutdown() {
	s.cancel()
	s.wg.Wait()
}
