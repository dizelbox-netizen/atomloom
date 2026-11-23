import { useEffect, type ReactNode } from "react";
import { createPortal } from "react-dom";

export type WindowSize = "sm" | "md" | "lg";

const SIZES: Record<WindowSize, string> = {
  sm: "max-w-3xl",
  md: "max-w-4xl",
  lg: "max-w-6xl",
};

/**
 * Единая оболочка служебных окон (T407, уточнение владельца: «старый формат»).
 * Один overlay, шапка с иконкой/подзаголовком/кнопкой закрытия, Esc,
 * блокировка прокрутки фона и согласованные размеры. Контент вкладками
 * и раскладкой решает сам вызывающий экран через bodyClass.
 */
export default function Window({
  title,
  subtitle,
  icon,
  headerExtra,
  onClose,
  size = "md",
  height = "max-h-[88vh]",
  bodyClass = "flex-1 min-h-0 overflow-y-auto",
  children,
}: {
  title: string;
  subtitle?: string;
  icon?: string;
  headerExtra?: React.ReactNode;
  onClose: () => void;
  size?: WindowSize;
  height?: string;
  bodyClass?: string;
  children: React.ReactNode;
}) {
  // Esc закрывает окно; фон под оверлеем не прокручивается
  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if (e.key === "Escape") onClose();
    };
    window.addEventListener("keydown", onKey);
    const prev = document.body.style.overflow;
    document.body.style.overflow = "hidden";
    return () => {
      window.removeEventListener("keydown", onKey);
      document.body.style.overflow = prev;
    };
  }, [onClose]);

  return createPortal(
    <div
      role="dialog"
      aria-modal="true"
      aria-label={title}
      className="fixed inset-0 z-[9000] flex items-center justify-center bg-black/55 p-4 backdrop-blur-[2px] sm:p-6"
      onClick={onClose}
    >
      <div
        className={
          "modal-root relative flex min-h-0 w-full flex-col overflow-hidden rounded-2xl border border-edge bg-panel shadow-pop " +
          SIZES[size] +
          " " +
          height
        }
        onClick={(e) => e.stopPropagation()}
      >
        <header className="flex shrink-0 items-center justify-between gap-3 border-b border-edge px-5 py-3.5">
          <div className="min-w-0">
            <h2 className="flex items-center gap-2 text-[0.9375rem] font-semibold">
              {icon && (
                <span aria-hidden="true">{icon}</span>
              )}
              <span className="truncate">{title}</span>
              {headerExtra}
            </h2>
            {subtitle && (
              <p className="mt-0.5 text-xs text-muted">{subtitle}</p>
            )}
          </div>
          <button
            onClick={onClose}
            aria-label="Закрыть окно"
            title="Закрыть (Esc)"
            className="flex h-8 w-8 shrink-0 items-center justify-center rounded-lg text-muted transition-colors hover:bg-panel-2 hover:text-text"
          >
            ✕
          </button>
        </header>
        <div className={bodyClass}>{children}</div>
      </div>
    </div>,
    document.body,
  );
}
