package handlers

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"cwmerch-api/internal/ai"
	"cwmerch-api/internal/models"
)

func TestProviderErrorDetail(t *testing.T) {
	h := &AIHandler{}
	conn := models.AIConnection{Provider: "openai", Model: "gpt-x", Token: "sk-secret-123456"}
	r := httptest.NewRequest(http.MethodPost, "/v1/ai/chat", nil)

	w := httptest.NewRecorder()
	h.writeProviderError(w, r, conn, ai.ErrRefused{Status: 401, Detail: "Incorrect API key sk-secret-123456",
		Body: `{"error":{"message":"Incorrect API key provided: sk-secret-123456"}}`, Endpoint: "POST https://api.test/v1/chat"}, true)
	var got struct {
		Message string        `json:"message"`
		Detail  aiErrorDetail `json:"detail"`
	}
	_ = json.Unmarshal(w.Body.Bytes(), &got)
	if w.Code != http.StatusBadGateway || got.Detail.Status != 401 || got.Detail.Endpoint != "POST https://api.test/v1/chat" || got.Detail.Provider != "openai" {
		t.Fatalf("detail: %d %+v", w.Code, got.Detail)
	}
	if strings.Contains(w.Body.String(), "sk-secret-123456") || !strings.Contains(got.Detail.Body, "***") {
		t.Fatalf("the key leaked: %s", w.Body.String())
	}

	w = httptest.NewRecorder()
	h.writeProviderError(w, r, conn, errors.New(`Post "https://g.test/v1/models:generate?key=sk-secret-123456": dial tcp: no such host`), true)
	if strings.Contains(w.Body.String(), "secret") || !strings.Contains(w.Body.String(), "no such host") {
		t.Fatalf("unreachable: %s", w.Body.String())
	}

	w = httptest.NewRecorder()
	h.writeProviderError(w, r, conn, ai.ErrRefused{Status: 500, Body: "boom"}, false)
	if strings.Contains(w.Body.String(), "detail") {
		t.Fatalf("no detail for visitors: %s", w.Body.String())
	}
}
