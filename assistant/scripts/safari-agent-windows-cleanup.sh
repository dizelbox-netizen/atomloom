#!/usr/bin/env bash
# safari-agent-windows-cleanup.sh — серверная страховка от забытых окон Safari.
# Журнал state/logs/safari-agent-windows.log: "<expire_epoch> <window_id>"
# на каждое окно агента (T445). Скрипт (сервер: после каждого release И
# периодически, main.py; вручную — POST /api/bridge/exec) закрывает окна
# из журнала с истёкшим expire — ТОЛЬКО миниатюризированные.
# T473-2: окна вне журнала не трогаются никогда (окно владельца
# неприкосновенно); сироты с URL вне журнала — только WARNING в server.log.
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

# T4289 (22.12): фоновый Safari молча игнорирует close (проверено пробой) —
# закрытие работает только при активном Safari. Единый блок: собрать список
# -> activate -> close -> вернуть фокус прежнему приложению. Заодно чинит
# латентный баг: пустышки-сироты дописывались в toClose ПОСЛЕ цикла закрытия
# и не закрывались вовсе.
osa_template = 'set idList to {%IDLIST%}\nset toClose to {}\nset dbg to ""\ntell application "Safari"\n  repeat with w in windows\n    try\n      set wid to id of w\n      if idList contains wid then\n        set toClose to toClose & wid\n      end if\n    end try\n  end repeat\n  set orphans to ""\n  repeat with w in windows\n    try\n      set wid to id of w\n      if not (idList contains wid) then\n        set isMini to false\n        try\n          set isMini to miniaturized of w\n        end try\n        set isInvisible to false\n        try\n          set isInvisible to not (visible of w)\n        end try\n        if isMini or isInvisible then\n          -- 12.11: сирота, у которого ВСЕ вкладки пустые (favorites://), —\n          -- заглушка агента: закрываем. T4289-2: невидимое окно с реальными URL — тоже окно агента (владелец невидимые окна не создаёт): закрываем. Миниатюризированное с URL — только репорт (могло быть окно владельца).\n          set allBlank to true\n          set u to "?"\n          try\n            repeat with tb in tabs of w\n              set tu to ""\n              try\n                set tu to (URL of tb) as text\n              end try\n              if tu is not "" and tu is not "missing value" and tu is not "favorites://" then\n                set allBlank to false\n                set u to tu\n              end if\n            end repeat\n          end try\n          if allBlank then\n            set toClose to toClose & wid\n          else if isInvisible then\n            set toClose to toClose & wid\n          else if u is not "?" and u is not "missing value" then\n            set orphans to orphans & wid & "=" & u & " | "\n          end if\n        end if\n      end if\n    end try\n  end repeat\n  -- T4289: фоновый Safari молча игнорирует close — закрытие только при активном Safari\n  if (count of toClose) > 0 then\n    set prevApp to ""\n    try\n      tell application "System Events" to set prevApp to name of first application process whose frontmost is true\n    end try\n    activate\n    delay 0.3\n    repeat with wid in toClose\n      try\n        close (every window whose id is wid)\n      end try\n    end repeat\n    if prevApp is not "" and prevApp is not "Safari" then\n      try\n        tell application "System Events" to set frontmost of application process prevApp to true\n      end try\n    end if\n  end if\nend tell\nreturn ((count of toClose) as text) & "|" & orphans'

# T4289-2 (22.12): скан сирот выполняется ВСЕГДА, а не только при истёкших
# записях журнала — иначе невидимая сирота вне журнала (скрипт умер до записи)
# живёт вечно. Пустой idList безопасен: видимые окна владельца не попадают
# ни в idList, ни в сироты (не mini и не invisible).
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
    # T473-3: сироты с реальными URL, которые НЕ закрыли (теперь только
    # миниатюризированные — невидимые закрываются автоматически), — в server.log.
    print('WARNING: agent windows not in journal (miniaturized, will NOT be auto-closed):', orphans.strip(), file=sys.stderr)

with open(logfile, 'w', encoding='utf-8') as f:
    for w, e in sorted(keep.items(), key=lambda kv: kv[1]):
        f.write(str(e) + ' ' + w + chr(10))
PY
