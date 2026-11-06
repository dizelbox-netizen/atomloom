#!/usr/bin/env bash
# close-safari-tabs.sh <подстрока URL> [...] — закрыть вкладки Safari владельца,
# чей URL содержит любую из подстрок (мусор после задач агентов: avito, cian…).
# Индексные close гонятся параллельными вкладками (индексы съезжают), поэтому
# закрываем по маске с конца. Запускать ВНЕ песочницы: POST /api/bridge/exec.
set -uo pipefail
[ $# -ge 1 ] || { echo "usage: close-safari-tabs.sh <url-substring>..."; exit 1; }
PATTS="$*"

# Бага 03.11 (T377): раньше маски резались `words of` — AppleScript делит по
# знакам препинания, и «grafana.o3t.ru/admin.t.o3.ru» превращался в токены
# «grafana.o3t.ru», «admin.t.o3», «ru». Голое «ru» подстрочно совпадает почти
# с любым URL → закрывались ВСЕ вкладки владельца. Теперь делим строго по
# пробелам и игнорируем маски короче 4 символов (страховка от «ru», «t»…).
osascript - "$PATTS" <<'AS' 2>&1
on splitSpaces(s)
  set astid to AppleScript's text item delimiters
  set AppleScript's text item delimiters to space
  set lst to text items of s
  set AppleScript's text item delimiters to astid
  return lst
end splitSpaces

on run argv
  set rawPats to my splitSpaces(item 1 of argv)
  set pats to {}
  repeat with p in rawPats
    set pt to (contents of p) as text
    if (length of pt) >= 4 then set end of pats to pt
  end repeat
  if (count of pats) = 0 then return "closed=0 (нет валидных масок: все короче 4 символов)"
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
