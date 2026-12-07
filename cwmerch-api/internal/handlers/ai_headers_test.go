package handlers

import (
	"encoding/json"
	"strings"
	"testing"

	"cwmerch-api/internal/models"
)

// The extra headers' values are masked in the troubleshooting console like the key.
func TestRedactAIMasksHeaderValues(t *testing.T) {
	connection := models.AIConnection{Token: "sk-secret-key", Headers: []models.AIHeader{{Name: "X-Gateway-Key", Value: "gw-secret"}}}
	got := redactAI(`refused: key sk-secret-key, gateway gw-secret`, connection)
	if strings.Contains(got, "sk-secret-key") || strings.Contains(got, "gw-secret") {
		t.Errorf("not masked: %q", got)
	}
}

// The header values never reach a client: names and hasValue only.
func TestAIConnectionHeadersWriteOnly(t *testing.T) {
	raw, _ := json.Marshal(models.AIConnection{Headers: []models.AIHeader{{Name: "X-Gateway-Key", Value: "gw-secret", HasValue: true}}})
	if strings.Contains(string(raw), "gw-secret") || !strings.Contains(string(raw), `"hasValue":true`) {
		t.Errorf("json = %s", raw)
	}
}
