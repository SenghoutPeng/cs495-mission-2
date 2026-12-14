package auth

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/google/uuid"
)

func TestPasswordHashAndVerify(t *testing.T) {
	hash, err := HashPassword("StrongPass123!")
	if err != nil {
		t.Fatalf("HashPassword failed: %v", err)
	}
	ok, err := VerifyPassword("StrongPass123!", hash)
	if err != nil || !ok {
		t.Fatalf("expected valid password match, ok=%v err=%v", ok, err)
	}
	ok, err = VerifyPassword("WrongPass123!", hash)
	if err != nil || ok {
		t.Fatalf("expected password mismatch, ok=%v err=%v", ok, err)
	}
}

func TestJWTIssueAndVerify(t *testing.T) {
	tm := NewTokenManager("super-secret-signing-key-32-chars-minimum", time.Hour)
	uid := uuid.New()
	tok, _, err := tm.Issue(uid, "alice", "alice@example.com", []string{"user"})
	if err != nil {
		t.Fatalf("Issue failed: %v", err)
	}
	p, err := tm.Verify(tok)
	if err != nil {
		t.Fatalf("Verify failed: %v", err)
	}
	if p.UserID != uid || p.Username != "alice" || p.IsAdmin() {
		t.Fatalf("unexpected principal: %+v", p)
	}
}

func TestRateLimiter(t *testing.T) {
	rl := NewRateLimiter(2, time.Minute)
	if ok, _ := rl.Allow("1.2.3.4"); !ok {
		t.Fatal("first attempt should pass")
	}
	if ok, _ := rl.Allow("1.2.3.4"); !ok {
		t.Fatal("second attempt should pass")
	}
	if ok, retry := rl.Allow("1.2.3.4"); ok || retry < 1 {
		t.Fatalf("third attempt should be blocked, ok=%v retry=%d", ok, retry)
	}
}

func TestRequireAuthCookieCSRFAndBearer(t *testing.T) {
	tm := NewTokenManager("super-secret-signing-key-32-chars-minimum", time.Hour)
	uid := uuid.New()
	tok, _, err := tm.Issue(uid, "admin", "admin@example.com", []string{"admin"})
	if err != nil {
		t.Fatal(err)
	}

	okHandler := RequireAuth(tm, nil)(RequireAdmin(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	})))

	// Cookie POST without CSRF header -> 403
	req := httptest.NewRequest(http.MethodPost, "/api/folders", nil)
	req.AddCookie(&http.Cookie{Name: SessionCookieName, Value: tok})
	req.AddCookie(&http.Cookie{Name: CSRFCookieName, Value: "csrf123"})
	rr := httptest.NewRecorder()
	okHandler.ServeHTTP(rr, req)
	if rr.Code != http.StatusForbidden {
		t.Fatalf("expected 403 missing CSRF header, got %d", rr.Code)
	}

	// Cookie POST with matching CSRF header -> 200
	req = httptest.NewRequest(http.MethodPost, "/api/folders", nil)
	req.AddCookie(&http.Cookie{Name: SessionCookieName, Value: tok})
	req.AddCookie(&http.Cookie{Name: CSRFCookieName, Value: "csrf123"})
	req.Header.Set(CSRFHeaderName, "csrf123")
	rr = httptest.NewRecorder()
	okHandler.ServeHTTP(rr, req)
	if rr.Code != http.StatusOK {
		t.Fatalf("expected 200 valid cookie+CSRF, got %d", rr.Code)
	}

	// Bearer token POST -> 200
	req = httptest.NewRequest(http.MethodPost, "/api/folders", nil)
	req.Header.Set("Authorization", "Bearer "+tok)
	rr = httptest.NewRecorder()
	okHandler.ServeHTTP(rr, req)
	if rr.Code != http.StatusOK {
		t.Fatalf("expected 200 valid bearer, got %d", rr.Code)
	}
}

