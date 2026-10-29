#!/usr/bin/env bash
# close-safari-tabs.sh <подстрока URL> [...] — закрыть вкладки Safari владельца,
# чей URL содержит любую из подстрок (мусор после задач агентов: avito, cian…).
# Индексные close гонятся параллельными вкладками (индексы съезжают), поэтому
# закрываем по маске с конца. Запускать ВНЕ песочницы: POST /api/bridge/exec.
set -uo pipefail
[ $# -ge 1 ] || { echo "usage: close-safari-tabs.sh <url-substring>..."; exit 1; }
PATTS="$*"

osascript - "$PATTS" <<'AS' 2>&1
on run argv
  set pats to words of (item 1 of argv)
  tell application "Safari"
    set closed to 0
    repeat with w in windows
      set ti to (count of tabs of w)
      repeat while ti > 0
        try
          set u to URL of tab ti of w
          repeat with p in pats
            if u contains (contents of p) then
              close tab ti of w
              set closed to closed + 1
              exit repeat
            end if
          end repeat
        end try
        set ti to ti - 1
      end repeat
    end repeat
    return "closed=" & closed
  end tell
end run
AS
