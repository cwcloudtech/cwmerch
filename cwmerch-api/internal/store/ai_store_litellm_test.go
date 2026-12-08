package store

import (
	"testing"

	"cwmerch-api/internal/models"
)

// A plain litellm connection's optional key is write-only: blank on update
// keeps the stored one, a new one replaces it; switching from another provider
// does not carry that provider's key over.
func TestKeepSecretsLiteLLMKey(t *testing.T) {
	litellm := models.AIConnection{Provider: "litellm", Format: models.AIFormatLiteLLM}
	stored := models.AIConnection{Provider: "litellm", Token: "sk-stored"}
	if got := KeepSecrets(litellm, stored); got.Token != "sk-stored" {
		t.Errorf("blank must keep the stored key: %q", got.Token)
	}
	changed := litellm
	changed.Token = " sk-new "
	if got := KeepSecrets(changed, stored); got.Token != "sk-new" {
		t.Errorf("a new key replaces it: %q", got.Token)
	}
	if got := KeepSecrets(litellm, models.AIConnection{Provider: "openai", Token: "sk-openai"}); got.Token != "" {
		t.Errorf("another provider's key must not be kept: %q", got.Token)
	}
	openai := models.AIConnection{Provider: "openai", Format: models.AIFormatOpenAI}
	if got := KeepSecrets(openai, models.AIConnection{Provider: "openai", Token: "sk-openai"}); got.Token != "sk-openai" {
		t.Errorf("openai keeps its key: %q", got.Token)
	}
}
