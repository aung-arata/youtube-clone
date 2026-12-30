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

	"github.com/aung-arata/youtube-clone/services/user-service/internal/database"
	"github.com/aung-arata/youtube-clone/services/user-service/internal/handlers"
	"github.com/aung-arata/youtube-clone/services/user-service/internal/middleware"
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
		port = "8082"
	}

	// Start server
	fmt.Printf("User Service starting on port %s...\n", port)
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

	// Auth routes (public)
	authHandler := handlers.NewAuthHandler(db)
	r.HandleFunc("/auth/signup", authHandler.Signup).Methods("POST")
	r.HandleFunc("/auth/login", authHandler.Login).Methods("POST")
	r.HandleFunc("/auth/refresh", authHandler.RefreshToken).Methods("POST")

	// Protected auth route
	protectedAuth := r.PathPrefix("/auth").Subrouter()
	protectedAuth.Use(middleware.AuthMiddleware)
	protectedAuth.HandleFunc("/me", authHandler.GetCurrentUser).Methods("GET")

	// User routes
	userHandler := handlers.NewUserHandler(db)
	r.Handle("/users", middleware.RequireAdmin(userHandler.CreateUser)).Methods("POST")
	r.Handle("/users/{id}", middleware.OptionalAuthMiddleware(http.HandlerFunc(userHandler.GetUser))).Methods("GET")
	r.Handle("/users/{id}", middleware.RequireSelf("id", userHandler.UpdateUser)).Methods("PUT")

	// Avatar routes
	avatarDir := os.Getenv("AVATAR_DIR")
	if avatarDir == "" {
		avatarDir = "./uploads/avatars"
	}
	avatarHandler := handlers.NewAvatarHandler(db, avatarDir)
	r.Handle("/users/{id}/avatar", middleware.RequireSelf("id", avatarHandler.UploadAvatar)).Methods("POST")
	r.HandleFunc("/uploads/avatars/{id:[0-9]+}.jpg", avatarHandler.ServeAvatar).Methods("GET", "HEAD")

	// Plan routes
	planHandler := handlers.NewPlanHandler(db)
	r.HandleFunc("/plans", planHandler.GetPlans).Methods("GET")
	r.HandleFunc("/plans/{id}", planHandler.GetPlan).Methods("GET")
	r.Handle("/plans", middleware.RequireAdmin(planHandler.CreatePlan)).Methods("POST")
	r.Handle("/plans/{id}", middleware.RequireAdmin(planHandler.UpdatePlan)).Methods("PUT")
	r.Handle("/plans/{id}", middleware.RequireAdmin(planHandler.DeletePlan)).Methods("DELETE")
	r.Handle("/users/{userId}/plan", middleware.RequireSelf("userId", planHandler.GetUserPlan)).Methods("GET")
	r.Handle("/users/{userId}/plan", middleware.RequireAdmin(planHandler.UpdateUserPlan)).Methods("PUT")

	// Subscription routes
	subscriptionHandler := handlers.NewSubscriptionHandler(db)
	r.Handle("/users/{userId}/subscriptions", middleware.RequireSelf("userId", subscriptionHandler.GetUserSubscriptions)).Methods("GET")
	r.Handle("/users/{userId}/subscriptions", middleware.RequireSelf("userId", subscriptionHandler.Subscribe)).Methods("POST")
	r.Handle("/users/{userId}/subscriptions/{channelName}", middleware.RequireSelf("userId", subscriptionHandler.CheckSubscription)).Methods("GET")
	r.Handle("/users/{userId}/subscriptions/{channelName}", middleware.RequireSelf("userId", subscriptionHandler.Unsubscribe)).Methods("DELETE")

	// Health check
	r.HandleFunc("/health", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		w.Write([]byte(`{"status":"ok","service":"user-service"}`))
	}).Methods("GET")

	return r
}
