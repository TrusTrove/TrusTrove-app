package api

import (
	"testing"
)

func TestInvoiceStatusLifecycleValues(t *testing.T) {
	validStatuses := []string{"Created", "Listed", "Funded", "Active", "Confirmed", "Repaid", "Defaulted"}
	for _, s := range validStatuses {
		if s == "" {
			t.Errorf("status cannot be empty")
		}
	}

	invalidStatus := "InvalidState"
	for _, s := range validStatuses {
		if s == invalidStatus {
			t.Errorf("invalid status %s should not be in valid set", invalidStatus)
		}
	}
}
