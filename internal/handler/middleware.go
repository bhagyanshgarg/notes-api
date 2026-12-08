package handler

import (
	"errors"
	"strings"

	"github.com/gin-gonic/gin"

	"github.com/bhagyanshgarg/notes-api/internal/service"
	"github.com/bhagyanshgarg/notes-api/pkg/response"
)

const (
	ctxUserID = "user_id"
	ctxRole   = "role"
)

// AuthRequired verifies the "Authorization: Bearer <token>" header and puts
// user_id and role in the context. Anything else is a 401.
func AuthRequired(tokens *service.AuthService) gin.HandlerFunc {
	return func(c *gin.Context) {
		scheme, token, found := strings.Cut(c.GetHeader("Authorization"), " ")
		if !found || scheme != "Bearer" || token == "" || strings.ContainsAny(token, " \t") {
			abort(c, response.Unauthorized("Missing or malformed Authorization header (expected: Bearer followed by one space and the token)"))
			return
		}
		claims, err := tokens.ParseToken(token)
		switch {
		case errors.Is(err, service.ErrTokenExpired):
			abort(c, response.Unauthorized("Token expired"))
			return
		case err != nil:
			abort(c, response.Unauthorized("Invalid token"))
			return
		}
		c.Set(ctxUserID, claims.UserID)
		c.Set(ctxRole, claims.Role)
		c.Next()
	}
}

// RequireRole allows only callers whose token carries the given role.
// Use it after AuthRequired.
func RequireRole(role string) gin.HandlerFunc {
	return func(c *gin.Context) {
		if got, _ := c.Get(ctxRole); got != role {
			abort(c, response.Forbidden("You do not have access to this resource"))
			return
		}
		c.Next()
	}
}

func abort(c *gin.Context, err error) {
	_ = c.Error(err)
	c.Abort()
}

// actor returns the caller set by AuthRequired.
func actor(c *gin.Context) service.Actor {
	id, _ := c.Get(ctxUserID)
	role, _ := c.Get(ctxRole)
	uid, _ := id.(uint)
	r, _ := role.(string)
	return service.Actor{UserID: uid, Role: r}
}
