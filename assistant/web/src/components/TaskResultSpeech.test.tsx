import { describe, expect, it, vi, beforeEach, afterEach } from "vitest";
import { act, fireEvent, render, screen, waitFor } from "@testing-library/react";
import TaskResultSpeech, { plainSpeechText, speechChunks } from "./TaskResultSpeech";
import { synthesizeSpeech } from "../api";
import * as speechRu from "../speechRu";
import * as api from "../api";

it("словарь не грузится при открытии; закрытие карточки отменяет ожидающую озвучку", async () => {
  window.localStorage.clear();
  let finish!: () => void;
  const dictionary = vi.spyOn(speechRu, "loadStressDictionary").mockReturnValue(new Promise<void>((resolve) => { finish = resolve; }));
  const synthesize = vi.spyOn(api, "synthesizeSpeech").mockResolvedValue(new Blob(["unused"]));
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
  it("берёт короткую первую фразу и сохраняет всё продолжение", () => {
    const sentence = "В каталоге есть результаты проверки. ";
    const content = sentence.repeat(20).trim();
    const chunks = speechChunks(content, 290, 120);
    expect(chunks[0].length).toBeLessThanOrEqual(120);
    expect(chunks[1].length).toBeGreaterThan(120);
    expect(chunks.every(chunk => chunk.length <= 290)).toBe(true);
    expect(chunks.join(" ")).toBe(content);
  });
  it("режет по предложениям", () => {
    const chunks = speechChunks("Первое предложение. Второе предложение. Третье!", 30);
    expect(chunks.length).toBeGreaterThan(1);
    expect(chunks.join(" ")).toContain("Третье");
    expect(chunks.every((c) => c.length <= 40)).toBe(true);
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

describe("Синтез и воспроизведение результата", () => {
  const long = "Первое длинное предложение потока. ".repeat(38);
  const blob = () => new Blob(["voice"], { type: "audio/wav" });
  const click = (name: string) => fireEvent.click(screen.getByRole("button", { name }));
  class Player {
    static all: Player[] = [];
    onended: (() => void) | null = null;
    onerror: (() => void) | null = null;
    onplaying: (() => void) | null = null;
    pause = vi.fn();
    removeAttribute = vi.fn();
    playbackRate = 1;
    constructor(public src: string) { Player.all.push(this); }
    play = async () => { this.onplaying?.(); };
  }
  beforeEach(() => {
    window.localStorage.clear();
    Player.all = [];
    vi.stubGlobal("Audio", Player);
    vi.stubGlobal("URL", class extends URL {
      static createObjectURL = vi.fn(() => "blob:utterance");
      static revokeObjectURL = vi.fn();
    });
    vi.spyOn(speechRu, "loadStressDictionary").mockResolvedValue();
  });
  afterEach(() => {
    vi.useRealTimers();
    vi.restoreAllMocks();
    vi.unstubAllGlobals();
  });
  it("передаёт только голос и текст, получает аудио без shell и временных вложений", async () => {
    const fetch = vi.fn(async (_path: string, _init: RequestInit) =>
      new Response(new Uint8Array([1, 2]), { headers: { "X-Speech-Voice": "piper-dmitri", "Content-Type": "audio/wav" } }));
    vi.stubGlobal("fetch", fetch);
    expect((await synthesizeSpeech("Привет", "piper-dmitri")).size).toBe(2);
    expect(fetch.mock.calls[0][0]).toBe("/api/voice/speech");
    expect(JSON.parse(fetch.mock.calls[0][1].body as string)).toEqual({ text: "Привет", voice: "piper-dmitri" });
    await expect(synthesizeSpeech("Фраза", "ru-RU-SvetlanaNeural")).rejects.toThrow("другой голос");
    expect(fetch).toHaveBeenCalledTimes(2);
  });
  it("не принимает пустые записи и не делает запросы с подменой голоса", async () => {
    const fetch = vi.fn(async () => new Response(null, { headers: {
      "X-Speech-Voice": "ru-RU-DmitryNeural", "Content-Type": "audio/mpeg",
    } }));
    vi.stubGlobal("fetch", fetch);
    await expect(synthesizeSpeech("Привет", "ru-RU-DmitryNeural")).rejects.toThrow("Пустая");
    expect(fetch).toHaveBeenCalledTimes(1);
  });
  it("следующая фраза готовится заранее и воспроизводится без повторного запроса", async () => {
    const synth = vi.spyOn(api, "synthesizeSpeech").mockResolvedValue(blob());
    render(<TaskResultSpeech text={long} />);
    click("Прослушать");
    await waitFor(() => expect(Player.all).toHaveLength(1));
    expect(synth).toHaveBeenCalledTimes(2);
    await act(async () => Player.all[0].onended?.());
    expect(Player.all).toHaveLength(2);
    expect(synth).toHaveBeenCalledTimes(3);
    await act(async () => { click("Остановить озвучивание"); });
    expect(URL.revokeObjectURL).toHaveBeenCalledTimes(2);
    expect(Player.all[1].pause).toHaveBeenCalled();
  });
  it("сбой второго фрагмента сохраняет голос и точку повтора", async () => {
    const synth = vi.spyOn(api, "synthesizeSpeech").mockResolvedValueOnce(blob())
      .mockRejectedValueOnce(new Error("Сеть недоступна")).mockResolvedValue(blob());
    const speak = vi.fn();
    vi.stubGlobal("speechSynthesis", { speak });
    render(<TaskResultSpeech text={"Начало. ".repeat(38) + "Продолжение текста. ".repeat(18)} />);
    click("Прослушать");
    await waitFor(() => expect(Player.all).toHaveLength(1));
    await act(async () => Player.all[0].onended?.());
    expect(screen.getByText("Сеть недоступна")).toBeTruthy();
    click("Повторить фрагмент");
    await waitFor(() => expect(Player.all).toHaveLength(2));
    expect(synth.mock.calls[2].slice(0, 2)).toEqual(synth.mock.calls[1].slice(0, 2));
    expect(synth.mock.calls[2][0]).not.toBe(synth.mock.calls[0][0]);
    expect(speak).not.toHaveBeenCalled();
  });
  it("закрытие ошибки возвращает кнопку чтения и сохраняет выбранный голос", async () => {
    const key = "assistant.taskSpeech.neuralVoice";
    localStorage.setItem(key, "ru-RU-DmitryNeural");
    const failure = "Сервис Microsoft не ответил за две попытки";
    const synth = vi.spyOn(api, "synthesizeSpeech").mockRejectedValueOnce(new Error(failure));
    render(<TaskResultSpeech text={long} label="Прослушать блок" compact />);
    await act(async () => { click("Прослушать блок"); });
    expect(screen.getByRole("status").textContent).toBe("Microsoft не ответил");
    expect(screen.getByRole("status").title).toBe(failure);
    expect(screen.getByRole("button", { name: "Повторить фрагмент" })).toBeTruthy();
    click("Закрыть сообщение об озвучивании");
    expect(screen.queryByRole("status")).toBeNull();
    expect(screen.queryByRole("button", { name: "Повторить фрагмент" })).toBeNull();
    expect(screen.getByRole("button", { name: "Прослушать блок" })).toBeTruthy();
    expect(localStorage.getItem(key)).toBe("ru-RU-DmitryNeural");
    expect(synth).toHaveBeenCalledTimes(1);
  });
  it("пауза не заканчивается сама и зависший звук не пропускает текст", async () => {
    vi.useFakeTimers();
    vi.spyOn(api, "synthesizeSpeech").mockResolvedValue(blob());
    render(<TaskResultSpeech text={long} />);
    await act(async () => { click("Прослушать"); });
    click("Поставить озвучивание на паузу");
    await act(async () => vi.advanceTimersByTimeAsync(95000));
    expect(Player.all).toHaveLength(1);
    click("Продолжить озвучивание");
    await act(async () => vi.advanceTimersByTimeAsync(16000));
    expect(screen.getByRole("button", { name: "Повторить фрагмент" })).toBeTruthy();
    expect(Player.all).toHaveLength(1);
  });
  it("новый блок отменяет подготовку старого и не допускает обратного захвата плеера", async () => {
    let finish!: (value: Blob) => void;
    const synth = vi.spyOn(api, "synthesizeSpeech")
      .mockReturnValueOnce(new Promise(resolve => { finish = resolve; })).mockResolvedValue(blob());
    render(<><TaskResultSpeech text="Первый" label="Один" /><TaskResultSpeech text="Второй" label="Два" /></>);
    await act(async () => { click("Один"); });
    await act(async () => { click("Два"); });
    await act(async () => finish(blob()));
    expect(synth.mock.calls[0][2]?.aborted).toBe(true);
    expect(Player.all).toHaveLength(1);
    expect(screen.getByRole("button", { name: "Один" })).toBeTruthy();
  });
  it("браузер читает весь ответ одним и тем же голосом", async () => {
    localStorage.setItem("assistant.taskSpeech.neuralVoice", "browser");
    const voice = { name: "Первый", lang: "ru-RU" };
    const speak = vi.fn();
    const getVoices = vi.fn().mockReturnValueOnce([voice]).mockReturnValue([{ name: "Второй", lang: "ru" }]);
    vi.stubGlobal("speechSynthesis", { speak, cancel: vi.fn(), getVoices });
    vi.stubGlobal("SpeechSynthesisUtterance", class { constructor(public text: string) {} });
    render(<TaskResultSpeech text={long} />);
    await act(async () => { click("Прослушать"); });
    await act(async () => speak.mock.calls[0][0].onend());
    expect(speak.mock.calls.map(([u]) => u.voice)).toEqual([voice, voice]);
    expect(getVoices).toHaveBeenCalledTimes(1);
  });
  it("при зависании Microsoft можно включить локальную озвучку, поздний ответ не запустится", async () => {
    vi.useFakeTimers();
    const key = "assistant.taskSpeech.neuralVoice";
    localStorage.setItem(key, "ru-RU-DmitryNeural");
    let finish!: (value: Blob) => void;
    const synth = vi.spyOn(api, "synthesizeSpeech")
      .mockReturnValueOnce(new Promise(resolve => { finish = resolve; })).mockResolvedValue(blob());
    render(<TaskResultSpeech text="Договор готов." />);
    await act(async () => { click("Прослушать"); });
    await act(async () => vi.advanceTimersByTimeAsync(3100));
    await act(async () => { click("Слушать локально · Денис"); });
    expect(synth.mock.calls[0][2]?.aborted).toBe(true);
    expect(synth.mock.calls[1].slice(0, 2)).toEqual([synth.mock.calls[0][0], "piper-denis"]);
    await act(async () => finish(blob()));
    expect(Player.all).toHaveLength(1);
    await act(async () => Player.all[0].onended?.());
    expect(localStorage.getItem(key)).toBe("ru-RU-DmitryNeural");
    expect((screen.getByLabelText("Выбрать голос для озвучивания") as HTMLSelectElement).value)
      .toBe("ru-RU-DmitryNeural");
  });
  it("ожидание словаря не даёт подменить пример проверки текстом результата", async () => {
    vi.useFakeTimers();
    localStorage.setItem("assistant.taskSpeech.neuralVoice", "ru-RU-DmitryNeural");
    let ready!: () => void;
    vi.mocked(speechRu.loadStressDictionary).mockReturnValue(new Promise(resolve => { ready = resolve; }));
    const synth = vi.spyOn(api, "synthesizeSpeech").mockReturnValueOnce(new Promise(() => {})).mockResolvedValue(blob());
    render(<TaskResultSpeech text="Текст результата не отправлять." />);
    click("Произношение");
    fireEvent.change(screen.getByLabelText("Пример для проверки"), { target: { value: "Два слова" } });
    await act(async () => { click("Проверить голос"); });
    await act(async () => vi.advanceTimersByTimeAsync(4000));
    expect(screen.queryByText(/Слушать локально/)).toBeNull();
    await act(async () => ready());
    await act(async () => vi.advanceTimersByTimeAsync(3100));
    await act(async () => { click("Слушать локально · Денис"); });
    expect(synth.mock.calls.map(args => args[0])).toEqual(["Два слова", "Два слова"]);
  });
  it("после ошибки читает локально с места обрыва, без повтора начала и подмены настроек", async () => {
    const key = "assistant.taskSpeech.neuralVoice";
    localStorage.setItem(key, "ru-RU-DmitryNeural");
    const save = vi.spyOn(api, "setVoice");
    const synth = vi.spyOn(api, "synthesizeSpeech").mockResolvedValueOnce(blob())
      .mockRejectedValueOnce(new Error("Microsoft не ответил")).mockResolvedValue(blob());
    render(<TaskResultSpeech text={"Начало. ".repeat(14) + "Середина. ".repeat(32)} />);
    await act(async () => { click("Прослушать"); });
    await act(async () => Player.all[0].onended?.());
    expect(Player.all).toHaveLength(1);
    await act(async () => { click("Продолжить локально · Денис"); });
    expect(synth.mock.calls[2].slice(0, 2)).toEqual([synth.mock.calls[1][0], "piper-denis"]);
    expect(synth.mock.calls[3][1]).toBe("piper-denis");
    expect(synth.mock.calls[2][0]).not.toBe(synth.mock.calls[0][0]);
    expect(localStorage.getItem(key)).toBe("ru-RU-DmitryNeural");
    expect(save).not.toHaveBeenCalled();
  });
  it("проверяет голос и словарь на примере без отправки текста результата", async () => {
    const synth = vi.spyOn(api, "synthesizeSpeech").mockResolvedValue(blob());
    render(<TaskResultSpeech text="Это личный результат." />);
    click("Произношение");
    fireEvent.change(screen.getByLabelText("Словарь произношения"), { target: { value: "замок = зАмок" } });
    fireEvent.change(screen.getByLabelText("Пример для проверки"), { target: { value: "Замок, 2 задачи." } });
    await act(async () => { click("Проверить голос"); });
    expect(synth.mock.calls[0].slice(0, 2)).toEqual(["за́мок, две задачи.", "piper-denis"]);
    await act(async () => Player.all[0].onended?.());
    expect(screen.getByLabelText("Словарь произношения")).toBeTruthy();
    await act(async () => { click("Прослушать"); });
    expect(synth.mock.calls[1][0]).toBe("Это личный результат.");
  });
  it("озвучивает единицы, личные замены и скорость из настроек", async () => {
    const synth = vi.spyOn(api, "synthesizeSpeech").mockResolvedValue(blob());
    render(<TaskResultSpeech text="Звук через ~1-2 с. OMS." />);
    click("Произношение");
    fireEvent.change(screen.getByLabelText("Словарь произношения"), { target: { value: "OMS = омс" } });
    fireEvent.change(screen.getByLabelText("Скорость чтения"), { target: { value: "1.25" } });
    await act(async () => { click("Прослушать"); });
    expect(synth.mock.calls[0][0]).toContain("примерно одну-две секунды. омс.");
    expect(Player.all[0].playbackRate).toBe(1.25);
  });
});
