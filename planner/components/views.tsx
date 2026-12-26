'use client';
// The planner views. Everything here reads and writes the decrypted vault.
import { useState, type FormEvent } from 'react';
import { usePlanner } from '@/lib/state.tsx';
import { AREAS, areaName, hours, hrs, money, uid, type Area, type Goal, type Vault } from '@/lib/model.ts';
import * as D from '@/lib/dates.ts';
import { AddBlock, AreaLegend, BlockRow, QuickAdd } from './blocks.tsx';
import { AREA_BG, AreaDot, Button, Card, cx, Field, Input, Meter, Select, Stat } from './ui.tsx';

const sum = (xs: number[]) => xs.reduce((a, b) => a + b, 0);
const between = (d: Vault, from: string, to: string) => d.blocks.filter((b) => b.date >= from && b.date <= to);
const byArea = (bs: Vault['blocks']) => Object.fromEntries(AREAS.map((a) => [a.id, sum(bs.filter((b) => b.area === a.id).map(hours))])) as Record<Area, number>;
const sorted = <T extends { date: string; start?: string }>(xs: T[]) => [...xs].sort((a, b) => (a.date + (a.start || '')).localeCompare(b.date + (b.start || '')));

function Pager({ label, onPrev, onNext, onToday }: { label: string; onPrev: () => void; onNext: () => void; onToday: () => void }) {
  return (
    <div className="flex flex-wrap items-center gap-2">
      <Button size="sm" onClick={onPrev} aria-label="Previous">‹</Button>
      <Button size="sm" onClick={onToday}>Today</Button>
      <Button size="sm" onClick={onNext} aria-label="Next">›</Button>
      <h1 className="ml-1 text-xl font-semibold" aria-live="polite">{label}</h1>
    </div>
  );
}

function AreaHours({ got, target, period }: { got: Record<Area, number>; target?: Record<Area, number>; period: string }) {
  return (
    <ul className="grid gap-3">
      {AREAS.map((a) => (
        <li key={a.id} className="grid gap-1">
          <div className="flex items-center justify-between text-sm">
            <span className="flex items-center gap-2"><AreaDot area={a.id} />{a.name}</span>
            <span className="tabular text-muted-foreground">{hrs(got[a.id])}{target ? ` of ${hrs(target[a.id])}` : ''}</span>
          </div>
          {target && <Meter value={got[a.id]} max={target[a.id]} area={a.id} label={`${a.name}: ${hrs(got[a.id])} of ${hrs(target[a.id])} this ${period}`} />}
        </li>
      ))}
    </ul>
  );
}

function Goals({ period, k }: { period: Goal['period']; k: string }) {
  const { data, change, toast } = usePlanner();
  const [title, setTitle] = useState('');
  const [area, setArea] = useState<Area>('work');
  const goals = data.goals.filter((g) => g.period === period && g.key === k);
  const add = (e: FormEvent) => {
    e.preventDefault();
    if (!title.trim()) return;
    change((d) => { d.goals.push({ id: uid(), period, key: k, area, title: title.trim(), done: false }); });
    setTitle('');
  };
  return (
    <Card title={`Goals for the ${period}`} action={<span className="tabular text-sm text-muted-foreground">{goals.filter((g) => g.done).length} of {goals.length} done</span>}>
      {goals.length === 0 && <p className="mb-3 text-sm text-muted-foreground">No goals yet. Two or three is plenty.</p>}
      <ul className="mb-3 grid gap-1.5">
        {goals.map((g) => (
          <li key={g.id} className="flex items-center gap-2">
            <input type="checkbox" className="size-4" aria-label={`Done: ${g.title}`} checked={g.done} onChange={() => change((d) => { const x = d.goals.find((y) => y.id === g.id); if (x) x.done = !x.done; })} />
            <AreaDot area={g.area} />
            <span className={cx('flex-1', g.done && 'text-muted-foreground line-through')}>{g.title}</span>
            <Button size="sm" variant="ghost" aria-label={`Remove goal ${g.title}`} onClick={() => {
              change((d) => { d.goals = d.goals.filter((x) => x.id !== g.id); });
              toast('Goal removed', () => change((d) => { d.goals.push(g); }));
            }}>Remove</Button>
          </li>
        ))}
      </ul>
      <form onSubmit={add} className="flex flex-wrap gap-2">
        <label className="sr-only" htmlFor={`goal-${period}`}>New goal</label>
        <Input id={`goal-${period}`} className="min-w-40 flex-1" placeholder="New goal" maxLength={140} value={title} onChange={(e) => setTitle(e.target.value)} />
        <label className="sr-only" htmlFor={`goal-area-${period}`}>Area</label>
        <Select id={`goal-area-${period}`} className="w-auto" value={area} onChange={(e) => setArea(e.target.value as Area)}>
          {AREAS.map((a) => <option key={a.id} value={a.id}>{a.name}</option>)}
        </Select>
        <Button type="submit">Add goal</Button>
      </form>
    </Card>
  );
}

function Review({ k, prompt }: { k: string; prompt: string }) {
  const { data, change } = usePlanner();
  return (
    <Card title="Review">
      <label htmlFor={`rev-${k}`} className="mb-1.5 block text-sm text-muted-foreground">{prompt}</label>
      <textarea id={`rev-${k}`} rows={4} className="w-full rounded-md border border-border bg-card p-3" defaultValue={data.reviews[k] || ''}
        onBlur={(e) => { const v = e.target.value; if (v !== (data.reviews[k] || '')) change((d) => { d.reviews[k] = v; }); }} />
    </Card>
  );
}

export function Overview({ go }: { go: (r: string) => void }) {
  const { data, user } = usePlanner();
  const today = D.today();
  const ws = D.weekStart(today, data.settings.weekStart);
  const week = between(data, ws, D.addDays(ws, 6));
  const todays = sorted(data.blocks.filter((b) => b.date === today));
  const planned = sum(todays.map(hours));
  const m = D.monthKey(today);
  const spent = sum(data.money.filter((x) => x.kind === 'expense' && x.date.startsWith(m)).map((x) => x.amount));
  const budget = sum(Object.values(data.budgets));
  const goals = data.goals.filter((g) => (g.period === 'week' && g.key === D.weekKey(today)) || (g.period === 'month' && g.key === m));
  const kb = data.settings.knowledgeBase;
  return (
    <div className="grid gap-4">
      <header>
        <h1 className="text-2xl font-semibold">Good {new Date().getHours() < 12 ? 'morning' : new Date().getHours() < 18 ? 'afternoon' : 'evening'}, {user}</h1>
        <p className="text-muted-foreground">{D.fmt(today, { weekday: 'long', day: 'numeric', month: 'long' })}</p>
      </header>
      <div className="grid grid-cols-2 gap-3 lg:grid-cols-4">
        <Stat label="Planned today" value={hrs(planned)} sub={`of ${hrs(data.settings.capacity)} you can give`} />
        <Stat label="This week" value={hrs(sum(week.map(hours)))} sub={`${week.filter((b) => b.done).length} of ${week.length} blocks done`} />
        <Stat label="Spent this month" value={money(spent, data.settings.currency)} sub={budget ? `of ${money(budget, data.settings.currency)} budgeted` : 'No budgets set'} />
        <Stat label="Goals done" value={`${goals.filter((g) => g.done).length} of ${goals.length}`} sub="this week and month" />
      </div>
      <div className="grid gap-4 lg:grid-cols-3">
        <Card title="Today" className="lg:col-span-2" action={<Button size="sm" variant="ghost" onClick={() => go('day')}>Open day →</Button>}>
          <QuickAdd date={today} />
          <ul className="mt-4 grid gap-1.5">
            {todays.map((b) => <BlockRow key={b.id} b={b} />)}
            {todays.length === 0 && <li className="text-sm text-muted-foreground">Nothing planned yet. Add your first block above.</li>}
          </ul>
        </Card>
        <Card title="Week by area" action={<Button size="sm" variant="ghost" onClick={() => go('week')}>Open week →</Button>}>
          <AreaHours got={byArea(week)} target={data.targets} period="week" />
        </Card>
      </div>
      {kb && data.settings.knowledgeDomains.length > 0 && (
        <Card title="Knowledge">
          <ul className="flex flex-wrap gap-2">
            {data.settings.knowledgeDomains.map((dm) => (
              <li key={dm}><a className="inline-flex min-h-10 items-center rounded-md border border-border px-3 hover:bg-muted" href={`${kb.replace(/\/$/, '')}/${dm}`} target="_blank" rel="noopener noreferrer">{dm} ↗</a></li>
            ))}
          </ul>
        </Card>
      )}
    </div>
  );
}

export function DayView() {
  const { data } = usePlanner();
  const [date, setDate] = useState(D.today());
  const bs = sorted(data.blocks.filter((b) => b.date === date));
  const planned = sum(bs.map(hours));
  const cap = data.settings.capacity;
  const parts: [string, number, number][] = [['Morning', 0, 12], ['Afternoon', 12, 17], ['Evening', 17, 24]];
  return (
    <div className="grid gap-4">
      <Pager label={D.fmt(date, { weekday: 'long', day: 'numeric', month: 'long', year: 'numeric' })}
        onPrev={() => setDate(D.addDays(date, -1))} onNext={() => setDate(D.addDays(date, 1))} onToday={() => setDate(D.today())} />
      <Card>
        <div className="mb-1.5 flex justify-between text-sm"><span>Planned</span><span className="tabular text-muted-foreground">{hrs(planned)} of {hrs(cap)}</span></div>
        <Meter value={planned} max={cap} label={`Planned ${hrs(planned)} of ${hrs(cap)}`} />
        {planned > cap && <p className="mt-2 text-sm text-destructive">Over your capacity by {hrs(planned - cap)}. Move something to another day?</p>}
        <div className="mt-4"><QuickAdd date={date} /></div>
      </Card>
      {parts.map(([name, from, to]) => {
        const xs = bs.filter((b) => Number(b.start.slice(0, 2)) >= from && Number(b.start.slice(0, 2)) < to);
        return (
          <Card key={name} title={name}>
            <ul className="grid gap-1.5">
              {xs.map((b) => <BlockRow key={b.id} b={b} />)}
              {xs.length === 0 && <li className="text-sm text-muted-foreground">Free</li>}
            </ul>
          </Card>
        );
      })}
      <Card title="Add a block"><AddBlock date={date} /></Card>
    </div>
  );
}

export function WeekView() {
  const { data } = usePlanner();
  const [start, setStart] = useState(D.weekStart(D.today(), data.settings.weekStart));
  const days = Array.from({ length: 7 }, (_, i) => D.addDays(start, i));
  const week = between(data, start, days[6]);
  const k = D.weekKey(start);
  const cap = data.settings.capacity;
  const today = D.today();
  return (
    <div className="grid gap-4">
      <Pager label={`Week ${k.slice(-2)} · ${D.fmt(start, { day: 'numeric', month: 'short' })} – ${D.fmt(days[6], { day: 'numeric', month: 'short' })}`}
        onPrev={() => setStart(D.addDays(start, -7))} onNext={() => setStart(D.addDays(start, 7))} onToday={() => setStart(D.weekStart(today, data.settings.weekStart))} />
      <AreaLegend />
      <div className="grid gap-2 md:grid-cols-7 [&>*]:min-w-0" role="list" aria-label="Days of the week">
        {days.map((d) => {
          const bs = sorted(week.filter((b) => b.date === d));
          const h = sum(bs.map(hours));
          return (
            <div role="listitem" key={d} className={cx('min-h-32 rounded-lg border bg-card p-2', d === today ? 'border-primary' : 'border-border')}>
              <div className="mb-2 flex items-baseline justify-between">
                <span className="font-medium">{D.fmt(d, { weekday: 'short', day: 'numeric' })}</span>
                <span className={cx('tabular text-xs', h > cap ? 'text-destructive' : 'text-muted-foreground')}>{hrs(h)}</span>
              </div>
              <ul className="grid gap-1">{bs.map((b) => <BlockRow key={b.id} b={b} compact />)}</ul>
            </div>
          );
        })}
      </div>
      <div className="grid gap-4 lg:grid-cols-2">
        <Card title="Hours by area"><AreaHours got={byArea(week)} target={data.targets} period="week" /></Card>
        <Goals period="week" k={k} />
      </div>
      <Review k={k} prompt="What went well this week, and what will you change next week?" />
    </div>
  );
}

export function MonthView() {
  const { data } = usePlanner();
  const [m, setM] = useState(D.monthKey(D.today()));
  const first = m + '-01';
  const last = D.lastOfMonth(m);
  const gridStart = D.weekStart(first, data.settings.weekStart);
  const weeks = Math.ceil((Math.round((D.parse(last).getTime() - D.parse(gridStart).getTime()) / 864e5) + 1) / 7);
  const cells = Array.from({ length: weeks * 7 }, (_, i) => D.addDays(gridStart, i));
  const bs = between(data, first, last);
  const today = D.today();
  const names = Array.from({ length: 7 }, (_, i) => D.fmt(D.addDays(gridStart, i), { weekday: 'short' }));
  return (
    <div className="grid gap-4">
      <Pager label={D.fmt(first, { month: 'long', year: 'numeric' })} onPrev={() => setM(D.monthKey(D.addDays(first, -1)))} onNext={() => setM(D.monthKey(D.addDays(last, 1)))} onToday={() => setM(D.monthKey(today))} />
      <Card>
        <div className="grid grid-cols-7 gap-1 text-center text-xs text-muted-foreground" aria-hidden>{names.map((n) => <div key={n}>{n}</div>)}</div>
        <ol className="mt-1 grid grid-cols-7 gap-1">
          {cells.map((d) => {
            const day = bs.filter((b) => b.date === d);
            const h = sum(day.map(hours));
            const inMonth = D.monthKey(d) === m;
            const areas = [...new Set(day.map((b) => b.area))];
            return (
              <li key={d} className={cx('min-h-16 rounded-md border p-1.5 text-left', d === today ? 'border-primary' : 'border-border', !inMonth && 'opacity-40')}
                aria-label={`${D.fmt(d, { day: 'numeric', month: 'long' })}: ${hrs(h)} planned${areas.length ? ', ' + areas.map(areaName).join(', ') : ''}`}>
                <span className="text-sm">{D.parse(d).getDate()}</span>
                {h > 0 && <span className="tabular block text-xs text-muted-foreground">{hrs(h)}</span>}
                <span className="mt-1 flex gap-0.5" aria-hidden>{areas.map((a) => <span key={a} className={cx('h-1.5 flex-1 rounded-full', AREA_BG[a])} />)}</span>
              </li>
            );
          })}
        </ol>
      </Card>
      <div className="grid gap-4 lg:grid-cols-2">
        <Card title="Hours by area"><AreaHours got={byArea(bs)} period="month" /></Card>
        <Goals period="month" k={m} />
      </div>
      <Review k={m} prompt="How did this month go for work, learning, fitness and money?" />
    </div>
  );
}

export function YearView() {
  const { data } = usePlanner();
  const [y, setY] = useState(D.yearKey(D.today()));
  const months = Array.from({ length: 12 }, (_, i) => `${y}-${String(i + 1).padStart(2, '0')}`);
  const totals = months.map((mk) => byArea(data.blocks.filter((b) => b.date.startsWith(mk))));
  const max = Math.max(1, ...totals.map((t) => sum(Object.values(t))));
  return (
    <div className="grid gap-4">
      <Pager label={y} onPrev={() => setY(String(Number(y) - 1))} onNext={() => setY(String(Number(y) + 1))} onToday={() => setY(D.yearKey(D.today()))} />
      <Card title="Hours each month" action={<AreaLegend />}>
        <ul className="grid gap-2">
          {months.map((mk, i) => {
            const t = totals[i];
            const total = sum(Object.values(t));
            return (
              <li key={mk} className="grid grid-cols-[3rem_1fr_4rem] items-center gap-2 text-sm">
                <span>{D.fmt(mk + '-01', { month: 'short' })}</span>
                <span className="flex h-3 gap-0.5" role="img" aria-label={`${D.fmt(mk + '-01', { month: 'long' })}: ${AREAS.map((a) => `${a.name} ${hrs(t[a.id])}`).join(', ')}`}>
                  {AREAS.filter((a) => t[a.id] > 0).map((a) => <span key={a.id} className={cx('area-fill h-full rounded-sm', AREA_BG[a.id])} style={{ width: (t[a.id] / max) * 100 + '%' }} />)}
                </span>
                <span className="tabular text-right text-muted-foreground">{hrs(total)}</span>
              </li>
            );
          })}
        </ul>
      </Card>
      <Goals period="year" k={y} />
      <Review k={y} prompt="What do you want this year to have been about?" />
    </div>
  );
}

export function MoneyView() {
  const { data, change, toast } = usePlanner();
  const [m, setM] = useState(D.monthKey(D.today()));
  const [f, setF] = useState({ kind: 'expense' as 'expense' | 'income', category: '', amount: '', date: D.today(), note: '' });
  const cur = data.settings.currency;
  const xs = sorted(data.money.filter((x) => x.date.startsWith(m))).reverse();
  const spent = sum(xs.filter((x) => x.kind === 'expense').map((x) => x.amount));
  const income = sum(xs.filter((x) => x.kind === 'income').map((x) => x.amount));
  const cats = [...new Set([...Object.keys(data.budgets), ...xs.filter((x) => x.kind === 'expense').map((x) => x.category)])].sort();
  const add = (e: FormEvent) => {
    e.preventDefault();
    const amount = Number(f.amount);
    if (!(amount > 0) || !f.category.trim()) return;
    const x = { id: uid(), date: f.date, kind: f.kind, category: f.category.trim().toLowerCase(), amount, note: f.note.trim() || undefined };
    change((d) => { d.money.push(x); });
    setF({ ...f, amount: '', note: '' });
    toast(`Added ${money(amount, cur)}`, () => change((d) => { d.money = d.money.filter((y) => y.id !== x.id); }));
  };
  return (
    <div className="grid gap-4">
      <Pager label={`Money · ${D.fmt(m + '-01', { month: 'long', year: 'numeric' })}`} onPrev={() => setM(D.monthKey(D.addDays(m + '-01', -1)))} onNext={() => setM(D.monthKey(D.addDays(D.lastOfMonth(m), 1)))} onToday={() => setM(D.monthKey(D.today()))} />
      <div className="grid grid-cols-3 gap-3">
        <Stat label="Income" value={money(income, cur)} />
        <Stat label="Spent" value={money(spent, cur)} />
        <Stat label="Left" value={money(income - spent, cur)} />
      </div>
      <Card title="Add">
        <form onSubmit={add} className="grid gap-3 sm:grid-cols-[1fr_1.5fr_1fr_1fr_auto] sm:items-end">
          <Field label="Kind">{(id) => <Select id={id} value={f.kind} onChange={(e) => setF({ ...f, kind: e.target.value as 'expense' | 'income' })}><option value="expense">Expense</option><option value="income">Income</option></Select>}</Field>
          <Field label="Category">{(id) => <Input id={id} list="cats" required maxLength={40} value={f.category} onChange={(e) => setF({ ...f, category: e.target.value })} />}</Field>
          <Field label="Amount">{(id) => <Input id={id} type="number" inputMode="decimal" min="0.01" step="0.01" required value={f.amount} onChange={(e) => setF({ ...f, amount: e.target.value })} />}</Field>
          <Field label="Date">{(id) => <Input id={id} type="date" required value={f.date} onChange={(e) => setF({ ...f, date: e.target.value })} />}</Field>
          <Button type="submit" variant="primary">Add</Button>
          <datalist id="cats">{cats.map((c) => <option key={c} value={c} />)}</datalist>
        </form>
      </Card>
      <div className="grid gap-4 lg:grid-cols-2">
        <Card title="Budgets">
          <ul className="grid gap-3">
            {cats.map((c) => {
              const s = sum(xs.filter((x) => x.kind === 'expense' && x.category === c).map((x) => x.amount));
              const lim = data.budgets[c] || 0;
              return (
                <li key={c} className="grid gap-1">
                  <div className="flex items-center justify-between gap-2 text-sm">
                    <span className="capitalize">{c}</span>
                    <span className="tabular flex items-center gap-1 text-muted-foreground">{money(s, cur)} of
                      <label className="sr-only" htmlFor={`b-${c}`}>Monthly budget for {c}</label>
                      <input id={`b-${c}`} type="number" min="0" step="1" className="tabular w-20 rounded border border-border bg-card px-1 text-right" defaultValue={lim || ''}
                        onBlur={(e) => { const v = Number(e.target.value) || 0; if (v !== lim) change((d) => { if (v) d.budgets[c] = v; else delete d.budgets[c]; }); }} />
                    </span>
                  </div>
                  {lim > 0 && <Meter value={s} max={lim} area="budget" label={`${c}: ${money(s, cur)} of ${money(lim, cur)}`} />}
                </li>
              );
            })}
            {cats.length === 0 && <li className="text-sm text-muted-foreground">Add an expense, then set a monthly limit for its category here.</li>}
          </ul>
        </Card>
        <Card title="This month">
          <div className="max-h-96 overflow-auto">
            <table className="w-full text-sm">
              <thead className="sticky top-0 bg-card text-left text-muted-foreground"><tr><th className="py-1 font-medium">Date</th><th className="font-medium">Category</th><th className="text-right font-medium">Amount</th><th><span className="sr-only">Actions</span></th></tr></thead>
              <tbody>
                {xs.map((x) => (
                  <tr key={x.id} className="border-t border-border">
                    <td className="tabular py-1.5">{D.fmt(x.date, { day: 'numeric', month: 'short' })}</td>
                    <td className="capitalize">{x.category}</td>
                    <td className={cx('tabular text-right', x.kind === 'income' && 'text-primary')}>{x.kind === 'income' ? '+' : '−'}{money(x.amount, cur)}</td>
                    <td className="text-right"><Button size="sm" variant="ghost" aria-label={`Remove ${x.category} ${money(x.amount, cur)}`} onClick={() => {
                      change((d) => { d.money = d.money.filter((y) => y.id !== x.id); });
                      toast('Removed', () => change((d) => { d.money.push(x); }));
                    }}>Remove</Button></td>
                  </tr>
                ))}
              </tbody>
            </table>
            {xs.length === 0 && <p className="py-2 text-sm text-muted-foreground">Nothing recorded this month.</p>}
          </div>
        </Card>
      </div>
    </div>
  );
}
