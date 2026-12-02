package response

import (
	"encoding/json"
	"errors"
	"net/http"
	"testing"

	"github.com/gin-gonic/gin/binding"
)

type sample struct {
	Title    string `json:"title" binding:"required,min=2,max=5"`
	Email    string `json:"email" binding:"omitempty,email"`
	Priority string `json:"priority" binding:"omitempty,oneof=low high"`
	Count    int    `json:"count" binding:"omitempty,gt=0"`
}

func TestFromBindErrorFieldMessages(t *testing.T) {
	tests := []struct {
		name string
		in   sample
		want ValidationDetails
	}{
		{"required", sample{}, ValidationDetails{"title": "is required"}},
		{"min", sample{Title: "x"}, ValidationDetails{"title": "must be at least 2 characters"}},
		{"max", sample{Title: "toolong"}, ValidationDetails{"title": "must be at most 5 characters"}},
		{"email", sample{Title: "ok", Email: "nope"}, ValidationDetails{"email": "must be a valid email address"}},
		{"oneof", sample{Title: "ok", Priority: "mid"}, ValidationDetails{"priority": "must be one of: low, high"}},
		{"other tags", sample{Title: "ok", Count: -1}, ValidationDetails{"count": "is invalid"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			appErr := FromBindError(binding.Validator.ValidateStruct(tt.in))
			if appErr.Status != http.StatusBadRequest || appErr.Code != "validation_failed" {
				t.Fatalf("got %d %q", appErr.Status, appErr.Code)
			}
			if len(appErr.Details) != len(tt.want) {
				t.Fatalf("details = %v, want %v", appErr.Details, tt.want)
			}
			for k, v := range tt.want {
				if appErr.Details[k] != v {
					t.Errorf("details[%q] = %q, want %q", k, appErr.Details[k], v)
				}
			}
		})
	}
}

func TestFromBindErrorInvalidJSON(t *testing.T) {
	var v sample
	err := json.Unmarshal([]byte("{"), &v)
	appErr := FromBindError(err)
	if appErr.Code != "invalid_json" || appErr.Status != http.StatusBadRequest {
		t.Errorf("got %+v", appErr)
	}
}

func TestErrorShape(t *testing.T) {
	appErr := BadRequest("invalid_id", "id must be a positive integer")
	var target *AppError
	if !errors.As(error(appErr), &target) || appErr.Error() != "id must be a positive integer" {
		t.Fatalf("AppError does not behave as an error: %v", appErr)
	}
	b, _ := json.Marshal(appErr.Response())
	if string(b) != `{"code":"invalid_id","message":"id must be a positive integer","details":{}}` {
		t.Errorf("JSON = %s", b)
	}
}
