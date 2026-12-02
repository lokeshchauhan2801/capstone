package middleware

import (
	"slices"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/lokeshchauhan2801/capstone/internal/service"
)

const (
	ctxUserID = "user_id"
	ctxRole   = "role"
)

// AuthRequired accepts only requests with a valid "Authorization: Bearer
// <token>" header, and stores the caller's user_id and role in the context.
// Missing, malformed, expired or wrongly signed tokens get 401.
func AuthRequired(auth *service.AuthService) gin.HandlerFunc {
	return func(c *gin.Context) {
		token, ok := strings.CutPrefix(c.GetHeader("Authorization"), "Bearer ")
		if !ok || token == "" {
			_ = c.Error(service.ErrUnauthorized)
			c.Abort()
			return
		}
		actor, err := auth.ParseAccessToken(token)
		if err != nil {
			_ = c.Error(err)
			c.Abort()
			return
		}
		c.Set(ctxUserID, actor.UserID)
		c.Set(ctxRole, actor.Role)
		c.Next()
	}
}

// RequireRole lets the request through only if the caller has one of the
// roles. It must run after AuthRequired. Any other role gets 403.
func RequireRole(roles ...string) gin.HandlerFunc {
	return func(c *gin.Context) {
		if !slices.Contains(roles, c.GetString(ctxRole)) {
			_ = c.Error(service.ErrForbidden)
			c.Abort()
			return
		}
		c.Next()
	}
}

// Actor returns the caller that AuthRequired stored in the context.
func Actor(c *gin.Context) service.Actor {
	return service.Actor{UserID: c.GetUint(ctxUserID), Role: c.GetString(ctxRole)}
}
