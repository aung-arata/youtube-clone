package middleware

import (
	"net"
	"net/http"
	"strings"
	"sync"
	"time"
)

// rateWindow is the period the request limit applies to.
const rateWindow = time.Minute

type visitor struct {
	windowStart time.Time
	count       int
}

var (
	visitors = make(map[string]*visitor)
	mu       sync.Mutex
)

func init() {
	go cleanupVisitors()
}

// RateLimitMiddleware limits requests per IP address and minute. Uploaded files
// don't count: one page can show dozens of thumbnails, and a player asks for a
// video in many small ranges.
func RateLimitMiddleware(requestsPerMinute int) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if !strings.HasPrefix(r.URL.Path, "/api/uploads/") && !allow(clientIP(r), requestsPerMinute, time.Now()) {
				http.Error(w, "Rate limit exceeded", http.StatusTooManyRequests)
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

// clientIP returns the address without the port, which is different for every
// connection. X-Forwarded-For is ignored on purpose, because any client can set
// it: behind a proxy, all requests share the proxy's limit.
func clientIP(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

// allow counts a request and reports whether it is within the limit.
func allow(ip string, limit int, now time.Time) bool {
	mu.Lock()
	defer mu.Unlock()

	v, exists := visitors[ip]
	if !exists || now.Sub(v.windowStart) >= rateWindow {
		visitors[ip] = &visitor{windowStart: now, count: 1}
		return true
	}
	if v.count >= limit {
		return false
	}
	v.count++
	return true
}

func cleanupVisitors() {
	for {
		time.Sleep(rateWindow)
		mu.Lock()
		for ip, v := range visitors {
			if time.Since(v.windowStart) >= rateWindow {
				delete(visitors, ip)
			}
		}
		mu.Unlock()
	}
}
