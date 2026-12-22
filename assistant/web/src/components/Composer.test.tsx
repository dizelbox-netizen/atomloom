// A6 (T967, Фаза A): композер под задачей — placeholder по статусу
// и черновик уточнения, пережидающий смену задачи/перезагрузку страницы.
import { act, render, screen, fireEvent, waitFor } from "@testing-library/react";
import { describe, expect, it, vi, beforeEach } from "vitest";
import Composer from "./Composer";
import { addNote, createTask, loomApi, runTask, uploadFiles } from "../api";
import type { Task } from "../types";

vi.mock("../api", () => ({
  loomApi: vi.fn().mockResolvedValue({ state: "disabled" }),
  addNote: vi.fn().mockResolvedValue({}),
  createSkill: vi.fn(),
  createTask: vi.fn(),
  runTask: vi.fn(),
  uploadFiles: vi.fn(),
  getHealth: vi.fn().mockResolvedValue({ adviser_ready: false }),
}));

vi.mock("../hooks/useSpeech", () => ({
  browserName: vi.fn(() => "test"),
  useSpeech: vi.fn(() => ({
    listening: false, toggle: vi.fn(), stop: vi.fn(), supported: false, error: null,
  })),
}));

vi.mock("../voiceConsent", () => ({ isBareConsent: vi.fn(() => false) }));

beforeEach(() => {
  localStorage.clear();
  vi.clearAllMocks();
  vi.mocked(addNote).mockResolvedValue({ status: "in_progress" } as Task);
  vi.mocked(createTask).mockResolvedValue({ id: "created", status: "open" } as Task);
  vi.mocked(runTask).mockResolvedValue({ ok: true });
});

describe("Composer — уточнение под задачей (A6, T967)", () => {
  it("placeholder зависит от статуса задачи", () => {
    const { rerender } = render(
      <Composer taskId="2026-11-14-T1" taskStatus="in_progress" />,
    );
    expect(screen.getByPlaceholderText("Добавить уточнение…")).toBeInTheDocument();

    rerender(<Composer taskId="2026-11-14-T1" taskStatus="done" />);
    expect(screen.getByPlaceholderText("Что уточнить или изменить?")).toBeInTheDocument();

    rerender(<Composer taskId="2026-11-14-T1" taskStatus="open" />);
    expect(screen.getByPlaceholderText("Комментарий или уточнение по этой задаче…")).toBeInTheDocument();

    rerender(<Composer />);
    expect(screen.getByPlaceholderText("О чём напомнить или что решить?")).toBeInTheDocument();
  });

  it("черновик уточнения сохраняется в localStorage и восстанавливается", () => {
    const { unmount } = render(
      <Composer taskId="2026-11-14-T1" taskStatus="in_progress" />,
    );
    fireEvent.change(screen.getByRole("textbox"), {
      target: { value: "недописанное уточнение" },
    });
    expect(localStorage.getItem("assistant.draft.task.2026-11-14-T1")).toBe(
      "недописанное уточнение");
    unmount();
    // смена задачи/перезагрузка: черновик вернулся в поле
    render(<Composer taskId="2026-11-14-T1" taskStatus="in_progress" />);
    expect(screen.getByRole("textbox")).toHaveValue("недописанное уточнение");
  });

  it("черновики разных задач не смешиваются, очистка поля убирает черновик", () => {
    const first = render(<Composer taskId="2026-11-14-T1" taskStatus="in_progress" />);
    fireEvent.change(screen.getByRole("textbox"), {
      target: { value: "для первой задачи" },
    });
    first.unmount();
    // у другой задачи своего черновика нет
    render(<Composer taskId="2026-11-14-T2" taskStatus="in_progress" />);
    expect(screen.getByRole("textbox")).toHaveValue("");
    expect(localStorage.getItem("assistant.draft.task.2026-11-14-T1")).toBe(
      "для первой задачи");
  });

  it("смена задачи без unmount не оставляет чужой текст (F001)", () => {
    const { rerender } = render(
      <Composer taskId="2026-11-14-T1" taskStatus="in_progress" />,
    );
    fireEvent.change(screen.getByRole("textbox"), {
      target: { value: "черновик задачи A" },
    });
    // как в App: Composer не ремоунтится, меняются только props
    rerender(<Composer taskId="2026-11-14-T2" taskStatus="in_progress" />);
    expect(screen.getByRole("textbox")).toHaveValue("");
    // чужой текст не сохранился под ключом новой задачи
    expect(localStorage.getItem("assistant.draft.task.2026-11-14-T2")).toBe(null);
    expect(localStorage.getItem("assistant.draft.task.2026-11-14-T1")).toBe(
      "черновик задачи A");
    // и наоборот: у задачи B свой черновик подставляется при переключении
    fireEvent.change(screen.getByRole("textbox"), {
      target: { value: "черновик задачи B" },
    });
    rerender(<Composer taskId="2026-11-14-T1" taskStatus="in_progress" />);
    expect(screen.getByRole("textbox")).toHaveValue("черновик задачи A");
  });
});

function deferred<T>() {
  let resolve!: (value: T) => void;
  const promise = new Promise<T>((done) => { resolve = done; });
  return { promise, resolve };
}

describe("Composer — сохранность поручений при отправке", () => {
  it("отклоняет вложение до загрузки при выборе текстовой формулы", async () => {
    vi.mocked(loomApi).mockResolvedValueOnce({
      state: "ready", definitions: [{id: "review", active: 1,
        versions: [{version: 1, inputs: {text: "string"}}]}],
    });
    const {container} = render(<Composer />);
    fireEvent.change(await screen.findByLabelText("Формула для задачи"), {target:{value:"review@1"}});
    fireEvent.change(screen.getByRole("textbox"), {target: {value: "Проверить"}});
    fireEvent.change(container.querySelector('input[type="file"]')!, {
      target: {files: [new File(["sample"], "sample.txt")]},
    });
    fireEvent.click(screen.getByRole("button", {name: "Отправить"}));
    expect(await screen.findByText(/Для запуска формулы уберите вложения/)).toBeInTheDocument();
    expect(uploadFiles).not.toHaveBeenCalled();
    expect(createTask).not.toHaveBeenCalled();
    expect(loomApi).toHaveBeenCalledTimes(1);
  });

  it("позволяет выбрать явное уточнение вместо автоматического типа", async () => {
    render(<Composer taskId="a" taskStatus="in_progress" />);
    expect(screen.getByRole("combobox")).toHaveValue("auto");
    fireEvent.change(screen.getByRole("combobox"), { target: { value: "clarify" } });
    fireEvent.change(screen.getByRole("textbox"), { target: { value: "что там?" } });
    fireEvent.click(screen.getByRole("button", { name: "Отправить" }));
    await waitFor(() => expect(addNote).toHaveBeenCalledWith("a", "что там?", false, [], "clarify"));
  });

  it("сохраняет черновик новой задачи после перезагрузки и отдельно от уточнений", () => {
    const first = render(<Composer />);
    fireEvent.change(screen.getByRole("textbox"), { target: { value: "новое поручение" } });
    first.unmount();
    const { rerender } = render(<Composer />);
    expect(screen.getByRole("textbox")).toHaveValue("новое поручение");
    rerender(<Composer taskId="a" taskStatus="open" />);
    fireEvent.change(screen.getByRole("textbox"), { target: { value: "уточнение A" } });
    rerender(<Composer />);
    expect(screen.getByRole("textbox")).toHaveValue("новое поручение");
    expect(localStorage.getItem("assistant.draft.task.a")).toBe("уточнение A");
  });

  it("успешный ответ по задаче A не стирает черновик задачи B", async () => {
    const pending = deferred<Task>();
    vi.mocked(addNote).mockReturnValueOnce(pending.promise);
    const { rerender } = render(<Composer taskId="a" taskStatus="in_progress" />);
    fireEvent.change(screen.getByRole("textbox"), { target: { value: "отправить A" } });
    fireEvent.click(screen.getByRole("button", { name: "Отправить" }));
    rerender(<Composer taskId="b" taskStatus="in_progress" />);
    fireEvent.change(screen.getByRole("textbox"), { target: { value: "черновик B" } });
    await act(async () => pending.resolve({ status: "in_progress" } as Task));
    expect(screen.getByRole("textbox")).toHaveValue("черновик B");
    expect(localStorage.getItem("assistant.draft.task.b")).toBe("черновик B");
    expect(localStorage.getItem("assistant.draft.task.a")).toBeNull();
    expect(screen.queryByText(/Сообщение добавлено/)).not.toBeInTheDocument();
  });

  it("сохраняет текст, набранный пока прежнее сообщение отправлялось", async () => {
    const pending = deferred<Task>();
    vi.mocked(addNote).mockReturnValueOnce(pending.promise);
    render(<Composer taskId="a" taskStatus="in_progress" />);
    fireEvent.change(screen.getByRole("textbox"), { target: { value: "первый текст" } });
    fireEvent.click(screen.getByRole("button", { name: "Отправить" }));
    fireEvent.change(screen.getByRole("textbox"), { target: { value: "новый текст" } });
    await act(async () => pending.resolve({ status: "in_progress" } as Task));
    expect(screen.getByRole("textbox")).toHaveValue("новый текст");
    expect(localStorage.getItem("assistant.draft.task.a")).toBe("новый текст");
  });

  it("при ошибке сохраняет текст и позволяет повторить отправку", async () => {
    vi.mocked(addNote).mockRejectedValueOnce(new Error("Сервер недоступен"));
    render(<Composer taskId="a" taskStatus="open" />);
    fireEvent.change(screen.getByRole("textbox"), { target: { value: "важное уточнение" } });
    fireEvent.click(screen.getByRole("button", { name: "Отправить" }));
    expect(await screen.findByText("Сервер недоступен")).toBeInTheDocument();
    expect(screen.getByRole("textbox")).toHaveValue("важное уточнение");
    expect(localStorage.getItem("assistant.draft.task.a")).toBe("важное уточнение");
    fireEvent.click(screen.getByRole("button", { name: "Отправить" }));
    await waitFor(() => expect(screen.getByRole("textbox")).toHaveValue(""));
    expect(addNote).toHaveBeenCalledTimes(2);
  });

  it("сбой запуска после создания не предлагает повторно создать задачу", async () => {
    vi.mocked(runTask).mockRejectedValueOnce(new Error("timeout"));
    const onCreated = vi.fn();
    render(<Composer onCreated={onCreated} />);
    fireEvent.change(screen.getByRole("textbox"), { target: { value: "поручение" } });
    fireEvent.click(screen.getByRole("button", { name: "Отправить" }));
    expect(await screen.findByText(/Задача created сохранена/)).toBeInTheDocument();
    expect(onCreated).toHaveBeenCalledWith("created");
    expect(screen.getByRole("textbox")).toHaveValue("");
    expect(localStorage.getItem("assistant.draft.new")).toBeNull();
    expect(createTask).toHaveBeenCalledOnce();
  });

  it("Enter во время ввода через IME не отправляет незаконченный текст", async () => {
    render(<Composer taskId="a" taskStatus="open" />);
    fireEvent.change(screen.getByRole("textbox"), { target: { value: "текст" } });
    fireEvent.keyDown(screen.getByRole("textbox"), { key: "Enter", isComposing: true });
    await act(async () => {});
    expect(addNote).not.toHaveBeenCalled();
  });

  it("две отправки до следующего рендера создают одно сообщение", async () => {
    const pending = deferred<Task>();
    vi.mocked(addNote).mockReturnValueOnce(pending.promise);
    const { container } = render(<Composer taskId="a" taskStatus="open" />);
    fireEvent.change(screen.getByRole("textbox"), { target: { value: "одно сообщение" } });
    act(() => {
      const form = container.querySelector("form")!;
      form.dispatchEvent(new Event("submit", { bubbles: true, cancelable: true }));
      form.dispatchEvent(new Event("submit", { bubbles: true, cancelable: true }));
    });
    expect(addNote).toHaveBeenCalledOnce();
    await act(async () => pending.resolve({ status: "open" } as Task));
  });

  it("завершившееся создание не переключает пользователя обратно из другой задачи", async () => {
    const pending = deferred<Task>();
    vi.mocked(createTask).mockReturnValueOnce(pending.promise);
    const onCreated = vi.fn();
    const { rerender } = render(<Composer onCreated={onCreated} />);
    fireEvent.change(screen.getByRole("textbox"), { target: { value: "новая задача" } });
    fireEvent.click(screen.getByRole("button", { name: "Отправить" }));
    rerender(<Composer taskId="b" taskStatus="open" onCreated={onCreated} />);
    fireEvent.change(screen.getByRole("textbox"), { target: { value: "уточнение B" } });
    await act(async () => pending.resolve({ id: "created", status: "open" } as Task));
    expect(onCreated).not.toHaveBeenCalled();
    expect(screen.getByRole("textbox")).toHaveValue("уточнение B");
    expect(localStorage.getItem("assistant.draft.new")).toBeNull();
  });

  it("позволяет вводить текст, когда браузер запретил localStorage", async () => {
    const storage = vi.spyOn(Storage.prototype, "getItem").mockImplementation(() => {
      throw new DOMException("Storage blocked", "SecurityError");
    });
    try {
      render(<Composer taskId="a" taskStatus="open" />);
      fireEvent.change(screen.getByRole("textbox"), { target: { value: "текст в памяти" } });
      expect(screen.getByRole("textbox")).toHaveValue("текст в памяти");
      await act(async () => {});
    } finally { storage.mockRestore(); }
  });
});
