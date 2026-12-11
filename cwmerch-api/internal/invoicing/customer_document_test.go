package invoicing

import "testing"

func TestNoDocumentStatus(t *testing.T) {
	for status, none := range map[string]bool{"processing": false, "on-hold": false, "completed": false, "pending": false,
		"cancelled": true, "failed": true, "checkout-draft": true, "trash": true} {
		if got := noDocumentStatus(status); got != none {
			t.Errorf("%s: got %v, want %v", status, got, none)
		}
	}
}
