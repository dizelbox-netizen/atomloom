import { useCallback, useEffect, useRef, useState } from "react";
import { getChiefAttention, type ChiefEntry } from "../api";
import { chiefSoundEnabled } from "./usePrefs";
import { isRecord, subscribeTasksEvents } from "../tasksEvents";

// Короткий двойной сигнал (WebAudio, без файлов): срабатывает, когда дело
// переходит в «⏳ готово к вашему решению» и переключатель звука включён
// (usePrefs: assistant.chiefSound, по умолчанию выключен).
export function chiefBeep() {
  try {
    const Ctx = window.AudioContext || (window as unknown as { webkitAudioContext?: typeof AudioContext }).webkitAudioContext;
    if (!Ctx) return;
    const ctx = new Ctx();
    const play = (delay: number) => {
      const osc = ctx.createOscillator();
      const gain = ctx.createGain();
      osc.type = "sine";
      osc.frequency.value = 880;
      gain.gain.setValueAtTime(0.0001, ctx.currentTime + delay);
      gain.gain.exponentialRampToValueAtTime(0.18, ctx.currentTime + delay + 0.02);
      gain.gain.exponentialRampToValueAtTime(0.0001, ctx.currentTime + delay + 0.25);
      osc.connect(gain).connect(ctx.destination);
      osc.start(ctx.currentTime + delay);
      osc.stop(ctx.currentTime + delay + 0.3);
    };
    play(0);
    play(0.35);
    setTimeout(() => { ctx.close().catch(() => {}); }, 1200);
  } catch {
    /* звук не критичен: браузер может заблокировать AudioContext */
  }
}

export type ChiefNotice = { id: string; title: string; at: number };

/**
 * Живое состояние реестра дел для бейджа, тоста и звука (редизайн реестра,
 * апрув владельца 20.11): слушает WS-события chief:updated, держит счётчик
 * дел, ждущих решения, и показывает всплывающую карточку при новом деле.
 * События приходят через общий менеджер tasksEvents (R002, аудит T2212:
 * одно WS-соединение на страницу вместо дублей в каждом хуке).
 */
export function useChiefAttention(): {
  pending: number;
  notice: ChiefNotice | null;
  dismissNotice: () => void;
  signal: number;
} {
  const [pending, setPending] = useState(0);
  const [notice, setNotice] = useState<ChiefNotice | null>(null);
  const [signal, setSignal] = useState(0);
  // Ревизии виденных карточек: звук и тост — только на новое событие,
  // повторные обновления одной карточки не дребезжат.
  const seen = useRef(new Map<string, number>());
  const first = useRef(true);

  const refresh = useCallback(() => {
    getChiefAttention()
      .then((counts) => setPending((counts?.work || 0) + (counts?.personal || 0)))
      .catch(() => {});
  }, []);

  useEffect(() => {
    refresh();
    const iv = window.setInterval(refresh, 60_000);
    const onEvent = (raw: unknown) => {
      if (!isRecord(raw) || raw.type !== "chief:updated") return;
      const entry = raw.entry as ChiefEntry | undefined;
      if (!entry?.id || !entry.status) return;
      setSignal((s) => s + 1);
      refresh();
      const prevRev = seen.current.get(entry.id);
      seen.current.set(entry.id, entry.revision);
      const needsOwner = !entry.task_id && entry.status === "WAITING_OWNER";
      if (!needsOwner || (prevRev !== undefined && prevRev >= entry.revision)) return;
      if (!first.current) {
        setNotice({ id: entry.id, title: entry.title || entry.id, at: Date.now() });
        if (chiefSoundEnabled()) chiefBeep();
      }
      first.current = false;
    };
    const unsubscribe = subscribeTasksEvents(onEvent);
    return () => {
      unsubscribe();
      window.clearInterval(iv);
    };
  }, [refresh]);

  const dismissNotice = useCallback(() => setNotice(null), []);
  return { pending, notice, dismissNotice, signal };
}
