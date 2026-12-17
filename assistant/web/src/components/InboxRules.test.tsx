import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";
import { RulePreview } from "./InboxRules";
import { applyRule, previewRule, inboxAction } from "../api";
import type { InboxTarget } from "../api";

vi.mock("../api", () => ({applyRule:vi.fn(), previewRule:vi.fn(), inboxAction:vi.fn()}));

const rule = {id:"rule-s2s", source:"email", enabled:true, field:"subject", op:"contains", value:"s2s", action:"seen_archive"};

describe("Проверка правила на истории", () => {
  it("ждёт подтверждение, делит 104 письма на 100 и 4, отменяет только доступные версии", async () => {
    const targets = Array.from({length:104}, (_,i)=>({id:"id-" + i, version:1}));
    const reload = vi.fn();
    vi.mocked(previewRule).mockResolvedValue({matches:112, targets, examples:[]});
    vi.mocked(applyRule).mockImplementation(async (_rule, _scope, part:InboxTarget[]) => ({
      applied:part.length, skipped:0, read_failed:0,
      reversible:part.map(t => ({...t, version:3}))
    }));
    vi.mocked(inboxAction).mockResolvedValue({repeated:false} as Awaited<ReturnType<typeof inboxAction>>);
    render(<RulePreview rule={rule} scope="work" readOnly={false} reload={reload} />);
    fireEvent.click(screen.getByText("Проверить на истории"));
    expect(await screen.findByText(/Совпало 112/)).toBeTruthy();
    expect(previewRule).toHaveBeenCalledWith(rule, "work");
    fireEvent.click(screen.getByText("Применить к истории…"));
    expect(applyRule).not.toHaveBeenCalled();
    fireEvent.click(screen.getByText(/Подтверждаю обработку/));
    fireEvent.click(await screen.findByText("Отменить архивацию · 104"));
    expect(applyRule).toHaveBeenCalledTimes(2);
    expect(applyRule).toHaveBeenNthCalledWith(1, rule, "work", targets.slice(0,100));
    expect(applyRule).toHaveBeenNthCalledWith(2, rule, "work", targets.slice(100));
    await waitFor(() => expect(reload).toHaveBeenCalledTimes(2));
    expect(inboxAction).toHaveBeenCalledTimes(104);
    expect(inboxAction).toHaveBeenLastCalledWith("id-103","undo",{expected_version:3});
    expect(screen.queryByText(/Отменить архивацию/)).toBeNull();
  });
});
