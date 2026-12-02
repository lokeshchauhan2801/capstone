package handler_test

import (
	"strings"
	"testing"
)

func TestTicketEndpoints(t *testing.T) {
	s := newTestRouter(t)
	ana := s.user("ana@example.com", "customer") // ID 1
	bob := s.user("bob@example.com", "customer") // ID 2
	staff := s.user("sam@example.com", "staff")  // ID 3
	admin := s.user("root@example.com", "admin") // ID 4

	create := func(token, subject string) {
		t.Helper()
		if w := s.do("POST", "/api/v1/tickets", token, `{"subject":"`+subject+`","body":"details"}`); w.Code != 201 {
			t.Fatalf("create: %d %s", w.Code, w.Body)
		}
	}
	create(ana, "Ana low")    // ticket 1
	create(ana, "Ana urgent") // ticket 2
	create(bob, "Bob high")   // ticket 3
	s.do("PATCH", "/api/v1/tickets/1", staff, `{"priority":"low"}`)
	s.do("PATCH", "/api/v1/tickets/2", staff, `{"priority":"urgent"}`)
	s.do("PATCH", "/api/v1/tickets/3", staff, `{"priority":"high","assignee_id":3}`)
	s.do("POST", "/api/v1/tickets/2/messages", staff, `{"body":"VIP customer, be careful","internal":true}`)

	s.run(t, []tc{
		{"create 201", "POST", "/api/v1/tickets", ana, `{"subject":"New one","body":"text"}`, 201, ""},
		{"create 400 short subject", "POST", "/api/v1/tickets", ana, `{"subject":"x","body":"text"}`, 400, "validation_failed"},
		{"create 400 blank body", "POST", "/api/v1/tickets", ana, `{"subject":"Hello","body":"   "}`, 400, "blank_text"},
		{"create 403 staff", "POST", "/api/v1/tickets", staff, `{"subject":"Hello","body":"text"}`, 403, "forbidden"},
		{"create 401", "POST", "/api/v1/tickets", "", `{"subject":"Hello","body":"text"}`, 401, "unauthorized"},

		{"list 200 customer", "GET", "/api/v1/tickets", ana, "", 200, ""},
		{"list 200 staff with filters", "GET", "/api/v1/tickets?status=open&priority=high&category=general&assignee=me&page=1&limit=10", staff, "", 200, ""},
		{"list 400 bad filter", "GET", "/api/v1/tickets?status=lost", staff, "", 400, "validation_failed"},
		{"list 400 limit too big", "GET", "/api/v1/tickets?limit=500", staff, "", 400, "validation_failed"},
		{"list 401", "GET", "/api/v1/tickets", "", "", 401, "unauthorized"},

		{"get 200 owner", "GET", "/api/v1/tickets/1", ana, "", 200, ""},
		{"get 200 staff", "GET", "/api/v1/tickets/3", staff, "", 200, ""},
		{"get 404 other customer", "GET", "/api/v1/tickets/3", ana, "", 404, "not_found"},
		{"get 404 missing", "GET", "/api/v1/tickets/999", staff, "", 404, "not_found"},
		{"get 400 bad id", "GET", "/api/v1/tickets/abc", ana, "", 400, "invalid_id"},

		{"reply 201 owner", "POST", "/api/v1/tickets/1/messages", ana, `{"body":"more info"}`, 201, ""},
		{"reply 201 staff internal", "POST", "/api/v1/tickets/1/messages", staff, `{"body":"note","internal":true}`, 201, ""},
		{"reply 403 customer internal", "POST", "/api/v1/tickets/1/messages", ana, `{"body":"x","internal":true}`, 403, "internal_staff_only"},
		{"reply 404 other customer", "POST", "/api/v1/tickets/3/messages", ana, `{"body":"hi"}`, 404, "not_found"},
		{"reply 400", "POST", "/api/v1/tickets/1/messages", ana, `{}`, 400, "validation_failed"},

		{"patch 200 staff", "PATCH", "/api/v1/tickets/1", staff, `{"status":"in_progress"}`, 200, ""},
		{"patch 200 admin", "PATCH", "/api/v1/tickets/1", admin, `{"category":"account"}`, 200, ""},
		{"patch 403 customer", "PATCH", "/api/v1/tickets/1", ana, `{"priority":"urgent"}`, 403, "forbidden"},
		{"patch 400 bad priority", "PATCH", "/api/v1/tickets/1", staff, `{"priority":"critical"}`, 400, "validation_failed"},
		{"patch 400 empty", "PATCH", "/api/v1/tickets/1", staff, `{}`, 400, "empty_update"},
		{"patch 400 customer as assignee", "PATCH", "/api/v1/tickets/1", staff, `{"assignee_id":2}`, 400, "invalid_assignee"},
		{"patch 404", "PATCH", "/api/v1/tickets/999", staff, `{"priority":"low"}`, 404, "not_found"},
		{"close 200", "PATCH", "/api/v1/tickets/1", staff, `{"status":"closed"}`, 200, ""},
		{"reopen closed 409", "PATCH", "/api/v1/tickets/1", staff, `{"status":"open"}`, 409, "invalid_transition"},
		{"reply to closed 409", "POST", "/api/v1/tickets/1/messages", ana, `{"body":"hello?"}`, 409, "ticket_closed"},
	})

	t.Run("customer never sees internal notes or triage fields", func(t *testing.T) {
		body := s.do("GET", "/api/v1/tickets/2", ana, "").Body.String()
		if strings.Contains(body, "VIP customer") || strings.Contains(body, `"internal":true`) || strings.Contains(body, "triage_status") {
			t.Errorf("customer view leaks staff data: %s", body)
		}
		if staffBody := s.do("GET", "/api/v1/tickets/2", staff, "").Body.String(); !strings.Contains(staffBody, "VIP customer") {
			t.Errorf("staff cannot see the internal note: %s", staffBody)
		}
	})

	t.Run("customer list holds only own tickets", func(t *testing.T) {
		var list struct {
			Items []struct {
				CustomerID uint `json:"customer_id"`
			} `json:"items"`
			Total int `json:"total"`
		}
		decode(t, s.do("GET", "/api/v1/tickets", bob, ""), &list)
		if list.Total != 1 || len(list.Items) != 1 || list.Items[0].CustomerID != 2 {
			t.Errorf("bob's list = %+v", list)
		}
	})

	t.Run("staff queue sorts by priority", func(t *testing.T) {
		var list struct {
			Items []struct {
				Priority string `json:"priority"`
			} `json:"items"`
			Page, Limit int
		}
		decode(t, s.do("GET", "/api/v1/tickets?status=open", staff, ""), &list)
		var got []string
		for _, it := range list.Items {
			got = append(got, it.Priority)
		}
		if strings.Join(got, ",") != "urgent,high,medium" {
			t.Errorf("queue priorities = %v", got)
		}
	})
}
