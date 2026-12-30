package middleware

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestRateLimitMiddleware_AllowsUnderLimit(t *testing.T) {
	// Use a high limit so all requests go through
	handler := RateLimitMiddleware(100)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))

	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.RemoteAddr = "192.0.2.1:1234"
	rr := httptest.NewRecorder()

	handler.ServeHTTP(rr, req)

	if rr.Code != http.StatusOK {
		t.Errorf("expected 200, got %d", rr.Code)
	}
}

func TestRateLimitMiddleware_BlocksOverLimit(t *testing.T) {
	const limit = 3
	// Reset visitors map to avoid state leakage from other tests
	mu.Lock()
	visitors = make(map[string]*visitor)
	mu.Unlock()

	handler := RateLimitMiddleware(limit)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))

	ip := "192.0.2.99:9999"

	// First `limit` requests should succeed
	for i := 0; i < limit; i++ {
		req := httptest.NewRequest(http.MethodGet, "/", nil)
		req.RemoteAddr = ip
		rr := httptest.NewRecorder()
		handler.ServeHTTP(rr, req)
		if rr.Code != http.StatusOK {
			t.Errorf("request %d: expected 200, got %d", i+1, rr.Code)
		}
	}

	// The next request should be rate limited
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.RemoteAddr = ip
	rr := httptest.NewRecorder()
	handler.ServeHTTP(rr, req)

	if rr.Code != http.StatusTooManyRequests {
		t.Errorf("expected 429 Too Many Requests after exceeding limit, got %d", rr.Code)
	}
}

func TestRateLimitMiddleware_DifferentIPsIndependent(t *testing.T) {
	const limit = 1
	mu.Lock()
	visitors = make(map[string]*visitor)
	mu.Unlock()

	handler := RateLimitMiddleware(limit)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))

	for _, ip := range []string{"10.0.0.1:1", "10.0.0.2:2", "10.0.0.3:3"} {
		req := httptest.NewRequest(http.MethodGet, "/", nil)
		req.RemoteAddr = ip
		rr := httptest.NewRecorder()
		handler.ServeHTTP(rr, req)
		if rr.Code != http.StatusOK {
			t.Errorf("ip %s: expected 200, got %d", ip, rr.Code)
		}
	}
}

func resetVisitors() {
	mu.Lock()
	visitors = make(map[string]*visitor)
	mu.Unlock()
}

// Each new connection comes from another port, so the port must not matter.
func TestRateLimitMiddleware_SameIPDifferentPorts(t *testing.T) {
	resetVisitors()
	handler := RateLimitMiddleware(1)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))

	for i, c := range []struct {
		addr string
		want int
	}{
		{"192.0.2.7:1001", http.StatusOK},
		{"192.0.2.7:1002", http.StatusTooManyRequests},
		{"[2001:db8::1]:1001", http.StatusOK},
		{"[2001:db8::1]:1002", http.StatusTooManyRequests},
	} {
		req := httptest.NewRequest(http.MethodGet, "/api/videos", nil)
		req.RemoteAddr = c.addr
		rr := httptest.NewRecorder()
		handler.ServeHTTP(rr, req)
		if rr.Code != c.want {
			t.Errorf("request %d from %s: got %d, want %d", i+1, c.addr, rr.Code, c.want)
		}
	}
}

func TestRateLimitMiddleware_UploadedFilesDoNotCount(t *testing.T) {
	resetVisitors()
	handler := RateLimitMiddleware(1)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))

	for i := 0; i < 5; i++ {
		rr := httptest.NewRecorder()
		handler.ServeHTTP(rr, httptest.NewRequest(http.MethodGet, "/api/uploads/thumbnails/a.jpg", nil))
		if rr.Code != http.StatusOK {
			t.Fatalf("file request %d: got %d, want 200", i+1, rr.Code)
		}
	}
}

// A client that keeps sending slow, steady requests must never be blocked.
func TestAllow_WindowResetsDuringSteadyTraffic(t *testing.T) {
	resetVisitors()
	now := time.Now()
	for i := 0; i < 50; i++ {
		if !allow("192.0.2.8", 3, now) {
			t.Fatalf("request %d was blocked at 2 requests per minute with a limit of 3", i+1)
		}
		now = now.Add(30 * time.Second)
	}
}
