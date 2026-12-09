import { useEffect, useState } from 'preact/hooks';
import { Cloud, LoaderCircle } from 'lucide-preact';
import { api, ApiError, errMsg } from '../lib/api';
import { Button } from '../ui/Button';
import { brandName } from '../lib/brand';

export function Login({ onSignedIn }: { onSignedIn: () => void }) {
  const [username, setUsername] = useState('');
  const [password, setPassword] = useState('');
  const [error, setError] = useState('');
  const [busy, setBusy] = useState(false);
  useEffect(() => { document.title = 'Sign in · ' + brandName.value; }, [brandName.value]);

  const submit = async (ev: Event) => {
    ev.preventDefault();
    setError('');
    setBusy(true);
    try {
      await api('POST', '/api/auth/login', { username: username.trim(), password });
      setPassword('');
      onSignedIn();
    } catch (e) {
      if (e instanceof ApiError && e.status === 429) setError('Too many attempts. Wait a few minutes and try again.');
      else if (e instanceof ApiError && e.code === 'invalid_credentials') setError('Wrong username or password.');
      else setError(errMsg(e));
    }
    setBusy(false);
  };

  return (
    <div class="center-page">
      <div class="login-card">
        <form class="card" onSubmit={submit}>
          <div class="card-header" style={{ alignItems: 'center', textAlign: 'center' }}>
            <span class="brand-mark"><Cloud /></span>
            <h1 class="card-title" style={{ fontSize: '1.25rem' }}>Sign in to {brandName.value}</h1>
            <p class="card-description">Your files, at home and on the go.</p>
          </div>
          <div class="card-content stack">
            <div class="field">
              <label class="label" for="login-user">Username</label>
              <input id="login-user" class="input" name="username" autocomplete="username" autocapitalize="none" spellcheck={false}
                required autofocus value={username} onInput={e => setUsername(e.currentTarget.value)} />
            </div>
            <div class="field">
              <label class="label" for="login-pw">Password</label>
              <input id="login-pw" class="input" name="password" type="password" autocomplete="current-password" required
                value={password} onInput={e => setPassword(e.currentTarget.value)} aria-invalid={error ? 'true' : undefined} />
            </div>
            {error && <p class="error-text" role="alert">{error}</p>}
            <Button type="submit" block disabled={busy}>{busy && <LoaderCircle class="spin" />}Sign in</Button>
          </div>
        </form>
      </div>
    </div>
  );
}
