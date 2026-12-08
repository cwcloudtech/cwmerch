package ai

// The plain litellm connection (global/ai-instruct-4): the same gateway as
// litellm-oidc-pkjwt, without the OIDC authentication. Same standard choice
// (openai | anthropic) and URL building (the base with exactly one /v1, then
// /chat/completions or /messages), reusing the OpenAI / Anthropic code; the
// optional API key goes as a Bearer, and any other authentication the gateway
// needs through the extra headers.

import (
	"context"
	"strings"

	"cwmerch-api/internal/models"
)

func (c *Client) askLiteLLM(ctx context.Context, connection models.AIConnection,
	model string, request Request) (Response, error) {
	gateway := connection
	gateway.Token = strings.TrimSpace(connection.Token)
	gateway.BaseURL = oidcAPIBase(connection.BaseURL)
	if connection.Standard == models.AIStandardAnthropic {
		return c.askAnthropic(ctx, gateway, model, request)
	}
	return c.askOpenAI(ctx, gateway, model, request)
}

// bearer is the Authorization header carrying key, or none when there is no
// key (a gateway that needs none, or authenticated by an extra header).
func bearer(key string) map[string]string {
	if strings.TrimSpace(key) == "" {
		return map[string]string{}
	}
	return map[string]string{"Authorization": "Bearer " + key}
}
