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

	"github.com/aung-arata/youtube-clone/services/notification-service/internal/database"
	"github.com/aung-arata/youtube-clone/services/notification-service/internal/handlers"
	"github.com/aung-arata/youtube-clone/services/notification-service/internal/middleware"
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
		port = "8086"
	}

	// Start server
	fmt.Printf("Notification Service starting on port %s...\n", port)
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

	// Notification routes
	notificationHandler := handlers.NewNotificationHandler(db)
	r.Handle("/users/{userId}/notifications", middleware.RequireSelf("userId", notificationHandler.GetUserNotifications)).Methods("GET")
	r.Handle("/users/{userId}/notifications/unread-count", middleware.RequireSelf("userId", notificationHandler.GetUnreadCount)).Methods("GET")
	r.Handle("/users/{userId}/notifications/mark-all-read", middleware.RequireSelf("userId", notificationHandler.MarkAllAsRead)).Methods("POST")
	r.Handle("/notifications", middleware.RequireAdmin(notificationHandler.CreateNotification)).Methods("POST")
	r.Handle("/notifications/{id}/mark-read", middleware.RequireLogin(notificationHandler.MarkAsRead)).Methods("POST")

	// Health check
	r.HandleFunc("/health", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		w.Write([]byte(`{"status":"ok","service":"notification-service"}`))
	}).Methods("GET")

	return r
}
