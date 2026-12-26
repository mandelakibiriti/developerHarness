'use client';
// Signing in, unlocking, accepting an invite and recovering. The passphrase
// and recovery code are used here and dropped; only derived keys are sent.
import { useEffect, useState, type FormEvent, type ReactNode } from 'react';
import { api, ApiError, type LoginReply, type Me } from '@/lib/api.ts';
import * as V from '@/lib/vault.ts';
import { Button, Field, Input } from './ui.tsx';

export interface Unlocked { user: string; dataKey: CryptoKey; recoveryCode?: string }

function Page({ title, lead, children }: { title: string; lead: ReactNode; children: ReactNode }) {
  return (
    <main id="main" className="grid min-h-dvh place-items-center p-4">
      <div className="fade-in w-full max-w-md rounded-lg border border-border bg-card p-6 shadow-sm">
        <p className="mb-4 text-sm font-semibold tracking-wide text-primary">Planner</p>
        <h1 className="text-2xl font-semibold">{title}</h1>
        <p className="mt-2 mb-5 text-muted-foreground">{lead}</p>
        {children}
      </div>
    </main>
  );
}

const msg = (e: unknown) => (e instanceof Error ? e.message : String(e));

function useSubmit(fn: () => Promise<void>) {
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState('');
  const submit = async (e: FormEvent) => {
    e.preventDefault();
    setError('');
    setBusy(true);
    try { await fn(); } catch (x) { setError(msg(x)); } finally { setBusy(false); }
  };
  return { busy, error, setError, submit };
}

const Err = ({ text }: { text: string }) => <p role="alert" className="min-h-5 text-sm text-destructive">{text}</p>;

function CodeStep({ challenge: first, onDone }: { challenge: string; onDone: (r: LoginReply) => Promise<void> }) {
  const [challenge, setChallenge] = useState(first);
  const [code, setCode] = useState('');
  const s = useSubmit(async () => {
    try {
      await onDone(await api<LoginReply>('login/code', { challenge, code }));
    } catch (x) {
      const next = (x as ApiError).body?.challenge;
      if (typeof next === 'string') setChallenge(next);
      setCode('');
      throw x;
    }
  });
  return (
    <form onSubmit={s.submit} className="grid gap-4">
      <Field label="Code from your authenticator app" hint="Six digits. It changes every 30 seconds.">
        {(id, d) => <Input id={id} aria-describedby={d} inputMode="numeric" autoComplete="one-time-code" pattern="[0-9 ]{6,7}" required autoFocus value={code} onChange={(e) => setCode(e.target.value)} />}
      </Field>
      <Err text={s.error} />
      <Button variant="primary" type="submit" disabled={s.busy}>{s.busy ? 'Checking…' : 'Verify'}</Button>
    </form>
  );
}

export function SignIn({ onUnlocked, notice }: { onUnlocked: (u: Unlocked) => void; notice?: string }) {
  const [name, setName] = useState('');
  const [pass, setPass] = useState('');
  const [step, setStep] = useState<{ challenge: string; wrapKey: CryptoKey; username: string } | null>(null);
  const [mode, setMode] = useState<'in' | 'recover'>('in');
  const finish = async (r: LoginReply, wrapKey: CryptoKey) => {
    onUnlocked({ user: r.username!, dataKey: await V.unwrapDataKey(wrapKey, r.wrapped_key!, r.username!) });
  };
  const s = useSubmit(async () => {
    const username = name.trim().toLowerCase();
    const pre = await api<{ kdf_salt: string; kdf_iter: number }>('prelogin', { username });
    const { authKey, wrapKey } = await V.derive(pass, pre.kdf_salt, pre.kdf_iter);
    const r = await api<LoginReply>('login', { username, auth_key: authKey });
    setPass('');
    if (r.needs_code) setStep({ challenge: r.challenge!, wrapKey, username });
    else await finish(r, wrapKey);
  });
  useEffect(() => { if (notice) s.setError(notice); }, [notice]); // eslint-disable-line react-hooks/exhaustive-deps

  if (mode === 'recover') return <Recover onUnlocked={onUnlocked} onBack={() => setMode('in')} />;
  if (step) {
    return (
      <Page title="One more step" lead={`Your passphrase is right. Enter the code your authenticator app shows for ${step.username}.`}>
        <CodeStep challenge={step.challenge} onDone={(r) => finish(r, step.wrapKey)} />
      </Page>
    );
  }
  return (
    <Page title="Sign in to your planner" lead="Your plans are encrypted on this device before they are saved.">
      <form onSubmit={s.submit} className="grid gap-4">
        <Field label="Name">{(id) => <Input id={id} autoComplete="username" autoCapitalize="none" required value={name} onChange={(e) => setName(e.target.value)} />}</Field>
        <Field label="Passphrase">{(id) => <Input id={id} type="password" autoComplete="current-password" required value={pass} onChange={(e) => setPass(e.target.value)} />}</Field>
        <Err text={s.error} />
        <Button variant="primary" type="submit" disabled={s.busy}>{s.busy ? 'Unlocking…' : 'Sign in'}</Button>
      </form>
      <p className="mt-5 text-sm">
        <button type="button" className="text-primary underline underline-offset-2" onClick={() => setMode('recover')}>Forgot your passphrase? Use your recovery code</button>
      </p>
      <p className="mt-2 text-sm text-muted-foreground">No account? Accounts are by invite: ask the person who runs this site for a link.</p>
    </Page>
  );
}

export function Unlock({ me, onUnlocked, onSignOut }: { me: Me; onUnlocked: (u: Unlocked) => void; onSignOut: () => void }) {
  const [pass, setPass] = useState('');
  const s = useSubmit(async () => {
    try {
      const { wrapKey } = await V.derive(pass, me.kdf_salt, me.kdf_iter);
      onUnlocked({ user: me.username, dataKey: await V.unwrapDataKey(wrapKey, me.wrapped_key, me.username) });
    } catch {
      throw new Error('That passphrase does not unlock this planner.');
    } finally { setPass(''); }
  });
  return (
    <Page title={`Welcome back, ${me.username}`} lead="Enter your passphrase to decrypt your planner on this device.">
      <form onSubmit={s.submit} className="grid gap-4">
        <Field label="Passphrase">{(id) => <Input id={id} type="password" autoComplete="current-password" required autoFocus value={pass} onChange={(e) => setPass(e.target.value)} />}</Field>
        <Err text={s.error} />
        <div className="flex gap-2">
          <Button variant="primary" type="submit" disabled={s.busy} className="flex-1">{s.busy ? 'Unlocking…' : 'Unlock'}</Button>
          <Button variant="ghost" onClick={onSignOut}>Sign out</Button>
        </div>
      </form>
    </Page>
  );
}

export function ChoosePassphrase({ name, cta, onDone }: { name: string; cta: string; onDone: (pass: string) => Promise<void> }) {
  const [a, setA] = useState('');
  const [b, setB] = useState('');
  const s = useSubmit(async () => {
    const problem = V.passphraseProblem(a, name);
    if (problem) throw new Error(problem);
    if (a !== b) throw new Error('The two passphrases differ.');
    await onDone(a);
  });
  return (
    <form onSubmit={s.submit} className="grid gap-4">
      <Field label="Passphrase" hint="At least 12 characters. Nobody can reset it for you, not even the admin: your recovery code is the way back.">
        {(id, d) => <Input id={id} aria-describedby={d} type="password" autoComplete="new-password" required value={a} onChange={(e) => setA(e.target.value)} />}
      </Field>
      <Field label="Passphrase again">{(id) => <Input id={id} type="password" autoComplete="new-password" required value={b} onChange={(e) => setB(e.target.value)} />}</Field>
      <Err text={s.error} />
      <Button variant="primary" type="submit" disabled={s.busy}>{s.busy ? 'Encrypting…' : cta}</Button>
    </form>
  );
}

export function Invite({ token, onUnlocked, onBad }: { token: string; onUnlocked: (u: Unlocked) => void; onBad: (m: string) => void }) {
  const [name, setName] = useState('');
  useEffect(() => {
    api<{ username: string }>('invite', { token }).then((r) => setName(r.username), (e) => onBad(msg(e)));
  }, [token]); // eslint-disable-line react-hooks/exhaustive-deps
  if (!name) return <Page title="Checking your invite…" lead="One moment."><span /></Page>;
  return (
    <Page title="Set up your planner" lead={`You were invited as “${name}”. Choose a passphrase: it encrypts your plans on this device.`}>
      <ChoosePassphrase name={name} cta="Create account" onDone={async (pass) => {
        const acct = await V.newAccount(pass, name);
        await api('register', { token, ...acct.body });
        onUnlocked({ user: name, dataKey: acct.dataKey, recoveryCode: acct.code });
      }} />
    </Page>
  );
}

export function ShowCode({ code, onDone }: { code: string; onDone: () => void }) {
  const [kept, setKept] = useState(false);
  const [copied, setCopied] = useState(false);
  return (
    <Page title="Save your recovery code" lead="It is shown once. If you forget your passphrase, this code (and your authenticator, if you set one up) is the only way into your plans. A password manager is a good place for it.">
      <p className="tabular rounded-md border border-border bg-muted p-4 text-center font-mono text-lg tracking-wider break-all select-all">{code}</p>
      <div className="mt-3 flex items-center gap-3">
        <Button size="sm" onClick={async () => { await navigator.clipboard.writeText(code); setCopied(true); }}>Copy code ⧉</Button>
        <span role="status" className="text-sm text-muted-foreground">{copied ? 'Copied' : ''}</span>
      </div>
      <label className="mt-5 flex items-center gap-2"><input type="checkbox" className="size-4" checked={kept} onChange={(e) => setKept(e.target.checked)} /> I saved my recovery code</label>
      <Button variant="primary" className="mt-4 w-full" disabled={!kept} onClick={onDone}>Open my planner</Button>
    </Page>
  );
}

function Recover({ onUnlocked, onBack }: { onUnlocked: (u: Unlocked) => void; onBack: () => void }) {
  const [name, setName] = useState('');
  const [code, setCode] = useState('');
  const [otp, setOtp] = useState('');
  const [ready, setReady] = useState<{ username: string; recAuth: string; dataKey: CryptoKey; challenge?: string } | null>(null);
  const s = useSubmit(async () => {
    const username = name.trim().toLowerCase();
    const start = await api<{ rec_salt: string; kdf_iter: number }>('recover/start', { username });
    const rec = await V.derive(V.cleanCode(code), start.rec_salt, start.kdf_iter);
    let r: { rec_wrapped_key: string; challenge?: string };
    try {
      r = await api('recover/key', { username, rec_auth_key: rec.authKey, code: otp || undefined });
    } catch (x) {
      if ((x as ApiError).status === 401 && !otp) throw new Error('That did not match. If you set up an authenticator app, enter its code too.');
      throw x;
    }
    setReady({ username, recAuth: rec.authKey, dataKey: await V.unwrapDataKey(rec.wrapKey, r.rec_wrapped_key, username), challenge: r.challenge });
    setCode('');
  });
  if (ready) {
    return (
      <Page title="Choose a new passphrase" lead="Your plans stay as they are. Your recovery code keeps working, and other devices are signed out.">
        <ChoosePassphrase name={ready.username} cta="Save passphrase" onDone={async (pass) => {
          await api('recover/finish', { username: ready.username, rec_auth_key: ready.recAuth, challenge: ready.challenge, ...(await V.keyMaterial(pass, ready.dataKey, ready.username)) });
          onUnlocked({ user: ready.username, dataKey: ready.dataKey });
        }} />
      </Page>
    );
  }
  return (
    <Page title="Use your recovery code" lead="Your recovery code unlocks your plans so you can choose a new passphrase.">
      <form onSubmit={s.submit} className="grid gap-4">
        <Field label="Name">{(id) => <Input id={id} autoComplete="username" autoCapitalize="none" required value={name} onChange={(e) => setName(e.target.value)} />}</Field>
        <Field label="Recovery code">{(id) => <Input id={id} autoComplete="off" autoCapitalize="characters" spellCheck={false} required placeholder="XXXXX-XXXXX-…" value={code} onChange={(e) => setCode(e.target.value)} />}</Field>
        <Field label="Authenticator code" hint="Only if you set up an authenticator app.">
          {(id, d) => <Input id={id} aria-describedby={d} inputMode="numeric" autoComplete="one-time-code" value={otp} onChange={(e) => setOtp(e.target.value)} />}
        </Field>
        <Err text={s.error} />
        <div className="flex gap-2">
          <Button variant="primary" type="submit" disabled={s.busy} className="flex-1">{s.busy ? 'Checking…' : 'Continue'}</Button>
          <Button variant="ghost" onClick={onBack}>Back</Button>
        </div>
      </form>
    </Page>
  );
}
