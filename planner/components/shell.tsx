'use client';
import { useEffect, useState } from 'react';
import { usePlanner } from '@/lib/state.tsx';
import { Agents } from './agents.tsx';
import { Settings } from './settings.tsx';
import { DayView, MonthView, MoneyView, Overview, WeekView, YearView } from './views.tsx';
import { cx } from './ui.tsx';

const ROUTES = [
  ['overview', 'Overview'], ['day', 'Day'], ['week', 'Week'], ['month', 'Month'], ['year', 'Year'],
  ['money', 'Money'], ['agents', 'Agents'], ['settings', 'Settings'],
] as const;
type Route = (typeof ROUTES)[number][0];
const read = (): Route => {
  const h = location.hash.slice(1);
  return (ROUTES.find(([r]) => r === h)?.[0]) || 'overview';
};

export function Shell() {
  const { saveState, user } = usePlanner();
  const [route, setRoute] = useState<Route>('overview');
  useEffect(() => {
    const on = () => { setRoute(read()); document.getElementById('main')?.focus({ preventScroll: true }); };
    setRoute(read());
    addEventListener('hashchange', on);
    return () => removeEventListener('hashchange', on);
  }, []);
  const go = (r: string) => { location.hash = r; };
  return (
    <div className="grid min-h-dvh md:grid-cols-[13rem_1fr]">
      <a href="#main" className="sr-only focus:not-sr-only focus:absolute focus:z-50 focus:m-2 focus:rounded focus:bg-card focus:p-2">Skip to content</a>
      <nav aria-label="Planner" className="border-b border-border bg-card md:sticky md:top-0 md:h-dvh md:border-r md:border-b-0">
        <div className="flex items-center justify-between gap-2 px-4 py-3 md:block">
          <p className="font-semibold">Planner <span className="font-normal text-muted-foreground">· {user}</span></p>
          <a href="/" className="text-sm text-muted-foreground hover:text-foreground md:mt-1 md:block">Command center ↗</a>
        </div>
        <ul className="flex gap-1 overflow-x-auto px-2 pb-2 md:grid md:overflow-visible">
          {ROUTES.map(([r, name]) => (
            <li key={r}>
              <a href={`#${r}`} aria-current={route === r ? 'page' : undefined}
                className={cx('flex min-h-10 items-center rounded-md px-3 whitespace-nowrap', route === r ? 'bg-accent font-medium text-primary' : 'hover:bg-muted')}>
                {name}
              </a>
            </li>
          ))}
        </ul>
        <p role="status" className="hidden px-4 py-2 text-xs text-muted-foreground md:block">{saveState}</p>
      </nav>
      <main id="main" tabIndex={-1} className="min-w-0 p-4 outline-none md:p-6">
        <div className="mx-auto max-w-6xl">
          {route === 'overview' && <Overview go={go} />}
          {route === 'day' && <DayView />}
          {route === 'week' && <WeekView />}
          {route === 'month' && <MonthView />}
          {route === 'year' && <YearView />}
          {route === 'money' && <MoneyView />}
          {route === 'agents' && <Agents go={go} />}
          {route === 'settings' && <Settings />}
          <p className="mt-6 text-xs text-muted-foreground md:hidden" aria-hidden>{saveState}</p>
        </div>
      </main>
    </div>
  );
}
