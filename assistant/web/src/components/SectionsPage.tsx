import { useState } from "react";
import { defaultPins, groups, ids, pageFor, sections, type SectionId, type PageId } from "../sections";
import { Icon } from "../ui/Icon";

export default function SectionsPage({ pins, onPins, navigate }: {
  pins: SectionId[];
  onPins: (pins: SectionId[]) => void;
  navigate: (id: PageId | null) => void;
}) {
  const [query, setQuery] = useState("");
  const [pinnedOnly, setPinnedOnly] = useState(false);
  const words = query.toLowerCase().trim().split(/\s+/);
  const visible = ids.filter(id => {
    const { label, description, tags, group } = sections[id];
    const text = [label, description, tags, groups[group].title].join(" ").toLowerCase();
    return (!pinnedOnly || pins.includes(id)) && words.every(word => text.includes(word));
  });
  return <div className="sections-page">
    <div className="sections-content">
      <h1>Все разделы</h1>
      <p>Закрепите нужные разделы в боковом меню. Остальные всегда доступны здесь.</p>
      <div className="sections-tools">
        <label><Icon name="search" /><input className="palette-input" aria-label="Найти раздел"
          placeholder="Например, протокол встречи" value={query} onChange={e => setQuery(e.target.value)} />
          {query && <button aria-label="Очистить поиск разделов" onClick={() => setQuery("")}><Icon name="close" size={16}/></button>}
        </label>
        <button aria-pressed={pinnedOnly} onClick={() => setPinnedOnly(v => !v)}>
          <Icon name="pin" size={16}/> В меню · {pins.length}
        </button>
        <button disabled={pins.join() === defaultPins.join()} onClick={() => onPins(defaultPins)}>Вернуть стандартное меню</button>
      </div>
      {groups.map(({ title, tone }, group) => {
        const groupIds = visible.filter(id => sections[id].group === group);
        return groupIds.length > 0 && <section key={title} aria-label={title}>
          <h2>{title}</h2>
          <div className="sections-grid">{groupIds.map(id => {
            const { label, description } = sections[id];
            const pinned = pins.includes(id);
            const action = pinned ? "Убрать из меню" : "Закрепить в меню";
            return <div key={id} className="section-entry">
              <button className="section-open" onClick={() => navigate(pageFor(id))}>
                <span className="section-symbol" data-tone={tone}><Icon name={id} size={19} /></span>
                <span><strong>{label}</strong><span>{description}</span></span>
              </button>
              <button className="section-pin" aria-pressed={pinned} title={action} aria-label={action + " · " + label}
                onClick={() => onPins(pinned ? pins.filter(key => key !== id) : [...pins, id])}><Icon name="pin" size={17}/></button>
            </div>;
          })}</div>
        </section>;
      })}
      {!visible.length && <div role="status" className="sections-empty">
        {pinnedOnly ? "Среди закреплённых разделов совпадений нет." : "Такого раздела нет. Попробуйте другое слово."}
        <button onClick={() => { setQuery(""); setPinnedOnly(false); }}>Показать все разделы</button>
      </div>}
    </div>
  </div>;
}
