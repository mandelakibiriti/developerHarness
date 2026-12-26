// Local dates: plans follow your day, not UTC.
export const iso = (d: Date) =>
  `${d.getFullYear()}-${String(d.getMonth() + 1).padStart(2, '0')}-${String(d.getDate()).padStart(2, '0')}`;
export const today = () => iso(new Date());
export const parse = (s: string) => {
  const [y, m, d] = s.split('-').map(Number);
  return new Date(y, m - 1, d || 1);
};
export const addDays = (s: string, n: number) => {
  const d = parse(s);
  d.setDate(d.getDate() + n);
  return iso(d);
};
export const weekStart = (s: string, first: 0 | 1 = 1) => {
  const d = parse(s);
  d.setDate(d.getDate() - ((d.getDay() - first + 7) % 7));
  return iso(d);
};
// ISO week, e.g. 2026-W52
export function weekKey(s: string) {
  const d = parse(s);
  d.setDate(d.getDate() + 3 - ((d.getDay() + 6) % 7));
  const y = d.getFullYear();
  const jan4 = new Date(y, 0, 4);
  const n = 1 + Math.round(((d.getTime() - jan4.getTime()) / 864e5 - 3 + ((jan4.getDay() + 6) % 7)) / 7);
  return `${y}-W${String(n).padStart(2, '0')}`;
}
export const monthKey = (s: string) => s.slice(0, 7);
export const yearKey = (s: string) => s.slice(0, 4);
export const fmt = (s: string, o: Intl.DateTimeFormatOptions) => parse(s).toLocaleDateString(undefined, o);
export const lastOfMonth = (m: string) => addDays(monthKey(addDays(m + '-01', 32)) + '-01', -1);
