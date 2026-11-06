#!/usr/bin/env bash
# safari-agent-windows-cleanup.sh — серверная страховка от забытых окон Safari.
# Скрипты-открыватели (duty-reactions-fetch.sh, graylog-fetch.sh, safari-tab.sh,
# docindex-*.sh) пишут в state/runtime/safari-agent-windows.log строки:
#   "<expire_epoch> <window_id>"
# на каждое СВОЁ окно агента (T445: окно агента миниатюризируется и закрывается
# самим скриптом — обёрткой closeAgentWin, — но при крэше/kill процесс мог
# умереть не закрыв окно).
#
# Этот скрипт (сервер: после каждого release И периодически каждые ~5 мин,
# см. main.py; вручную — POST /api/bridge/exec):
#   закрывает окна из журнала с истёкшим expire — ТОЛЬКО миниатюризированные
#   (журнал может содержать чужой id — неминиатюризированное окно владельца
#   не трогаем).
#   T473-2 (уточнение владельца 06.11: «основное окно браузера было закрыто
#   автоматически — не надо его закрывать»): прежнее правило T473 «закрывать
#   ЛЮБЫЕ миниатюризированные окна без URL» снято — под него попадало
#   свёрнутое окно владельца (на стартовой странице Safari URL документа =
#   missing value). Снова закрываем СТРОГО только окна из журнала; окна вне
#   журнала не трогаются никогда, независимо от URL и миниатюризации.
# Запускать ВНЕ песочницы (osascript): POST /api/bridge/exec или сервером.
set -uo pipefail
LOGFILE="state/runtime/safari-agent-windows.log"
[ -f "$LOGFILE" ] || exit 0

NOW=$(date +%s)
python3 - "$LOGFILE" "$NOW" <<'PY'
import subprocess, sys

logfile, now = sys.argv[1], int(sys.argv[2])
max_exp = {}
for line in open(logfile, encoding='utf-8', errors='replace'):
    parts = line.split()
    if len(parts) != 2:
        continue
    exp, wid = parts
    if not (exp.isdigit() and wid.isdigit()):
        continue  # мусорные строки пропускаем
    max_exp[wid] = max(max_exp.get(wid, 0), int(exp))
expired = [w for w, e in max_exp.items() if e <= now]
keep = {w: e for w, e in max_exp.items() if e > now}

# истёкшие из журнала (только миниатюризированные) — одним osascript.
# T473-2: ничего вне журнала не закрываем (окно владельца неприкосновенно).
osa = '''
on run argv
  set idList to words of (item 1 of argv)
  set toClose to {}
  tell application "Safari"
    -- сначала СОБРАТЬ id кандидатов (закрытие во время итерации по windows
    -- пропускает элементы — фикс T445), потом закрыть по id.
    repeat with w in windows
      try
        set wid to (id of w) as text
        -- T473-2: строго по журналу. Окна вне журнала (в т.ч. миниатюризированные
        -- без URL) не трогаем: под «пустышку» попадало свёрнутое окно владельца.
        if idList contains wid then
          set m to false
          try
            set m to miniaturized of w
          end try
          if m then
            set toClose to toClose & (id of w)
          end if
        end if
      end try
    end repeat
    repeat with wid in toClose
      try
        -- T473-3: форма "close window id N" НЕ РАБОТАЕТ в Safari (ошибки нет,
        -- окно остаётся). Рабочая форма — whose id is.
        close (every window whose id is (wid as integer))
      end try
    end repeat
  end tell
  -- T473-3: видимость сирот — миниатюризированные окна с URL, которых НЕТ в
  -- журнале. НЕ закрываем (окно владельца неприкосновенно), только перечисляем.
  set orphans to ""
  repeat with w in windows
    try
      set wid to (id of w) as text
      if not (idList contains wid) then
        set m to false
        try
          set m to miniaturized of w
        end try
        if m then
          set u to "?"
          try
            set u to (URL of document of w) as text
          end try
          if u is not "?" and u is not "missing value" and u is not "favorites://" then
            set orphans to orphans & wid & "=" & u & " | "
          end if
        end if
      end if
    end try
  end repeat
  return ((count of toClose) as text) & "|" & orphans
end run
'''

r = subprocess.run(['osascript', '-', ','.join(expired)],
                   input=osa, capture_output=True, text=True, timeout=60)
out = (r.stdout or '').strip()
closed, _, orphans = out.partition('|')
print('closed:', closed or '0', 'expired:', len(expired), file=sys.stderr)
if orphans.strip():
    # T473-3: сироты (миниатюризированные окна с URL вне журнала) — агент не
    # выполнил правило T473. НЕ закрываются автоматически (окно владельца
    # неприкосновенно), но попадают в server.log — видно владельцу и агенту.
    print('WARNING: agent windows not in journal (miniaturized, will NOT be auto-closed):', orphans.strip(), file=sys.stderr)

with open(logfile, 'w', encoding='utf-8') as f:
    for w, e in sorted(keep.items(), key=lambda kv: kv[1]):
        f.write(str(e) + ' ' + w + chr(10))
PY
