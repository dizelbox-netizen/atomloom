import { useEffect, type ReactNode } from "react";
import { Icon } from "../../ui/Icon";
import { groups, sections, type SectionId } from "../../sections";

export function SectionHeader({ id, title, subtitle, onClose, children }: {
  id?: SectionId; title?: string; subtitle?: ReactNode; onClose?: () => void; children?: ReactNode;
}) {
  const info = id && sections[id];
  return <header className="section-head">
    {id && info && <span className="section-symbol" data-tone={groups[info.group].tone}><Icon name={id} size={20} /></span>}
    <div className="section-heading">
      <h2>{title ?? info?.label}</h2>
      <p>{subtitle ?? info?.description}</p>
    </div>
    {children && <div className="section-actions">{children}</div>}
    {onClose && <button className="section-close" aria-label="Закрыть страницу" title="Закрыть (Esc)" onClick={onClose}>
      <Icon name="close" size={19} />
    </button>}
  </header>;
}

export default function Page({ id, title, subtitle, headerExtra, onClose,
  bodyClass = "flex-1 min-h-0 overflow-y-auto", children }: {
  id?: SectionId; title?: string; subtitle?: string; headerExtra?: ReactNode;
  onClose: () => void; bodyClass?: string; children: ReactNode;
}) {
  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if (e.defaultPrevented || e.key !== "Escape" || e.isComposing ||
        (e.target instanceof HTMLElement && e.target.closest("input, textarea, select, [contenteditable=true], [role=dialog]")) ||
        document.querySelector('[role=dialog][aria-modal=true]')) return;
      e.preventDefault();
      onClose();
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, [onClose]);

  return <section aria-label={title ?? (id && sections[id].label)} className="section-view" data-section={id}>
    <SectionHeader id={id} title={title} subtitle={subtitle} onClose={onClose}>{headerExtra}</SectionHeader>
    <div className={bodyClass}>{children}</div>
  </section>;
}
