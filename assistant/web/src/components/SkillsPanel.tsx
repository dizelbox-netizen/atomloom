import { useEffect, useState } from "react";
import { createPortal } from "react-dom";
import {
  getSkill,
  listSkills,
  patchSkill,
  renameSkill,
  runSkill,
  stopTask,
} from "../api";
import type { SkillDoc } from "../api";
import type { Task } from "../types";

/** Отдельное окно «Типизированные задачи (навыки)»: открывается по кнопке
 *  внизу слева (как «Подключения»/«Диагностика»/«Знания»). Блок перенесён
 *  из сайдбара: слева — список навыков, справа — шаблон, опыт и экземпляры
 *  выбранного навыка. */
export default function SkillsPanel({
  onClose,
  tasks,
}: {
  onClose: () => void;
  tasks: Task[];
}) {
  const [skills, setSkills] = useState<SkillDoc[]>([]);
  const [sel, setSel] = useState<SkillDoc | null>(null);
  // Форма шаблона навыка (T030): тело задачи + настройки запуска
  // (включаемость, режим, расписание). Хранится в skill.md навыка.
  const [skillForm, setSkillForm] = useState<{
    name: string;
    text: string;
    enabled: boolean;
    run_mode: "manual" | "schedule";
    schedule_text: string;
    duration_min: string;
    until: string;
    update_interval_min: string;
    email_result: boolean;
  } | null>(null);
  const [savingSkill, setSavingSkill] = useState(false);
  const [skillMsg, setSkillMsg] = useState<string | null>(null);

  useEffect(() => {
    let closed = false;
    listSkills()
      .then((s) => {
        if (closed) return;
        setSkills(s);
        // по умолчанию открываем первый АКТИВНЫЙ навык (архив скрыт, T048) —
        // иначе при старте показывался archived-навык (баг владельца 25.10)
        const act = s.filter((x) => x.enabled !== false);
        if (act[0]) openSkillDoc(act[0].name);
      })
      .catch(() => {});
    return () => {
      closed = true;
    };
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);

  // окно закрывается по Escape
  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if (e.key === "Escape") onClose();
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, [onClose]);

  const openSkillDoc = (name: string) => {
    getSkill(name)
      .then((s) => {
        setSel(s);
        // параметры шаблона (T030) — из skill.md, а не из задачи
        setSkillForm({
          name: s.name,
          text: s.text || "",
          enabled: s.enabled !== false,
          run_mode: s.run_mode === "schedule" ? "schedule" : "manual",
          schedule_text: s.schedule_text || "",
          duration_min: s.duration_min ? String(s.duration_min) : "",
          until: (s.until || "").slice(0, 16),
          update_interval_min: s.update_interval_min
            ? String(s.update_interval_min)
            : "",
          email_result: s.email_result === true,
        });
      })
      .catch(() => {
        setSel(null);
        setSkillForm(null);
      });
    setSkillMsg(null);
  };

  const saveSkill = async (name: string) => {
    const f = skillForm;
    if (!f) return;
    setSavingSkill(true);
    setSkillMsg(null);
    try {
      // переименование (T043): изменено имя — сначала переносим навык целиком
      let cur = sel;
      const newName = (f.name || "").trim();
      const renamed = Boolean(newName && newName !== name && cur);
      if (renamed) cur = await renameSkill(cur!.name, newName);
      // правка шаблона — уже по актуальному имени
      const sk = await patchSkill((cur ?? sel)!.name, {
        text: f.text,
        enabled: f.enabled,
        run_mode: f.run_mode,
        schedule_text: f.run_mode === "schedule" ? f.schedule_text.trim() : "",
        duration_min: f.duration_min ? Number(f.duration_min) : 0,
        until: f.until || "",
        update_interval_min:
          f.run_mode === "schedule" && f.update_interval_min
            ? Number(f.update_interval_min)
            : 0,
        email_result: f.email_result,
      });
      setSel(sk);
      setSkillForm({
        name: sk.name,
        text: sk.text || "",
        enabled: sk.enabled !== false,
        run_mode: sk.run_mode === "schedule" ? "schedule" : "manual",
        schedule_text: sk.schedule_text || "",
        duration_min: sk.duration_min ? String(sk.duration_min) : "",
        until: (sk.until || "").slice(0, 16),
        update_interval_min: sk.update_interval_min
          ? String(sk.update_interval_min)
          : "",
        email_result: sk.email_result === true,
      });
      setSkillMsg(renamed ? "✓ Сохранено (навык переименован)" : "✓ Сохранено");
      // обновляем список слева (имя/архив могли измениться)
      listSkills().then(setSkills).catch(() => {});
      // по уточнению владельца (T050): сохранение закрывает редактирование
      setSkillForm(null);
    } catch (e) {
      setSkillMsg("✖ Не удалось сохранить: " + String((e as Error)?.message || e));
    } finally {
      setSavingSkill(false);
    }
  };

  const launchSkill = async (name: string) => {
    setSkillMsg(null);
    try {
      await runSkill(name);
      setSkillMsg("✓ Экземпляр задачи создан");
    } catch (e) {
      setSkillMsg("✖ " + String((e as Error)?.message || e));
    }
  };

  // Активные навыки показываем, архивный список скрыт по просьбе владельца (T048).
  const activeSkills = skills.filter((s) => s.enabled !== false);

  return createPortal(
    <div
      role="dialog"
      aria-modal="true"
      className="pointer-events-auto fixed inset-0 z-[9999] flex items-start justify-center bg-black/50 p-4 sm:p-6"
      onClick={onClose}
    >
      <div
        className="modal-root pointer-events-auto relative w-full max-w-4xl rounded-xl border border-edge bg-panel p-4 shadow-xl max-h-[90vh] flex flex-col min-h-0 overflow-x-hidden"
        onClick={(e) => e.stopPropagation()}
      >
        <div className="flex items-start justify-between gap-3 shrink-0">
          <div>
            <h3 className="text-base font-semibold">
              🧩 Типизированные задачи (навыки)
            </h3>
            <div className="text-xs text-muted">
              {activeSkills.length} активн. · шаблон задачи + настройки запуска +
              накопленный опыт
            </div>
          </div>
          <button
            onClick={onClose}
            className="px-2 py-0.5 rounded-md border border-edge text-xs text-muted hover:text-text hover:border-accent-2/40"
            title="Закрыть"
          >
            ✕
          </button>
        </div>

        <div className="mt-3 grid grid-cols-[240px_1fr] gap-3 min-h-0 flex-1">
          {/* список навыков */}
          <div className="space-y-1 overflow-auto min-h-0 pr-1">
            {activeSkills.map((s) => (
              <button
                key={s.name}
                onClick={() => openSkillDoc(s.name)}
                className={`w-full text-left px-2.5 py-2 rounded-lg border text-sm transition-colors ${
                  sel?.name === s.name
                    ? "border-accent bg-panel-2"
                    : "border-edge bg-surface/50 hover:border-accent-2/40"
                }`}
              >
                <span className="truncate block">
                  🧩 {s.name}
                  <span className="text-xs text-muted ml-1">
                    · {s.runs} прогон{s.runs === 1 ? "" : "ов"}
                  </span>
                </span>
                {s.last && (
                  <span className="text-xs text-muted line-clamp-1 block">
                    последний: {s.last}
                  </span>
                )}
              </button>
            ))}
            {activeSkills.length === 0 && (
              <div className="text-xs text-muted px-2">
                Нет типизированных задач — создайте через «🧩 Навык»
              </div>
            )}
          </div>

          {/* правая колонка: шаблон + опыт + экземпляры выбранного навыка */}
          <div className="overflow-auto min-h-0 pr-1">
            {sel && skillForm ? (
              <div className="grid gap-3">
                <div className="flex items-start justify-between gap-3">
                  <div>
                    <h4 className="text-sm font-semibold">🧩 {sel.name}</h4>
                    <div className="text-xs text-muted">
                      {sel.runs} прогон{sel.runs === 1 ? "" : "ов"}
                    </div>
                  </div>
                </div>

                <div className="rounded-lg border border-edge bg-surface p-3 text-xs whitespace-pre-wrap max-h-48 overflow-auto">
                  <div className="text-muted mb-1">
                    Контекст «как и что работать»:
                  </div>
                  {sel.skill}
                  <div className="text-muted mt-2 mb-1">Накопленный опыт:</div>
                  {sel.experience || "пока нет записей"}
                </div>

                <div className="rounded-lg border border-edge bg-panel-2 p-3 text-xs space-y-2">
                  <div className="text-muted">Шаблон задачи</div>
                  <label className="block">
                    <span className="text-muted">
                      Название навыка (смена имени перенесёт каталог и перепривяжет
                      задачи)
                    </span>
                    <input
                      type="text"
                      spellCheck={false}
                      style={{ caretColor: "var(--color-text)" }}
                      value={skillForm.name}
                      onChange={(e) =>
                        setSkillForm({ ...skillForm, name: e.target.value })
                      }
                      placeholder="например «контроль очереди» — пробелы станут дефисами"
                      className="mt-1 w-full rounded-md border border-edge bg-panel px-2 py-1 text-text outline-none focus:border-accent"
                    />
                  </label>
                  <label className="block">
                    <span className="text-muted">Что нужно сделать</span>
                    <textarea
                      rows={8}
                      spellCheck={false}
                      style={{ caretColor: "var(--color-text)" }}
                      value={skillForm.text}
                      onChange={(e) =>
                        setSkillForm({ ...skillForm, text: e.target.value })
                      }
                      className="mt-1 w-full rounded-md border border-edge bg-panel px-2 py-1 text-text outline-none focus:border-accent"
                    />
                  </label>
                  <label className="flex items-center gap-2">
                    <input
                      type="checkbox"
                      checked={skillForm.enabled}
                      onChange={(e) =>
                        setSkillForm({
                          ...skillForm,
                          enabled: e.target.checked,
                        })
                      }
                    />
                    Включён (планирование/запуск разрешены)
                  </label>
                  <label className="flex items-center gap-2">
                    <input
                      type="checkbox"
                      checked={skillForm.email_result}
                      onChange={(e) =>
                        setSkillForm({
                          ...skillForm,
                          email_result: e.target.checked,
                        })
                      }
                    />
                    Результат на e-mail (после выполнения задачи письмом)
                  </label>
                  <label className="block">
                    <span className="text-muted">Режим запуска</span>
                    <select
                      value={skillForm.run_mode}
                      onChange={(e) =>
                        setSkillForm({
                          ...skillForm,
                          run_mode: e.target.value as "manual" | "schedule",
                        })
                      }
                      className="mt-1 w-full rounded-md border border-edge bg-panel px-2 py-1 text-text"
                    >
                      <option value="manual">Вручную</option>
                      <option value="schedule">По расписанию</option>
                    </select>
                  </label>
                  {skillForm.run_mode === "schedule" && (
                    <label className="block">
                      <span className="text-muted">
                        Расписание (свободно: «каждый день в 10:00» или cron)
                      </span>
                      <input
                        type="text"
                        value={skillForm.schedule_text}
                        onChange={(e) =>
                          setSkillForm({
                            ...skillForm,
                            schedule_text: e.target.value,
                          })
                        }
                        placeholder="каждый день в 10:00"
                        className="mt-1 w-full rounded-md border border-edge bg-panel px-2 py-1 text-text"
                      />
                    </label>
                  )}
                  {skillForm.run_mode === "schedule" && (
                    <label className="block">
                      <span className="text-muted">
                        Интервал обновления, мин (фоновый процесс без cron)
                      </span>
                      <input
                        type="number"
                        min={1}
                        value={skillForm.update_interval_min}
                        onChange={(e) =>
                          setSkillForm({
                            ...skillForm,
                            update_interval_min: e.target.value,
                          })
                        }
                        placeholder="например 30"
                        className="mt-1 w-full rounded-md border border-edge bg-panel px-2 py-1 text-text"
                      />
                    </label>
                  )}
                  <label className="block">
                    <span className="text-muted">
                      Сколько должен выполняться, мин (0 — бессрочно)
                    </span>
                    <input
                      type="number"
                      min={0}
                      value={skillForm.duration_min}
                      onChange={(e) =>
                        setSkillForm({
                          ...skillForm,
                          duration_min: e.target.value,
                        })
                      }
                      placeholder="например 1440 (сутки)"
                      className="mt-1 w-full rounded-md border border-edge bg-panel px-2 py-1 text-text"
                    />
                  </label>
                  <label className="block">
                    <span className="text-muted">
                      Работать до (ГГГГ-ММ-ДД ЧЧ:ММ, пусто — бессрочно)
                    </span>
                    <input
                      type="text"
                      value={skillForm.until}
                      onChange={(e) =>
                        setSkillForm({ ...skillForm, until: e.target.value })
                      }
                      placeholder="2026-10-25 12:00"
                      className="mt-1 w-full rounded-md border border-edge bg-panel px-2 py-1 text-text"
                    />
                  </label>
                  <div className="flex items-center gap-2">
                    <button
                      onClick={() => saveSkill(sel.name)}
                      disabled={savingSkill}
                      className="px-2.5 py-1 rounded-md bg-accent text-white text-xs font-medium hover:bg-accent-2 disabled:opacity-40"
                    >
                      {savingSkill ? "…" : "Сохранить"}
                    </button>
                    <button
                      onClick={() => launchSkill(sel.name)}
                      disabled={savingSkill || sel.enabled === false}
                      className="px-2.5 py-1 rounded-md border border-edge text-xs font-medium hover:border-accent-2/40 hover:text-text disabled:opacity-40"
                      title="Создать экземпляр задачи из шаблона и решать в текущих процессах"
                    >
                      ▶ Запустить
                    </button>
                    {skillMsg && <span className="text-muted">{skillMsg}</span>}
                    <button
                      onClick={async () => {
                        setSavingSkill(true);
                        try {
                          const sk = await patchSkill(sel.name, {
                            enabled: sel.enabled === false,
                          });
                          setSel(sk);
                          setSkillForm((f) =>
                            f ? { ...f, enabled: sk.enabled !== false } : f,
                          );
                          setSkillMsg(
                            sk.enabled === false ? "✓ В архиве" : "✓ Активен",
                          );
                          // после архивации переключаемся на активный навык
                          listSkills()
                            .then((ls) => {
                              setSkills(ls);
                              if (sk.enabled === false) {
                                const act = ls.filter(
                                  (x) => x.enabled !== false,
                                );
                                if (act[0]) openSkillDoc(act[0].name);
                              }
                            })
                            .catch(() => {});
                        } catch (e) {
                          setSkillMsg(
                            "✖ " + String((e as Error)?.message || e),
                          );
                        } finally {
                          setSavingSkill(false);
                        }
                      }}
                      disabled={savingSkill}
                      className="ml-auto px-2.5 py-1 rounded-md border border-edge text-muted text-xs font-medium hover:border-accent-2/40 hover:text-text disabled:opacity-40"
                      title={
                        sel.enabled === false
                          ? "Вернуть навык из архива"
                          : "Перенести навык в архив"
                      }
                    >
                      {sel.enabled === false ? "↩ Из архива" : "🗄 В архив"}
                    </button>
                  </div>
                </div>

                {/* Экземпляры навыка (T043): запущенные можно остановить здесь же */}
                {(() => {
                  const inst = tasks
                    .filter((t) => t.skill === sel.name)
                    .sort(
                      (a, b) =>
                        (b.status === "in_progress" ? 1 : 0) -
                          (a.status === "in_progress" ? 1 : 0) ||
                        (b.created || "").localeCompare(a.created || ""),
                    );
                  if (!inst.length) return null;
                  const running = inst.filter(
                    (t) => t.status === "in_progress",
                  );
                  return (
                    <div className="rounded-lg border border-edge bg-panel-2 p-3 text-xs space-y-1.5">
                      <div className="flex items-center justify-between gap-2 text-muted">
                        <span>Задачи по навыку: {inst.length}</span>
                        <button
                          onClick={async () => {
                            setSkillMsg(null);
                            try {
                              await Promise.all(
                                running.map((t) => stopTask(t.id)),
                              );
                              setSkillMsg(
                                "✓ Остановлено: " +
                                  running.map((t) => t.id).join(", "),
                              );
                            } catch (e) {
                              setSkillMsg(
                                "✖ " + String((e as Error)?.message || e),
                              );
                            }
                          }}
                          disabled={!running.length}
                          className="text-accent hover:underline disabled:opacity-40"
                          title="Остановить все запущенные экземпляры навыка"
                        >
                          {running.length
                            ? `⏹ остановить все (${running.length})`
                            : "запущенных нет"}
                        </button>
                      </div>
                      {inst.slice(0, 8).map((t) => (
                        <div
                          key={t.id}
                          className="flex items-center gap-2 min-w-0"
                        >
                          <span
                            className="flex-1 truncate"
                            title={t.id + "\n" + (t.text || "")}
                          >
                            {t.text?.split("\n")[0] || t.id}
                          </span>
                          <span className="text-muted shrink-0">
                            {t.status === "in_progress"
                              ? "⏳"
                              : t.status === "open"
                                ? "○"
                                : t.status === "done"
                                  ? "✓"
                                  : "▫"}
                          </span>
                          {t.status === "in_progress" && (
                            <button
                              onClick={async () => {
                                setSkillMsg(null);
                                try {
                                  await stopTask(t.id);
                                  setSkillMsg("✓ Остановлена: " + t.id);
                                } catch (e) {
                                  setSkillMsg(
                                    "✖ " + String((e as Error)?.message || e),
                                  );
                                }
                              }}
                              className="shrink-0 px-2 py-0.5 rounded border border-edge text-muted hover:text-text hover:border-bad/50"
                              title="Остановить задачу"
                            >
                              ⏹
                            </button>
                          )}
                        </div>
                      ))}
                      {inst.length > 8 && (
                        <div className="text-muted">
                          … и ещё {inst.length - 8} экземпляр(ов)
                        </div>
                      )}
                    </div>
                  );
                })()}
              </div>
            ) : sel ? (
              <div className="text-xs text-muted rounded-lg border border-edge bg-panel-2 p-2.5">
                Не удалось загрузить шаблон навыка.
              </div>
            ) : (
              <div className="text-xs text-muted rounded-lg border border-edge bg-panel-2 p-2.5">
                Выберите навык слева — здесь появятся шаблон, настройки запуска,
                накопленный опыт и задачи по навыку.
              </div>
            )}
          </div>
        </div>
      </div>
    </div>,
    document.body,
  );
}
