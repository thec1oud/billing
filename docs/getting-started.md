# Getting Started

Gebeta Billing requires **PostgreSQL**, **Redis**, and **RabbitMQ**. The local Docker Compose setup also starts a development-only OAuth2/OIDC provider.

Because of these dependencies, **deploying via Docker Compose is the recommended and easiest method**. It spins up the Gebeta Billing application alongside all its required databases and queues in a single, isolated environment.

---

## Installation Steps

### 1. Requirements
*   [Docker](https://docs.docker.com/get-docker/) installed.
*   [Docker Compose](https://docs.docker.com/compose/install/) installed.

### 2. Get the Repository
Compose builds the services from the repository, so clone it rather than downloading only the Compose file:

```bash
git clone https://github.com/thec1oud/billing.git
cd billing
```

### 3. Configuration
The checked-in Compose defaults are suitable for local development. To customize them, copy the example file:

```bash
cp .env.example .env
```

On Windows PowerShell, use `Copy-Item .env.example .env`.

The local identity settings are:

```env
AUTH_JWKS_URL=http://mock-idp:8080/default/jwks
AUTH_ISSUER=http://localhost:18081/default
AUTH_AUDIENCE=billing-api
WEB_OIDC_ISSUER=http://localhost:18081/default
WEB_OIDC_CLIENT_ID=billing-web
WEB_OIDC_AUDIENCE=billing-api
MOCK_IDP_PORT=18081
WEB_PORT=8081
```

The web app is available at `http://localhost:8081` and the mock IdP at `http://localhost:18081`. If either port is in use, choose separate available ports for `WEB_PORT` and `MOCK_IDP_PORT`; update `AUTH_ISSUER` and `WEB_OIDC_ISSUER` to `http://localhost:<MOCK_IDP_PORT>/default`. The Go and BFF `AUTH_JWKS_URL` stays on the Compose service URL.

The mock provider is for local development only. Replace these values with your production IdP's JWKS URL, issuer, audience, and registered SPA client before deploying. Production Compose requires explicit OIDC values and does not start the mock provider.

> [!NOTE]
> The API accepts HTTP JWKS only for localhost or the local `mock-idp` service in development. It requires HTTPS for other IdPs.
>
> Development-only invoice generation and fake payment routes are disabled by default. To enable them locally, set `ENABLE_DEV_ENDPOINTS=true` and set `FAKE_WEBHOOK_HMAC_SECRET` to the same random value of at least 32 bytes for both services. Do not enable this setting in production.
>
> When running the BFF directly with `npm run dev`, create `platform/bff/.env` from `platform/bff/.env.example`; the dev script loads that file. Use `AUTH_JWKS_URL=http://localhost:18081/default/jwks` and `AUTH_ISSUER=http://localhost:18081/default` for the local mock IdP (port `8081` is the web app). To use the development invoice and fake payment routes, set `ENABLE_DEV_ENDPOINTS=true` and the same `FAKE_WEBHOOK_HMAC_SECRET` (at least 32 bytes) in `platform/bff/.env` and the repository-root `.env` used by Docker Compose. Restart the BFF and Go API after changing these settings.
>
> The web app uses OAuth2 Authorization Code with PKCE. Its access token is held in the current browser session and automatically sent as a bearer token on API calls.
>
> Account, invoice, and subscription access is scoped to the verified token subject through `account_memberships`. A user who creates a new account becomes its owner. Existing accounts are not automatically assigned; an operator must provision memberships before users can access them. See the [BFF/API authorization notes](./api/platform-bff.md#account-membership-authorization).

### 4. Start the System
Start the services from the repository root:

```bash
docker compose up --build -d
```

**What happens next?**
1. Docker starts PostgreSQL, Redis, RabbitMQ, the development IdP, the billing API, the BFF, and the web app.
2. The databases will initialize.
3. The billing app automatically runs database migrations.
4. Open `http://localhost:8081` (or the configured `WEB_PORT`), click **Sign in**, and complete the mock IdP login. The mock IdP is available at `http://localhost:18081`.

The API starts without fetching JWKS. On the first authenticated API request it loads and caches the signing keys; if the IdP is unavailable then, authentication fails closed and the next request retries the JWKS fetch.

---

## Verifying the Installation

To verify the billing API is running, hit its health check endpoint:

```bash
curl http://localhost:8080/health
```

If everything is wired up correctly, you should receive a 200 OK response.
