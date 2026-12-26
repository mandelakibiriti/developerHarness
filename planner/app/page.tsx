'use client';
// The planner app. It decides which screen to show: an invite, sign in,
// unlock (a live session, but the key is only ever in this tab's memory),
// the recovery code after sign-up, or the planner.
import { useEffect, useState } from 'react';
import { api, type Me } from '@/lib/api.ts';
import { openVault, PlannerProvider } from '@/lib/state.tsx';
import { Invite, ShowCode, SignIn, Unlock, type Unlocked } from '@/components/auth.tsx';
import { Shell } from '@/components/shell.tsx';

type Screen =
  | { k: 'loading' }
  | { k: 'signin'; notice?: string }
  | { k: 'unlock'; me: Me }
  | { k: 'invite'; token: string }
  | { k: 'code'; code: string; session: Awaited<ReturnType<typeof openVault>> }
  | { k: 'app'; session: Awaited<ReturnType<typeof openVault>> };

export default function Planner() {
  const [screen, setScreen] = useState<Screen>({ k: 'loading' });
  useEffect(() => {
    const m = location.hash.match(/^#invite=([\w-]+)$/);
    if (m) {
      history.replaceState(null, '', location.pathname); // the token leaves the address bar and history
      setScreen({ k: 'invite', token: m[1] });
      return;
    }
    api<Me>('me').then((me) => setScreen({ k: 'unlock', me }), () => setScreen({ k: 'signin' }));
  }, []);
  const unlocked = async (u: Unlocked) => {
    const session = await openVault(u.user, u.dataKey);
    setScreen(u.recoveryCode ? { k: 'code', code: u.recoveryCode, session } : { k: 'app', session });
  };
  const signOut = async () => {
    await api('logout', {}).catch(() => {});
    setScreen({ k: 'signin' });
  };
  switch (screen.k) {
    case 'loading': return <p className="p-6 text-muted-foreground" role="status">Loading…</p>;
    case 'signin': return <SignIn onUnlocked={unlocked} notice={screen.notice} />;
    case 'unlock': return <Unlock me={screen.me} onUnlocked={unlocked} onSignOut={signOut} />;
    case 'invite': return <Invite token={screen.token} onUnlocked={unlocked} onBad={(notice) => setScreen({ k: 'signin', notice })} />;
    case 'code': return <ShowCode code={screen.code} onDone={() => setScreen({ k: 'app', session: screen.session })} />;
    case 'app': return <PlannerProvider session={screen.session} onSignOut={signOut}><Shell /></PlannerProvider>;
  }
}
