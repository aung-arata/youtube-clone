package main

import (
	"context"
	"database/sql"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/aung-arata/youtube-clone/services/comment-service/internal/database"
	"github.com/aung-arata/youtube-clone/services/comment-service/internal/handlers"
	"github.com/aung-arata/youtube-clone/services/comment-service/internal/middleware"
	"github.com/gorilla/mux"
)

func main() {
	// Initialize database connection
	db, err := database.InitDB()
	if err != nil {
		log.Fatal("Failed to connect to database:", err)
	}
	defer db.Close()

	r := newRouter(db)

	// Get port from environment or use default
	port := os.Getenv("PORT")
	if port == "" {
		port = "8083"
	}

	// Start server
	fmt.Printf("Comment Service starting on port %s...\n", port)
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
func newRouter(db *sql.DB) *mux.Router {
	r := mux.NewRouter()

	// Comment routes
	commentHandler := handlers.NewCommentHandler(db)
	r.HandleFunc("/videos/{videoId}/comments", commentHandler.GetComments).Methods("GET")
	r.Handle("/videos/{videoId}/comments", middleware.RequireLogin(commentHandler.CreateComment)).Methods("POST")
	r.HandleFunc("/videos/{videoId}/comments/{commentId}/replies", commentHandler.GetReplies).Methods("GET")
	r.Handle("/videos/{videoId}/comments/{commentId}/replies", middleware.RequireLogin(commentHandler.CreateReply)).Methods("POST")
	r.HandleFunc("/comments/{id}", commentHandler.GetComment).Methods("GET")
	r.Handle("/comments/{id}", middleware.RequireLogin(commentHandler.UpdateComment)).Methods("PUT")
	r.Handle("/comments/{id}", middleware.RequireLogin(commentHandler.DeleteComment)).Methods("DELETE")

	// Health check
	r.HandleFunc("/health", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		w.Write([]byte(`{"status":"ok","service":"comment-service"}`))
	}).Methods("GET")

	return r
}
