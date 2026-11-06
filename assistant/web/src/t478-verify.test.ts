
import { beforeAll, describe, expect, it, vi } from "vitest";
import { readFileSync } from "node:fs";
import { plainSpeechText, speechChunks } from "./components/TaskResultSpeech";
import { loadStressDictionary, normalizeRussianSpeech } from "./speechRu";

describe("T478 verify v4", () => {
  beforeAll(async () => {
    const dict = readFileSync("public/stress-ru.txt", "utf-8");
    vi.stubGlobal("fetch", vi.fn(async () => new Response(dict)));
    await loadStressDictionary();
  });

  it("owner chunks after fix", () => {
    const raw = readFileSync("../state/tasks/2026/11/06/2026-11-06-T478.md", "utf-8");
    const variants: string[] = [];
    for (const nm of raw.matchAll(/- 2026-11-06T\d\d:\d\d:\d\d: \[агент\] ([\s\S]*?)(\n- 2026-11-06T|\n\n## |$)/g)) {
      variants.push("[агент] " + nm[1]);
    }
    for (const v of variants) {
      const sp = normalizeRussianSpeech(plainSpeechText(v), { stress: true });
      for (const c of speechChunks(sp, 400)) {
        if (c.includes("обновлена") || c.includes("загружена")) {
          const i = c.search(/обновлена|загружена/);
          console.log("AFTER:", JSON.stringify(c.slice(Math.max(0, i - 60), i + 80)));
        }
      }
    }
    expect(true).toBe(true);
  });
});
