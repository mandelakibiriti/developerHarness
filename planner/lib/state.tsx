'use client';
// The unlocked planner: who, the data key (in memory only), the vault and
// its version. change() applies a mutation and queues it, so a save that
// meets a newer copy from another device replays it on top of that copy.
import { createContext, useCallback, useContext, useEffect, useRef, useState, type ReactNode } from 'react';
import { api, ApiError } from './api.ts';
import * as V from './vault.ts';
import { upgrade, type Vault } from './model.ts';

type Mutation = (d: Vault) => void;
interface Session { user: string; dataKey: CryptoKey; version: number; data: Vault }
interface Planner {
  user: string;
  data: Vault;
  saveState: string;
  change: (fn: Mutation, undoLabel?: string) => void;
  toast: (msg: string, undo?: () => void) => void;
  signOut: () => void;
}

const Ctx = createContext<Planner | null>(null);
export const usePlanner = () => useContext(Ctx)!;

export async function openVault(user: string, dataKey: CryptoKey): Promise<Session> {
  const v = await api<{ version: number; iv: string; data: string }>('vault');
  const data = v.version ? upgrade(await V.decryptJSON<Vault>(dataKey, v.iv, v.data, user)) : upgrade(null);
  return { user, dataKey, version: v.version || 0, data };
}

export function PlannerProvider({ session, onSignOut, children }: { session: Session; onSignOut: () => void; children: ReactNode }) {
  const [data, setData] = useState<Vault>(session.data);
  const [saveState, setSaveState] = useState('');
  const [note, setNote] = useState<{ msg: string; undo?: () => void } | null>(null);
  const s = useRef({ ...session, data: session.data, pending: [] as Mutation[], saving: false, timer: 0 as unknown as ReturnType<typeof setTimeout> });

  const save = useCallback(async (): Promise<void> => {
    const st = s.current;
    if (st.saving) { st.timer = setTimeout(save, 400); return; }
    st.saving = true;
    const sent = st.pending.length;
    try {
      const blob = await V.encryptJSON(st.dataKey, st.data, st.user);
      const r = await api<{ version: number }>('vault', { version: st.version, ...blob }, 'PUT');
      st.version = r.version;
      st.pending.splice(0, sent);
      setSaveState('Saved, encrypted');
    } catch (e) {
      const err = e as ApiError;
      const cur = err.body?.current as { version: number; iv: string; data: string } | undefined;
      if (err.status === 409 && cur) {
        st.version = cur.version;
        st.data = upgrade(await V.decryptJSON<Vault>(st.dataKey, cur.iv, cur.data, st.user));
        for (const fn of st.pending) fn(st.data);
        setData(structuredClone(st.data));
        st.saving = false;
        setNote({ msg: 'Merged changes from another device' });
        return save();
      }
      setSaveState(err.status === 401 ? 'Signed out: sign in again to save' : 'Not saved: ' + err.message);
    } finally {
      st.saving = false;
    }
  }, []);

  const change = useCallback((fn: Mutation) => {
    const st = s.current;
    fn(st.data);
    st.pending.push(fn);
    setData(structuredClone(st.data));
    setSaveState('Saving…');
    clearTimeout(st.timer);
    st.timer = setTimeout(save, 600);
  }, [save]);

  const toast = useCallback((msg: string, undo?: () => void) => setNote({ msg, undo }), []);
  useEffect(() => {
    if (!note) return;
    const t = setTimeout(() => setNote(null), note.undo ? 6000 : 2400);
    return () => clearTimeout(t);
  }, [note]);
  useEffect(() => { document.documentElement.dataset.accent = data.settings.accent; }, [data.settings.accent]);

  const value: Planner = { user: session.user, data, saveState, change, toast, signOut: onSignOut };
  return (
    <Ctx.Provider value={value}>
      {children}
      <div role="status" aria-live="polite" className="pointer-events-none fixed bottom-4 right-4 z-50">
        {note && (
          <div className="fade-in pointer-events-auto flex items-center gap-3 rounded-full bg-foreground px-4 py-2 text-sm text-background shadow-lg">
            <span>{note.msg}</span>
            {note.undo && (
              <button type="button" className="font-semibold underline underline-offset-2" onClick={() => { note.undo!(); setNote(null); }}>
                Undo
              </button>
            )}
          </div>
        )}
      </div>
    </Ctx.Provider>
  );
}
