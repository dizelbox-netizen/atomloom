import { describe, expect, it } from "vitest";
import cases from "../testFixtures/clarifyPending.json";
import { findPendingClarify, findPendingClarifyState } from "./ClarifyCard";

describe("общий контракт ожидания Python/UI", () => {
  it.each(cases)("$case", ({ notes, pending_title }) => {
    const raw = findPendingClarify(notes);
    expect(raw ? JSON.parse(raw).title : null).toBe(pending_title);
  });

  it("новый раунд имеет другой ключ, а финальная копия сохраняет его", () => {
    const fresh = cases.find((row) => row.case === "same_question_asked_again_is_a_new_round")!;
    const copy = cases.find((row) => row.case === "final_report_copy_belongs_to_the_latest_round")!;
    const first = findPendingClarifyState(fresh.notes.slice(0, 1))!;
    const second = findPendingClarifyState(fresh.notes)!;
    expect(second.key).not.toBe(first.key);
    expect(second.note_index).toBe(2);
    expect(findPendingClarifyState(copy.notes)?.key).toBe(second.key);
  });
});
