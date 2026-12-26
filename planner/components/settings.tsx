'use client';
// Settings: preferences (inside the vault), and the account's sync tokens,
// authenticator and passphrase (on the server, never the plans themselves).
import { useEffect, useState, type FormEvent } from 'react';
import QRCode from 'qrcode';
import { api, type Me } from '@/lib/api.ts';
import * as V from '@/lib/vault.ts';
import { usePlanner } from '@/lib/state.tsx';
import { AREAS, type Area, type Settings as S } from '@/lib/model.ts';
import { ChoosePassphrase } from './auth.tsx';
import { Button, Card, Field, Input, Select } from './ui.tsx';

interface Token { id: string; label: string; created_at: string; last_used: string }
const when = (s: string) => (s ? new Date(s).toLocaleString(undefined, { dateStyle: 'medium', timeStyle: 'short' }) : 'never');

function Preferences() {
  const { data, change } = usePlanner();
  const set = (fn: (s: S) => void) => change((d) => fn(d.settings));
  const [domains, setDomains] = useState(data.settings.knowledgeDomains.join(', '));
  return (
    <Card title="Preferences">
      <div className="grid gap-4 sm:grid-cols-2">
        <Field label="Hours you can plan in a day">{(id) => <Input id={id} type="number" min={1} max={16} step={0.5} defaultValue={data.settings.capacity} onBlur={(e) => set((s) => { s.capacity = Number(e.target.value) || 8; })} />}</Field>
        <Field label="Week starts on">{(id) => <Select id={id} value={data.settings.weekStart} onChange={(e) => set((s) => { s.weekStart = Number(e.target.value) as 0 | 1; })}><option value={1}>Monday</option><option value={0}>Sunday</option></Select>}</Field>
        <Field label="Currency" hint="A code like USD, EUR or KES. Empty shows plain numbers.">{(id, d) => <Input id={id} aria-describedby={d} maxLength={3} defaultValue={data.settings.currency} onBlur={(e) => set((s) => { s.currency = e.target.value.trim().toUpperCase(); })} />}</Field>
        <Field label="Accent">{(id) => <Select id={id} value={data.settings.accent} onChange={(e) => set((s) => { s.accent = e.target.value as S['accent']; })}>{['teal', 'sky', 'mint', 'lilac'].map((a) => <option key={a} value={a}>{a[0].toUpperCase() + a.slice(1)}</option>)}</Select>}</Field>
      </div>
      <h3 className="mt-6 mb-2 font-semibold">Weekly targets</h3>
      <div className="grid grid-cols-2 gap-4 sm:grid-cols-4">
        {AREAS.map((a) => (
          <Field key={a.id} label={`${a.name}, hours`}>{(id) => <Input id={id} type="number" min={0} max={100} defaultValue={data.targets[a.id]} onBlur={(e) => change((d) => { d.targets[a.id as Area] = Number(e.target.value) || 0; })} />}</Field>
        ))}
      </div>
      <h3 className="mt-6 mb-2 font-semibold">Knowledge base</h3>
      <div className="grid gap-4 sm:grid-cols-2">
        <Field label="Site" hint="Your own knowledge site. Each topic opens at site/topic.">{(id, d) => <Input id={id} aria-describedby={d} type="url" placeholder="https://example.dev" defaultValue={data.settings.knowledgeBase} onBlur={(e) => set((s) => { s.knowledgeBase = e.target.value.trim(); })} />}</Field>
        <Field label="Topics" hint="Comma separated, like math, systems.">{(id, d) => <Input id={id} aria-describedby={d} value={domains} onChange={(e) => setDomains(e.target.value)}
          onBlur={() => set((s) => { s.knowledgeDomains = domains.split(',').map((x) => x.trim().replace(/[^a-z0-9._-]/gi, '')).filter(Boolean); })} />}</Field>
      </div>
    </Card>
  );
}

function SyncTokens() {
  const { toast } = usePlanner();
  const [list, setList] = useState<Token[]>([]);
  const [label, setLabel] = useState('');
  const [fresh, setFresh] = useState<{ token: string; label: string } | null>(null);
  const [err, setErr] = useState('');
  const load = () => api<{ tokens: Token[] }>('tokens').then((r) => setList(r.tokens), (e) => setErr(e.message));
  useEffect(() => { load(); }, []);
  const make = async (e: FormEvent) => {
    e.preventDefault(); setErr('');
    try {
      const r = await api<{ token: string; label: string }>('tokens', { label });
      setFresh(r); setLabel(''); load();
    } catch (x) { setErr((x as Error).message); }
  };
  return (
    <Card title="Sync tokens">
      <p className="mb-3 text-sm text-muted-foreground">A sync token lets <code className="font-mono">harness store sync</code> on one of your machines send its agent sessions to your Agents page. It can only send and read your sessions: nobody else, the admin included, sees them.</p>
      {fresh && (
        <div className="mb-4 rounded-md border border-primary bg-accent p-3">
          <p className="mb-2 text-sm font-medium">Token for “{fresh.label}”. It is shown once: put it in that machine’s shell profile now.</p>
          <p className="font-mono text-sm break-all select-all">export HARNESS_STORE_TOKEN={fresh.token}</p>
          <div className="mt-2 flex gap-2">
            <Button size="sm" onClick={async () => { await navigator.clipboard.writeText(`export HARNESS_STORE_TOKEN=${fresh.token}`); toast('Copied'); }}>Copy command ⧉</Button>
            <Button size="sm" variant="ghost" onClick={() => setFresh(null)}>Done</Button>
          </div>
        </div>
      )}
      <ul className="mb-3 grid gap-1.5">
        {list.map((t) => (
          <li key={t.id} className="flex flex-wrap items-center gap-2 rounded-md border border-border px-3 py-2">
            <span className="flex-1 font-medium">{t.label}</span>
            <span className="text-sm text-muted-foreground">made {when(t.created_at)} · last used {when(t.last_used)}</span>
            <Button size="sm" variant="danger" onClick={async () => { await api('tokens/revoke', { id: t.id }); toast(`Revoked “${t.label}”`); load(); }}>Revoke</Button>
          </li>
        ))}
        {list.length === 0 && <li className="text-sm text-muted-foreground">No tokens yet.</li>}
      </ul>
      <form onSubmit={make} className="flex flex-wrap items-end gap-2">
        <div className="min-w-48 flex-1"><Field label="Machine name" error={err}>{(id, d) => <Input id={id} aria-describedby={d} required maxLength={40} placeholder="Work laptop" value={label} onChange={(e) => setLabel(e.target.value)} />}</Field></div>
        <Button type="submit" variant="primary">Make token</Button>
      </form>
    </Card>
  );
}

function Authenticator() {
  const { user, toast } = usePlanner();
  const [on, setOn] = useState<boolean | null>(null);
  const [setup, setSetup] = useState<{ qr: string; secret: string } | null>(null);
  const [code, setCode] = useState('');
  const [pass, setPass] = useState('');
  const [err, setErr] = useState('');
  useEffect(() => { api<Me>('me').then((m) => setOn(!!m.totp)); }, []);
  const start = async () => {
    setErr('');
    try {
      const r = await api<{ uri: string; secret: string }>('2fa/setup', {});
      setSetup({ qr: await QRCode.toDataURL(r.uri, { margin: 1, width: 208 }), secret: r.secret });
    } catch (x) { setErr((x as Error).message); }
  };
  const enable = async (e: FormEvent) => {
    e.preventDefault(); setErr('');
    try { await api('2fa/enable', { code }); setOn(true); setSetup(null); setCode(''); toast('Authenticator on'); } catch (x) { setErr((x as Error).message); }
  };
  const disable = async (e: FormEvent) => {
    e.preventDefault(); setErr('');
    try {
      const me = await api<Me>('me');
      const { authKey } = await V.derive(pass, me.kdf_salt, me.kdf_iter);
      await api('2fa/disable', { code, auth_key: authKey });
      setOn(false); setCode(''); setPass(''); toast('Authenticator off');
    } catch (x) { setErr((x as Error).message); }
  };
  return (
    <Card title="Authenticator app">
      <p className="mb-3 text-sm text-muted-foreground">
        With an authenticator app (any that reads a QR code), signing in asks for its six-digit code after your passphrase, and resetting a forgotten passphrase needs the code together with your recovery code.
        Your plans are encrypted with keys only your passphrase and recovery code make, so the app adds a lock; it cannot open your plans alone.
      </p>
      {on === null ? <p className="text-sm text-muted-foreground">Checking…</p> : on ? (
        <form onSubmit={disable} className="grid gap-3 sm:grid-cols-[1fr_1fr_auto] sm:items-end">
          <p className="sm:col-span-3 font-medium text-primary">On for {user}.</p>
          <Field label="Passphrase">{(id) => <Input id={id} type="password" autoComplete="current-password" required value={pass} onChange={(e) => setPass(e.target.value)} />}</Field>
          <Field label="Current code" error={err}>{(id, d) => <Input id={id} aria-describedby={d} inputMode="numeric" autoComplete="one-time-code" required value={code} onChange={(e) => setCode(e.target.value)} />}</Field>
          <Button type="submit" variant="danger">Turn off</Button>
        </form>
      ) : setup ? (
        <form onSubmit={enable} className="grid gap-4 sm:grid-cols-[auto_1fr]">
          <img src={setup.qr} width={208} height={208} alt="QR code to add this planner to your authenticator app" className="rounded-md border border-border bg-white" />
          <div className="grid content-start gap-3">
            <p className="text-sm">Scan it with your app. Can’t scan? Enter this key by hand:</p>
            <p className="font-mono text-sm break-all select-all">{setup.secret.match(/.{1,4}/g)!.join(' ')}</p>
            <Field label="Code the app shows" error={err}>{(id, d) => <Input id={id} aria-describedby={d} inputMode="numeric" autoComplete="one-time-code" required value={code} onChange={(e) => setCode(e.target.value)} />}</Field>
            <div className="flex gap-2"><Button type="submit" variant="primary">Turn on</Button><Button variant="ghost" onClick={() => setSetup(null)}>Cancel</Button></div>
          </div>
        </form>
      ) : (
        <>
          <Button variant="primary" onClick={start}>Set up an authenticator</Button>
          {err && <p className="mt-2 text-sm text-destructive">{err}</p>}
        </>
      )}
    </Card>
  );
}

function Passphrase() {
  const { user, toast } = usePlanner();
  const [cur, setCur] = useState('');
  const [open, setOpen] = useState(false);
  if (!open) return <Card title="Passphrase"><Button onClick={() => setOpen(true)}>Change passphrase</Button></Card>;
  return (
    <Card title="Change passphrase">
      <div className="mb-4"><Field label="Current passphrase">{(id) => <Input id={id} type="password" autoComplete="current-password" required value={cur} onChange={(e) => setCur(e.target.value)} />}</Field></div>
      <ChoosePassphrase name={user} cta="Save passphrase" onDone={async (np) => {
        const me = await api<Me>('me');
        const c = await V.derive(cur, me.kdf_salt, me.kdf_iter);
        const dataKey = await V.unwrapDataKey(c.wrapKey, me.wrapped_key, user).catch(() => { throw new Error('The current passphrase is wrong.'); });
        await api('passphrase', { current_auth_key: c.authKey, ...(await V.keyMaterial(np, dataKey, user)) });
        setCur(''); setOpen(false); toast('Passphrase changed. Other devices are signed out.');
      }} />
    </Card>
  );
}

export function Settings() {
  const { signOut } = usePlanner();
  return (
    <div className="grid gap-4">
      <h1 className="text-xl font-semibold">Settings</h1>
      <Preferences />
      <SyncTokens />
      <Authenticator />
      <Passphrase />
      <Card title="This device"><Button onClick={signOut}>Sign out</Button></Card>
    </div>
  );
}
