package handler

import (
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"

	"github.com/gin-gonic/gin"

	"github.com/bhagyanshgarg/notes-api/internal/service"
	"github.com/bhagyanshgarg/notes-api/pkg/response"
)

// ErrorHandler is the only place that turns an error into an HTTP response.
// Handlers just call c.Error(err) and return.
func ErrorHandler() gin.HandlerFunc {
	return func(c *gin.Context) {
		c.Next()

		if len(c.Errors) == 0 || c.Writer.Written() {
			return
		}
		status, body := toResponse(c, c.Errors.Last().Err)
		c.JSON(status, body)
	}
}

func toResponse(c *gin.Context, err error) (int, response.ErrorResponse) {
	var (
		appErr    *AppErr
		syntaxErr *json.SyntaxError
		typeErr   *json.UnmarshalTypeError
	)
	if details, ok := response.ValidationDetails(err); ok {
		return http.StatusBadRequest, response.New("validation_failed", "invalid request", details)
	}
	switch {
	case errors.As(err, &appErr):
		return appErr.Status, response.New(appErr.Code, appErr.Message, nil)
	case errors.Is(err, service.ErrNotFound):
		return http.StatusNotFound, response.New("not_found", "note not found", nil)
	case errors.Is(err, service.ErrInvalidNote):
		return http.StatusBadRequest, response.New("validation_failed", err.Error(), nil)
	case errors.As(err, &syntaxErr), errors.As(err, &typeErr), errors.Is(err, io.EOF), errors.Is(err, io.ErrUnexpectedEOF):
		return http.StatusBadRequest, response.New("bad_request", "request body is not valid JSON", nil)
	default:
		// Unexpected: log the details, send a short message. Raw errors leak internals.
		slog.Error("request failed", "method", c.Request.Method, "path", c.Request.URL.Path, "error", err)
		return http.StatusInternalServerError, response.New("internal_error", "internal error", nil)
	}
}

// AppErr aliases response.AppError so this file reads naturally.
type AppErr = response.AppError

// Recovery turns a panic into the standard 500 body: no dropped connection, no stack trace for the client.
func Recovery() gin.HandlerFunc {
	return gin.CustomRecovery(func(c *gin.Context, recovered any) {
		slog.Error("panic recovered", "method", c.Request.Method, "path", c.Request.URL.Path, "panic", recovered)
		c.AbortWithStatusJSON(http.StatusInternalServerError, response.New("internal_error", "internal error", nil))
	})
}
