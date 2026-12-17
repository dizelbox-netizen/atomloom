import type { TaskStatus } from '../types';
import { STATUS_LABEL } from '../types';
import type { Health } from '../api';

/** Одинаковая разбивка в боковой панели и в диагностике. */
export function stuckReasons(stuck: Health['stuck_tasks']) {
  return [
    { key: 'expired_lease', label: 'Аренда истекла', ids: stuck?.expired_lease ?? [] },
    { key: 'no_lease', label: 'Без аренды', ids: stuck?.no_lease ?? [] },
    { key: 'backoff', label: 'Повторные попытки', ids: stuck?.backoff ?? [] },
    { key: 'starved', label: 'Нет исполнителя', ids: stuck?.starved ?? [] },
  ].filter(({ ids }) => ids.length > 0);
}

/**
 * ЕДИНАЯ палитра статусов задач (Этап 10, T522).
 *
 * До этого карты статусов дублировались в TaskCard, FilterBar,
 * TaskDetailPanel и расходились: карточка красит 'Решается' янтарным
 * (поручение владельца T527), панель деталей — зелёным, формулировки
 * тоже различались. Теперь цвет и подпись берутся отсюда; новые экраны
 * обязаны использовать этот модуль вместо собственных Record'ов
 * (см. web/src/ui/README.md).
 *
 * Палитра по поручению T527: выполняющиеся — янтарный, ожидающие —
 * голубой, готовые — зелёный, проблемные — красный.
 */
export interface StatusVisual {
  dot: string;       // цветная точка-индикатор (bg-*)
  chip: string;      // бейдж статуса (bg/text чипа)
  strip: string;     // акцент-полоса слева в карточке (gradient from/to)
  border: string;    // рамка карточки
  tint: string;      // лёгкий тинт фона карточки ('' — не красить)
}

export const STATUS_STYLE: Record<TaskStatus, StatusVisual> = {
  open: {
    dot: 'bg-sky-400',
    chip: 'bg-sky-500/15 text-sky-300',
    strip: 'from-sky-400/80 to-sky-500/40',
    border: 'border-sky-500/30',
    tint: 'bg-sky-500/5',
  },
  in_progress: {
    dot: 'bg-amber-400',
    chip: 'bg-amber-500/15 text-amber-300',
    strip: 'from-amber-400/80 to-amber-500/40',
    border: 'border-amber-400/50',
    tint: 'bg-amber-500/5',
  },
  // Под ревью (T1046): done с запущенным кросс-агентным ревью — ожидание
  // цикла, поэтому голубой (палитра T527: ожидающие — голубой).
  review: {
    dot: 'bg-cyan-400',
    chip: 'bg-cyan-500/15 text-cyan-300',
    strip: 'from-cyan-400/80 to-cyan-500/40',
    border: 'border-cyan-500/40',
    tint: 'bg-cyan-500/5',
  },
  blocked: {
    dot: 'bg-rose-400',
    chip: 'bg-rose-500/15 text-rose-300',
    strip: 'from-rose-400/80 to-rose-500/40',
    border: 'border-rose-500/40',
    tint: 'bg-rose-500/5',
  },
  // Требует действия владельца (T1046): результат есть, но владелец должен
  // ответить/решить — оранжевый как призыв к действию (не «проблема»).
  waits_owner: {
    dot: 'bg-orange-400',
    chip: 'bg-orange-500/15 text-orange-300',
    strip: 'from-orange-400/80 to-orange-500/40',
    border: 'border-orange-500/40',
    tint: 'bg-orange-500/5',
  },
  beta: {
    dot: 'bg-fuchsia-400',
    chip: 'bg-fuchsia-500/15 text-fuchsia-300',
    strip: 'from-fuchsia-400/80 to-fuchsia-500/40',
    border: 'border-fuchsia-500/40',
    tint: 'bg-fuchsia-500/5',
  },
  done: {
    dot: 'bg-emerald-400',
    chip: 'bg-emerald-500/15 text-emerald-300',
    strip: 'from-emerald-400/80 to-emerald-500/40',
    border: 'border-emerald-500/30',
    tint: 'bg-emerald-500/5',
  },
  dropped: {
    dot: 'bg-slate-400',
    chip: 'bg-slate-500/15 text-slate-400',
    strip: 'from-slate-500/60 to-slate-500/30',
    border: 'border-edge',
    tint: '',
  },
  scheduled: {
    dot: 'bg-violet-400',
    chip: 'bg-violet-500/15 text-violet-300',
    strip: 'from-violet-400/80 to-violet-500/40',
    border: 'border-violet-500/40',
    tint: 'bg-violet-500/5',
  },
  archived: {
    dot: 'bg-zinc-500',
    chip: 'bg-zinc-500/15 text-zinc-400',
    strip: 'from-zinc-500/60 to-zinc-600/30',
    border: 'border-edge',
    tint: '',
  },
};

// Точка статуса; для 'Решается' — пульс (живость очереди).
export function statusDotCls(status: TaskStatus, pulse?: boolean): string {
  const p = pulse === undefined ? status === 'in_progress' : pulse;
  return STATUS_STYLE[status].dot + (p ? ' animate-pulse' : '');
}

/** Цвет аватара исполнителя задачи (T823, Jira-стиль): по имени агента.
 *  Исполнитель — assignee (агент, взявший задачу) или executor-модель.
 *  Общий хелпер: строки подзадач панели деталей и строки групп доски задач. */
export function agentAvatarCls(name: string): string {
  const n = name.toLowerCase();
  if (n.startsWith('claude')) return 'bg-amber-500/25 text-amber-300';
  if (n.startsWith('codex')) return 'bg-sky-500/25 text-sky-300';
  if (n.startsWith('opencode')) return 'bg-violet-500/25 text-violet-300';
  if (n.startsWith('gpt-oss')) return 'bg-rose-500/25 text-rose-300';
  if (n.startsWith('engine')) return 'bg-zinc-500/25 text-zinc-300';
  return 'bg-emerald-500/25 text-emerald-300';
}

// Подпись статуса — канонический источник types.ts STATUS_LABEL.
export function statusText(status: TaskStatus): string {
  return STATUS_LABEL[status];
}
