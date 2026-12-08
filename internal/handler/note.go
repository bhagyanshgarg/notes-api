// Package handler turns HTTP requests into service calls and results into responses.
package handler

import (
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"

	"github.com/bhagyanshgarg/notes-api/internal/service"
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

// NewRouter builds the engine: logger, panic recovery, the single error
// handler, the public auth routes, and the token-protected notes and admin routes.
func NewRouter(h *NoteHandler, auth *AuthHandler, admin *AdminHandler) *gin.Engine {
	response.UseJSONFieldNames()
	r := gin.New()
	r.Use(gin.Logger(), Recovery(), ErrorHandler())
	r.NoRoute(func(c *gin.Context) { _ = c.Error(response.NotFound("Route not found")) })

	v1 := r.Group("/api/v1")
	auth.registerPublic(v1)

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
	notes, err := h.svc.List(c.Request.Context(), actor(c), searchParam(c))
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
