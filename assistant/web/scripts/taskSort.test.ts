// Честный тест сортировки задач (без тест-раннера: node --experimental-strip-types).
// Запуск: node --experimental-strip-types src/taskSort.test.ts
// Падает, если byNewest не ставит сверху задачи с самым ПОСЛЕДНИМ изменением.
import assert from "node:assert/strict";
import { byNewest } from "../src/taskSort.ts";

function mk(id: string, created: string, priority = 0, updated?: string) {
  return { id, created, priority, updated } as unknown as import("./types.ts").Task;
}

// 1. Сверху — с самым свежим `updated`, даже если создавались давно.
assert.deepEqual(
  [
    mk("touched", "2026-10-01", 1, "2026-10-17T12:00:00"),
    mk("fresh", "2026-10-16", 9, "2026-10-17T09:00:00"),
    mk("untouched", "2026-10-15", 5),
  ]
    .sort(byNewest)
    .map((t) => t.id),
  ["touched", "fresh", "untouched"],
  "порядок определяет последнее изменение, а не created/приоритет",
);

// 2. Новые созданные — сверху, когда изменений не было (обратная хронология created).
assert.deepEqual(
  [mk("old", "2026-10-01", 10), mk("mid", "2026-10-09", 5), mk("new", "2026-10-16", 1)]
    .sort(byNewest)
    .map((t) => t.id),
  ["new", "mid", "old"],
  "без updated — новейшие созданные первыми, несмотря на приоритеты",
);

// 3. При равном ключе — приоритет вторичен (стабильность прежней группировки).
assert.deepEqual(
  [mk("lo", "2026-10-16", 1), mk("hi", "2026-10-16", 99)].sort(byNewest).map((t) => t.id),
  ["hi", "lo"],
  "при равном времени выше задача с бо́льшим приоритетом",
);

// 4. Задачи без дат не выпадают и не ломают порядок.
assert.deepEqual(
  [mk("noid", undefined), mk("a", "2026-10-16", 5), mk("b", "2026-10-10", 5)]
    .sort(byNewest)
    .map((t) => t.id),
  ["a", "b", "noid"],
  "задача без даты опускается в самый низ",
);

// 5. Более поздний `updated` важнее более позднего `created`.
assert.deepEqual(
  [
    mk("edited", "2026-10-01", 1, "2026-10-17T18:00:00"),
    mk("newborn", "2026-10-17", 1, "2026-10-17T10:00:00"),
  ]
    .sort(byNewest)
    .map((t) => t.id),
  ["edited", "newborn"],
  "правка старой задачи выводит её выше свежесозданной",
);

console.log("taskSort.test: OK (5/5)");
