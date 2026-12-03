import { useCallback, useEffect, useRef, useState } from "react";
import type { RadarSignal } from "../api";
import { isRecord, subscribeTasksEvents } from "../tasksEvents";

export type RadarNotice = {
  id: string;
  title: string;
  evidence: string;
  at: number;
};

/**
 * Немедленное уведомление о срочном сигнале радара (ревью T1502, F001):
 * слушает WS-событие radar:signal и показывает тост только для urgent.
 * Сигналы поменьше (informational, needs_investigation) ждут на странице
 * «Радар» — пушить каждое событие не нужно. События приходят через общий
 * менеджер tasksEvents (R002, аудит T2212: одно WS-соединение на страницу
 * вместо дублей в каждом хуке).
 */
export function useRadarAttention(): {
  notice: RadarNotice | null;
  dismissNotice: () => void;
} {
  const [notice, setNotice] = useState<RadarNotice | null>(null);
  const seen = useRef(new Set<string>());
  const dismissNotice = useCallback(() => setNotice(null), []);
  useEffect(() => {
    const onEvent = (raw: unknown) => {
      if (!isRecord(raw)) return;
      if (raw.type !== "radar:signal") return;
      const sig = raw.signal as RadarSignal | undefined;
      if (!sig?.signal_id || sig.severity !== "urgent") return;
      if (seen.current.has(sig.signal_id)) return; // без дребезга
      seen.current.add(sig.signal_id);
      setNotice({
        id: sig.signal_id,
        title: sig.subject_ref || sig.event_type || sig.source,
        evidence: sig.evidence_refs?.[0] || "",
        at: Date.now(),
      });
    };
    return subscribeTasksEvents(onEvent);
  }, []);
  return { notice, dismissNotice };
}
