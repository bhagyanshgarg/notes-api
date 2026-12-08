// Package handler turns HTTP requests into service calls and results into responses.
package handler

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"go.uber.org/zap"

	"github.com/bhagyanshgarg/notes-api/internal/service"
	"github.com/bhagyanshgarg/notes-api/pkg/ratelimit"
	"github.com/bhagyanshgarg/notes-api/pkg/response"
)

// NoteRequest is the body for creating or updating a note.
type NoteRequest struct {
	Title  string `json:"title" binding:"required,min=2,max=200"`
	Body   string `json:"body" binding:"max=10000"`
	Pinned bool   `json:"pinned"`
	// Priority is optional; when sent it must be low, medium or high.
	Priority string `json:"priority" binding:"omitempty,oneof=low medium high"`
}

type NoteHandler struct {
	svc *service.NoteService
}

func NewNoteHandler(svc *service.NoteService) *NoteHandler {
	return &NoteHandler{svc: svc}
}

// Options configures the cross-cutting security features of the router.
// The zero value switches CORS and rate limiting off.
type Options struct {
	CORSAllowedOrigins []string                    // browser origins allowed to call the API
	TrustedProxies     []string                    // proxies whose X-Forwarded-For is believed; empty = none
	RateLimit          int                         // requests per Window per client IP, all routes; 0 = off
	LoginRateLimit     int                         // login attempts per Window per client IP; 0 = off
	Window             time.Duration               // length of the rate-limit window
	Logger             *zap.Logger                 // nil = no logging
	Ready              func(context.Context) error // checked by /readyz; nil = always ready
}

// NewRouter builds the engine: security headers, logger, panic recovery, the
// single error handler, CORS, the global rate limit, the public auth routes,
// and the token-protected notes and admin routes.
func NewRouter(h *NoteHandler, auth *AuthHandler, admin *AdminHandler, opts Options) *gin.Engine {
	response.UseJSONFieldNames()
	r := gin.New()
	// Never believe X-Forwarded-For unless the peer is a listed proxy; otherwise
	// anyone could pick their own IP and dodge the rate limit.
	if err := r.SetTrustedProxies(opts.TrustedProxies); err != nil {
		panic(err) // config.Load has already validated the list
	}
	log := opts.Logger
	if log == nil {
		log = zap.NewNop()
	}
	r.Use(RequestID(), SecurityHeaders(), RequestLogger(log), Recovery(log), ErrorHandler(log))
	// Probes are registered before CORS and the rate limit, so a busy platform
	// checking every second can never be answered with 429.
	registerHealth(r, log, opts.Ready)
	if len(opts.CORSAllowedOrigins) > 0 {
		r.Use(CORS(opts.CORSAllowedOrigins))
	}
	if opts.RateLimit > 0 {
		r.Use(RateLimit(ratelimit.New(opts.RateLimit, opts.Window)))
	}
	r.NoRoute(func(c *gin.Context) { _ = c.Error(response.NotFound("route not found")) })

	v1 := r.Group("/api/v1")
	var loginLimit gin.HandlerFunc = func(c *gin.Context) { c.Next() }
	if opts.LoginRateLimit > 0 {
		loginLimit = RateLimit(ratelimit.New(opts.LoginRateLimit, opts.Window))
	}
	auth.registerPublic(v1, loginLimit)

	protected := v1.Group("", AuthRequired(auth.svc)) // everything below needs a valid access token
	protected.GET("/auth/me", auth.me)
	protected.POST("/notes", h.create)
	protected.GET("/notes", h.list)
	protected.GET("/notes/:id", h.get)
	protected.PUT("/notes/:id", h.update)
	protected.DELETE("/notes/:id", h.delete)

	admin.register(protected.Group("/admin", RequireRole(service.RoleAdmin)))
	return r
}

func (h *NoteHandler) create(c *gin.Context) {
	var req NoteRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		_ = c.Error(err)
		return
	}
	note, err := h.svc.Create(c.Request.Context(), actor(c), req.Title, req.Body, req.Priority, req.Pinned)
	if err != nil {
		_ = c.Error(err)
		return
	}
	c.JSON(http.StatusCreated, note)
}

func (h *NoteHandler) list(c *gin.Context) {
	notes, err := h.svc.List(c.Request.Context(), actor(c), searchParam(c), c.Query("sort"))
	if err != nil {
		_ = c.Error(err)
		return
	}
	c.JSON(http.StatusOK, notes)
}

func (h *NoteHandler) get(c *gin.Context) {
	id, ok := parseID(c)
	if !ok {
		return
	}
	note, err := h.svc.Get(c.Request.Context(), actor(c), id)
	if err != nil {
		_ = c.Error(err)
		return
	}
	c.JSON(http.StatusOK, note)
}

func (h *NoteHandler) update(c *gin.Context) {
	id, ok := parseID(c)
	if !ok {
		return
	}
	var req NoteRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		_ = c.Error(err)
		return
	}
	note, err := h.svc.Update(c.Request.Context(), actor(c), id, req.Title, req.Body, req.Priority, req.Pinned)
	if err != nil {
		_ = c.Error(err)
		return
	}
	c.JSON(http.StatusOK, note)
}

func (h *NoteHandler) delete(c *gin.Context) {
	id, ok := parseID(c)
	if !ok {
		return
	}
	if err := h.svc.Delete(c.Request.Context(), actor(c), id); err != nil {
		_ = c.Error(err)
		return
	}
	c.Status(http.StatusNoContent)
}

// searchParam reads ?search=. Go's query parser silently drops any pair that
// contains a raw ";", which would turn a search for "'; DROP ..." into "no
// filter". Escaping ";" first makes it an ordinary character.
func searchParam(c *gin.Context) string {
	q, err := url.ParseQuery(strings.ReplaceAll(c.Request.URL.RawQuery, ";", "%3B"))
	if err != nil {
		return ""
	}
	return q.Get("search")
}

func parseID(c *gin.Context) (uint, bool) {
	id, err := strconv.ParseUint(c.Param("id"), 10, 64)
	if err != nil {
		_ = c.Error(&badIDError{})
		return 0, false
	}
	return uint(id), true
}
