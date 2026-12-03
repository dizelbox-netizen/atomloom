// Общий менеджер WebSocket /ws/tasks (R002, интеграционный аудит T2212):
// одно соединение на страницу вместо дублей в useLiveTasks,
// useRadarAttention и useChiefAttention. Хуки подписываются на уже
// разобранные JSON-события; переподключение с экспоненциальным backoff и
// реакция на «online» — общие, а не по экземпляру хука. Последний
// отказ от подписки закрывает сокет: фоновых соединений без слушателей нет.
import { tasksWebSocketUrl } from "./api";

type Listener = (event: unknown) => void;
type OpenListener = () => void;
type CloseListener = () => void;

const listeners = new Set<Listener>();
const openListeners = new Set<OpenListener>();
const closeListeners = new Set<CloseListener>();
let ws: WebSocket | null = null;
let idle = true; // подписчиков нет — менеджер не должен держать сокет
let attempts = 0;
let timer: ReturnType<typeof setTimeout> | null = null;

const backoff = () => Math.min(1000 * 2 ** attempts++, 10_000);

function connect() {
  if (ws || idle) return;
  let socket: WebSocket;
  try {
    socket = new WebSocket(tasksWebSocketUrl());
  } catch {
    timer = setTimeout(connect, backoff());
    return;
  }
  ws = socket;
  socket.onmessage = (ev: MessageEvent) => {
    let e: unknown;
    try { e = JSON.parse(String(ev.data)); } catch { return; }
    if (!e || typeof e !== "object") return;
    for (const l of [...listeners]) l(e);
  };
  socket.onopen = () => {
    attempts = 0;
    for (const l of [...openListeners]) l();
  };
  socket.onclose = () => {
    if (ws !== socket) return;
    ws = null;
    for (const l of [...closeListeners]) l();
    if (idle) return;
    timer = setTimeout(connect, backoff());
  };
}

function disconnect() {
  if (timer) { clearTimeout(timer); timer = null; }
  if (ws) {
    ws.onclose = null;
    ws.onmessage = null;
    ws.onopen = null;
    ws.close();
    ws = null;
  }
}

// Возвращение сети: переподключаемся немедленно, не дожидаясь backoff.
// Слушатель вешается один раз на модуль, а не на каждую подписку.
window.addEventListener("online", () => {
  if (idle || ws) return;
  if (timer) { clearTimeout(timer); timer = null; }
  connect();
});

export function isRecord(e: unknown): e is Record<string, unknown> {
  return typeof e === "object" && e !== null;
}

export function subscribeTasksEvents(
  onEvent: Listener,
  onOpen?: OpenListener,
  onClose?: CloseListener,
): () => void {
  const first = listeners.size === 0;
  listeners.add(onEvent);
  if (onOpen) openListeners.add(onOpen);
  if (onClose) closeListeners.add(onClose);
  if (first) {
    attempts = 0;
    if (timer) { clearTimeout(timer); timer = null; }
    idle = false;
    connect();
  }
  let active = true;
  return () => {
    if (!active) return;
    active = false;
    listeners.delete(onEvent);
    if (onOpen) openListeners.delete(onOpen);
    if (onClose) closeListeners.delete(onClose);
    if (listeners.size === 0) {
      idle = true;
      disconnect();
    }
  };
}

// vitest: полный сброс singleton-состояния между тестами
export function resetTasksEventsForTests(): void {
  listeners.clear();
  openListeners.clear();
  closeListeners.clear();
  idle = true;
  attempts = 0;
  disconnect();
}
