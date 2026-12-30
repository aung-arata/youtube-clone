package main

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestProxyToService_KeepsThePathEscaped(t *testing.T) {
	var got string
	backend := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = r.RequestURI
	}))
	defer backend.Close()

	for _, path := range []string{
		"/users/1/subscriptions/AC%2FDC",
		"/users/1/subscriptions/100%25",
		"/users/1/subscriptions/what%3F",
		"/users/1/subscriptions/C%23",
		"/videos?q=a%26b&page=2",
	} {
		rr := httptest.NewRecorder()
		proxyToService(backend.URL, "")(rr, httptest.NewRequest(http.MethodGet, "/api"+path, nil))
		if rr.Code != http.StatusOK || got != path {
			t.Errorf("service received %q with status %d, want %q", got, rr.Code, path)
		}
	}
}
