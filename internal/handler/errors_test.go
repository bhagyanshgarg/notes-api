package handler

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"

	"github.com/bhagyanshgarg/notes-api/internal/model"
	"github.com/bhagyanshgarg/notes-api/internal/service"
	"github.com/bhagyanshgarg/notes-api/pkg/response"
)

// stubRepo lets these tests run without a database.
type stubRepo struct{ err error }

func (s stubRepo) Create(_ context.Context, n model.Note) (model.Note, error) { return n, s.err }
func (s stubRepo) List(context.Context, uint, string, service.NoteSort) ([]model.Note, error) {
	return nil, s.err
}
func (s stubRepo) Get(context.Context, uint) (model.Note, error) { return model.Note{}, s.err }
func (s stubRepo) Update(_ context.Context, _ uint, n model.Note) (model.Note, error) {
	return n, s.err
}
func (s stubRepo) Delete(context.Context, uint) error { return s.err }

func stubRouter(repoErr error) *gin.Engine { return stubRouterWith(repoErr, Options{}) }

func stubRouterWith(repoErr error, opts Options) *gin.Engine {
	gin.SetMode(gin.TestMode)
	auth := service.NewAuthService(stubUsers{}, stubRefresh{}, testSecret)
	return NewRouter(NewNoteHandler(service.NewNoteService(stubRepo{err: repoErr})), NewAuthHandler(auth),
		NewAdminHandler(service.NewUserService(stubUsers{})), opts)
}

// decode checks that the body has exactly the three standard fields.
func decode(t *testing.T, rec *httptest.ResponseRecorder) response.ErrorResponse {
	t.Helper()
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(rec.Body.Bytes(), &raw); err != nil {
		t.Fatalf("body %q is not JSON: %v", rec.Body.String(), err)
	}
	for k := range raw {
		if k != "code" && k != "message" && k != "details" {
			t.Fatalf("unexpected field %q in %s", k, rec.Body.String())
		}
	}
	if raw["code"] == nil || raw["message"] == nil {
		t.Fatalf("body %s must have code and message", rec.Body.String())
	}
	var er response.ErrorResponse
	_ = json.Unmarshal(rec.Body.Bytes(), &er)
	return er
}

func TestValidationErrorFormat(t *testing.T) {
	rec := serveAs(stubRouter(nil), userToken(), "POST", "/api/v1/notes", `{"title":"x","priority":"urgent"}`)
	if rec.Code != 400 {
		t.Fatalf("code = %d", rec.Code)
	}
	er := decode(t, rec)
	if er.Code != "VALIDATION_FAILED" || er.Details["title"] != "must be at least 2 characters" ||
		er.Details["priority"] != "must be one of: low medium high" {
		t.Errorf("got %+v", er)
	}
}

func TestMissingTitleAndLongBody(t *testing.T) {
	body := `{"body":"` + strings.Repeat("a", 10001) + `"}`
	er := decode(t, serveAs(stubRouter(nil), userToken(), "POST", "/api/v1/notes", body))
	if er.Details["title"] != "is required" || er.Details["body"] != "must be at most 10000 characters" {
		t.Errorf("got %+v", er)
	}
}

func TestPriorityIsOptionalAndAccepted(t *testing.T) {
	for _, body := range []string{`{"title":"Go"}`, `{"title":"Go","priority":"high"}`} {
		if rec := serveAs(stubRouter(nil), userToken(), "POST", "/api/v1/notes", body); rec.Code != 201 {
			t.Errorf("%s -> %d %s", body, rec.Code, rec.Body.String())
		}
	}
}

func TestAllErrorsShareOneFormat(t *testing.T) {
	tests := []struct {
		name         string
		repoErr      error
		method, path string
		body         string
		code         int
		errCode      string
	}{
		{"bad json", nil, "POST", "/api/v1/notes", `oops`, 400, "VALIDATION_FAILED"},
		{"empty body", nil, "POST", "/api/v1/notes", ``, 400, "VALIDATION_FAILED"},
		{"wrong type", nil, "POST", "/api/v1/notes", `{"title":5}`, 400, "VALIDATION_FAILED"},
		{"bad id", nil, "GET", "/api/v1/notes/abc", ``, 400, "VALIDATION_FAILED"},
		{"blank title (service rule)", nil, "POST", "/api/v1/notes", `{"title":"   "}`, 400, "VALIDATION_FAILED"},
		{"unknown id", service.ErrNotFound, "GET", "/api/v1/notes/1", ``, 404, "NOT_FOUND"},
		{"unknown id on delete", service.ErrNotFound, "DELETE", "/api/v1/notes/1", ``, 404, "NOT_FOUND"},
		{"unknown route", nil, "GET", "/nope", ``, 404, "NOT_FOUND"},
		{"database failure", errors.New("pq: relation \"notes\" does not exist"), "GET", "/api/v1/notes", ``, 500, "INTERNAL"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			rec := serveAs(stubRouter(tc.repoErr), userToken(), tc.method, tc.path, tc.body)
			if rec.Code != tc.code {
				t.Fatalf("code = %d, want %d (%s)", rec.Code, tc.code, rec.Body.String())
			}
			er := decode(t, rec)
			if er.Code != tc.errCode {
				t.Errorf("code = %q, want %q", er.Code, tc.errCode)
			}
			if strings.Contains(rec.Body.String(), "pq:") || strings.Contains(rec.Body.String(), "notes\"") {
				t.Errorf("internal detail leaked: %s", rec.Body.String())
			}
		})
	}
}

func TestPanicReturnsStandard500AndServerKeepsRunning(t *testing.T) {
	r := stubRouter(nil)
	r.GET("/panic", func(c *gin.Context) { panic("boom: secret internal detail") }) // temporary test-only route

	srv := httptest.NewServer(r)
	defer srv.Close()

	for i := 0; i < 2; i++ { // twice: the server must survive the first panic
		resp, err := http.Get(srv.URL + "/panic")
		if err != nil {
			t.Fatalf("connection dropped: %v", err)
		}
		data, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		rec := httptest.NewRecorder()
		rec.Code = resp.StatusCode
		rec.Body.Write(data)
		if resp.StatusCode != 500 || decode(t, rec).Code != "INTERNAL" || strings.Contains(string(data), "boom") {
			t.Fatalf("got %d %s", resp.StatusCode, data)
		}
	}
	if rec := serveAs(r, userToken(), "GET", "/api/v1/notes", ""); rec.Code != 200 {
		t.Errorf("server unhealthy after panic: %d", rec.Code)
	}
}
