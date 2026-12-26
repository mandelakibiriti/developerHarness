'use client';
// Small building blocks in the shadcn/ui style (same token names), kept local
// so the static export needs no component registry at build time.
import type { ButtonHTMLAttributes, InputHTMLAttributes, ReactNode, SelectHTMLAttributes } from 'react';
import { useId } from 'react';

const cx = (...c: (string | false | undefined)[]) => c.filter(Boolean).join(' ');

export function Button({ variant = 'default', size = 'md', className, ...p }: ButtonHTMLAttributes<HTMLButtonElement> & {
  variant?: 'default' | 'primary' | 'ghost' | 'danger'; size?: 'sm' | 'md';
}) {
  return (
    <button
      type="button"
      {...p}
      className={cx(
        'inline-flex min-h-10 items-center justify-center gap-1.5 rounded-md border font-medium transition-colors disabled:cursor-not-allowed disabled:opacity-50',
        size === 'sm' ? 'min-h-8 px-2.5 text-sm' : 'px-3.5 text-sm',
        variant === 'primary' && 'border-primary bg-primary text-primary-foreground hover:opacity-90',
        variant === 'default' && 'border-border bg-card hover:bg-muted',
        variant === 'ghost' && 'border-transparent bg-transparent hover:bg-muted',
        variant === 'danger' && 'border-destructive bg-transparent text-destructive hover:bg-destructive/10',
        className,
      )}
    />
  );
}

export function Field({ label, hint, error, children }: { label: string; hint?: string; error?: string; children: (id: string, describedBy?: string) => ReactNode }) {
  const id = useId();
  const hintId = hint || error ? id + '-hint' : undefined;
  return (
    <div className="grid gap-1.5">
      <label htmlFor={id} className="text-sm font-medium">{label}</label>
      {children(id, hintId)}
      {(hint || error) && <p id={hintId} className={cx('text-sm', error ? 'text-destructive' : 'text-muted-foreground')}>{error || hint}</p>}
    </div>
  );
}

const inputCls = 'min-h-10 w-full rounded-md border border-border bg-card px-3 text-base text-foreground placeholder:text-muted-foreground';
export const Input = ({ className, ...p }: InputHTMLAttributes<HTMLInputElement>) => <input {...p} className={cx(inputCls, className)} />;
export const Select = ({ className, ...p }: SelectHTMLAttributes<HTMLSelectElement>) => <select {...p} className={cx(inputCls, className)} />;

export function Card({ title, action, className, children }: { title?: ReactNode; action?: ReactNode; className?: string; children: ReactNode }) {
  return (
    <section className={cx('rounded-lg border border-border bg-card p-4', className)}>
      {(title || action) && (
        <div className="mb-3 flex items-center justify-between gap-2">
          {title && <h2 className="text-base font-semibold">{title}</h2>}
          {action}
        </div>
      )}
      {children}
    </section>
  );
}

export function Stat({ label, value, sub }: { label: string; value: ReactNode; sub?: ReactNode }) {
  return (
    <div className="rounded-lg border border-border bg-card p-4">
      <p className="text-sm text-muted-foreground">{label}</p>
      <p className="tabular mt-1 text-2xl font-semibold">{value}</p>
      {sub && <p className="mt-1 text-sm text-muted-foreground">{sub}</p>}
    </div>
  );
}

// Full class names, so Tailwind finds them in the source.
export const AREA_BG: Record<string, string> = { work: 'bg-work', learning: 'bg-learning', fitness: 'bg-fitness', budget: 'bg-budget' };
export const AREA_BORDER: Record<string, string> = { work: 'border-l-work', learning: 'border-l-learning', fitness: 'border-l-fitness', budget: 'border-l-budget' };

export const AreaDot = ({ area }: { area: string }) => (
  <span aria-hidden className={cx('area-fill inline-block size-2.5 shrink-0 rounded-full', AREA_BG[area])} />
);

// Meter: a value against a limit, with the number in text (never colour alone).
export function Meter({ value, max, area, label }: { value: number; max: number; area?: string; label: string }) {
  const pct = max > 0 ? Math.min(100, (value / max) * 100) : 0;
  const over = max > 0 && value > max;
  return (
    <div role="meter" aria-label={label} aria-valuemin={0} aria-valuemax={max} aria-valuenow={value} className="h-2 w-full overflow-hidden rounded-full bg-muted">
      <div className={cx('area-fill h-full rounded-full', over ? 'bg-destructive' : (area && AREA_BG[area]) || 'bg-primary')} style={{ width: pct + '%' }} />
    </div>
  );
}

export { cx };
