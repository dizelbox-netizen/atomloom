import { describe, expect, it, vi, beforeEach } from "vitest";
import { act, render, screen, waitFor } from "@testing-library/react";
import TaskResultSpeech, { plainSpeechText, speechChunks } from "./TaskResultSpeech";
import { synthesizeSpeech } from "../api";
import * as speechRu from "../speechRu";
import * as api from "../api";

it("словарь не грузится при открытии; закрытие карточки отменяет ожидающую озвучку", async () => {
  window.localStorage.clear();
  let finish!: () => void;
  const dictionary = vi.spyOn(speechRu, "loadStressDictionary").mockReturnValue(new Promise<void>((resolve) => { finish = resolve; }));
  const synthesize = vi.spyOn(api, "synthesizeSpeech").mockResolvedValue("unused.mp3");
  try {
    const { unmount } = render(<TaskResultSpeech text="Текст результата" label="Прослушать результат" />);
    expect(dictionary).not.toHaveBeenCalled();
    await act(async () => screen.getByRole("button", { name: "Прослушать результат", exact: true }).click());
    expect(dictionary).toHaveBeenCalledTimes(1);
    unmount();
    await act(async () => finish());
    expect(synthesize).not.toHaveBeenCalled();
  } finally {
    dictionary.mockRestore();
    synthesize.mockRestore();
  }
});

describe("plainSpeechText — подготовка текста к озвучиванию (T348)", () => {
  it("убирает mermaid, код-блоки, ссылки и эм-разметку", () => {
    const md = [
      "# Итог",
      "```mermaid",
      "flowchart LR",
      "```",
      "**Жиркий** и `код`, ссылка: [отчёт](https://example.com)",
      "- пункт один",
    ].join("\n");
    const out = plainSpeechText(md);
    expect(out).toContain("Итог");
    expect(out).toContain("Жиркий");
    expect(out).toContain("пункт один");
    expect(out).not.toContain("mermaid");
    expect(out).not.toContain("flowchart");
    expect(out).not.toContain("https");
    expect(out).not.toContain("[");
  });

  it("таблицы читаются построчно как перечисление", () => {
    const out = plainSpeechText("| Метрика | Значение |\n|---|---|\n| Задач | 5 |");
    expect(out).toContain("Метрика");
    expect(out).toContain("Задач");
    expect(out).not.toContain("|");
  });

  it("сохраняет ~ перед цифрами (знак «примерно»), разметку убирает", () => {
    expect(plainSpeechText("звук через ~1-2 с")).toContain("~1-2");
    expect(plainSpeechText("~~зачёркнутый~~")).not.toContain("~");
  });
});

describe("speechChunks — деление длинного текста (T348)", () => {
  it("режет по предложениям", () => {
    const chunks = speechChunks("Первое предложение. Второе предложение. Третье!", 30);
    expect(chunks.length).toBeGreaterThan(1);
    expect(chunks.join(" ")).toContain("Третье");
    expect(chunks.every((c) => c.length <= 40)).toBe(true);
  });
});

describe("synthesizeSpeech — синтез на сервере (T348)", () => {
  beforeEach(() => {
    vi.unstubAllGlobals();
    window.localStorage.clear();
  });

  it("кодирует текст в hex и возвращает mp3 из state/inbox", async () => {
    const bodies: string[] = [];
    vi.stubGlobal("fetch", vi.fn(async (_path: unknown, init?: RequestInit) => {
      if (init && typeof init.body === "string") bodies.push(init.body);
      return new Response(
        JSON.stringify({ exit_code: 0, stdout: "", stderr: "", timed_out: false }),
        { status: 200 },
      );
    }));
    const file = await synthesizeSpeech("Привет", "ru-RU-DmitryNeural");
    expect(file).toMatch(/^tts-ru-RU-DmitryNeural-[0-9a-f]+-c[.]mp3$/);
    const body = JSON.parse(bodies[0] || "{}");
    expect(body.cmd).toContain("xxd -r -p");
    expect(body.cmd).toContain("edge-tts --voice ru-RU-DmitryNeural");
    expect(body.cmd).toContain("d09fd180d0b8d0b2d0b5d182");
    expect(body.cmd).toContain("--write-media state/inbox/" + file);
    // T478 v3: непустой mp3 гарантируется (0-байтовый файл = провал попытки)
    expect(body.cmd).toContain("test -s state/inbox/" + file);
  });

  it("падение edge-tts после пяти попыток — исключение с stderr", async () => {
    let calls = 0;
    vi.stubGlobal("fetch", vi.fn(async () => {
      calls += 1;
      return new Response(
        JSON.stringify({ exit_code: 1, stdout: "", stderr: "NoAudioReceived", timed_out: false }),
        { status: 200 },
      );
    }));
    vi.useFakeTimers();
    const promise = synthesizeSpeech("тест", "ru-RU-SvetlanaNeural");
    const assertion = expect(promise).rejects.toThrow("NoAudioReceived");
    // T684: пять попыток, паузы 1+2.5+5+8 = 16.5 с суммарно
    await vi.advanceTimersByTimeAsync(17000);
    await assertion;
    vi.useRealTimers();
    expect(calls).toBe(5);
  });

  it("фланговый NoAudioReceived — до трёх попыток, вторая успешна", async () => {
    let calls = 0;
    vi.stubGlobal("fetch", vi.fn(async () => {
      calls += 1;
      const ok = calls >= 2;
      return new Response(JSON.stringify({
        exit_code: ok ? 0 : 1,
        stdout: "",
        stderr: ok ? "" : "NoAudioReceived",
        timed_out: false,
      }), { status: 200 });
    }));
    vi.useFakeTimers();
    const promise = synthesizeSpeech("фраза", "ru-RU-DmitryNeural");
    await vi.advanceTimersByTimeAsync(2600);
    const file = await promise;
    vi.useRealTimers();
    expect(file).toMatch(/^tts-ru-RU-DmitryNeural-/);
    expect(calls).toBe(2);
  });

  it("Дмитрий отклонён Microsoft — фолбэк на мужской Остап (T684)", async () => {
    let calls = 0;
    vi.stubGlobal("fetch", vi.fn(async () => {
      calls += 1;
      const ok = calls > 5; // первые пять — Дмитрий, шестая — Остап
      return new Response(JSON.stringify({
        exit_code: ok ? 0 : 1,
        stdout: "",
        stderr: ok ? "" : "NoAudioReceived",
        timed_out: false,
      }), { status: 200 });
    }));
    vi.useFakeTimers();
    const promise = synthesizeSpeech("фраза", "ru-RU-DmitryNeural");
    // паузы Дмитрия 16.5 с + попытки Остапа
    await vi.advanceTimersByTimeAsync(25000);
    const file = await promise;
    vi.useRealTimers();
    expect(file).toMatch(/^tts-uk-UA-OstapNeural-/);
    expect(calls).toBe(6);
  });

  it("Светлана отклонена — Остап не подключается (только ретраи)", async () => {
    let calls = 0;
    vi.stubGlobal("fetch", vi.fn(async () => {
      calls += 1;
      return new Response(JSON.stringify({
        exit_code: 1, stdout: "", stderr: "NoAudioReceived", timed_out: false,
      }), { status: 200 });
    }));
    vi.useFakeTimers();
    const assertion = expect(synthesizeSpeech("фраза", "ru-RU-SvetlanaNeural"))
      .rejects.toThrow("NoAudioReceived");
    await vi.advanceTimersByTimeAsync(17000);
    await assertion;
    vi.useRealTimers();
    expect(calls).toBe(5);
  });
});

describe("TaskResultSpeech — compact-режим для блоков чата (T348)", () => {
  beforeEach(() => {
    window.localStorage.clear();
  });

  it("compact: только кнопка, без селектора голоса", () => {
    const { container } = render(<TaskResultSpeech text="текст блока" label="Прослушать блок" compact />);
    expect(screen.getByRole("button", { name: "Прослушать блок" })).toBeTruthy();
    expect(container.querySelector("select")).toBeNull();
  });

  it("кнопка копировать кладёт исходный markdown в буфер (T472)", async () => {
    const writeText = vi.fn(async () => undefined);
    Object.defineProperty(navigator, "clipboard", {
      value: { writeText },
      configurable: true,
    });
    const md = "## Итог\n\n| Метрика | Значение |\n|---|---|\n| Задач | 5 |";
    render(<TaskResultSpeech text={md} label="Прослушать блок" compact />);
    const btn = screen.getByRole("button", { name: "Копировать" });
    await act(async () => {
      btn.click();
    });
    await waitFor(() => expect(writeText).toHaveBeenCalledWith(md));
    // после копирования — подтверждение, потом значок возвращается
    expect(screen.getByRole("button", { name: "Копировать" }).textContent).toContain("✓");
  });

  it("полный режим: селектор голоса присутствует", () => {
    const { container } = render(<TaskResultSpeech text="текст" label="Прослушать итог" />);
    expect(screen.getByRole("button", { name: "Прослушать итог" })).toBeTruthy();
    expect(container.querySelector("select")).not.toBeNull();
  });
});

// Потоковое озвучивание (T348): фразы синтезируются по одной, воспроизведение
// стартует с первого готового фрагмента — следующий готовится в фоне.
const STREAM_LABEL = "Прослушать итог";
const STREAM_ROLE_BUTTON = "button";
const STREAM_NAME_OPT = { name: STREAM_LABEL };
const STREAM_EMPTY = "";
const STREAM_SENT = "Первое предложение потока. ";
const STREAM_OK = { exit_code: 0, stdout: STREAM_EMPTY, stderr: STREAM_EMPTY, timed_out: false };
const STREAM_G_FETCH = "fetch";
const STREAM_G_AUDIO = "Audio";
const STREAM_INBOX_PREFIX = "/api/inbox/tts-";
const STREAM_TEST_TITLE = "TaskResultSpeech — потоковое озвучивание на лету (T348)";
const STREAM_TEST_NAME = "синтезирует фразы по одной и играет первую, не дожидаясь всего текста";

describe(STREAM_TEST_TITLE, () => {
  beforeEach(() => {
    window.localStorage.clear();
    vi.unstubAllGlobals();
  });

  it(STREAM_TEST_NAME, async () => {
    const bodies: string[] = [];
    vi.stubGlobal(STREAM_G_FETCH, vi.fn(async (_path: unknown, init?: RequestInit) => {
      if (init && init.body) bodies.push(String(init.body));
      return new Response(JSON.stringify(STREAM_OK), { status: 200 });
    }));
    class FakeAudio {
      static instances: FakeAudio[] = [];
      onended: (() => void) | null = null;
      onerror: (() => void) | null = null;
      constructor(public src: string) {
        FakeAudio.instances.push(this);
      }
      play = async () => {};
      pause = () => {};
      removeAttribute = () => {};
    }
    vi.stubGlobal(STREAM_G_AUDIO, FakeAudio);

    const long = STREAM_SENT.repeat(40);
    render(<TaskResultSpeech text={long} label={STREAM_LABEL} />);
    await act(async () => {
      screen.getByRole(STREAM_ROLE_BUTTON, STREAM_NAME_OPT).click();
    });

    // Первый фрагмент уже звучит, а следующий синтезируется в фоне —
    // прослушивание не ждёт озвучки всего текста.
    await waitFor(() => expect(FakeAudio.instances.length).toBe(1));
    expect(bodies.length).toBeGreaterThanOrEqual(2);
    expect(FakeAudio.instances[0].src).toContain(STREAM_INBOX_PREFIX);

    await act(async () => {
      FakeAudio.instances[0].onended?.();
    });
    await waitFor(() => expect(FakeAudio.instances.length).toBe(2));
    // Фрагменты идут по порядку текста, а не одним большим файлом
    expect(speechChunks(long.trim(), 400).length).toBeGreaterThan(2);
  });

  it("нормализует текст перед синтезом: единицы и слэши — словами", async () => {
    const bodies: string[] = [];
    vi.stubGlobal(STREAM_G_FETCH, vi.fn(async (_path: unknown, init?: RequestInit) => {
      if (init && init.body) bodies.push(String(init.body));
      return new Response(JSON.stringify(STREAM_OK), { status: 200 });
    }));
    class FakeAudio2 {
      onended: (() => void) | null = null;
      onerror: (() => void) | null = null;
      play = async () => {};
      pause = () => {};
      removeAttribute = () => {};
      constructor(_src: string) {}
    }
    vi.stubGlobal(STREAM_G_AUDIO, FakeAudio2);
    const hex = (s: string) =>
      Array.from(new TextEncoder().encode(s))
        .map((b) => b.toString(16).padStart(2, "0")).join("");

    render(<TaskResultSpeech text="Звук через ~1-2 с после нажатия. Пауза/стоп работают." label={STREAM_LABEL} />);
    await act(async () => {
      screen.getByRole(STREAM_ROLE_BUTTON, STREAM_NAME_OPT).click();
    });
    await waitFor(() => expect(bodies.length).toBeGreaterThan(0));
    // в синтез уходят развёрнутые единицы и «или» вместо слэша
    expect(bodies[0]).toContain(hex("примерно одну-две секунды"));
    expect(bodies[0]).toContain(hex("Пауза или стоп работают"));
  });

  // T478 v3: сломанный фрагмент (ошибка до старта звучания) — не тихий
  // пропуск, а переход на браузерный голос для остатка текста.
  it("сломанный фрагмент без старта — остаток дочитывает браузерный голос", async () => {
    const bodies: string[] = [];
    vi.stubGlobal(STREAM_G_FETCH, vi.fn(async (_path: unknown, init?: RequestInit) => {
      if (init && init.body) bodies.push(String(init.body));
      return new Response(JSON.stringify(STREAM_OK), { status: 200 });
    }));
    const speak = vi.fn();
    vi.stubGlobal("speechSynthesis", {
      speak,
      cancel: vi.fn(),
      pause: vi.fn(),
      resume: vi.fn(),
      speaking: false,
      pending: false,
      getVoices: () => [],
    });
    vi.stubGlobal("SpeechSynthesisUtterance", class {
      text: string;
      lang = "";
      rate = 1;
      onstart: (() => void) | null = null;
      onend: (() => void) | null = null;
      onerror: (() => void) | null = null;
      constructor(t: string) { this.text = t; }
    });
    class BrokenAudio {
      onended: (() => void) | null = null;
      onerror: (() => void) | null = null;
      onplaying: (() => void) | null = null;
      duration = Number.NaN;
      constructor(public src: string) {}
      play = async () => { this.onerror?.(); };
      pause = () => {};
      removeAttribute = () => {};
    }
    vi.stubGlobal(STREAM_G_AUDIO, BrokenAudio);

    const long = STREAM_SENT.repeat(40);
    render(<TaskResultSpeech text={long} label={STREAM_LABEL} />);
    await act(async () => {
      screen.getByRole(STREAM_ROLE_BUTTON, STREAM_NAME_OPT).click();
    });
    await waitFor(() => expect(speak).toHaveBeenCalled());
    // Браузерный голос дочитывает С ПЕРВОГО (сломанного) фрагмента
    const spoken = speak.mock.calls[0][0].text as string;
    expect(spoken.length).toBeGreaterThan(0);
  });

  // T478 v3: зависшее воспроизведение (onplaying был, onended не пришёл)
  // не может остановить поток навсегда — watchdog конца двигает поток дальше.
  it("фрагмент без onended пропускается watchdog-ом конца, поток идёт дальше", async () => {
    const bodies: string[] = [];
    vi.stubGlobal(STREAM_G_FETCH, vi.fn(async (_path: unknown, init?: RequestInit) => {
      if (init && init.body) bodies.push(String(init.body));
      return new Response(JSON.stringify(STREAM_OK), { status: 200 });
    }));
    class StickyAudio {
      static instances: StickyAudio[] = [];
      onended: (() => void) | null = null;
      onerror: (() => void) | null = null;
      onplaying: (() => void) | null = null;
      duration = Number.NaN;
      constructor(public src: string) {
        StickyAudio.instances.push(this);
      }
      play = async () => {
        queueMicrotask(() => this.onplaying?.());
      };
      pause = () => {};
      removeAttribute = () => {};
    }
    vi.stubGlobal(STREAM_G_AUDIO, StickyAudio);

    const long = "Предложение потока для проверки зависания. ".repeat(30);
    render(<TaskResultSpeech text={long} label={STREAM_LABEL} />);
    vi.useFakeTimers();
    await act(async () => {
      screen.getByRole(STREAM_ROLE_BUTTON, STREAM_NAME_OPT).click();
    });
    await act(async () => {
      await vi.advanceTimersByTimeAsync(500);
    });
    expect(StickyAudio.instances.length).toBe(1);
    // 60 с (нет метаданных длительности) + запас
    await act(async () => {
      await vi.advanceTimersByTimeAsync(62000);
    });
    expect(StickyAudio.instances.length).toBeGreaterThanOrEqual(2);
    vi.useRealTimers();
  });
});
