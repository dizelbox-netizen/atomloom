import { afterAll, beforeAll, describe, expect, it, vi } from "vitest";
import { readFileSync } from "node:fs";
import { plainSpeechText, speechChunks } from "./components/TaskResultSpeech";
import { loadStressDictionary, normalizeRussianSpeech } from "./speechRu";

describe("Озвучивание с полным словарём ударений", () => {
  beforeAll(async () => {
    const dict = readFileSync("public/stress-ru.txt", "utf-8");
    vi.stubGlobal("fetch", vi.fn(async () => new Response(dict)));
    await loadStressDictionary();
  });

  afterAll(() => vi.unstubAllGlobals());

  it("учитывает правки поверх частотного словаря и не удваивает метки", () => {
    const raw = "**Готов** договор. Через 2 часа будет создана́ задача. Данные обновлены.";
    const prepared = normalizeRussianSpeech(plainSpeechText(raw), { stress: true });
    expect(speechChunks(prepared, 40).join(" ")).toBe(
      "Гото́в догово́р. Че́рез два часа́ бу́дет создана́ зада́ча. Да́нные обновлены́.");
    expect(normalizeRussianSpeech("загру́жена, о́бновлена́, со́здана", { stress: true }))
      .toBe("загружена́, обновлена́, создана́");
  });

  it("оставляет владельцу выбор значения омографа", () => {
    for (const [replacement, expected] of [["зАмок", "за́мок"], ["замОк", "замо́к"]]) {
      expect(normalizeRussianSpeech("Замок", { stress: true, dictionary: "замок = " + replacement })).toBe(expected);
    }
  });
});
