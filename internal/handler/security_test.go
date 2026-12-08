package handler

import (
	"github.com/gin-gonic/gin"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func do(r http.Handler, method, path, body string, headers map[string]string, remote string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	if remote != "" {
		req.RemoteAddr = remote
	}
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	return rec
}

const (
	loginPath = "/api/v1/auth/login"
	loginBody = `{"email":"ana@example.com","password":"wrong-password"}`
)

func TestLoginIsLimitedToFivePerMinute(t *testing.T) {
	r := stubRouterWith(nil, Options{RateLimit: 100, LoginRateLimit: 5, Window: time.Minute})
	for i := 1; i <= 5; i++ {
		if rec := do(r, "POST", loginPath, loginBody, nil, "203.0.113.7:4000"); rec.Code != 401 {
			t.Fatalf("attempt %d = %d, want 401 (wrong password, not limited)", i, rec.Code)
		}
	}
	rec := do(r, "POST", loginPath, loginBody, nil, "203.0.113.7:4001")
	if rec.Code != 429 || decode(t, rec).Code != "RATE_LIMITED" || rec.Header().Get("Retry-After") == "" {
		t.Errorf("6th attempt = %d %s, Retry-After=%q", rec.Code, rec.Body.String(), rec.Header().Get("Retry-After"))
	}
	if rec := do(r, "POST", loginPath, loginBody, nil, "203.0.113.99:4000"); rec.Code != 401 {
		t.Errorf("another IP = %d, want 401: one client must not use up everyone's allowance", rec.Code)
	}
	if rec := do(r, "GET", "/api/v1/notes", "", map[string]string{"Authorization": "Bearer " + userToken()}, "203.0.113.7:4000"); rec.Code != 200 {
		t.Errorf("other routes are not covered by the login limit: %d", rec.Code)
	}
}

func TestGlobalLimit(t *testing.T) {
	r := stubRouterWith(nil, Options{RateLimit: 3, Window: time.Minute})
	auth := map[string]string{"Authorization": "Bearer " + userToken()}
	for i := 1; i <= 3; i++ {
		if rec := do(r, "GET", "/api/v1/notes", "", auth, "198.51.100.1:1"); rec.Code != 200 {
			t.Fatalf("request %d = %d", i, rec.Code)
		}
	}
	if rec := do(r, "GET", "/api/v1/notes", "", auth, "198.51.100.1:1"); rec.Code != 429 {
		t.Errorf("4th request = %d, want 429", rec.Code)
	}
	if rec := do(r, "GET", "/api/v1/notes", "", auth, "198.51.100.2:1"); rec.Code != 200 {
		t.Errorf("a different IP = %d, want 200", rec.Code)
	}
}

func TestSpoofedForwardedForDoesNotDodgeTheLimit(t *testing.T) {
	r := stubRouterWith(nil, Options{LoginRateLimit: 5, Window: time.Minute}) // no trusted proxies
	var last *httptest.ResponseRecorder
	for i := 0; i < 6; i++ {
		last = do(r, "POST", loginPath, loginBody, map[string]string{"X-Forwarded-For": "10.9.9." + string(rune('1'+i))}, "203.0.113.7:4000")
	}
	if last.Code != 429 {
		t.Errorf("6 attempts with a different X-Forwarded-For each = %d, want 429", last.Code)
	}
}

func TestTrustedProxyForwardedForIsUsed(t *testing.T) {
	r := stubRouterWith(nil, Options{LoginRateLimit: 1, TrustedProxies: []string{"10.0.0.1"}, Window: time.Minute})
	do(r, "POST", loginPath, loginBody, map[string]string{"X-Forwarded-For": "203.0.113.5"}, "10.0.0.1:80")
	if rec := do(r, "POST", loginPath, loginBody, map[string]string{"X-Forwarded-For": "203.0.113.5"}, "10.0.0.1:80"); rec.Code != 429 {
		t.Errorf("same real client behind the proxy = %d, want 429", rec.Code)
	}
	if rec := do(r, "POST", loginPath, loginBody, map[string]string{"X-Forwarded-For": "203.0.113.6"}, "10.0.0.1:80"); rec.Code != 401 {
		t.Errorf("a different real client behind the proxy = %d, want 401", rec.Code)
	}
}

func TestCORS(t *testing.T) {
	const allowed = "https://app.example.com"
	r := stubRouterWith(nil, Options{CORSAllowedOrigins: []string{allowed, "http://localhost:3000"}})
	preflight := func(origin string) *httptest.ResponseRecorder {
		return do(r, "OPTIONS", "/api/v1/notes", "", map[string]string{
			"Origin":                         origin,
			"Access-Control-Request-Method":  "POST",
			"Access-Control-Request-Headers": "authorization,content-type",
		}, "")
	}

	rec := preflight(allowed)
	if rec.Code != 204 || rec.Header().Get("Access-Control-Allow-Origin") != allowed ||
		rec.Header().Get("Access-Control-Allow-Credentials") != "true" ||
		!strings.Contains(strings.ToLower(rec.Header().Get("Access-Control-Allow-Headers")), "authorization") {
		t.Errorf("allowed preflight = %d %v", rec.Code, rec.Header())
	}
	if rec := preflight("http://localhost:3000"); rec.Code != 204 {
		t.Errorf("second allowed origin = %d", rec.Code)
	}

	for _, origin := range []string{"https://evil.example", "http://app.example.com", "https://app.example.com:8443", "https://sub.app.example.com", "null"} {
		rec := preflight(origin)
		for h := range rec.Header() {
			if strings.HasPrefix(h, "Access-Control-") {
				t.Errorf("origin %q got CORS header %s", origin, h)
			}
		}
		if rec.Code == 204 {
			t.Errorf("origin %q preflight succeeded", origin)
		}
	}

	// A real request from an allowed origin carries the header; from another origin it does not.
	auth := map[string]string{"Authorization": "Bearer " + userToken()}
	if rec := do(r, "GET", "/api/v1/notes", "", map[string]string{"Origin": allowed, "Authorization": auth["Authorization"]}, ""); rec.Code != 200 || rec.Header().Get("Access-Control-Allow-Origin") != allowed {
		t.Errorf("actual request = %d %v", rec.Code, rec.Header())
	}
	if rec := do(r, "GET", "/api/v1/notes", "", map[string]string{"Origin": "https://evil.example", "Authorization": auth["Authorization"]}, ""); rec.Header().Get("Access-Control-Allow-Origin") != "" {
		t.Error("evil origin got an Allow-Origin header on a normal request")
	}
}

func TestNoCORSWhenNoOriginsConfigured(t *testing.T) {
	r := stubRouter(nil)
	rec := do(r, "OPTIONS", "/api/v1/notes", "", map[string]string{"Origin": "https://app.example.com", "Access-Control-Request-Method": "GET"}, "")
	for h := range rec.Header() {
		if strings.HasPrefix(h, "Access-Control-") {
			t.Errorf("unexpected CORS header %s", h)
		}
	}
}

func TestSecurityHeadersOnEveryKindOfResponse(t *testing.T) {
	r := stubRouterWith(nil, Options{LoginRateLimit: 1, Window: time.Minute})
	r.GET("/panic", func(c *gin.Context) { panic("boom") })

	want := map[string]string{
		"X-Content-Type-Options":    "nosniff",
		"X-Frame-Options":           "DENY",
		"Referrer-Policy":           "no-referrer",
		"Content-Security-Policy":   "default-src 'none'; frame-ancestors 'none'",
		"Strict-Transport-Security": "max-age=63072000; includeSubDomains",
		"Cache-Control":             "no-store",
	}
	auth := map[string]string{"Authorization": "Bearer " + userToken()}
	responses := map[string]*httptest.ResponseRecorder{
		"200":       do(r, "GET", "/api/v1/notes", "", auth, ""),
		"401":       do(r, "GET", "/api/v1/notes", "", nil, ""),
		"404 route": do(r, "GET", "/nope", "", nil, ""),
		"400":       do(r, "POST", "/api/v1/notes", `{"title":"x"}`, auth, ""),
		"500 panic": do(r, "GET", "/panic", "", nil, ""),
		"429":       nil,
	}
	do(r, "POST", loginPath, loginBody, nil, "")
	responses["429"] = do(r, "POST", loginPath, loginBody, nil, "")
	for name, rec := range responses {
		if rec == nil {
			continue
		}
		for k, v := range want {
			if got := rec.Header().Get(k); got != v {
				t.Errorf("%s response: %s = %q, want %q", name, k, got, v)
			}
		}
	}
	if responses["500 panic"].Code != 500 || responses["429"].Code != 429 {
		t.Errorf("panic = %d, limited = %d", responses["500 panic"].Code, responses["429"].Code)
	}
}
