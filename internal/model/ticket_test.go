package model

import "testing"

func TestCanTransition(t *testing.T) {
	tests := []struct {
		from, to string
		want     bool
	}{
		{StatusOpen, StatusInProgress, true},
		{StatusOpen, StatusOpen, true},
		{StatusWaitingCustomer, StatusResolved, true},
		{StatusResolved, StatusOpen, true},
		{StatusResolved, StatusInProgress, false},
		{StatusClosed, StatusOpen, false},
		{StatusClosed, StatusClosed, true},
		{"unknown", StatusOpen, false},
	}
	for _, tt := range tests {
		if got := CanTransition(tt.from, tt.to); got != tt.want {
			t.Errorf("CanTransition(%s, %s) = %v, want %v", tt.from, tt.to, got, tt.want)
		}
	}
}

func TestValidPriorityAndCategory(t *testing.T) {
	if !ValidPriority(PriorityUrgent) || ValidPriority("critical") {
		t.Error("ValidPriority")
	}
	if !ValidCategory(CategoryBilling) || ValidCategory("refunds") {
		t.Error("ValidCategory")
	}
}
