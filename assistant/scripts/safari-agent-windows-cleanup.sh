#!/usr/bin/env bash
# safari-agent-windows-cleanup.sh — серверная страховка от забытых окон Safari.
# Журнал state/runtime/safari-agent-windows.log: "<expire_epoch> <window_id>"
# на каждое окно агента (T445). Скрипт (сервер: после каждого release И
# периодически, main.py; вручную — POST /api/bridge/exec) закрывает окна
# из журнала с истёкшим expire — ТОЛЬКО миниатюризированные.
# T473-2: окна вне журнала не трогаются никогда (окно владельца
# неприкосновенно); сироты с URL вне журнала — только WARNING в server.log.
# Запускать ВНЕ песочницы (osascript): сервером или POST /api/bridge/exec.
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
        continue
    max_exp[wid] = max(max_exp.get(wid, 0), int(exp))
expired = [w for w, e in max_exp.items() if e <= now]
keep = dict((w, e) for w, e in max_exp.items() if e > now)

# T617: id встраиваются в текст AppleScript ЦЕЛОЧИСЛЕННЫМ списком.
# Прежний вариант (argv-строка "a,b,c" + words of) ломался дважды:
# 1) AppleScript words трактует "29274,29475" как ОДНО число с разделителем
#    тысяч -> contains всегда false, cleanup молча не закрывал НИЧЕГО;
# 2) текстовое сравнение id в цикле по окнам тоже давало сбой.
# 12.11: просроченные журнальные окна закрываем независимо от miniaturized —
# set miniaturized на современных macOS часто падает молча (try в
# safari-tab.sh), окно оставалось видимым и жило вечно («10+ пустых окон»).
# В журнал пишутся ТОЛЬКО агентские окна, окно владельца туда не попадает.
osa_template = 'set idList to {%IDLIST%}\nset toClose to {}\nset dbg to ""\ntell application "Safari"\n  repeat with w in windows\n    try\n      set wid to id of w\n      if idList contains wid then\n        set toClose to toClose & wid\n      end if\n    end try\n  end repeat\n  repeat with wid in toClose\n    try\n      close (every window whose id is wid)\n    end try\n  end repeat\n  set orphans to ""\n  repeat with w in windows\n    try\n      set wid to id of w\n      if not (idList contains wid) then\n        set m to false\n        try\n          set m to miniaturized of w\n        end try\n        if m then\n          -- 12.11: миниатюризированный сирота, у которого ВСЕ вкладки пустые\n          -- (favorites://), — заглушка агента (make new document, чья вкладка
          -- не создалась): закрываем. Сирота с реальными URL — только репорт.
          set allBlank to true\n          set u to "?"\n          try\n            repeat with tb in tabs of w\n              set tu to ""\n              try\n                set tu to (URL of tb) as text\n              end try\n              if tu is not "" and tu is not "missing value" and tu is not "favorites://" then\n                set allBlank to false\n                set u to tu\n              end if\n            end repeat\n          end try\n          if allBlank then\n            set toClose to toClose & wid\n          else if u is not "?" and u is not "missing value" then\n            set orphans to orphans & wid & "=" & u & " | "\n          end if\n        end if\n      end if\n    end try\n  end repeat\nend tell\nreturn ((count of toClose) as text) & "|" & orphans'

if expired:
    osa = osa_template.replace('%IDLIST%', ', '.join(expired))
    r = subprocess.run(['osascript', '-'], input=osa,
                       capture_output=True, text=True, timeout=60)
    out = (r.stdout or '').strip()
    if not out:
        # T617: пустой ответ osascript (ошибка close) молча превращался
        # в closed: 0 — показываем stderr для диагностики.
        print('WARNING: osascript no output, stderr:', (r.stderr or '')[:300], file=sys.stderr)
    closed, _, orphans = out.partition('|')
    print('closed:', closed or '0', 'expired:', len(expired), file=sys.stderr)
    if orphans.strip():
        # T473-3: сироты НЕ закрываются автоматически (окно владельца
        # неприкосновенно), только попадают в server.log.
        print('WARNING: agent windows not in journal (miniaturized, will NOT be auto-closed):', orphans.strip(), file=sys.stderr)
else:
    print('closed: 0 expired: 0', file=sys.stderr)

with open(logfile, 'w', encoding='utf-8') as f:
    for w, e in sorted(keep.items(), key=lambda kv: kv[1]):
        f.write(str(e) + ' ' + w + chr(10))
PY
