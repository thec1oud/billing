interface OIDCMetadata {
  issuer: string;
  authorization_endpoint: string;
  token_endpoint: string;
}

interface TokenResponse {
  access_token?: unknown;
  token_type?: unknown;
  error?: unknown;
  error_description?: unknown;
}

const STATE_KEY = 'billingOidcState';
const VERIFIER_KEY = 'billingOidcCodeVerifier';

function configuration() {
  const issuer = import.meta.env.VITE_OIDC_ISSUER?.trim();
  const clientId = import.meta.env.VITE_OIDC_CLIENT_ID?.trim();
  const audience = import.meta.env.VITE_OIDC_AUDIENCE?.trim();
  if (!issuer || !clientId || !audience) {
    throw new Error('OIDC issuer, client ID, and audience must be configured');
  }
  return { issuer, clientId, audience };
}

async function getMetadata(issuer: string): Promise<OIDCMetadata> {
  const discoveryUrl = `${issuer.replace(/\/+$/, '')}/.well-known/openid-configuration`;
  const response = await fetch(discoveryUrl);
  if (!response.ok) {
    throw new Error(`OIDC discovery failed with HTTP ${response.status}`);
  }

  const metadata = (await response.json()) as Partial<OIDCMetadata>;
  if (
    metadata.issuer !== issuer ||
    typeof metadata.authorization_endpoint !== 'string' ||
    typeof metadata.token_endpoint !== 'string'
  ) {
    throw new Error('OIDC discovery returned invalid or mismatched metadata');
  }
  return metadata as OIDCMetadata;
}

function base64Url(bytes: Uint8Array): string {
  let binary = '';
  for (const byte of bytes) {
    binary += String.fromCharCode(byte);
  }
  return btoa(binary).replace(/\+/g, '-').replace(/\//g, '_').replace(/=+$/, '');
}

function randomValue(): string {
  return base64Url(crypto.getRandomValues(new Uint8Array(32)));
}

async function codeChallenge(verifier: string): Promise<string> {
  const digest = await crypto.subtle.digest('SHA-256', new TextEncoder().encode(verifier));
  return base64Url(new Uint8Array(digest));
}

export async function beginLogin(): Promise<void> {
  const { issuer, clientId, audience } = configuration();
  const metadata = await getMetadata(issuer);
  const state = randomValue();
  const verifier = randomValue();
  sessionStorage.setItem(STATE_KEY, state);
  sessionStorage.setItem(VERIFIER_KEY, verifier);

  const authorizationUrl = new URL(metadata.authorization_endpoint);
  const parameters = new URLSearchParams(authorizationUrl.search);
  for (const [key, value] of Object.entries({
    response_type: 'code',
    client_id: clientId,
    redirect_uri: new URL('/auth/callback', window.location.origin).toString(),
    scope: 'openid profile',
    state,
    code_challenge: await codeChallenge(verifier),
    code_challenge_method: 'S256',
    audience,
  })) {
    parameters.set(key, value);
  }
  authorizationUrl.search = parameters.toString();
  window.location.assign(authorizationUrl.toString());
}

export async function completeLogin(code: string, returnedState: string): Promise<string> {
  const expectedState = sessionStorage.getItem(STATE_KEY);
  const verifier = sessionStorage.getItem(VERIFIER_KEY);
  sessionStorage.removeItem(STATE_KEY);
  sessionStorage.removeItem(VERIFIER_KEY);

  if (!expectedState || !verifier || returnedState !== expectedState) {
    throw new Error('OIDC login state is missing or invalid; please sign in again');
  }

  const { issuer, clientId, audience } = configuration();
  const metadata = await getMetadata(issuer);
  const response = await fetch(metadata.token_endpoint, {
    method: 'POST',
    headers: { 'Content-Type': 'application/x-www-form-urlencoded' },
    body: new URLSearchParams({
      grant_type: 'authorization_code',
      client_id: clientId,
      code,
      redirect_uri: new URL('/auth/callback', window.location.origin).toString(),
      code_verifier: verifier,
      audience,
    }),
  });
  const tokenResponse = (await response.json()) as TokenResponse;
  if (!response.ok) {
    const description =
      typeof tokenResponse.error_description === 'string'
        ? tokenResponse.error_description
        : typeof tokenResponse.error === 'string'
          ? tokenResponse.error
          : `HTTP ${response.status}`;
    throw new Error(`OIDC token exchange failed: ${description}`);
  }
  if (
    typeof tokenResponse.access_token !== 'string' ||
    (tokenResponse.token_type !== undefined &&
      (typeof tokenResponse.token_type !== 'string' ||
        tokenResponse.token_type.toLowerCase() !== 'bearer'))
  ) {
    throw new Error('OIDC token response did not contain a bearer access token');
  }
  return tokenResponse.access_token;
}
