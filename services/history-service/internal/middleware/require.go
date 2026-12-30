package middleware

import (
	"context"
	"net/http"
	"strconv"

	"github.com/gorilla/mux"
)

// UserID returns the ID of the signed-in caller, if there is one.
func UserID(ctx context.Context) (int, bool) {
	id, ok := ctx.Value(UserIDKey).(int)
	return id, ok
}

// IsAdmin reports whether the signed-in caller has the admin role.
func IsAdmin(ctx context.Context) bool {
	role, _ := ctx.Value(UserRoleKey).(string)
	return role == "admin"
}

// RequireLogin only lets signed-in callers through.
func RequireLogin(next http.HandlerFunc) http.Handler {
	return AuthMiddleware(next)
}

// RequireAdmin only lets callers with the admin role through.
func RequireAdmin(next http.HandlerFunc) http.Handler {
	return AuthMiddleware(AdminOnlyMiddleware(next))
}

// RequireSelf only lets a caller through to their own data. param is the name
// of the route variable that holds the user ID, as in /users/{userId}/history.
func RequireSelf(param string, next http.HandlerFunc) http.Handler {
	return AuthMiddleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		target, err := strconv.Atoi(mux.Vars(r)[param])
		if err != nil {
			http.Error(w, "Invalid user ID", http.StatusBadRequest)
			return
		}
		if caller, ok := UserID(r.Context()); !ok || caller != target {
			http.Error(w, "Forbidden", http.StatusForbidden)
			return
		}
		next(w, r)
	}))
}
