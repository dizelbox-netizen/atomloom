import { STATUS_LABEL, type TaskStatus } from "../types";

export type Filter = "all" | "fresh" | "skills" | "unread" | "active" | "finished" | "favorites" | TaskStatus;

const primary: [Filter, string][] = [
  ["fresh", "Актуальные"], ["favorites", "Избранное"], ["unread", "Новые"],
  ["active", "В работе"], ["waits_owner", "Ждут вашего ответа"],
  ["finished", "Завершённые"], ["all", "Все"],
];
const extra: [Filter, string][] = [
  ...Object.entries(STATUS_LABEL).filter(([key]) => key !== "waits_owner") as [TaskStatus, string][],
  ["skills", "Скилы"],
];
const hints: Partial<Record<Filter, string>> = {
  fresh: "Обновлены за последние 24 часа, кроме архива",
  active: "В очереди, в работе, на проверке или ждут вашего ответа",
  unread: "Готовые результаты, которые вы ещё не открывали",
};

export default function FilterBar({ value, onChange, counts }: {
  value: Filter;
  onChange: (f: Filter) => void;
  counts?: Partial<Record<Filter, number>>;
}) {
  const custom = extra.some(([key]) => key === value);
  const options = (items: [Filter, string][]) => items.map(([key, label]) => (
    <option key={key} value={key}>{label} · {counts?.[key] ?? 0}</option>
  ));
  return (
    <div className="task-filters flex flex-wrap items-center" role="group" aria-label="Фильтры задач">
      {primary.map(([key, label]) => (
        <button key={key} type="button" onClick={() => onChange(key)}
          aria-pressed={value === key} title={hints[key] || label}
          className={`task-tab whitespace-nowrap ${value === key ? "border-accent" : ""}`}>
          {label}
          {!!counts?.[key] && <span>{counts[key]}</span>}
        </button>
      ))}
      <select className="task-extra" aria-label="Другие фильтры задач"
        data-active={custom} value={custom ? value : ""}
        onChange={e => onChange(e.target.value as Filter)}>
        <option value="" disabled>Ещё</option>
        {options(extra)}
      </select>
      <select className="task-mobile-filter" aria-label="Фильтр задач" value={value}
        onChange={e => onChange(e.target.value as Filter)}>
        {options(primary)}{options(extra)}
      </select>
    </div>
  );
}
