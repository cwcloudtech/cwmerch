package handlers

import (
	"reflect"

	"cwmerch-api/internal/models"
	"cwmerch-api/internal/openapi"
)

// EndpointDocs maps "METHOD /route" to the request shape the OpenAPI generator
// can't derive from the router alone: the JSON body struct (its schema is
// reflected, so it tracks the struct), and the query parameters the handler
// reads. Only this route→doc mapping is maintained by hand — add a line to
// document another endpoint's body or query params.
//
// It lives in this package (not openapi) because almost every payload is an
// unexported handler type (registerPayload, clientPayload, chatPayload, …)
// that only this package can name.
//
// The route keys are the patterns chi.Walk emits, so an index route registered
// as Post("/") carries a trailing slash (e.g. "POST /v1/organizations/") while
// a named sub-path does not.
func EndpointDocs() map[string]openapi.EndpointDoc {
	t := reflect.TypeOf
	body := func(v any) openapi.EndpointDoc { return openapi.EndpointDoc{Body: t(v)} }
	// contract documents a route's whole exchange — the request body, the 200
	// answer and the refusal — each with a sentence of its own. Only an endpoint
	// written to somebody else's contract wants this: whoever integrates against
	// it reads /openapi.json and never this repository, so "OK" tells them
	// nothing about the fields their parser has to read. Every other route stays
	// on body(...) and the bare 200, because its reply is readable in the handler
	// and a response schema maintained by hand would drift from it.
	contract := func(in, out, bad any, success, refusal string) openapi.EndpointDoc {
		return openapi.EndpointDoc{
			Body:               t(in),
			Answer:             t(out),
			AnswerDescription:  success,
			Failure:            t(bad),
			FailureDescription: refusal,
		}
	}

	docs := map[string]openapi.EndpointDoc{
		// --- public (registration / login / password / contact) ---
		"POST /v1/contact":               body(contactPayload{}),
		"POST /v1/users/":                body(registerPayload{}),
		"POST /v1/users/login":           body(credentials{}),
		"POST /v1/users/forgot-password": body(forgotPasswordPayload{}),
		"POST /v1/users/reset-password":  body(resetPasswordPayload{}),

		// --- login MFA (challenge/ceremony tokens, pre-session) ---
		"POST /v1/users/login/mfa/totp":            body(mfaTOTPLoginPayload{}),
		"POST /v1/users/login/mfa/webauthn/begin":  body(mfaChallengeTokenPayload{}),
		"POST /v1/users/login/mfa/webauthn/finish": body(mfaWebAuthnFinishPayload{}),

		// --- own account (profile / config file / MFA enrolment) ---
		"PUT /v1/users/me":                               body(updateProfilePayload{}),
		"PUT /v1/users/me/picture":                       body(updatePicturePayload{}),
		"POST /v1/users/me/mfa/totp/confirm":             body(mfaCodePayload{}),
		"POST /v1/users/me/mfa/webauthn/register/finish": body(mfaWebAuthnRegisterFinishPayload{}),

		// --- admin (superuser) ---
		"PUT /v1/admin/users/{id}":    body(adminUpdateUserPayload{}),
		"POST /v1/admin/users/import": body(importUserPayload{}),
		"POST /v1/admin/users/copy": body(struct {
			Email     string `json:"email"`
			TargetAPI string `json:"targetApi"`
			TargetKey string `json:"targetKey"`
			Update    bool   `json:"update"`
		}{}),
		"PUT /v1/admin/ip-bans/": body(models.IpBanAction{}),

		// --- AI assistant ---
		"POST /v1/ai/connections/":      body(aiConnectionPayload{}),
		"PUT /v1/ai/connections/{id}":   body(aiConnectionPayload{}),
		"POST /v1/ai/connections/order": body(aiOrderPayload{}),
		"POST /v1/ai/connections/test": contract(aiTestPayload{}, aiTestResponse{}, errorBody{},
			"The outcome of the test (nothing is saved): ok, http_code, duration_ms, endpoint; on failure step (token | model) and body "+
				"(secrets masked); request (and token_request) is the request sent, to reproduce it: the API key and the extra "+
				"headers' values as placeholders, the litellm-oidc-pkjwt Bearer in clear.",
			"400 a payload a save would refuse (same i18n codes), 404 an id that is not one of the caller's subscriptions."),
		"POST /v1/ai/connections/{id}/shares": body(aiGrantPayload{}),
		"POST /v1/ai/chat": contract(chatPayload{}, chatResponse{}, aiChatErrorBody{},
			"The assistant's answer, stored in the conversation.",
			"502 the provider refused or could not be reached: detail is the troubleshooting console (provider's HTTP status, "+
				"endpoint, body, cid, secrets masked) and request (or token_request when the OIDC token request failed) the call "+
				"that failed as sent, every secret (keys, Bearer, extra headers' values, ai-agent tool key, secret fields of the "+
				"tools payload) replaced by *******; 428 no AI subscription, 404 an unknown subscription or conversation."),
		// The CWAI external adapter, the one endpoint whose reply is a contract
		// somebody else parses: https://www.cwcloud.tech/docs/tutorials/cwai#external-adapter-interface
		"POST /v1/ai/cwcloud/adapter": contract(cwcloudAdapterPayload{}, cwcloudAdapterResponse{}, errorBody{},
			"The answer. `status` is \"ok\", the assistant's reply is the text in `message` (Markdown, and the only place it is — nothing is attached), "+
				"and `usage` carries what the call cost on the subscription that was spent: `prompt_tokens`, `completion_tokens` and their sum `total_tokens`.",
			"A refusal, carrying no answer: `message` says what went wrong and `i18n_code` is cwmerch's own code for it. "+
				"The HTTP status says it too — 400 a malformed body or an empty prompt, 401 a bad or missing credential, 404 an `adapter` naming a subscription that is not the caller's, "+
				"428 a caller with no AI subscription at all, 502 a provider that refused or could not be reached."),
		"DELETE /v1/ai/conversations/": body(deleteConversationsPayload{}),
	}
	for k, v := range shopDocs() {
		docs[k] = v
	}
	for k, v := range reportsCustomersReviewsDocs() {
		docs[k] = v
	}
	// routes answer with and without a trailing slash: document both
	for k, v := range docs {
		if len(k) > 1 && k[len(k)-1] == '/' {
			if _, ok := docs[k[:len(k)-1]]; !ok {
				docs[k[:len(k)-1]] = v
			}
		}
	}
	return docs
}
