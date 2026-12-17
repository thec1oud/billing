import React, { useEffect, useRef, useState } from 'react';
import { Link, useNavigate } from 'react-router-dom';
import { completeLogin } from '../auth/oidc';
import { useAppState } from '../context/AppState';

export const AuthCallback: React.FC = () => {
  const { setAccessToken } = useAppState();
  const navigate = useNavigate();
  const started = useRef(false);
  const [error, setError] = useState<string | null>(null);

  useEffect(() => {
    if (started.current) return;
    started.current = true;

    const params = new URLSearchParams(window.location.search);
    const providerError = params.get('error_description') || params.get('error');
    const code = params.get('code');
    const state = params.get('state');
    if (providerError) {
      setError(`Sign in failed: ${providerError}`);
      return;
    }
    if (!code || !state) {
      setError('The identity provider returned an incomplete sign-in response');
      return;
    }

    completeLogin(code, state)
      .then((token) => {
        setAccessToken(token);
        navigate('/', { replace: true });
      })
      .catch((cause: unknown) => {
        setError(cause instanceof Error ? cause.message : 'Sign in failed');
      });
  }, [navigate, setAccessToken]);

  return (
    <div className="container">
      <div className="card">
        <h2>Completing sign in</h2>
        {error ? (
          <>
            <p className="alert-error" style={{ marginTop: '1rem' }}>{error}</p>
            <Link to="/">Return to sign in</Link>
          </>
        ) : (
          <p style={{ marginTop: '1rem' }}>Verifying your identity...</p>
        )}
      </div>
    </div>
  );
};
