package handler_test

import (
	"strings"
	"testing"
	"time"
)

// TestTicketToApprovedReply is the Milestone 4 flow end to end: raising a
// ticket returns 201 at once, a draft appears in the background, and
// approving it posts the reply and sets waiting_customer.
func TestTicketToApprovedReply(t *testing.T) {
	s := newTestRouter(t)
	ana := s.user("ana@example.com", "customer")
	staff := s.user("sam@example.com", "staff")

	start := time.Now()
	w := s.do("POST", "/api/v1/tickets", ana, `{"subject":"Charged twice","body":"I was charged twice this month."}`)
	if w.Code != 201 {
		t.Fatalf("create: %d %s", w.Code, w.Body)
	}
	if took := time.Since(start); took > 200*time.Millisecond {
		t.Errorf("create took %v; triage must not run in the request", took)
	}

	waitFor(t, "AI draft", func() bool { return s.do("GET", "/api/v1/tickets/1/ai-draft", staff, "").Code == 200 })
	var draft struct {
		Status, Category, Priority, Reply, Model string
	}
	decode(t, s.do("GET", "/api/v1/tickets/1/ai-draft", staff, ""), &draft)
	if draft.Status != "pending" || draft.Category != "billing" || draft.Model != "test-model" {
		t.Errorf("draft = %+v", draft)
	}

	// Nothing reaches the customer before approval.
	if body := s.do("GET", "/api/v1/tickets/1", ana, "").Body.String(); strings.Contains(body, "refund") {
		t.Fatalf("customer sees the draft before approval: %s", body)
	}

	var approved struct {
		Draft   struct{ Status string }
		Message struct {
			Body     string
			AuthorID uint `json:"author_id"`
		}
		Ticket struct{ Status, Category, Priority string }
	}
	w = s.do("POST", "/api/v1/tickets/1/ai-draft/approve", staff, "")
	decode(t, w, &approved)
	if w.Code != 200 || approved.Draft.Status != "approved" || approved.Message.AuthorID != 2 ||
		approved.Ticket.Status != "waiting_customer" || approved.Ticket.Category != "billing" || approved.Ticket.Priority != "high" {
		t.Fatalf("approve: %d %s", w.Code, w.Body)
	}
	if body := s.do("GET", "/api/v1/tickets/1", ana, "").Body.String(); !strings.Contains(body, "We will refund the extra charge.") {
		t.Errorf("customer does not see the approved reply: %s", body)
	}
}

func TestDraftEndpoints(t *testing.T) {
	s := newTestRouter(t)
	ana := s.user("ana@example.com", "customer")
	staff := s.user("sam@example.com", "staff")
	admin := s.user("root@example.com", "admin")
	for _, subject := range []string{"Ticket one", "Ticket two", "Ticket three", "This will fail"} {
		s.do("POST", "/api/v1/tickets", ana, `{"subject":"`+subject+`","body":"help"}`)
	}
	waitFor(t, "drafts", func() bool {
		return s.do("GET", "/api/v1/tickets/3/ai-draft", staff, "").Code == 200 &&
			strings.Contains(s.do("GET", "/api/v1/tickets/4", staff, "").Body.String(), `"triage_status":"failed"`)
	})

	s.run(t, []tc{
		{"draft 200", "GET", "/api/v1/tickets/1/ai-draft", staff, "", 200, ""},
		{"draft 403 customer", "GET", "/api/v1/tickets/1/ai-draft", ana, "", 403, "forbidden"},
		{"draft 401", "GET", "/api/v1/tickets/1/ai-draft", "", "", 401, "unauthorized"},
		{"draft 404 failed triage", "GET", "/api/v1/tickets/4/ai-draft", staff, "", 404, "no_draft"},
		{"draft 404 missing ticket", "GET", "/api/v1/tickets/99/ai-draft", staff, "", 404, "not_found"},
		{"draft 400 bad id", "GET", "/api/v1/tickets/x/ai-draft", staff, "", 400, "invalid_id"},

		{"approve 403 customer", "POST", "/api/v1/tickets/1/ai-draft/approve", ana, "", 403, "forbidden"},
		{"approve 400 too long", "POST", "/api/v1/tickets/1/ai-draft/approve", staff, `{"reply":"` + strings.Repeat("a", 4001) + `"}`, 400, "validation_failed"},
		{"approve 400 blank edit", "POST", "/api/v1/tickets/1/ai-draft/approve", staff, `{"reply":"  "}`, 400, "blank_text"},
		{"approve 200 edited", "POST", "/api/v1/tickets/1/ai-draft/approve", staff, `{"reply":"Refund issued today."}`, 200, ""},
		{"approve 409 again", "POST", "/api/v1/tickets/1/ai-draft/approve", staff, "", 409, "draft_not_pending"},
		{"approve 404 no draft", "POST", "/api/v1/tickets/4/ai-draft/approve", staff, "", 404, "no_draft"},
		{"approve 400 bad id", "POST", "/api/v1/tickets/x/ai-draft/approve", staff, "", 400, "invalid_id"},

		{"reject 400 long reason", "POST", "/api/v1/tickets/2/ai-draft/reject", staff, `{"reason":"` + strings.Repeat("a", 501) + `"}`, 400, "validation_failed"},
		{"reject 200", "POST", "/api/v1/tickets/2/ai-draft/reject", staff, `{"reason":"wrong policy"}`, 200, ""},
		{"reject 200 without body", "POST", "/api/v1/tickets/3/ai-draft/reject", admin, "", 200, ""},
		{"reject 409 again", "POST", "/api/v1/tickets/2/ai-draft/reject", staff, "", 409, "draft_not_pending"},
		{"reject 403 customer", "POST", "/api/v1/tickets/2/ai-draft/reject", ana, "", 403, "forbidden"},
		{"reject 400 bad id", "POST", "/api/v1/tickets/x/ai-draft/reject", staff, "", 400, "invalid_id"},

		{"rerun 403 customer", "POST", "/api/v1/tickets/4/triage", ana, "", 403, "forbidden"},
		{"rerun 404", "POST", "/api/v1/tickets/99/triage", staff, "", 404, "not_found"},
		{"rerun 400 bad id", "POST", "/api/v1/tickets/x/triage", staff, "", 400, "invalid_id"},
		{"rerun 202", "POST", "/api/v1/tickets/2/triage", staff, "", 202, ""},

		{"stats 200 admin", "GET", "/api/v1/admin/stats", admin, "", 200, ""},
		{"stats 403 staff", "GET", "/api/v1/admin/stats", staff, "", 403, "forbidden"},
	})

	t.Run("re-run produces a new pending draft", func(t *testing.T) {
		waitFor(t, "new draft", func() bool {
			return strings.Contains(s.do("GET", "/api/v1/tickets/2/ai-draft", staff, "").Body.String(), `"status":"pending"`)
		})
	})

	t.Run("failed triage shows the reason to staff only", func(t *testing.T) {
		if body := s.do("GET", "/api/v1/tickets/4", staff, "").Body.String(); !strings.Contains(body, "model crashed") {
			t.Errorf("staff view = %s", body)
		}
		if body := s.do("GET", "/api/v1/tickets/4", ana, "").Body.String(); strings.Contains(body, "triage") {
			t.Errorf("customer view leaks triage: %s", body)
		}
	})

	t.Run("stats numbers", func(t *testing.T) {
		var st struct {
			TicketsByStatus   map[string]int `json:"tickets_by_status"`
			AvgFirstResponse  *float64       `json:"avg_first_response_seconds"`
			DraftApprovalRate *float64       `json:"draft_approval_rate"`
			TriageFailed      int            `json:"triage_failed"`
		}
		decode(t, s.do("GET", "/api/v1/admin/stats", admin, ""), &st)
		if st.TicketsByStatus["waiting_customer"] != 1 || st.TriageFailed != 1 || st.AvgFirstResponse == nil ||
			st.DraftApprovalRate == nil || *st.DraftApprovalRate < 0.33 || *st.DraftApprovalRate > 0.34 {
			t.Errorf("stats = %+v (approval %v)", st, st.DraftApprovalRate)
		}
	})
}
