import { useEffect, useState } from "react";
import { listSpeechVoices } from "../api";
import { DEFAULT_VOICE, NEURAL_VOICES } from "../speechPlayer";

// До проверки списка показываем локальные голоса штатной установки.
// Не делаем отдельный запрос для каждого блока длинного диалога.
let cached = [DEFAULT_VOICE, "piper-dmitri", "piper-irina"];
let checked = 0;
let pending: Promise<string[]> | undefined;

function available() {
  if (checked && Date.now() - checked < 30000) return Promise.resolve(cached);
  if (!pending) {
    pending = listSpeechVoices().then(({ local }) => {
      if (Array.isArray(local)) cached = local;
      return cached;
    }).catch(() => cached).finally(() => {
      checked = Date.now();
      pending = undefined;
    });
  }
  return pending;
}

export function useSpeechVoices(enabled = true) {
  const [local, setLocal] = useState(cached);
  useEffect(() => {
    if (!enabled) return;
    let mounted = true;
    const refresh = () => void available().then(rows => { if (mounted) setLocal(rows); });
    refresh();
    window.addEventListener("focus", refresh);
    return () => {
      mounted = false;
      window.removeEventListener("focus", refresh);
    };
  }, [enabled]);
  return NEURAL_VOICES.filter(v => !v.id.startsWith("piper-") || local.includes(v.id));
}
