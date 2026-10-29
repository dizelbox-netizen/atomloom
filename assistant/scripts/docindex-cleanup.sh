#!/usr/bin/env bash
# docindex-cleanup.sh — закрыть вкладку краулера (маркер __docindex) в Safari.
set -uo pipefail
osascript <<'AS' 2>/dev/null
tell application "Safari"
  repeat with w in windows
    set ti to (count of tabs of w)
    repeat while ti > 0
      try
        if URL of tab ti of w contains "__docindex" then close tab ti of w
      end try
      set ti to ti - 1
    end repeat
  end repeat
end tell
AS
