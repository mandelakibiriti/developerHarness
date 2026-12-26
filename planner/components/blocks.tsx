'use client';
// Time blocks: quick add, the add form and a block row.
import { useState, type FormEvent } from 'react';
import { usePlanner } from '@/lib/state.tsx';
import { AREAS, hours, hrs, uid, type Area, type Block } from '@/lib/model.ts';
import { addDays } from '@/lib/dates.ts';
import { parseQuick } from '@/lib/quickadd.ts';
import { AREA_BORDER, AreaDot, Button, cx, Field, Input, Select } from './ui.tsx';

export function QuickAdd({ date }: { date: string }) {
  const { change, toast } = usePlanner();
  const [line, setLine] = useState('');
  const [err, setErr] = useState('');
  const submit = (e: FormEvent) => {
    e.preventDefault();
    const q = parseQuick(line);
    if (!q) { setErr('Write a time range and a title, like “7:00-7:45 Run #fitness”.'); return; }
    const b: Block = { id: uid(), date: addDays(date, q.dayOffset), start: q.start, end: q.end, area: q.area, title: q.title, done: false };
    change((d) => { d.blocks.push(b); });
    setLine(''); setErr('');
    toast(`Added “${b.title}”`, () => change((d) => { d.blocks = d.blocks.filter((x) => x.id !== b.id); }));
  };
  return (
    <form onSubmit={submit} className="grid gap-1.5">
      <label htmlFor="quick" className="text-sm font-medium">Quick add</label>
      <div className="flex gap-2">
        <Input id="quick" aria-describedby="quick-hint" value={line} onChange={(e) => setLine(e.target.value)} placeholder="9-11 Deep work #work, or tomorrow 7-7:45 Run #fitness" />
        <Button variant="primary" type="submit">Add</Button>
      </div>
      <p id="quick-hint" className={cx('text-sm', err ? 'text-destructive' : 'text-muted-foreground')}>
        {err || 'Tags: #work #learning #fitness #budget. Words: today, tomorrow.'}
      </p>
    </form>
  );
}

export function AddBlock({ date }: { date: string }) {
  const { change, toast } = usePlanner();
  const [f, setF] = useState({ title: '', area: 'work' as Area, start: '09:00', end: '10:00' });
  const [err, setErr] = useState('');
  const submit = (e: FormEvent) => {
    e.preventDefault();
    if (f.end <= f.start) { setErr('End after start.'); return; }
    const b: Block = { id: uid(), date, ...f, title: f.title.trim(), done: false };
    change((d) => { d.blocks.push(b); });
    setF({ ...f, title: '' }); setErr('');
    toast(`Added “${b.title}”`);
  };
  return (
    <form onSubmit={submit} className="grid gap-3 sm:grid-cols-[2fr_1fr_1fr_1fr_auto] sm:items-end">
      <Field label="What">{(id) => <Input id={id} required maxLength={120} value={f.title} onChange={(e) => setF({ ...f, title: e.target.value })} />}</Field>
      <Field label="Area">{(id) => (
        <Select id={id} value={f.area} onChange={(e) => setF({ ...f, area: e.target.value as Area })}>
          {AREAS.map((a) => <option key={a.id} value={a.id}>{a.name}</option>)}
        </Select>)}
      </Field>
      <Field label="Start">{(id) => <Input id={id} type="time" required value={f.start} onChange={(e) => setF({ ...f, start: e.target.value })} />}</Field>
      <Field label="End" error={err}>{(id, d) => <Input id={id} aria-describedby={d} type="time" required value={f.end} onChange={(e) => setF({ ...f, end: e.target.value })} />}</Field>
      <Button type="submit">Add block</Button>
    </form>
  );
}

export function BlockRow({ b, compact }: { b: Block; compact?: boolean }) {
  const { change, toast } = usePlanner();
  const remove = () => {
    change((d) => { d.blocks = d.blocks.filter((x) => x.id !== b.id); });
    toast(`Removed “${b.title}”`, () => change((d) => { d.blocks.push(b); }));
  };
  const toggle = () => change((d) => { const x = d.blocks.find((y) => y.id === b.id); if (x) x.done = !x.done; });
  if (compact) {
    return (
      <li className={cx('min-w-0 rounded-md border border-border border-l-4 bg-card px-2 py-1', AREA_BORDER[b.area], b.done && 'opacity-60')}>
        <label className="flex min-w-0 items-start gap-1.5">
          <input type="checkbox" className="mt-0.5 size-3.5 shrink-0" checked={b.done} onChange={toggle} />
          <span className="min-w-0">
            <span className="tabular block text-xs text-muted-foreground">{b.start}–{b.end}</span>
            <span className={cx('block text-sm leading-snug break-words', b.done && 'line-through')}>{b.title}</span>
          </span>
        </label>
      </li>
    );
  }
  return (
    <li className={cx('flex items-center gap-2 rounded-md border border-border border-l-4 bg-card px-2.5 py-1.5', AREA_BORDER[b.area], b.done && 'opacity-60')}>
      <input type="checkbox" className="size-4 shrink-0" aria-label={`Done: ${b.title}`} checked={b.done}
        onChange={toggle} />
      <span className="tabular shrink-0 text-sm text-muted-foreground">{b.start}–{b.end}</span>
      <span className={cx('min-w-0 flex-1 truncate', b.done && 'line-through')} title={b.title}>{b.title}</span>
      <span className="tabular hidden text-sm text-muted-foreground sm:inline">{hrs(hours(b))}</span>
      <Button size="sm" variant="ghost" aria-label={`Remove ${b.title}`} onClick={remove}>Remove</Button>
    </li>
  );
}

export function AreaLegend() {
  return (
    <ul className="flex flex-wrap gap-x-4 gap-y-1 text-sm text-muted-foreground" aria-label="Areas">
      {AREAS.map((a) => <li key={a.id} className="flex items-center gap-1.5"><AreaDot area={a.id} />{a.name}</li>)}
    </ul>
  );
}
