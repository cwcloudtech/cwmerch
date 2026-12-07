package store

import (
	"testing"

	"cwmerch-api/internal/models"
)

// Header values are write-only: a value sent back blank keeps the stored one
// (same name, case-insensitive); a new value replaces it; reads drop them.
func TestKeepHeaderValues(t *testing.T) {
	stored := []models.AIHeader{{Name: "X-Tenant", Value: "acme"}, {Name: "X-Key", Value: "old"}}
	got := keepHeaderValues([]models.AIHeader{{Name: "x-tenant"}, {Name: "X-Key", Value: "new"}, {Name: "X-New"}}, stored)
	if got[0].Value != "acme" || !got[0].HasValue || got[1].Value != "new" || got[2].Value != "" || got[2].HasValue {
		t.Errorf("got %+v", got)
	}
	blank := blankHeaderValues(stored)
	if blank[0].Value != "" || blank[0].Name != "X-Tenant" || stored[0].Value != "acme" {
		t.Errorf("blank %+v, stored %+v", blank, stored)
	}
	if d := headersData(nil); d != nil {
		t.Errorf("no headers must not be stored: %+v", d)
	}
}
