import type { Task } from './types';

/**
 * Возможности операций над задачей (Этап 10, T522): ЕДИНОЕ место, где
 * выводится, какие операции сервер примет для задачи в текущем состоянии.
 *
 * Принцип этапа: визуальное состояние (кнопка видна/активна) и фактическое
 * разрешение (сервер примет запрос) — разные вещи. Скрытая/погашенная
 * кнопка — не механизм безопасности: сервер проверяет каждый запрос сам
 * (POST /run → 409 для родителя и in_progress, POST /stop → 409 вне
 * in_progress). Этот модуль отвечает за АФФОРДАНС: причины в подсказках
 * кнопок и согласованность между экранами; последняя инстанция — сервер.
 *
 * Найдено аудитом (сервер vs UI, см. отчёт T522):
 *  - PATCH /api/tasks/{id} принимает `runner` даже у in_progress-задачи —
 *    UI дополнительно блокирует селектор на время решения (мягче сервера —
 *    допустимо, но причина должна быть видна);
 *  - POST /run сервер не проверяет статус done/dropped/scheduled — только
 *    UI прячет кнопку для этих статусов. Это дыра слоя разрешений на
 *    сервере (рекомендация в отчёте), capabilities её честно отражает.
 */

export interface TaskCaps {
  /** Сервер примет POST /run (нет 409 parent/in_progress). */
  canRun: boolean;
  /** Почему «Решать» недоступна (для title/подсказки). */
  runBlockReason?: string;
  /** Сервер примет POST /stop (осмысленно только у решающейся задачи). */
  canStop: boolean;
  /** Кнопку «Решать» стоит вообще показывать (не терминальный статус). */
  showRun: boolean;
  /** Кнопку «Остановить» стоит показывать. */
  showStop: boolean;
  /** Сервер примет PATCH runner в любой момент (аудит T522), но UI
   *  не даёт менять исполнителя у решающейся задачи — гонка с роутингом. */
  canEditRunner: boolean;
  runnerEditReason?: string;
  /** Архив (PUT status=archived) — сервер принимает вне in_progress. */
  canArchive: boolean;
}

export function taskCapabilities(
  task: Pick<Task, 'status'> & Partial<Pick<Task, 'children'>> & { parent?: string },
): TaskCaps {
  const isParent = (task.children ?? []).length > 0 || Boolean(task.parent);
  const status = task.status;
  return {
    canRun: !isParent && status !== 'in_progress',
    runBlockReason: isParent
      ? 'Задача разбита на подзадачи — решаются подзадачи, сборка автоматическая'
      : status === 'in_progress'
        ? 'Задача уже решается'
        : undefined,
    canStop: status === 'in_progress',
    // done/dropped/scheduled: сервер /run формально не отклоняет (аудит),
    // но показывать кнопку бессмысленно — операция скрывается, а не «разрешена»
    showRun: status !== 'done' && status !== 'review' && status !== 'dropped' && status !== 'scheduled',
    showStop: status === 'in_progress',
    canEditRunner: status !== 'in_progress',
    runnerEditReason:
      status === 'in_progress'
        ? 'Назначение нельзя менять, пока задача решается'
        : undefined,
    canArchive: status !== 'in_progress',
  };
}
