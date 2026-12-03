/** Умные дайджесты (промпт 12/30, T1508): свежий обзор, история и настройки.
 *  Prod-рассылка выключена по умолчанию; тестовая отправка — только в
 *  разрешённый тестовый чат. */
import { useCallback, useEffect, useState } from "react";
import {
  DigestRun,
  DigestSettings,
  getDigestHistory,
  getDigestPreview,
  getDigestSettings,
  patchDigestSettings,
  testDigestSend,
} from "../api";
import { fmtMskShort } from "../utils";

const SECTION_TITLES: Array<[string, string]> = [
  ["main", "📌 Главное"],
  ["done", "✅ Сделано"],
  ["attention", "🟡 Нужен ты"],
  ["next", "⏭ Далее"],
];

const DELIVERY_LABEL: Record<string, string> = {
  sent: "отправлен",
  skipped_send_disabled: "рассылка выключена",
  skipped_empty: "пустой день — не отправлялся",
  postponed: "отложен (тихие часы)",
  failed: "ошибка отправки",
};

export default function DigestsPanel({ onClose }: { onClose: () => void }) {
  const [digest, setDigest] = useState<DigestRun | null>(null);
  const [settings, setSettings] = useState<DigestSettings | null>(null);
  const [enabled, setEnabled] = useState(true);
  const [history, setHistory] = useState<DigestRun[]>([]);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState("");
  const [notice, setNotice] = useState("");
  const [saving, setSaving] = useState(false);

  const reload = useCallback(async () => {
    setLoading(true);
    setError("");
    try {
      const [d, s, h] = await Promise.all([
        getDigestPreview(24),
        getDigestSettings(),
        getDigestHistory(20),
      ]);
      setDigest(d);
      setSettings(s.settings);
      setEnabled(s.enabled);
      setHistory(h.runs);
    } catch (e) {
      setError("Не удалось загрузить дайджесты: " + (e instanceof Error ? e.message : String(e)));
    } finally {
      setLoading(false);
    }
  }, []);

  useEffect(() => {
    void reload();
  }, [reload]);

  const save = async (patch: Partial<DigestSettings>) => {
    setSaving(true);
    setNotice("");
    try {
      const r = await patchDigestSettings(patch);
      setSettings(r.settings);
      setNotice("Настройки сохранены");
    } catch (e) {
      setError("Сохранение не удалось: " + (e instanceof Error ? e.message : String(e)));
    } finally {
      setSaving(false);
    }
  };

  const testSend = async () => {
    setNotice("");
    try {
      const r = await testDigestSend(24);
      setNotice(r.ok ? "Тестовый дайджест отправлен в тестовый чат"
        : "Отправка не удалась (см. delivery_status)");
      void reload();
    } catch (e) {
      setError("Тестовая отправка не удалась: " + (e instanceof Error ? e.message : String(e)));
    }
  };

  return (
    <div className="flex h-full flex-col overflow-hidden">
      <header className="flex shrink-0 items-center justify-between border-b border-edge px-4 py-3">
        <div>
          <h2 className="text-sm font-semibold">Умные дайджесты</h2>
          <p className="text-xs text-muted">
            Обзор изменений за окно. Рассылка: {enabled ? "флаг включён, " : "флаг выключен, "}
            prod-отправка {settings?.send_enabled ? "включена" : "выключена по умолчанию"}.
          </p>
        </div>
        <div className="flex items-center gap-2">
          <button onClick={() => void reload()} className="rounded-lg border border-edge px-3 py-1.5 text-xs hover:bg-panel-2">
            Обновить
          </button>
          <button onClick={onClose} className="rounded-lg border border-edge px-3 py-1.5 text-xs hover:bg-panel-2">✕</button>
        </div>
      </header>
      <div className="min-h-0 flex-1 overflow-y-auto p-4 text-sm">
        {loading && <p className="text-muted">Загрузка…</p>}
        {error && <p className="rounded-lg border border-edge bg-panel-2 p-3 text-xs">{error}</p>}
        {notice && <p className="rounded-lg border border-edge bg-panel-2 p-3 text-xs">{notice}</p>}
        {!loading && digest && (
          <section aria-label="Свежий дайджест" className="rounded-xl border border-edge bg-panel p-4">
            <div className="flex items-baseline justify-between gap-2">
              <h3 className="font-semibold">Дайджест за сутки</h3>
              <span className="text-xs text-muted">{fmtMskShort(digest.created_at || "")}</span>
            </div>
            {digest.empty && <p className="mt-2 text-muted">За окно значимых изменений нет.</p>}
            {digest.confidence === "partial" && (
              <p className="mt-2 rounded-lg bg-panel-2 p-2 text-xs">
                ⚠ Данные могут быть неполными (confidence: partial)
                {digest.warnings && digest.warnings.length > 0 && (
                  <span>: {digest.warnings.join("; ")}</span>
                )}
              </p>
            )}
            {SECTION_TITLES.map(([key, title]) => {
              const items = digest.sections?.[key as keyof NonNullable<DigestRun["sections"]>] || [];
              if (items.length === 0) return null;
              return (
                <div key={key} className="mt-3">
                  <h4 className="text-xs font-semibold text-muted">{title}</h4>
                  <ul className="mt-1 list-disc pl-5">
                    {items.map((it, i) => (
                      <li key={i}>{it.text}</li>
                    ))}
                  </ul>
                </div>
              );
            })}
          </section>
        )}
        {!loading && settings && (
          <section aria-label="Настройки дайджеста" className="mt-4 rounded-xl border border-edge bg-panel p-4">
            <h3 className="font-semibold">Настройки</h3>
            <div className="mt-3 grid grid-cols-2 gap-3 text-xs md:grid-cols-3">
              <label className="flex flex-col gap-1">
                Час утренней отправки
                <input type="number" min={0} max={23} value={settings.send_hour}
                  onChange={(e) => setSettings({ ...settings, send_hour: Number(e.target.value) })}
                  className="rounded-lg border border-edge bg-panel-2 px-2 py-1.5" />
              </label>
              <label className="flex flex-col gap-1">
                Тихие часы от
                <input type="number" min={0} max={23} value={settings.quiet_start}
                  onChange={(e) => setSettings({ ...settings, quiet_start: Number(e.target.value) })}
                  className="rounded-lg border border-edge bg-panel-2 px-2 py-1.5" />
              </label>
              <label className="flex flex-col gap-1">
                Тихие часы до
                <input type="number" min={0} max={23} value={settings.quiet_end}
                  onChange={(e) => setSettings({ ...settings, quiet_end: Number(e.target.value) })}
                  className="rounded-lg border border-edge bg-panel-2 px-2 py-1.5" />
              </label>
              <label className="flex flex-col gap-1">
                Максимум пунктов в разделе
                <input type="number" min={1} max={50} value={settings.max_items}
                  onChange={(e) => setSettings({ ...settings, max_items: Number(e.target.value) })}
                  className="rounded-lg border border-edge bg-panel-2 px-2 py-1.5" />
              </label>
              <label className="flex flex-col gap-1">
                Тестовый чат (chat_id)
                <input value={settings.test_chat_id}
                  onChange={(e) => setSettings({ ...settings, test_chat_id: e.target.value })}
                  placeholder="напр. -1001234567890"
                  className="rounded-lg border border-edge bg-panel-2 px-2 py-1.5" />
              </label>
              <label className="mt-5 flex items-center gap-2 text-xs">
                <input type="checkbox" checked={settings.send_enabled}
                  onChange={(e) => setSettings({ ...settings, send_enabled: e.target.checked })} />
                Производственная рассылка в Telegram
              </label>
            </div>
            <div className="mt-3 flex items-center gap-2">
              <button disabled={saving}
                onClick={() => void save({
                  send_hour: settings.send_hour,
                  quiet_start: settings.quiet_start,
                  quiet_end: settings.quiet_end,
                  max_items: settings.max_items,
                  send_enabled: settings.send_enabled,
                  test_chat_id: settings.test_chat_id,
                })}
                className="rounded-lg border border-edge px-3 py-1.5 text-xs hover:bg-panel-2 disabled:opacity-50">
                Сохранить настройки
              </button>
              <button onClick={() => void testSend()}
                className="rounded-lg border border-edge px-3 py-1.5 text-xs hover:bg-panel-2">
                Тестовая отправка
              </button>
            </div>
          </section>
        )}
        <section aria-label="История дайджестов" className="mt-4">
          <h3 className="text-xs font-semibold text-muted">История</h3>
          {history.length === 0 ? (
            <p className="mt-1 text-xs text-muted">Пока дайджесты не собирались.</p>
          ) : (
            <ul className="mt-1 space-y-1">
              {history.map((r) => (
                <li key={r.digest_id} className="rounded-lg border border-edge bg-panel px-3 py-2 text-xs">
                  окно {fmtMskShort(r.window?.start || "")} — {fmtMskShort(r.window?.end || "")} ·{" "}
                  {DELIVERY_LABEL[r.delivery_status || ""] || r.delivery_status || "—"}
                  {r.empty ? " · пустой день" : ""}
                </li>
              ))}
            </ul>
          )}
        </section>
      </div>
    </div>
  );
}
