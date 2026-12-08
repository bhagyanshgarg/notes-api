package handler

import (
	"net/http"

	"github.com/gin-gonic/gin"

	"github.com/bhagyanshgarg/notes-api/internal/service"
)

type AdminHandler struct {
	users *service.UserService
}

func NewAdminHandler(users *service.UserService) *AdminHandler {
	return &AdminHandler{users: users}
}

func (h *AdminHandler) register(admin *gin.RouterGroup) {
	admin.GET("/users", h.listUsers)
}

func (h *AdminHandler) listUsers(c *gin.Context) {
	users, err := h.users.List(c.Request.Context())
	if err != nil {
		_ = c.Error(err)
		return
	}
	c.JSON(http.StatusOK, users)
}
