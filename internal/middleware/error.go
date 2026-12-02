package middleware

import (
	"errors"
	"io"
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/lokeshchauhan2801/capstone/internal/service"
	"github.com/lokeshchauhan2801/capstone/pkg/response"
	"go.uber.org/zap"
)

// ErrorHandler writes the response for the last error a handler added with
// c.Error. It is the only place that turns errors into status codes.
func ErrorHandler(log *zap.Logger) gin.HandlerFunc {
	return func(c *gin.Context) {
		c.Next()

		if len(c.Errors) == 0 || c.Writer.Written() {
			return
		}
		err := c.Errors.Last().Err

		var appErr *response.AppError
		switch {
		case errors.As(err, &appErr):
			c.JSON(appErr.Status, appErr.Response())
		case errors.Is(err, service.ErrNotFound):
			c.JSON(http.StatusNotFound, response.New("not_found", err.Error(), nil))
		default:
			log.Error("internal error", zap.String("request_id", GetRequestID(c)), zap.Error(err))
			c.JSON(http.StatusInternalServerError, response.New("internal_error", "internal server error", nil))
		}
	}
}

// Recovery turns a panic into the standard 500 response, without a stack
// trace in the body, and keeps the server running.
func Recovery(log *zap.Logger) gin.HandlerFunc {
	return gin.CustomRecoveryWithWriter(io.Discard, func(c *gin.Context, recovered any) {
		log.Error("panic recovered",
			zap.String("request_id", GetRequestID(c)),
			zap.Any("panic", recovered),
			zap.Stack("stack"),
		)
		c.AbortWithStatusJSON(http.StatusInternalServerError,
			response.New("internal_error", "internal server error", nil))
	})
}
