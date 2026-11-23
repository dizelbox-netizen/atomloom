import type { ButtonHTMLAttributes, ReactNode } from "react";

/**
 * UI-примитивы дизайн-системы (T967, фаза D4): единые Button / Badge / Tabs /
 * EmptyState. Одна реализация на всё приложение — Tasks, Skills и Settings
 * не рисуют свои варианты кнопок. Стили в токенах темы (index.css).
 */

type ButtonVariant = "primary" | "outline" | "ghost";

const VARIANTS: Record<ButtonVariant, string> = {
  primary:
    "bg-accent text-white border-accent hover:bg-accent/85 disabled:opacity-50",
  outline:
    "border border-edge bg-panel-2/60 text-text hover:border-accent-2/50 hover:bg-panel-2 disabled:opacity-50",
  ghost: "border border-transparent text-muted hover:text-text hover:bg-panel-2/70",
};

export function Button({
  variant = "outline",
  size = "md",
  className = "",
  children,
  ...rest
}: ButtonHTMLAttributes<HTMLButtonElement> & {
  variant?: ButtonVariant;
  size?: "sm" | "md";
}) {
  const sizeCls = size === "sm" ? "h-7 px-2.5 text-xs" : "h-9 px-3.5 text-sm";
  return (
    <button
      {...rest}
      className={`inline-flex items-center justify-center gap-1.5 rounded-lg border font-medium transition-colors ${sizeCls} ${VARIANTS[variant]} ${className}`}
    >
      {children}
    </button>
  );
}

export function Badge({
  tone = "muted",
  className = "",
  children,
}: {
  tone?: "muted" | "accent" | "ok" | "warn" | "bad";
  className?: string;
  children: ReactNode;
}) {
  const tones: Record<string, string> = {
    muted: "border-edge bg-panel-2/60 text-muted",
    accent: "border-accent-2/40 bg-accent/10 text-accent-2",
    ok: "border-emerald-400/40 bg-emerald-500/10 text-emerald-300",
    warn: "border-amber-400/40 bg-amber-400/10 text-amber-300",
    bad: "border-bad/40 bg-bad/10 text-bad",
  };
  return (
    <span
      className={`inline-flex items-center gap-1 rounded-md border px-1.5 py-0.5 text-[0.6875rem] font-medium leading-none ${tones[tone]} ${className}`}
    >
      {children}
    </span>
  );
}

export function Tabs<T extends string>({
  value,
  onChange,
  items,
  ariaLabel,
}: {
  value: T;
  onChange: (v: T) => void;
  items: Array<{ id: T; label: string; count?: number }>;
  ariaLabel?: string;
}) {
  return (
    <div
      role="tablist"
      aria-label={ariaLabel}
      className="inline-flex flex-wrap items-center gap-1 rounded-lg border border-edge bg-panel-2/40 p-1"
    >
      {items.map((it) => (
        <button
          key={it.id}
          role="tab"
          aria-selected={value === it.id}
          onClick={() => onChange(it.id)}
          className={`flex items-center gap-1.5 rounded-md px-2.5 py-1 text-xs transition-colors ${
            value === it.id
              ? "bg-panel text-text shadow-sm border border-edge"
              : "text-muted hover:text-text border border-transparent"
          }`}
        >
          {it.label}
          {it.count != null && it.count > 0 && (
            <span className="tabular-nums text-muted/80">{it.count}</span>
          )}
        </button>
      ))}
    </div>
  );
}

export function EmptyState({
  icon,
  title,
  hint,
  children,
}: {
  icon?: string;
  title: string;
  hint?: string;
  children?: ReactNode;
}) {
  return (
    <div className="flex flex-col items-center justify-center gap-2 py-12 text-center">
      {icon && (
        <div
          className="flex h-12 w-12 select-none items-center justify-center rounded-xl border border-edge bg-panel-2/60 text-2xl"
          aria-hidden="true"
        >
          {icon}
        </div>
      )}
      <div className="text-sm font-medium text-text">{title}</div>
      {hint && <div className="max-w-md text-xs text-muted">{hint}</div>}
      {children}
    </div>
  );
}
