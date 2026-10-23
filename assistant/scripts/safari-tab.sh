#!/usr/bin/env bash
# safari-tab.sh — единый механизм работы с вкладкой Safari из агента.
# Дисциплина (поручение владельца 23.10, ретроспектива T216):
#   страница открывается ОДИН раз, все действия — на ней, вкладка закрывается
#   в конце. Хелпер гарантирует переиспользование по подстроке URL.
#
# Использование:
#   safari-tab.sh js <url-substr> <file-with-js>   # выполнить JS во вкладке
#                                                  # (создать при отсутствии;
#                                                  #  НЕ закрывает вкладку)
#   safari-tab.sh close <url-substr>               # закрыть вкладки по подстроке
#   safari-tab.sh list <url-substr>                # список совпавших URL
#
# Вкладка, открытая через js, остаётся открытой — вызывающий ОБЯЗАН вызвать
# `close` в конце работы (в т.ч. по ошибке/таймауту). Для гарантии очистки
# используйте:  trap 'safari-tab.sh close "<substr>"' EXIT
set -uo pipefail
CMD="${1:-}"; SUBSTR="${2:-}"; JSFILE="${3:-}"

osascript - "$CMD" "$SUBSTR" "$JSFILE" <<'AS' 2>&1
on run argv
  set cmd to item 1 of argv
  set substr to item 2 of argv
  set jsfile to item 3 of argv
  tell application "Safari"
    -- найти существующую вкладку по подстроке URL
    set myTab to missing value
    repeat with w in windows
      try
        repeat with tb in tabs of w
          if URL of tb contains substr then
            set myTab to tb
            exit repeat
          end if
        end repeat
      end try
      if myTab is not missing value then exit repeat
    end repeat
    if cmd is "list" then
      set out to ""
      repeat with w in windows
        try
          repeat with tb in tabs of w
            if URL of tb contains substr then set out to out & (URL of tb) & linefeed
          end repeat
        end try
      end repeat
      return out
    else if cmd is "close" then
      set closed_n to 0
      repeat 10 times
        set found to false
        repeat with w in windows
          try
            set idx to 0
            repeat with tb in tabs of w
              set idx to idx + 1
              if URL of tb contains substr then
                close (tab idx of w)
                set closed_n to closed_n + 1
                set found to true
                exit repeat
              end if
            end repeat
          end try
        end repeat
        if not found then exit repeat
      end repeat
      return "closed:" & closed_n
    else if cmd is "js" then
      set jsCode to read (POSIX file jsfile) as «class utf8»
      if myTab is missing value then
        tell front window
          set myTab to make new tab with properties {URL:substr}
          set current tab to myTab
        end tell
        repeat 20 times
          delay 1
          try
            set loadState to do JavaScript "String(document.readyState)" in myTab
            if loadState is "complete" then exit repeat
          end try
        end repeat
      end if
      try
        set isComplete to do JavaScript "String(document.readyState)" in myTab
      on error
        set isComplete to ""
      end try
      if isComplete is not "complete" then
        do JavaScript "location.reload()" in myTab
        repeat 20 times
          delay 1
          set loadState to do JavaScript "String(document.readyState)" in myTab
          if loadState is "complete" then exit repeat
        end repeat
      end if
      delay 2
      return do JavaScript jsCode in myTab
    end if
    return "unknown cmd"
  end tell
end run
AS
