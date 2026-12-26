// The planner's data. It all lives inside the encrypted vault, so a new field
// needs no database change: blank() fills anything an older vault lacks.

export type Area = 'work' | 'learning' | 'fitness' | 'budget';
export const AREAS: { id: Area; name: string }[] = [
  { id: 'work', name: 'Work' },
  { id: 'learning', name: 'Learning' },
  { id: 'fitness', name: 'Fitness' },
  { id: 'budget', name: 'Budget' },
];
export const areaName = (a: string) => AREAS.find((x) => x.id === a)?.name ?? a;

export interface Block { id: string; date: string; start: string; end: string; area: Area; title: string; done: boolean }
export interface Goal { id: string; period: 'week' | 'month' | 'year'; key: string; area: Area; title: string; done: boolean }
export interface Money { id: string; date: string; kind: 'expense' | 'income'; category: string; amount: number; note?: string }
export interface Settings {
  capacity: number; // hours you can plan in a day
  weekStart: 0 | 1; // 0 Sunday, 1 Monday
  currency: string;
  accent: 'teal' | 'sky' | 'mint' | 'lilac';
  knowledgeBase: string; // your knowledge site, e.g. https://example.dev
  knowledgeDomains: string[]; // its topics: <knowledgeBase>/<domain>
}
export interface Vault {
  v: number;
  blocks: Block[];
  goals: Goal[];
  money: Money[];
  budgets: Record<string, number>;
  targets: Record<Area, number>; // hours a week
  reviews: Record<string, string>;
  settings: Settings;
  currency?: string; // v1 kept it here
}

export const DEFAULT_TARGETS: Record<Area, number> = { work: 40, learning: 6, fitness: 4, budget: 1 };

export function blank(): Vault {
  return {
    v: 2, blocks: [], goals: [], money: [], budgets: {}, targets: { ...DEFAULT_TARGETS }, reviews: {},
    settings: { capacity: 8, weekStart: 1, currency: '', accent: 'teal', knowledgeBase: process.env.NEXT_PUBLIC_KNOWLEDGE_BASE || '', knowledgeDomains: [] },
  };
}

// upgrade reads a vault of any version into the current shape.
export function upgrade(raw: Partial<Vault> | null): Vault {
  const b = blank();
  if (!raw) return b;
  const v: Vault = { ...b, ...raw, targets: { ...b.targets, ...raw.targets }, settings: { ...b.settings, ...raw.settings } };
  if (raw.currency && !v.settings.currency) v.settings.currency = raw.currency;
  delete v.currency;
  v.v = 2;
  return v;
}

export const minutes = (t: string) => {
  const [h, m] = (t || '0:0').split(':').map(Number);
  return h * 60 + m;
};
export const hours = (b: Pick<Block, 'start' | 'end'>) => Math.max(0, minutes(b.end) - minutes(b.start)) / 60;
export const hrs = (n: number) => (Math.round(n * 10) / 10).toLocaleString() + ' h';
export const uid = () => crypto.getRandomValues(new Uint32Array(3)).reduce((s, n) => s + n.toString(36), '');

export function money(n: number, currency: string) {
  try {
    if (currency) return new Intl.NumberFormat(undefined, { style: 'currency', currency }).format(n);
  } catch { /* an unknown code falls through */ }
  return n.toFixed(2);
}
