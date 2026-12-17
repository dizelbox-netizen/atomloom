import { useEffect, useMemo, useRef, useState } from 'react';
import { sections, ids, pageFor, type PageId } from '../sections';
import { Icon, type IconName } from '../ui/Icon';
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
  icon: IconName;
  keywords?: string;
  run: () => void;
}

export function CommandPaletteInner({
  open,
  onClose,
  onOpenPage,
  onSearchQuery,
  onCloseTask,
  onNewTask,
  hasSelectedTask,
}: {
  open: boolean;
  onClose: () => void;
  onOpenPage: (page: PageId | null) => void;
  onSearchQuery: (q: string) => void;
  onCloseTask: () => void;
  onNewTask?: () => void;
  hasSelectedTask: boolean;
}) {
  const [query, setQuery] = useState('');
  const [active, setActive] = useState(0);
  const inputRef = useRef<HTMLInputElement>(null);
  const listRef = useRef<HTMLUListElement>(null);
  const { cycle: cycleTheme, resolved: themeResolved } = useTheme();

  const commands = useMemo<Command[]>(() => {
    const base: Command[] = [
      { id: 'new-task', label: 'Новая задача', icon: 'plus', keywords: 'создать поручение',
        run: onNewTask ?? (() => onOpenPage("home")) },
      { id: 'sections', label: 'Все разделы', icon: 'sections', hint: 'Настроить боковое меню',
        run: () => onOpenPage('sections') },
      ...ids.map(id => ({ id, icon: id, label: sections[id].label,
        hint: sections[id].description, keywords: sections[id].tags, run: () => onOpenPage(pageFor(id)) })),
      { id: 'theme', label: 'Переключить тему', hint: themeResolved === "light" ? "Светлая" : "Тёмная",
        icon: themeResolved === "light" ? "light" : "dark", keywords: 'тема dark light', run: cycleTheme },
    ];
    if (hasSelectedTask) {
      base.push({
        id: 'close-task',
        label: 'Закрыть задачу',
        hint: 'вернуться к списку',
        icon: 'back',
        keywords: 'закрыть назад',
        run: onCloseTask,
      });
    }
    return base;
  }, [hasSelectedTask, onCloseTask, onNewTask, onOpenPage, cycleTheme, themeResolved]);

  const filtered = useMemo<Command[]>(() => {
    const q = query.trim().toLowerCase();
    if (!q) return commands;
    const hit = commands.filter((c) =>
      (c.label + ' ' + (c.keywords ?? '') + ' ' + (c.hint ?? ''))
        .toLowerCase()
        .includes(q),
    );
    const search: Command = { id: 'search-query', label: `Найти «${query.trim()}»`,
      hint: 'Искать по задачам и документам', icon: 'search', run: () => onSearchQuery(query.trim()) };
    if (q.length < 2) return hit;
    const exact = hit.find(c => c.label.toLowerCase() === q);
    return exact ? [exact, search, ...hit.filter(c => c !== exact)] : [search, ...hit];
  }, [commands, onSearchQuery, query]);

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

  useEffect(() => {
    if (open) listRef.current?.children[active]?.scrollIntoView?.({ block: 'nearest' });
  }, [open, active]);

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
        className='modal-root flex max-h-[78dvh] w-full max-w-xl flex-col overflow-hidden rounded-xl border border-edge bg-panel shadow-pop'
        onClick={(e) => e.stopPropagation()}
      >
        <input
          ref={inputRef}
          value={query}
          onChange={(e) => setQuery(e.target.value)}
          onKeyDown={(e) => {
            if (e.key === 'ArrowDown') {
              e.preventDefault();
              setActive((a) => Math.max(0, Math.min(a + 1, filtered.length - 1)));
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
          placeholder='Найти задачу, документ или раздел'
          aria-label='Поиск команды'
          className='palette-input w-full shrink-0 text-sm'
        />
        <ul ref={listRef} role='listbox' className='min-h-0 overflow-y-auto' aria-label='Команды'>
          {filtered.map((cmd, i) => (
            <li key={cmd.id} role='option' aria-selected={i === active}>
              <button
                type='button'
                onMouseMove={() => setActive(i)}
                onKeyDown={e => { if (e.key === 'Escape') { e.stopPropagation(); onClose(); } }}
                onClick={() => runAt(i)}
                className={
                  'flex w-full items-center gap-3 px-4 py-2.5 text-left text-sm ' +
                  (i === active ? 'bg-accent/15 text-text' : 'text-muted')
                }
              >
                <Icon name={cmd.icon} size={17} />
                <span className='min-w-0 flex-1 truncate text-text'>{cmd.label}</span>
                {cmd.hint && (
                  <span className='hidden max-w-[55%] truncate text-xs text-muted sm:block'>{cmd.hint}</span>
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
