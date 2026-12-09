import { useEffect, useState } from 'preact/hooks';
import { Check, Copy, KeyRound, LoaderCircle, Monitor, Moon, Plus, Sun } from 'lucide-preact';
import { api, errCode, errMsg } from '../lib/api';
import { fmtDate, fmtDay } from '../lib/format';
import type { NewToken, TokenInfo } from '../lib/types';
import { Button } from '../ui/Button';
import { confirmDialog } from '../ui/dialog';
import { Segmented } from '../ui/misc';
import { copyText, toast } from '../ui/toast';
import { auth, server, theme, user } from './state';

export function SettingsView() {
  return (
    <>
      <div class="page-head">
        <div class="grow">
          <h1 class="page-title">Settings</h1>
          <p class="page-sub">Your account, app tokens and how lite-cloud looks.</p>
        </div>
      </div>
      <div class="settings">
        <Appearance />
        <Account />
        <Password />
        <Tokens />
        {server.value?.webdav && <WebDav />}
      </div>
    </>
  );
}

function Card({ title, description, children }: { title: string; description?: string; children: preact.ComponentChildren }) {
  return (
    <section class="card">
      <div class="card-header">
        <h2 class="card-title">{title}</h2>
        {description && <p class="card-description">{description}</p>}
      </div>
      <div class="card-content">{children}</div>
    </section>
  );
}

function Appearance() {
  return (
    <Card title="Appearance" description="Light, dark, or follow your device.">
      <Segmented label="Theme" value={theme.value} onChange={v => { theme.value = v; }}
        options={[{ value: 'light', label: 'Light', icon: Sun }, { value: 'dark', label: 'Dark', icon: Moon }, { value: 'system', label: 'System', icon: Monitor }]} />
    </Card>
  );
}

function Account() {
  const u = user.value!, s = server.value;
  return (
    <Card title="Account">
      <div class="settings-row">
        <div class="row-flex">
          <span class="avatar" aria-hidden="true">{u.username.slice(0, 2)}</span>
          <div>
            <div style={{ fontWeight: 500 }}>{u.username}</div>
            <div class="hint">Member since {fmtDay(u.created_at)}</div>
          </div>
        </div>
        {s && <span class="badge badge-secondary">{s.name} {s.version}</span>}
      </div>
    </Card>
  );
}

function Password() {
  const [cur, setCur] = useState('');
  const [next, setNext] = useState('');
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState('');
  const submit = async (ev: Event) => {
    ev.preventDefault();
    setError('');
    if (next.length < 8) { setError('The new password needs at least 8 characters.'); return; }
    setBusy(true);
    try {
      await api('POST', '/api/auth/password', { current: cur, new: next });
      toast.success('Password changed. Sign in again with the new one.');
      setTimeout(() => { auth.value = 'signed-out'; }, 1200);
    } catch (err) {
      setError(errCode(err) === 'invalid_credentials' ? 'The current password is wrong.' : errMsg(err));
    }
    setBusy(false);
  };
  return (
    <Card title="Change password" description="This signs out every browser. Apps using tokens stay signed in.">
      <form class="stack" onSubmit={submit}>
        {/* Hidden username field so password managers know which account this is. */}
        <input type="text" autocomplete="username" value={user.value?.username} hidden readOnly />
        <div class="field">
          <label class="label" for="pw-cur">Current password</label>
          <input id="pw-cur" class="input" type="password" autocomplete="current-password" required value={cur} onInput={e => setCur(e.currentTarget.value)} />
        </div>
        <div class="field">
          <label class="label" for="pw-new">New password</label>
          <input id="pw-new" class="input" type="password" autocomplete="new-password" required minLength={8} value={next} onInput={e => setNext(e.currentTarget.value)} />
          <p class="hint">At least 8 characters.</p>
        </div>
        {error && <p class="error-text" role="alert">{error}</p>}
        <div><Button type="submit" disabled={busy || !cur || !next}>{busy && <LoaderCircle class="spin" />}Change password</Button></div>
      </form>
    </Card>
  );
}

function Tokens() {
  const [tokens, setTokens] = useState<TokenInfo[] | null>(null);
  const [name, setName] = useState('');
  const [created, setCreated] = useState<NewToken | null>(null);
  const load = () => api<{ tokens: TokenInfo[] }>('GET', '/api/auth/tokens').then(r => setTokens(r.tokens), e => toast.error(errMsg(e)));
  useEffect(() => { load(); }, []);

  const create = async (ev: Event) => {
    ev.preventDefault();
    try {
      const res = await api<NewToken>('POST', '/api/auth/tokens', { name: name.trim() || 'token' });
      setName('');
      setCreated(res);
      load();
    } catch (err) { toast.error(errMsg(err)); }
  };
  const revoke = async (t: TokenInfo) => {
    if (!await confirmDialog({ title: `Revoke "${t.name}"?`, description: 'Apps and scripts using this token are signed out right away.', confirm: 'Revoke', destructive: true })) return;
    try { await api('DELETE', '/api/auth/tokens/' + t.id); toast.success('Token revoked'); load(); }
    catch (err) { toast.error(errMsg(err)); }
  };

  return (
    <Card title="App tokens" description="Long-lived passwords for the Android app, scripts and WebDAV. Each one can be revoked on its own.">
      <div class="stack">
        {created && (
          <div class="alert alert-success">
            <Check />
            <div class="grow stack-sm">
              <span class="alert-title">Token “{created.info.name}” created. Copy it now: it won't be shown again.</span>
              <div class="code-box">
                <span>{created.token}</span>
                <Button variant="ghost" size="icon-sm" aria-label="Copy token" onClick={() => copyText(created.token, 'Token')}><Copy /></Button>
              </div>
            </div>
          </div>
        )}
        {tokens && tokens.length > 0 && (
          <div class="items">
            {tokens.map(t => (
              <div key={t.id} class="item">
                <span class="thumb other"><KeyRound /></span>
                <div class="item-body">
                  <span class="item-title truncate">{t.name}</span>
                  <span class="item-meta"><span class="sep">Created {fmtDate(t.created_at)}</span><span class="sep">{t.last_used_at ? 'Last used ' + fmtDate(t.last_used_at) : 'Never used'}</span></span>
                </div>
                <div class="item-actions">
                  <Button variant="ghost-destructive" size="sm" onClick={() => revoke(t)}>Revoke</Button>
                </div>
              </div>
            ))}
          </div>
        )}
        {tokens && !tokens.length && <p class="hint">No app tokens yet.</p>}
        <form class="row-flex" onSubmit={create}>
          <input class="input grow" type="text" aria-label="New token name" placeholder="Name, e.g. laptop WebDAV" value={name} onInput={e => setName(e.currentTarget.value)} />
          <Button type="submit" variant="outline"><Plus />Create</Button>
        </form>
      </div>
    </Card>
  );
}

function WebDav() {
  const url = location.origin + '/dav/';
  return (
    <Card title="WebDAV" description={`Mount your files on a computer. Username: ${user.value?.username}. Password: your password or, better, an app token.`}>
      <div class="code-box">
        <span>{url}</span>
        <Button variant="ghost" size="icon-sm" aria-label="Copy WebDAV address" onClick={() => copyText(url, 'Address')}><Copy /></Button>
      </div>
    </Card>
  );
}
