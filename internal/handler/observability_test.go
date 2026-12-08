package handler

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"go.uber.org/zap"
	"go.uber.org/zap/zapcore"
	"go.uber.org/zap/zaptest/observer"
)

func observedRouter(t *testing.T, repoErr error, ready func(context.Context) error) (http.Handler, *observer.ObservedLogs) {
	t.Helper()
	core, logs := observer.New(zapcore.DebugLevel)
	return stubRouterWith(repoErr, Options{Logger: zap.New(core), Ready: ready}), logs
}

func TestRequestIDHeaderMatchesLogLine(t *testing.T) {
	r, logs := observedRouter(t, nil, nil)
	rec := serve(r, "GET", "/api/v1/nothing-here", "")
	id := rec.Header().Get("X-Request-ID")
	if len(id) != 32 {
		t.Fatalf("X-Request-ID = %q, want a generated 32-char id", id)
	}
	entries := logs.FilterMessage("request").All()
	if len(entries) != 1 {
		t.Fatalf("got %d request log lines, want exactly 1", len(entries))
	}
	f := entries[0].ContextMap()
	if f["request_id"] != id || f["method"] != "GET" || f["path"] != "/api/v1/nothing-here" ||
		f["status"] != int64(404) || f["latency"] == nil {
		t.Errorf("log fields = %v (id %s)", f, id)
	}
	if entries[0].Level != zapcore.WarnLevel {
		t.Errorf("404 logged at %v, want warn", entries[0].Level)
	}
}

func TestRequestIDKeepsSaneCallerIDAndReplacesBadOnes(t *testing.T) {
	r, _ := observedRouter(t, nil, nil)
	for _, tc := range []struct {
		name, in string
		keep     bool
	}{
		{"sane", "abc-123_X.y", true},
		{"newline", "abc\nforged line", false},
		{"too long", strings.Repeat("a", 65), false},
		{"space", "a b", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest("GET", "/healthz", nil)
			req.Header.Set("X-Request-ID", tc.in)
			rec := httptest.NewRecorder()
			r.ServeHTTP(rec, req)
			got := rec.Header().Get("X-Request-ID")
			if (got == tc.in) != tc.keep || got == "" {
				t.Errorf("in %q -> %q, keep=%v", tc.in, got, tc.keep)
			}
		})
	}
}

func TestRequestLogIncludesUserAndQueryIsNotLogged(t *testing.T) {
	core, logs := observer.New(zapcore.DebugLevel)
	r := stubRouterWith(nil, Options{Logger: zap.New(core)})
	token := userToken()
	logs.TakeAll()
	rec := serveAs(r, token, "GET", "/api/v1/auth/me?search=secret", "")
	if rec.Code != 200 {
		t.Fatalf("me = %d %s", rec.Code, rec.Body.String())
	}
	f := logs.FilterMessage("request").All()[0].ContextMap()
	if f["user_id"] == nil {
		t.Errorf("no user_id in %v", f)
	}
	for k, v := range f {
		if s, ok := v.(string); ok && strings.Contains(s, "secret") {
			t.Errorf("query string leaked into field %s=%q", k, s)
		}
	}
}

func TestUnexpectedErrorAndPanicLogsCarryRequestID(t *testing.T) {
	r, logs := observedRouter(t, errors.New("db exploded"), nil)
	token := userToken()
	rec := serveAs(r, token, "GET", "/api/v1/notes", "")
	if rec.Code != 500 {
		t.Fatalf("status = %d, want 500", rec.Code)
	}
	id := rec.Header().Get("X-Request-ID")
	failed := logs.FilterMessage("request failed").All()
	if len(failed) != 1 || failed[0].ContextMap()["request_id"] != id {
		t.Fatalf("'request failed' lines = %v, want one with id %s", failed, id)
	}
	if lines := logs.FilterMessage("request").All(); lines[len(lines)-1].Level != zapcore.ErrorLevel {
		t.Errorf("500 request line level = %v, want error", lines[len(lines)-1].Level)
	}
}

func TestHealthz(t *testing.T) {
	r, logs := observedRouter(t, nil, func(context.Context) error { return errors.New("db down") })
	rec := serve(r, "GET", "/healthz", "")
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), "ok") {
		t.Fatalf("healthz = %d %s; it must stay 200 even when the database is down", rec.Code, rec.Body.String())
	}
	if n := len(logs.FilterLevelExact(zapcore.InfoLevel).All()); n != 0 {
		t.Errorf("probe logged %d info lines, want it at debug only", n)
	}
}

func TestReadyz(t *testing.T) {
	var err error
	r, logs := observedRouter(t, nil, func(context.Context) error { return err })
	if rec := serve(r, "GET", "/readyz", ""); rec.Code != 200 {
		t.Fatalf("ready = %d, want 200", rec.Code)
	}
	err = errors.New("connection refused")
	rec := serve(r, "GET", "/readyz", "")
	if rec.Code != 503 || strings.Contains(rec.Body.String(), "refused") {
		t.Fatalf("not ready = %d %s, want 503 without internals", rec.Code, rec.Body.String())
	}
	if len(logs.FilterMessage("not ready").All()) != 1 {
		t.Error("the reason was not logged")
	}
}

func TestReadyzTimesOutSlowDatabase(t *testing.T) {
	r, _ := observedRouter(t, nil, func(ctx context.Context) error {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(10 * time.Second):
			return nil
		}
	})
	start := time.Now()
	rec := serve(r, "GET", "/readyz", "")
	if rec.Code != 503 || time.Since(start) > 5*time.Second {
		t.Fatalf("slow db: %d after %v, want 503 within the 2s timeout", rec.Code, time.Since(start))
	}
}

func TestProbesAreNotRateLimited(t *testing.T) {
	r := stubRouterWith(nil, Options{RateLimit: 1, Window: time.Minute})
	for i := 0; i < 5; i++ {
		if rec := serve(r, "GET", "/healthz", ""); rec.Code != 200 {
			t.Fatalf("probe %d = %d, want 200", i+1, rec.Code)
		}
	}
}
