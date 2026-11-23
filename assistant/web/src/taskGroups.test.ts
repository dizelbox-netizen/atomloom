import { describe, expect, it } from "vitest";
import { taskGroups, byGroupOrder } from "./taskGroups";
import type { Task } from "./types";

const mk = (id: string, extra: Partial<Task> = {}) => ({ id, ...extra } as Task);

describe("Группы связанных задач", () => {
  it("объединяет исходную, подзадачу и ревью подзадачи независимо от порядка", () => {
    const { groups, byTask } = taskGroups([
      mk("review", { review_of: "child" }), mk("other"),
      mk("child", { parent: "root" }), mk("root"),
    ]);
    expect(groups).toHaveLength(2);
    expect(byTask.get("review")).toBe(byTask.get("root"));
    expect(byTask.get("root")?.tasks.map((t) => t.id)).toEqual(["root", "review", "child"]);
    expect(byTask.get("other")?.related).toBe(false);
  });

  it("сохраняет общий корень, когда исходной задачи нет в списке", () => {
    const { groups } = taskGroups([mk("a", { review_of: "missing" }), mk("b", { parent: "missing" })]);
    expect(groups).toHaveLength(1);
    expect(groups[0]).toMatchObject({ id: "missing", related: true, root: undefined });
  });

  it("использует список детей и не подменяет явного родителя", () => {
    const { byTask } = taskGroups([
      mk("a", { children: ["child", "explicit"] }), mk("child"),
      mk("explicit", { parent: "b" }), mk("b"),
    ]);
    expect(byTask.get("child")?.id).toBe("a");
    expect(byTask.get("explicit")?.id).toBe("b");
  });

  it("не зацикливается и выбирает один корень для цикла и входящей ветви", () => {
    const data = [mk("branch", { review_of: "b" }), mk("b", { parent: "a" }), mk("a", { parent: "b" })];
    for (const input of [data, [...data].reverse()]) {
      const { groups } = taskGroups(input);
      expect(groups).toHaveLength(1);
      expect(groups[0].id).toBe("a");
      expect(groups[0].tasks).toHaveLength(3);
    }
  });

  it("не объединяет независимые запуски одного навыка и игнорирует ссылку на себя", () => {
    const { groups } = taskGroups([mk("a", { skill: "daily", parent: "a" }), mk("b", { skill: "daily" })]);
    expect(groups).toHaveLength(2);
    expect(groups.every((g) => !g.related)).toBe(true);
  });

  it("ставит Основную первой, остальные сортирует по приоритету", () => {
    const { groups } = taskGroups([
      mk("low", { parent: "root", importance: "low" }),
      mk("high", { parent: "root", importance: "high" }),
      mk("root", { importance: "low" }),
      mk("normal", { parent: "root" }),
    ]);
    expect(groups[0].tasks.map((t) => t.id)).toEqual(["root", "high", "normal", "low"]);
  });

  it("byGroupOrder при равном приоритете сохраняет прежний порядок", () => {
    const a = mk("a", { importance: "high" });
    const b = mk("b", { importance: "high" });
    const list = [a, b, mk("root")];
    expect([...list].sort(byGroupOrder("root"))).toEqual([list[2], a, b]);
  });
});
