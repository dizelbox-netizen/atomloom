import { useCallback, useEffect, useState } from "react";

/**
 * Пользовательские настройки представления (T967, фазы D3/D5):
 *  — масштаб текста 90–125 % (меняет базовый размер корня, rem-вёрстка
 *    масштабируется целиком);
 *  — плотность списков Comfortable/Compact.
 * Оба значения переживают перезагрузку (localStorage) и применяются к
 * <html>, поэтому работают независимо от того, какой компонент смонтирован.
 */

export type TextScale = 90 | 100 | 110 | 125;
export type Density = "comfortable" | "compact";

const SCALE_KEY = "assistant.textScale";
const DENSITY_KEY = "assistant.density";
const SOUND_KEY = "assistant.chiefSound";

function loadScale(): TextScale {
  try {
    const v = Number(localStorage.getItem(SCALE_KEY));
    if (v === 90 || v === 110 || v === 125) return v;
  } catch {
    /* localStorage недоступен — базовый масштаб */
  }
  return 100;
}

function loadDensity(): Density {
  try {
    const v = localStorage.getItem(DENSITY_KEY);
    if (v === "compact") return "compact";
  } catch {
    /* localStorage недоступен — базовая плотность */
  }
  return "comfortable";
}

function applyScale(scale: TextScale) {
  document.documentElement.style.setProperty("--app-text-scale", String(scale / 100));
}

export function useTextScale(): {
  scale: TextScale;
  setScale: (s: TextScale) => void;
} {
  const [scale, setScaleState] = useState<TextScale>(loadScale);
  useEffect(() => {
    applyScale(scale);
    try {
      localStorage.setItem(SCALE_KEY, String(scale));
    } catch {
      /* масштаб не запомнится, не мешаем работе */
    }
  }, [scale]);
  return { scale, setScale: setScaleState };
}

export function useDensity(): {
  density: Density;
  setDensity: (d: Density) => void;
} {
  const [density, setDensityState] = useState<Density>(loadDensity);
  useEffect(() => {
    const sync = (e: Event) => setDensityState((e as CustomEvent<Density>).detail);
    window.addEventListener("assistant:density", sync);
    return () => window.removeEventListener("assistant:density", sync);
  }, []);
  const setDensity = useCallback((d: Density) => {
    window.dispatchEvent(new CustomEvent("assistant:density", { detail: d }));
    try {
      localStorage.setItem(DENSITY_KEY, d);
    } catch {
      /* плотность не запомнится, не мешаем работе */
    }
  }, []);
  return { density, setDensity };
}

// Звуковое оповещение о делах «⏳ готово к вашему решению» (редизайн
// реестра, апрув владельца 20.11): по умолчанию выключен — звук всегда
// опционален, включается переключателем в «Подключениях».
export function chiefSoundEnabled(): boolean {
  try {
    return localStorage.getItem(SOUND_KEY) === "1";
  } catch {
    return false;
  }
}

export function useChiefSound(): { enabled: boolean; setEnabled: (v: boolean) => void } {
  const [enabled, setState] = useState(() => chiefSoundEnabled());
  const setEnabled = useCallback((v: boolean) => {
    setState(v);
    try {
      localStorage.setItem(SOUND_KEY, v ? "1" : "0");
    } catch {
      /* настройка не запомнится, не мешаем работе */
    }
  }, []);
  return { enabled, setEnabled };
}
