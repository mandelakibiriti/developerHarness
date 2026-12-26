'use client';
// Your own command center: the agent sessions your machines sent with your
// sync tokens. Nobody else's, and nobody else sees yours.
import { useEffect, useState } from 'react';
import { api } from '@/lib/api.ts';
import { Button, Card, cx, Stat } from './ui.tsx';

interface Day { day: string; tokens?: number; cost_usd?: number; sessions?: number } // proto JSON leaves out zeros
interface Session { project: string; id: string; agent: string; via: string; model: string; started_at: string; ended_at?: string; tokens: number; cost_usd?: number; tokens_reported?: boolean; evals?: number; evals_passed?: number }
interface Reply { days: number; by_day: Day[]; sessions: Session[] }

const tok = (n: number) => (n >= 1e6 ? (n / 1e6).toFixed(1) + 'M' : n >= 1e3 ? (n / 1e3).toFixed(1) + 'k' : String(n));
const usd = (n: number) => '$' + n.toFixed(n < 1 ? 3 : 2);

export function Agents({ go }: { go: (r: string) => void }) {
  const [days, setDays] = useState(30);
  const [r, setR] = useState<Reply | null>(null);
  const [err, setErr] = useState('');
  useEffect(() => { api<Reply>(`agents?days=${days}`).then(setR, (e) => setErr(e.message)); }, [days]);
  if (err) return <Card title="Agents"><p className="text-destructive">{err}</p></Card>;
  if (!r) return <p className="text-muted-foreground">Loading your sessions…</p>;
  const today = new Date().toISOString().slice(0, 10);
  const byDay = new Map(r.by_day.map((d) => [d.day, d]));
  const series = Array.from({ length: days }, (_, i) => {
    const d = new Date(Date.now() - (days - 1 - i) * 864e5).toISOString().slice(0, 10);
    return byDay.get(d) || { day: d, tokens: 0, cost_usd: 0, sessions: 0 };
  });
  const max = Math.max(1, ...series.map((d) => d.tokens || 0));
  const total = series.reduce((a, d) => a + (d.tokens || 0), 0);
  const cost = series.reduce((a, d) => a + (d.cost_usd || 0), 0);
  return (
    <div className="grid gap-4">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <h1 className="text-xl font-semibold">Agents</h1>
        <div role="group" aria-label="Range" className="flex gap-1">
          {[7, 30, 90].map((n) => <Button key={n} size="sm" variant={n === days ? 'primary' : 'default'} aria-pressed={n === days} onClick={() => setDays(n)}>{n} days</Button>)}
        </div>
      </div>
      {r.sessions.length === 0 ? (
        <Card title="No sessions yet">
          <p className="text-muted-foreground">Make a sync token in Settings and give it to <code className="font-mono">harness store sync</code> on your machine. Its agent sessions show up here, for you only.</p>
          <Button className="mt-3" variant="primary" onClick={() => go('settings')}>Make a sync token</Button>
        </Card>
      ) : (
        <>
          <div className="grid grid-cols-2 gap-3 lg:grid-cols-4">
            <Stat label="Tokens today" value={tok(byDay.get(today)?.tokens || 0)} />
            <Stat label={`Tokens, ${days} days`} value={tok(total)} />
            <Stat label="Cost" value={usd(cost)} sub="where the agent reports it" />
            <Stat label="Sessions" value={r.sessions.length} />
          </div>
          <Card title="Tokens per day">
            <div className="flex h-40 items-end gap-0.5" role="list" aria-label="Tokens per day">
              {series.map((d) => (
                <div key={d.day} role="listitem" tabIndex={0} title={`${d.day}: ${tok(d.tokens || 0)} tokens, ${d.sessions || 0} sessions`}
                  aria-label={`${d.day}: ${tok(d.tokens || 0)} tokens`} className="group flex h-full flex-1 items-end">
                  <div className={cx('w-full rounded-t-sm bg-primary group-hover:opacity-80 group-focus:opacity-80', !d.tokens && 'bg-border')}
                    style={{ height: Math.max(2, ((d.tokens || 0) / max) * 100) + '%' }} />
                </div>
              ))}
            </div>
            <div className="tabular mt-1 flex justify-between text-xs text-muted-foreground"><span>{series[0].day}</span><span>{tok(max)} peak</span><span>{today}</span></div>
          </Card>
          <Card title="Sessions">
            <div className="max-h-[26rem] overflow-auto">
              <table className="w-full text-sm">
                <thead className="sticky top-0 bg-card text-left text-muted-foreground">
                  <tr><th className="py-1 font-medium">Started</th><th className="font-medium">Project</th><th className="font-medium">Agent</th><th className="font-medium">Model</th><th className="text-right font-medium">Tokens</th><th className="text-right font-medium">Evals</th></tr>
                </thead>
                <tbody>
                  {r.sessions.map((s) => (
                    <tr key={s.project + s.id} className="border-t border-border">
                      <td className="tabular py-1.5">{new Date(s.started_at).toLocaleString(undefined, { month: 'short', day: 'numeric', hour: '2-digit', minute: '2-digit' })}</td>
                      <td>{s.project}</td>
                      <td>{s.agent}<span className="text-muted-foreground"> · {s.via}</span></td>
                      <td className="font-mono text-xs">{s.model}</td>
                      <td className="tabular text-right">{s.tokens_reported ? tok(s.tokens) : '—'}</td>
                      <td className="tabular text-right">{s.evals ? `${s.evals_passed || 0}/${s.evals}` : '—'}</td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
          </Card>
        </>
      )}
    </div>
  );
}
