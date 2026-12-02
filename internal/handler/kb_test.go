package handler_test

import (
	"strings"
	"testing"
)

func TestKBEndpoints(t *testing.T) {
	s := newTestRouter(t)
	customer := s.user("cus@example.com", "customer")
	staff := s.user("sam@example.com", "staff")
	admin := s.user("root@example.com", "admin")

	s.run(t, []tc{
		{"create 201 admin", "POST", "/api/v1/kb", admin, `{"title":"Reset your password","body":"Use the forgot password link."}`, 201, ""},
		{"create 201 second", "POST", "/api/v1/kb", admin, `{"title":"Refunds","body":"Refunds take 5 days."}`, 201, ""},
		{"create 403 staff", "POST", "/api/v1/kb", staff, `{"title":"Nope","body":"x"}`, 403, "forbidden"},
		{"create 400", "POST", "/api/v1/kb", admin, `{"title":"x"}`, 400, "validation_failed"},
		{"create 400 blank body", "POST", "/api/v1/kb", admin, `{"title":"Title","body":"  "}`, 400, "blank_text"},
		{"list 200 staff", "GET", "/api/v1/kb", staff, "", 200, ""},
		{"search 200 staff", "GET", "/api/v1/kb?q=refund", staff, "", 200, ""},
		{"list 403 customer", "GET", "/api/v1/kb", customer, "", 403, "forbidden"},
		{"list 401", "GET", "/api/v1/kb", "", "", 401, "unauthorized"},
		{"get 200", "GET", "/api/v1/kb/1", staff, "", 200, ""},
		{"get 404", "GET", "/api/v1/kb/99", staff, "", 404, "not_found"},
		{"get 400", "GET", "/api/v1/kb/x", staff, "", 400, "invalid_id"},
		{"update 200 admin", "PUT", "/api/v1/kb/1", admin, `{"title":"Reset password","body":"New steps."}`, 200, ""},
		{"update 403 staff", "PUT", "/api/v1/kb/1", staff, `{"title":"Reset password","body":"x"}`, 403, "forbidden"},
		{"update 404", "PUT", "/api/v1/kb/99", admin, `{"title":"Title","body":"x"}`, 404, "not_found"},
		{"update 400", "PUT", "/api/v1/kb/1", admin, `{}`, 400, "validation_failed"},
		{"update 400 bad id", "PUT", "/api/v1/kb/x", admin, `{"title":"Title","body":"x"}`, 400, "invalid_id"},
		{"delete 403 staff", "DELETE", "/api/v1/kb/1", staff, "", 403, "forbidden"},
		{"delete 204 admin", "DELETE", "/api/v1/kb/1", admin, "", 204, ""},
		{"delete 404", "DELETE", "/api/v1/kb/1", admin, "", 404, "not_found"},
		{"delete 400", "DELETE", "/api/v1/kb/x", admin, "", 400, "invalid_id"},
	})

	t.Run("search returns the matching article", func(t *testing.T) {
		var hits []struct {
			Title string `json:"title"`
		}
		decode(t, s.do("GET", "/api/v1/kb?q=refund", staff, ""), &hits)
		if len(hits) != 1 || !strings.HasPrefix(hits[0].Title, "Refunds") {
			t.Errorf("hits = %+v", hits)
		}
	})
}
