import type { Area } from './model.ts';

// parseQuick reads a one-line block: "7:00-7:45 Run #fitness", "9-11 deep work",
// "tomorrow 18:30-19 call mum #budget". Missing area: work. Missing time: none.
export interface Quick { title: string; area: Area; start: string; end: string; dayOffset: number }

const AREA_WORDS: Record<string, Area> = {
  work: 'work', learning: 'learning', learn: 'learning', study: 'learning',
  fitness: 'fitness', gym: 'fitness', run: 'fitness', budget: 'budget', money: 'budget',
};

const pad = (t: string) => {
  const [h, m = '0'] = t.split(':');
  return `${String(Number(h)).padStart(2, '0')}:${String(Number(m)).padStart(2, '0')}`;
};

export function parseQuick(line: string): Quick | null {
  let s = ` ${line.trim()} `;
  let area: Area = 'work';
  s = s.replace(/\s#(\w+)/g, (all, w: string) => {
    const a = AREA_WORDS[w.toLowerCase()];
    if (a) area = a;
    return a ? ' ' : all;
  });
  let dayOffset = 0;
  s = s.replace(/\s(today|tomorrow)\s/i, (_, w: string) => {
    dayOffset = w.toLowerCase() === 'tomorrow' ? 1 : 0;
    return ' ';
  });
  const m = s.match(/\s(\d{1,2}(?::\d{2})?)\s*(?:-|–|to)\s*(\d{1,2}(?::\d{2})?)\s/);
  if (!m) return null;
  const start = pad(m[1]);
  const end = pad(m[2]);
  const valid = (t: string) => Number(t.slice(0, 2)) < 24 && Number(t.slice(3)) < 60;
  if (!valid(start) || !valid(end) || end <= start) return null;
  const title = s.replace(m[0], ' ').replace(/\s+/g, ' ').trim();
  if (!title) return null;
  return { title, area, start, end, dayOffset };
}
