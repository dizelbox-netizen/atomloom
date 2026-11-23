import { useEffect, type ReactNode } from "react";

/**
 * Оболочка полных страниц (T407v4, уточнение владельца 16:38: настройки —
 * не всплывающее окно, а полностью страница на всю площадь браузера).
 * Пришла на смену ui/Window (модальный оверлей): страница занимает всё
 * рабочее поле справа от сайдбара, шапка закреплена, прокручивается только
 * тело. Esc тоже закрывает. Пропсы совпадают с Window (кроме size/height) —
 * конверсия панелей механическая.
 */
export default function Page({
  title,
  subtitle,
  icon,
  headerExtra,
  onClose,
  bodyClass = "flex-1 min-h-0 overflow-y-auto",
  children,
}: {
  title: string;
  subtitle?: string;
  icon?: string;
  headerExtra?: ReactNode;
  onClose: () => void;
  bodyClass?: string;
  children: ReactNode;
}) {
  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if (e.key === "Escape") onClose();
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, [onClose]);

  return (
    <section
      aria-label={title}
      className="flex h-full min-h-0 flex-col overflow-hidden bg-panel"
    >
      <header className="flex shrink-0 items-center gap-3 border-b border-edge px-4 py-3 sm:px-6">
        <button
          onClick={onClose}
          title="Вернуться к задачам (Esc)"
          aria-label="Вернуться к задачам"
          className="flex h-8 shrink-0 items-center gap-1.5 rounded-lg border border-edge bg-panel-2/60 px-2.5 text-xs text-muted transition-colors hover:border-accent-2/50 hover:text-text"
        >
          ← К задачам
        </button>
        <div className="min-w-0 flex-1">
          <h2 className="flex items-center gap-2 truncate text-[0.9375rem] font-semibold">
            {icon && <span aria-hidden="true">{icon}</span>}
            <span className="truncate">{title}</span>
            {headerExtra}
          </h2>
          {subtitle && (
            <p className="mt-0.5 truncate text-xs text-muted">{subtitle}</p>
          )}
        </div>
        <button
          onClick={onClose}
          aria-label="Закрыть страницу"
          title="Закрыть (Esc)"
          className="flex h-8 w-8 shrink-0 items-center justify-center rounded-lg text-muted transition-colors hover:bg-panel-2 hover:text-text"
        >
          ✕
        </button>
      </header>
      <div className={bodyClass}>{children}</div>
    </section>
  );
}
