package api

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestBearerAuthMiddleware(t *testing.T) {
	srv, cleanup := setupTestServer(t)
	defer cleanup()

	// Off by default when APIToken is empty
	req := httptest.NewRequest(http.MethodGet, "/api/recipes", nil)
	w := httptest.NewRecorder()
	srv.Router().ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("expected 200 when API_TOKEN is unset, got %d", w.Code)
	}

	// Enable bearer token auth
	srv.cfg.APIToken = "super-secret-token"

	// /api/health remains exempt
	reqHealth := httptest.NewRequest(http.MethodGet, "/api/health", nil)
	wHealth := httptest.NewRecorder()
	srv.Router().ServeHTTP(wHealth, reqHealth)
	if wHealth.Code != http.StatusOK {
		t.Fatalf("expected /api/health to bypass auth, got %d", wHealth.Code)
	}

	// Missing token -> 401
	reqUnauth := httptest.NewRequest(http.MethodGet, "/api/recipes", nil)
	wUnauth := httptest.NewRecorder()
	srv.Router().ServeHTTP(wUnauth, reqUnauth)
	if wUnauth.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 without bearer token, got %d", wUnauth.Code)
	}

	// Wrong token -> 401
	reqWrong := httptest.NewRequest(http.MethodGet, "/api/recipes", nil)
	reqWrong.Header.Set("Authorization", "Bearer wrong-token")
	wWrong := httptest.NewRecorder()
	srv.Router().ServeHTTP(wWrong, reqWrong)
	if wWrong.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 with wrong bearer token, got %d", wWrong.Code)
	}

	// Valid bearer token -> 200
	reqValid := httptest.NewRequest(http.MethodGet, "/api/recipes", nil)
	reqValid.Header.Set("Authorization", "Bearer super-secret-token")
	wValid := httptest.NewRecorder()
	srv.Router().ServeHTTP(wValid, reqValid)
	if wValid.Code != http.StatusOK {
		t.Fatalf("expected 200 with valid bearer token, got %d", wValid.Code)
	}
}

func TestChatRateLimiter(t *testing.T) {
	rl := newIPRateLimiter(12) // burst = 5, refill = 0.2/sec
	now := time.Now()

	for i := 0; i < 5; i++ {
		if ok, _ := rl.allow("10.0.0.1", now); !ok {
			t.Fatalf("expected burst request %d to be allowed", i+1)
		}
	}
	// 6th immediate request from same IP should be rate limited
	if ok, retry := rl.allow("10.0.0.1", now); ok || retry <= 0 {
		t.Fatalf("expected 6th immediate request to be rejected with positive Retry-After, got ok=%v retry=%v", ok, retry)
	}
	// Different IP is unaffected
	if ok, _ := rl.allow("10.0.0.2", now); !ok {
		t.Fatalf("expected different IP to have its own bucket")
	}
	// After 6 seconds (> 1 token refilled), 10.0.0.1 is allowed again
	if ok, _ := rl.allow("10.0.0.1", now.Add(6*time.Second)); !ok {
		t.Fatalf("expected request to be allowed after token refill")
	}
}

func TestChatEndpointReturns429WhenRateLimited(t *testing.T) {
	srv, cleanup := setupTestServer(t)
	defer cleanup()

	srv.chatLimiter = newIPRateLimiter(12) // burst 5
	body := []byte(`{"messages":[]}`)      // triggers 422 after passing rate limiter

	for i := 0; i < 5; i++ {
		req := httptest.NewRequest(http.MethodPost, "/api/chat", bytes.NewReader(body))
		req.RemoteAddr = "203.0.113.10:12345"
		w := httptest.NewRecorder()
		srv.Router().ServeHTTP(w, req)
		if w.Code != http.StatusUnprocessableEntity {
			t.Fatalf("attempt %d: expected 422 (passed limiter), got %d", i+1, w.Code)
		}
	}

	req6 := httptest.NewRequest(http.MethodPost, "/api/chat", bytes.NewReader(body))
	req6.RemoteAddr = "203.0.113.10:12345"
	w6 := httptest.NewRecorder()
	srv.Router().ServeHTTP(w6, req6)
	if w6.Code != http.StatusTooManyRequests {
		t.Fatalf("attempt 6: expected 429 Too Many Requests, got %d", w6.Code)
	}
	if w6.Header().Get("Retry-After") == "" {
		t.Fatalf("expected Retry-After header on 429 response")
	}
}
