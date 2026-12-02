// Package response defines the single error shape every endpoint returns.
package response

import (
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/go-playground/validator/v10"
)

// ValidationDetails maps a JSON field name to a human-readable message.
type ValidationDetails map[string]string

// ErrorResponse is the body of every error response.
type ErrorResponse struct {
	Code    string            `json:"code"`
	Message string            `json:"message"`
	Details ValidationDetails `json:"details"`
}

// AppError is an error that already knows its status code and response body.
type AppError struct {
	Status  int
	Code    string
	Message string
	Details ValidationDetails
}

func (e *AppError) Error() string { return e.Message }

// Response converts the error to the body sent to the client.
func (e *AppError) Response() ErrorResponse {
	return New(e.Code, e.Message, e.Details)
}

// New builds an ErrorResponse; details is never null in the JSON.
func New(code, message string, details ValidationDetails) ErrorResponse {
	if details == nil {
		details = ValidationDetails{}
	}
	return ErrorResponse{Code: code, Message: message, Details: details}
}

// BadRequest returns a 400 AppError.
func BadRequest(code, message string) *AppError {
	return &AppError{Status: http.StatusBadRequest, Code: code, Message: message}
}

// FromBindError turns an error from ShouldBindJSON into a 400 AppError. For
// validation failures it lists a message for every invalid field.
func FromBindError(err error) *AppError {
	var ve validator.ValidationErrors
	if !errors.As(err, &ve) {
		return BadRequest("invalid_json", "request body is not valid JSON")
	}
	details := ValidationDetails{}
	for _, fe := range ve {
		details[strings.ToLower(fe.Field())] = fieldMessage(fe)
	}
	return &AppError{
		Status:  http.StatusBadRequest,
		Code:    "validation_failed",
		Message: "one or more fields are invalid",
		Details: details,
	}
}

func fieldMessage(fe validator.FieldError) string {
	switch fe.Tag() {
	case "required":
		return "is required"
	case "min":
		return fmt.Sprintf("must be at least %s characters", fe.Param())
	case "max":
		return fmt.Sprintf("must be at most %s characters", fe.Param())
	case "email":
		return "must be a valid email address"
	case "oneof":
		return "must be one of: " + strings.ReplaceAll(fe.Param(), " ", ", ")
	default:
		return "is invalid"
	}
}
