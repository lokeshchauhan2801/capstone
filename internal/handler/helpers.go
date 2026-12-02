// Package handler holds the Gin handlers, request/response DTOs and the
// router. Handlers bind and validate input, call a service, and report
// errors with c.Error so middleware.ErrorHandler writes one error shape.
package handler

import (
	"strconv"

	"github.com/gin-gonic/gin"
	"github.com/lokeshchauhan2801/capstone/pkg/response"
)

// bind decodes the JSON body into req and reports validation errors.
func bind(c *gin.Context, req any) bool {
	if err := c.ShouldBindJSON(req); err != nil {
		_ = c.Error(response.FromBindError(err))
		return false
	}
	return true
}

// pathID parses the :id path parameter.
func pathID(c *gin.Context) (uint, bool) {
	id, err := strconv.ParseUint(c.Param("id"), 10, 0)
	if err != nil || id == 0 {
		_ = c.Error(response.BadRequest("invalid_id", "id must be a positive integer"))
		return 0, false
	}
	return uint(id), true
}
