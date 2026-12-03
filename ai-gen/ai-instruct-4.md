# ai-instruct-4 - Implement ClicToPay Payment Provider Integration (Tunisia)

Your task is to research, implement, and integrate **ClicToPay, provided by Société Monétique Tunisie (SMT)**, into the existing payment provider system.

The project already supports multiple payment providers (e.g. Stripe). ClicToPay must be implemented as another payment provider adapter, following exactly the same architecture, conventions, interfaces, and integration patterns as the existing providers.

## 1. Explore the existing codebase first

Before making any changes:

- Identify the existing payment provider architecture.
- Locate the Stripe adapter and all other payment provider implementations.
- Understand the common interfaces, abstractions, and contracts.
- Identify how providers are registered and instantiated.
- Understand how configuration, credentials, and environment variables are managed.
- Identify existing payment lifecycle handling, transaction persistence, callbacks, and webhook mechanisms.
- Review existing tests and coding conventions.

**Important:** Implement ClicToPay in the same location and structure as the existing payment provider adapters. Do not introduce a separate payment subsystem or unnecessarily modify the existing architecture.

## 2. Research the official ClicToPay API

Before implementing the adapter, research the official technical documentation.

Prioritize:

- Société Monétique Tunisie (SMT) official website.
- Official ClicToPay API documentation.
- Merchant integration guides.
- Documentation provided by Tunisian banks offering ClicToPay.
- Official SDKs and code examples, if available.

Do not confuse SMT's ClicToPay with the international Click to Pay service provided by EMVCo.

Investigate and document:

### Authentication
- Merchant credential requirements.
- Authentication mechanism.
- Credential transmission.
- Test and production environments.

### Payment initialization
- API endpoint and HTTP method.
- Required headers and parameters.
- Request and response formats.
- Merchant order identification.
- Amount and currency handling.
- Payment redirection URL retrieval.

### Payment verification
- Transaction status verification endpoint.
- Browser return URL behavior.
- Server-to-server callbacks or notifications.
- Notification authenticity verification.
- Definitive payment status retrieval.

### Additional operations
- Payment cancellation.
- Full and partial refunds.
- Transaction status retrieval.
- Expired transaction handling.
- Error codes and failure scenarios.

For every operation, identify the exact endpoint, HTTP method, parameters, response format, and expected behavior.

Never invent endpoints, parameters, or authentication mechanisms. If documentation is unavailable, explicitly identify what needs to be requested from SMT or the acquiring bank.

## 3. Implement the ClicToPay adapter

Once the existing architecture and API specifications are understood, implement ClicToPay as a first-class payment provider.

Requirements:

- Follow the same structure and conventions as Stripe and other existing providers.
- Implement the existing payment provider interface without changing its contract unnecessarily.
- Reuse existing services, models, repositories, and utilities wherever possible.
- Keep provider-specific API communication encapsulated within the ClicToPay adapter.
- Follow the existing dependency injection and provider registration mechanisms.
- Reuse existing HTTP clients and error-handling conventions.
- Keep the implementation consistent with the project's coding standards.

Implement all operations supported by the existing payment provider abstraction and confirmed by ClicToPay documentation.

At a minimum, investigate and implement where supported:

1. Payment session / transaction creation.
2. Payment URL retrieval.
3. Customer redirection.
4. Payment return handling.
5. Server-side payment verification.
6. Webhook / callback processing, if supported.
7. Payment status synchronization.
8. Cancellation and refund operations, if available.

Do not expose unsupported operations as if they were implemented.

## 4. Payment lifecycle and reliability

Ensure that the integration correctly handles:

- Pending payments.
- Successful payments.
- Declined payments.
- Cancelled payments.
- Expired sessions.
- Network errors and timeouts.
- Duplicate notifications.
- Repeated payment requests.
- Uncertain transaction outcomes.

Important security requirements:

- Never consider a browser redirect alone as proof of payment.
- Verify payment status server-side with ClicToPay whenever the API supports it.
- Validate notification authenticity using the documented mechanism.
- Prevent duplicate payment processing.
- Implement idempotent operations where appropriate.
- Never store card numbers or CVV values.
- Never expose merchant credentials to the frontend.
- Follow applicable PCI DSS requirements.

## 5. Configuration

Integrate ClicToPay configuration using the existing provider configuration mechanism.

Identify and implement all required settings, such as:

- Merchant identifier.
- API username/password or other documented credentials.
- API base URL.
- Environment (Sandbox / Production).
- Callback or return URLs, where required.

Follow existing naming conventions and configuration patterns.

Do not hardcode credentials, URLs, or environment-specific values.

Update `.env.example` or the project's equivalent configuration template with the necessary variables, without adding real credentials.

## 6. Testing

Add tests following the existing payment provider testing conventions.

Cover:

- Successful payment initialization.
- API authentication failures.
- Invalid payment parameters.
- Successful payment verification.
- Declined payments.
- Cancelled and expired transactions.
- Invalid or forged callbacks.
- Duplicate notifications.
- API timeouts and unexpected responses.
- Refunds and cancellations, if supported.

Mock external API requests where appropriate.

If a Sandbox environment is available, document how to configure and execute integration tests against it.

## 7. Documentation

Create `CLICTOPAY_INTEGRATION.md` in the project.

Include:

- Official documentation references and URLs.
- API authentication requirements.
- Available endpoints and operations.
- Configuration variables.
- Sandbox setup.
- Payment lifecycle.
- Callback and verification behavior.
- Supported and unsupported operations.
- Known limitations.
- Steps required to enable production payments.

Clearly distinguish documented behavior from assumptions or features requiring confirmation from SMT.

## 8. Implementation constraints

- Do not rewrite or refactor the existing payment provider system
