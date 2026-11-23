import { useCallback, useEffect, useState, type Dispatch, type SetStateAction } from "react";

function readDraft(key: string): string {
  try { return localStorage.getItem(key) ?? ""; } catch { return ""; }
}

export function useDraft(key: string): [string, Dispatch<SetStateAction<string>>] {
  const [draft, setDraft] = useState(() => ({ key, text: readDraft(key) }));
  const text = draft.key === key ? draft.text : readDraft(key);

  useEffect(() => {
    setDraft((prev) => prev.key === key ? prev : { key, text: readDraft(key) });
  }, [key]);
  useEffect(() => {
    if (draft.key !== key) return;
    try {
      if (draft.text) localStorage.setItem(key, draft.text);
      else localStorage.removeItem(key);
    } catch { /* Хранилище может быть недоступно в приватном режиме. */ }
  }, [draft, key]);

  const setText = useCallback<Dispatch<SetStateAction<string>>>((value) => {
    setDraft((prev) => ({
      key,
      text: typeof value === "function"
        ? value(prev.key === key ? prev.text : readDraft(key)) : value,
    }));
  }, [key]);

  return [text, setText];
}
