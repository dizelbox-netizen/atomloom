#!/usr/bin/env bash
# safari-agent-windows-cleanup.sh — серверная страховка от забытых окон Safari.
# Журнал state/logs/safari-agent-windows.log: "<expire_epoch> <window_id>"
# на каждое окно агента (T445). Скрипт (сервер: после каждого release И
# периодически, main.py; вручную — POST /api/bridge/exec) закрывает окна
# из журнала с истёкшим expire — ТОЛЬКО миниатюризированные или невидимые.
# Фикс T4751 (23.12, жалоба владельца «вкладки закрываются сами»): раньше
# журнальное окно закрывалось по одному id БЕЗ проверки состояния, а Safari
# переиспользует id окон (живое подтверждение: id окон 23.12 меньше id из
# журнала 18.12) — протухший id из журнала мог указывать на СВЕЖЕЕ окно
# владельца, и уборка каждые ~5 мин закрывала его со всеми вкладками.
# T473-2: окна вне журнала не трогаются никогда, КРОМЕ невидимых сирот
# с URL (невидимое окно не может быть окном владельца) и пустышек
# favorites://. Видимое миниатюризированное окно с URL вне журнала — только
# WARNING в server.log.
# Запускать ВНЕ песочницы (osascript): сервером или POST /api/bridge/exec.
set -uo pipefail
LOGFILE="state/logs/safari-agent-windows.log"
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
        continue
    max_exp[wid] = max(max_exp.get(wid, 0), int(exp))
expired = [w for w, e in max_exp.items() if e <= now]
keep = dict((w, e) for w, e in max_exp.items() if e > now)

osa_template = '''set idList to {%IDLIST%}
set toClose to {}
set skipped to ""
tell application "Safari"
  -- журнальные окна: закрываем ТОЛЬКО если окно скрыто или миниатюризировано
  -- (фикс T4751: видимое окно с переиспользованным id — окно владельца)
  repeat with w in windows
    try
      set wid to id of w
      if idList contains wid then
        set isMini to false
        try
          set isMini to miniaturized of w
        end try
        set isInvisible to false
        try
          set isInvisible to not (visible of w)
        end try
        if isMini or isInvisible then
          set toClose to toClose & wid
        else
          set skipped to skipped & wid & " "
        end if
      end if
    end try
  end repeat
  set orphans to ""
  repeat with w in windows
    try
      set wid to id of w
      if not (idList contains wid) then
        set isMini to false
        try
          set isMini to miniaturized of w
        end try
        set isInvisible to false
        try
          set isInvisible to not (visible of w)
        end try
        if isMini or isInvisible then
          -- 12.11: сирота, у которого ВСЕ вкладки пустые (favorites://), —
          -- заглушка агента: закрываем. T4289-2: невидимое окно с реальными URL — тоже окно агента (владелец невидимые окна не создаёт): закрываем. Миниатюризированное с URL — только репорт (могло быть окно владельца).
          set allBlank to true
          set u to "?"
          try
            repeat with tb in tabs of w
              set tu to ""
              try
                set tu to (URL of tb) as text
              end try
              if tu is not "" and tu is not "missing value" and tu is not "favorites://" then
                set allBlank to false
                set u to tu
              end if
            end repeat
          end try
          if allBlank then
            set toClose to toClose & wid
          else if isInvisible then
            set toClose to toClose & wid
          else if u is not "?" and u is not "missing value" then
            set orphans to orphans & wid & "=" & u & " | "
          end if
        end if
      end if
    end try
  end repeat
  -- T4289: фоновый Safari молча игнорирует close — закрытие только при активном Safari
  if (count of toClose) > 0 then
    set prevApp to ""
    try
      tell application "System Events" to set prevApp to name of first application process whose frontmost is true
    end try
    activate
    delay 0.3
    repeat with wid in toClose
      try
        close (every window whose id is wid)
      end try
    end repeat
    if prevApp is not "" and prevApp is not "Safari" then
      try
        tell application "System Events" to set frontmost of application process prevApp to true
      end try
    end if
  end if
end tell
return ((count of toClose) as text) & "|" & orphans & "|" & skipped'''

osa = osa_template.replace('%IDLIST%', ', '.join(expired))
r = subprocess.run(['osascript', '-'], input=osa,
                   capture_output=True, text=True, timeout=60)
out = (r.stdout or '').strip()
if not out:
    # T617: пустой ответ osascript (ошибка close) молча превращался
    # в closed: 0 — показываем stderr для диагностики.
    print('WARNING: osascript no output, stderr:', (r.stderr or '')[:300], file=sys.stderr)
closed, _, rest = out.partition('|')
orphans, _, skipped = rest.partition('|')
print('closed:', closed or '0', 'expired:', len(expired), file=sys.stderr)
if skipped.strip():
    # Фикс T4751: видимое окно с журнальным (переиспользованным) id —
    # НЕ закрываем, только репорт: похоже на окно владельца.
    print('WARNING: journal-expired ids on VISIBLE windows, not closed (owner window?):', skipped.strip(), file=sys.stderr)
if orphans.strip():
    # T473-3: сироты с реальными URL, которые НЕ закрыли (теперь только
    # миниатюризированные — невидимые закрываются автоматически), — в server.log.
    print('WARNING: agent windows not in journal (miniaturized, will NOT be auto-closed):', orphans.strip(), file=sys.stderr)

with open(logfile, 'w', encoding='utf-8') as f:
    for w, e in sorted(keep.items(), key=lambda kv: kv[1]):
        f.write(str(e) + ' ' + w + chr(10))
PY
