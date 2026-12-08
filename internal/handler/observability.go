package handler

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"
	"go.uber.org/zap"
)

const (
	// HeaderRequestID is read from the request (if sane) and always set on the response.
	HeaderRequestID = "X-Request-ID"
	ctxRequestID    = "request_id"
	maxRequestIDLen = 64
	readyTimeout    = 2 * time.Second
)

// RequestID gives every request an ID, returned in X-Request-ID and put in the
// context for the logger. A caller-supplied ID (for example from a load
// balancer) is kept only if it is short and made of harmless characters, so it
// cannot be used to forge log lines.
func RequestID() gin.HandlerFunc {
	return func(c *gin.Context) {
		id := c.GetHeader(HeaderRequestID)
		if !validRequestID(id) {
			id = newRequestID()
		}
		c.Set(ctxRequestID, id)
		c.Header(HeaderRequestID, id)
		c.Next()
	}
}

func validRequestID(id string) bool {
	if id == "" || len(id) > maxRequestIDLen {
		return false
	}
	for _, r := range id {
		ok := r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '-' || r == '_' || r == '.'
		if !ok {
			return false
		}
	}
	return true
}

func newRequestID() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b) // never fails on supported platforms
	return hex.EncodeToString(b)
}

// requestID returns the ID set by RequestID ("" if the middleware is not installed).
func requestID(c *gin.Context) string {
	id, _ := c.Get(ctxRequestID)
	s, _ := id.(string)
	return s
}

// requestLog returns the logger with the request ID attached, so every line
// written while handling one request can be found by that ID.
func requestLog(c *gin.Context, log *zap.Logger) *zap.Logger {
	return log.With(zap.String("request_id", requestID(c)))
}

// RequestLogger writes one line per request: request ID, method, path, status,
// latency and user ID (when the caller is logged in). The query string is left
// out because it can hold search terms. 5xx is logged as error, 4xx as warn,
// the rest as info; health probes only at debug so they do not drown the log.
func RequestLogger(log *zap.Logger) gin.HandlerFunc {
	return func(c *gin.Context) {
		start := time.Now()
		c.Next()

		status := c.Writer.Status()
		fields := []zap.Field{
			zap.String("request_id", requestID(c)),
			zap.String("method", c.Request.Method),
			zap.String("path", c.Request.URL.Path),
			zap.String("route", c.FullPath()),
			zap.Int("status", status),
			zap.Duration("latency", time.Since(start)),
			zap.Int("bytes", c.Writer.Size()),
			zap.String("client_ip", c.ClientIP()),
		}
		if uid := actor(c).UserID; uid != 0 {
			fields = append(fields, zap.Uint("user_id", uid))
		}
		switch {
		case status >= http.StatusInternalServerError:
			log.Error("request", fields...)
		case status >= http.StatusBadRequest:
			log.Warn("request", fields...)
		case c.FullPath() == "/healthz" || c.FullPath() == "/readyz":
			log.Debug("request", fields...)
		default:
			log.Info("request", fields...)
		}
	}
}

// registerHealth adds the probe routes. /healthz says the process is alive and
// never touches the database; /readyz says it can serve traffic, so it pings
// the database and answers 503 when that fails.
func registerHealth(r *gin.Engine, log *zap.Logger, ready func(context.Context) error) {
	r.GET("/healthz", func(c *gin.Context) { c.JSON(http.StatusOK, gin.H{"status": "ok"}) })
	r.GET("/readyz", func(c *gin.Context) {
		if ready != nil {
			ctx, cancel := context.WithTimeout(c.Request.Context(), readyTimeout)
			defer cancel()
			if err := ready(ctx); err != nil {
				requestLog(c, log).Error("not ready", zap.Error(err))
				c.JSON(http.StatusServiceUnavailable, gin.H{"status": "unavailable"})
				return
			}
		}
		c.JSON(http.StatusOK, gin.H{"status": "ready"})
	})
}
