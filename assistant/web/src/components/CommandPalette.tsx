import { useEffect, useMemo, useRef, useState } from 'react';
import type { PageId } from '../App';
import { useTheme } from '../hooks/useTheme';

/**
 * Command Palette (Этап 10, T522): единая точка клавиатурного доступа ко
 * всем разделам и частым действиям. Открывается Cmd/Ctrl+K (раньше это
 * сочетание вело только на страницу поиска — теперь поиск остаётся первым
 * пунктом палитры и доступен Enter'ом по любому непустому запросу).
 * ↑/↓ — навигация, Enter — выполнить, Esc — закрыть.
 *
 * Палитра только НАВИГИРУЕТ (открывает разделы/фокусирует поля); операции
 * над задачами остаются на их экранах — визуальный доступ ≠ разрешение
 * (см. src/capabilities.ts).
 */

export interface Command {
  id: string;
  label: string;
  hint?: string;
  icon: string;
  keywords?: string;
  run: () => void;
}

export function CommandPaletteInner({
  open,
  onClose,
  onOpenPage,
  onSearchQuery,
  onCloseTask,
  hasSelectedTask,
}: {
  open: boolean;
  onClose: () => void;
  onOpenPage: (page: PageId | null) => void;
  onSearchQuery: (q: string) => void;
  onCloseTask: () => void;
  hasSelectedTask: boolean;
}) {
  const [query, setQuery] = useState('');
  const [active, setActive] = useState(0);
  const inputRef = useRef<HTMLInputElement>(null);
  const listRef = useRef<HTMLUListElement>(null);
  const { cycle: cycleTheme, resolved: themeResolved } = useTheme();

  const commands = useMemo<Command[]>(() => {
    const base: Command[] = [
      {
        id: 'new-task',
        label: 'Новая задача',
        hint: 'главная — «Чем займёмся?»',
        icon: '＋',
        keywords: 'создать новая задача home',
        run: () => onOpenPage('home'),
      },
      {
        id: 'tasks-list',
        label: 'Список задач',
        hint: 'вернуться к задачам',
        icon: '📋',
        keywords: 'задачи список board',
        run: () => onOpenPage(null),
      },
      {
        id: 'agents',
        label: 'Агенты',
        hint: 'состояния и нагрузка',
        icon: '🤖',
        keywords: 'агенты claude codex opencode',
        run: () => onOpenPage('agents'),
      },
      {
        id: 'search',
        label: 'Поиск',
        hint: 'по задачам, скилам и знаниям',
        icon: '🔎',
        keywords: 'найти search',
        run: () => onOpenPage('search'),
      },
      {
        id: 'knowledge',
        label: 'Знания',
        icon: '🧠',
        keywords: 'knowledge база',
        run: () => onOpenPage('knowledge'),
      },
      {
        id: 'goals',
        label: 'Цели',
        hint: 'долгоживущие цели с измеримой метрикой',
        icon: '🎯',
        keywords: 'цели goals автопилот метрика итерации',
        run: () => onOpenPage('goals'),
      },
      {
        id: 'skills',
        label: 'Скилы',
        icon: '🧩',
        keywords: 'skills навыки workflow',
        run: () => onOpenPage('skills'),
      },
      {
        id: 'digests',
        label: 'Дайджесты',
        hint: 'обзор изменений и настройки рассылки',
        icon: '📰',
        keywords: 'дайджест digest обзор рассылка',
        run: () => onOpenPage('digests'),
      },
      {
        id: 'attention',
        label: 'Нужен ты',
        hint: 'решения, без которых работа стоит',
        icon: '⏳',
        keywords: 'нужен ты attention решения уточнения гейты гранты',
        run: () => onOpenPage('attention'),
      },
      {
        id: 'commitments',
        label: 'Обязательства',
        hint: 'кто, что и до какого срока обещал',
        icon: '🤝',
        keywords: 'обязательства commitment жду ответ срок обещал напомнить',
        run: () => onOpenPage('commitments'),
      },
      {
        id: 'inbox',
        label: 'Inbox',
        hint: 'почта, чаты и документы в одной очереди triage',
        icon: '📥',
        keywords: 'inbox входящие почта triage разобрать классифицировать',
        run: () => onOpenPage('inbox'),
      },
      {
        id: 'external',
        label: 'Внешние исполнители',
        hint: 'реестр внешних агентных служб и делегирование задач',
        icon: '🛰️',
        keywords: 'внешние исполнители external агенты делегирование delegation',
        run: () => onOpenPage('external'),
      },
      {
        id: 'optimization',
        label: 'Оптимизация',
        hint: 'предложения: дубли, устаревшие задачи, мёртвые скрипты',
        icon: '♻️',
        keywords: 'optimization оптимизация waste дубли скрипты ревизор',
        run: () => onOpenPage('optimization'),
      },
      {
        id: 'theme',
        label: 'Переключить тему',
        hint: `сейчас: ${themeResolved === 'light' ? 'светлая' : 'тёмная'}`,
        icon: '🌗',
        keywords: 'тема dark light тема тема',
        run: () => cycleTheme(),
      },
      {
        id: 'settings',
        label: 'Подключения',
        icon: '⚙',
        keywords: 'модели провайдеры настройки',
        run: () => onOpenPage('settings'),
      },
      {
        id: 'diagnostics',
        label: 'Диагностика',
        icon: '🩺',
        keywords: 'агенты health сервис',
        run: () => onOpenPage('diagnostics'),
      },
      {
        id: 'learning',
        label: 'Чему я научился',
        hint: 'правила из ваших исправлений',
        icon: '🎓',
        keywords: 'обучение правила предпочтения feedback learning',
        run: () => onOpenPage('learning'),
      },
      {
        id: 'docs',
        label: 'Документация',
        icon: '📖',
        keywords: 'справка help',
        run: () => onOpenPage('docs'),
      },
    ];
    if (hasSelectedTask) {
      base.push({
        id: 'close-task',
        label: 'Закрыть задачу',
        hint: 'вернуться к списку',
        icon: '↩',
        keywords: 'закрыть назад',
        run: onCloseTask,
      });
    }
    return base;
  }, [hasSelectedTask, onCloseTask, onOpenPage, cycleTheme, themeResolved]);

  const filtered = useMemo(() => {
    const q = query.trim().toLowerCase();
    if (!q) return commands;
    const hit = commands.filter((c) =>
      (c.label + ' ' + (c.keywords ?? '') + ' ' + (c.hint ?? ''))
        .toLowerCase()
        .includes(q),
    );
    // Запрос не совпал ни с одной командой — предлагаем поиск по ассистенту
    if (hit.length === 0 && q.length > 0) {
      return [
        {
          id: 'search-fallback',
          label: `Найти «${query.trim()}»`,
          hint: 'полный поиск по ассистенту',
          icon: '🔎',
          run: () => onSearchQuery(query.trim()),
        },
      ];
    }
    return hit;
  }, [commands, onOpenPage, query]);

  // Сброс состояния при открытии + фокус в поле
  useEffect(() => {
    if (open) {
      setQuery('');
      setActive(0);
      // фокус после монтирования портала/оверлея
      requestAnimationFrame(() => inputRef.current?.focus());
    }
  }, [open]);

  useEffect(() => {
    setActive(0);
  }, [query]);

  if (!open) return null;

  const runAt = (i: number) => {
    const cmd = filtered[i];
    if (!cmd) return;
    onClose();
    cmd.run();
  };

  return (
    <div
      role='dialog'
      aria-modal='true'
      aria-label='Палитра команд'
      className='fixed inset-0 z-[9500] flex items-start justify-center bg-black/50 p-4 pt-[12vh] backdrop-blur-[2px]'
      onClick={onClose}
    >
      <div
        className='modal-root w-full max-w-xl overflow-hidden rounded-xl border border-edge bg-panel shadow-pop'
        onClick={(e) => e.stopPropagation()}
      >
        <input
          ref={inputRef}
          value={query}
          onChange={(e) => setQuery(e.target.value)}
          onKeyDown={(e) => {
            if (e.key === 'ArrowDown') {
              e.preventDefault();
              setActive((a) => Math.min(a + 1, filtered.length - 1));
            } else if (e.key === 'ArrowUp') {
              e.preventDefault();
              setActive((a) => Math.max(a - 1, 0));
            } else if (e.key === 'Enter') {
              e.preventDefault();
              runAt(active);
            } else if (e.key === 'Escape') {
              e.preventDefault();
              e.stopPropagation();
              onClose();
            }
          }}
          placeholder='Команда или раздел… (Enter — выполнить)'
          aria-label='Поиск команды'
          className='w-full border-0 border-b border-edge bg-transparent px-4 py-3 text-sm outline-none focus:border-edge'
        />
        <ul ref={listRef} role='listbox' aria-label='Команды'>
          {filtered.map((cmd, i) => (
            <li key={cmd.id} role='option' aria-selected={i === active}>
              <button
                type='button'
                onMouseMove={() => setActive(i)}
                onClick={() => runAt(i)}
                className={
                  'flex w-full items-center gap-3 px-4 py-2.5 text-left text-sm ' +
                  (i === active ? 'bg-accent/15 text-text' : 'text-muted')
                }
              >
                <span aria-hidden='true' className='w-5 text-center'>
                  {cmd.icon}
                </span>
                <span className='flex-1 text-text'>{cmd.label}</span>
                {cmd.hint && (
                  <span className='text-xs text-muted'>{cmd.hint}</span>
                )}
              </button>
            </li>
          ))}
          {filtered.length === 0 && (
            <li className='px-4 py-3 text-sm text-muted'>Ничего не найдено</li>
          )}
        </ul>
        <div className='flex items-center gap-3 border-t border-edge px-4 py-2 text-[0.75rem] text-muted'>
          <span>↑↓ — выбор</span>
          <span>Enter — открыть</span>
          <span>Esc — закрыть</span>
        </div>
      </div>
    </div>
  );
}

export default function CommandPalette(props: Parameters<typeof CommandPaletteInner>[0]) {
  return CommandPaletteInner(props);
}
