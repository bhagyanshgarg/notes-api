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
// handler, and the /api/v1 notes and auth routes.
func NewRouter(h *NoteHandler, auth *AuthHandler) *gin.Engine {
	response.UseJSONFieldNames()
	r := gin.New()
	r.Use(gin.Logger(), Recovery(), ErrorHandler())
	r.NoRoute(func(c *gin.Context) { _ = c.Error(response.NotFound("Route not found")) })

	v1 := r.Group("/api/v1")
	v1.POST("/notes", h.create)
	v1.GET("/notes", h.list)
	v1.GET("/notes/:id", h.get)
	v1.PUT("/notes/:id", h.update)
	v1.DELETE("/notes/:id", h.delete)
	auth.register(v1)
	return r
}

func (h *NoteHandler) create(c *gin.Context) {
	var req NoteRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		_ = c.Error(err)
		return
	}
	note, err := h.svc.Create(c.Request.Context(), req.Title, req.Body, req.Priority, req.Pinned)
	if err != nil {
		_ = c.Error(err)
		return
	}
	c.JSON(http.StatusCreated, note)
}

func (h *NoteHandler) list(c *gin.Context) {
	notes, err := h.svc.List(c.Request.Context(), searchParam(c))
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
	note, err := h.svc.Get(c.Request.Context(), id)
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
	note, err := h.svc.Update(c.Request.Context(), id, req.Title, req.Body, req.Priority, req.Pinned)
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
	if err := h.svc.Delete(c.Request.Context(), id); err != nil {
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
