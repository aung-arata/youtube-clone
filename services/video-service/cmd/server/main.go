package main

import (
	"context"
	"database/sql"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"syscall"
	"time"

	"github.com/aung-arata/youtube-clone/services/video-service/internal/database"
	"github.com/aung-arata/youtube-clone/services/video-service/internal/handlers"
	"github.com/aung-arata/youtube-clone/services/video-service/internal/middleware"
	"github.com/aung-arata/youtube-clone/services/video-service/internal/storage"
	"github.com/aung-arata/youtube-clone/services/video-service/internal/transcoding"
	"github.com/gorilla/mux"
)

func main() {
	// Initialize database connection
	db, err := database.InitDB()
	if err != nil {
		log.Fatal("Failed to connect to database:", err)
	}
	defer db.Close()

	// Initialize file storage
	fileStorage, err := storage.NewFileStorage("")
	if err != nil {
		log.Fatal("Failed to initialize file storage:", err)
	}
	uploadBaseDir := storage.UploadPath

	transcodingOutputDir := os.Getenv("TRANSCODING_OUTPUT_DIR")
	if transcodingOutputDir == "" {
		transcodingOutputDir = "/tmp/transcoded"
	}
	if err := os.MkdirAll(transcodingOutputDir, 0750); err != nil {
		log.Fatal("Failed to create transcoding output directory:", err)
	}
	maxConcurrent := 2
	if workers := os.Getenv("TRANSCODING_MAX_CONCURRENT"); workers != "" {
		if value, parseErr := strconv.Atoi(workers); parseErr == nil && value > 0 {
			maxConcurrent = value
		}
	}
	transcodingService := transcoding.NewTranscodingService(db, transcodingOutputDir, maxConcurrent, uploadBaseDir)
	defer transcodingService.Shutdown()
	if err := transcodingService.ResumeUnfinished(); err != nil {
		log.Printf("Failed to resume unfinished transcoding jobs: %v", err)
	}

	uploadHandler := handlers.NewUploadHandler(db, fileStorage, transcodingService, uploadBaseDir)
	r := newRouter(db, uploadHandler, uploadBaseDir)

	// Get port from environment or use default
	port := os.Getenv("PORT")
	if port == "" {
		port = "8081"
	}

	// Start server
	fmt.Printf("Video Service starting on port %s...\n", port)
	srv := &http.Server{Addr: ":" + port, Handler: r}
	go func() {
		if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			log.Fatal(err)
		}
	}()

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	<-ctx.Done()

	log.Println("Shutting down...")
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := srv.Shutdown(shutdownCtx); err != nil {
		log.Printf("Server shutdown error: %v", err)
	}
}

// newRouter wires every route to its handler and access rule.
func newRouter(db *sql.DB, uploadHandler *handlers.UploadHandler, uploadBaseDir string) *mux.Router {
	r := mux.NewRouter()

	// Serve uploaded files
	r.PathPrefix("/uploads/").Handler(http.StripPrefix("/uploads/", http.FileServer(storage.FilesOnly(http.Dir(uploadBaseDir)))))

	// Upload routes (protected)
	protectedUpload := r.PathPrefix("/upload").Subrouter()
	protectedUpload.Use(middleware.AuthMiddleware)
	protectedUpload.HandleFunc("/video", uploadHandler.UploadVideo).Methods("POST")
	protectedUpload.HandleFunc("/video/{id}/status", uploadHandler.GetTranscodingStatus).Methods("GET")
	protectedUpload.HandleFunc("/video/{id}/metadata", uploadHandler.UpdateMetadata).Methods("PATCH")
	protectedUpload.HandleFunc("/video/{id}", uploadHandler.DeleteVideo).Methods("DELETE")

	// Video routes
	videoHandler := handlers.NewVideoHandler(db)
	r.HandleFunc("/videos", videoHandler.GetVideos).Methods("GET")
	r.HandleFunc("/videos/categories", videoHandler.GetCategories).Methods("GET")
	r.HandleFunc("/videos/trending", videoHandler.GetTrendingVideos).Methods("GET")
	r.HandleFunc("/videos/popular", videoHandler.GetPopularVideos).Methods("GET")
	r.Handle("/videos/{id}", middleware.OptionalAuthMiddleware(http.HandlerFunc(videoHandler.GetVideo))).Methods("GET")
	r.Handle("/videos/{id}/recommendations", middleware.OptionalAuthMiddleware(http.HandlerFunc(videoHandler.GetRecommendations))).Methods("GET")
	r.Handle("/videos/{id}/analytics", middleware.OptionalAuthMiddleware(http.HandlerFunc(videoHandler.GetVideoAnalytics))).Methods("GET")
	r.Handle("/videos", middleware.RequireLogin(videoHandler.CreateVideo)).Methods("POST")
	r.HandleFunc("/videos/{id}/views", videoHandler.IncrementViews).Methods("POST")
	r.Handle("/videos/{id}/like", middleware.RequireLogin(videoHandler.LikeVideo)).Methods("POST")
	r.Handle("/videos/{id}/dislike", middleware.RequireLogin(videoHandler.DislikeVideo)).Methods("POST")
	r.Handle("/videos/{id}/reaction", middleware.RequireLogin(videoHandler.RemoveReaction)).Methods("DELETE")

	// Playlist routes
	playlistHandler := handlers.NewPlaylistHandler(db)
	r.HandleFunc("/users/{userId}/playlists", playlistHandler.GetUserPlaylists).Methods("GET")
	r.Handle("/users/{userId}/playlists", middleware.RequireSelf("userId", playlistHandler.CreatePlaylist)).Methods("POST")
	r.Handle("/playlists/{id}", middleware.OptionalAuthMiddleware(http.HandlerFunc(playlistHandler.GetPlaylist))).Methods("GET")
	r.Handle("/playlists/{id}", middleware.RequireLogin(playlistHandler.UpdatePlaylist)).Methods("PUT")
	r.Handle("/playlists/{id}", middleware.RequireLogin(playlistHandler.DeletePlaylist)).Methods("DELETE")
	r.Handle("/playlists/{id}/videos", middleware.RequireLogin(playlistHandler.AddVideoToPlaylist)).Methods("POST")
	r.Handle("/playlists/{id}/videos/{videoId}", middleware.RequireLogin(playlistHandler.RemoveVideoFromPlaylist)).Methods("DELETE")

	// Health check
	r.HandleFunc("/health", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		w.Write([]byte(`{"status":"ok","service":"video-service"}`))
	}).Methods("GET")

	return r
}
