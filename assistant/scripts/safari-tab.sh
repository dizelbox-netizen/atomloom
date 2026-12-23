#!/usr/bin/env bash
# safari-tab.sh — единый механизм работы с вкладкой Safari из агента.
# Дисциплина (поручение владельца 23.10, ретроспектива T216; переосмыслено
# в T3689, 13.12): ОДНО окно агента на сессию, новые страницы подгружаются
# В НЕГО (nav), а не плодят новые окна. Окно ищется по реестру id
# (state/runtime/safari-agent-registry/<slug>.id) — матч по URL хрупок:
# после сбоя загрузки URL вкладки становится safari-resource:/ErrorPage.html
# и перестаёт совпадать с ключом (первопричина «десятков окон», T3685).
# T4289 (22.12): окно агента создаётся СКРЫТЫМ (visible=false) — не мелькает
# поверх работы владельца и не перехватывает фокус (фокус возвращается
# прежнему приложению); fallback — миниатюризация, если set visible упал.
#
# Использование:
#   safari-tab.sh nav <key> <url> <slug>    # открыть/навигировать ОКНО
#                                           # агента на url (одно окно на key)
#   safari-tab.sh js <key> <file-with-js> <slug>
#                                           # выполнить JS в окне (создать
#                                           # при отсутствии; НЕ закрывает)
#   safari-tab.sh close <key> <slug>        # закрыть окна агента по ключу
#   safari-tab.sh list <key>                # список совпавших URL
#
# nav/js НЕ закрывают окно: вызывающий ОБЯЗАН вызвать `close` в конце работы
# (в т.ч. по ошибке/таймауту):  trap 'safari-tab.sh close "<key>" "<slug>"' EXIT
# Страховка: серверная уборка просроченных журнальных окон
# (safari-agent-windows-cleanup.sh) — журнал <expire> <winId> пишется при
# создании окна.
set -uo pipefail
CMD="${1:-}"; SUBSTR="${2:-}"; ARG3="${3:-}"; SLUG="${4:-}"
REGDIR="state/runtime/safari-agent-registry"
mkdir -p "$REGDIR" 2>/dev/null || true
# slug не задан (старый 2-3-арг вызов) — ключом служит хэш substr
[ -n "$SLUG" ] || SLUG="$(printf '%s' "$SUBSTR" | md5 -q | cut -c1-12)"
REG="$REGDIR/$SLUG.id"

osascript - "$CMD" "$SUBSTR" "$ARG3" "$REG" <<'AS' 2>&1
on readText(f)
	try
		return (do shell script "cat " & quoted form of f & " 2>/dev/null")
	on error
		return ""
	end try
end readText

on hideAgentWin(w)
	-- T4289: невидимое окно не мелькает и не копит Dock; JS работает и в
	-- невидимом окне. Если set visible упал молча (бывает на новых macOS) —
	-- откат к миниатюризации (старое поведение T445).
	tell application "Safari"
		try
			set visible of w to false
		end try
		try
			if (visible of w) then set miniaturized of w to true
		end try
	end tell
end hideAgentWin

on restoreFront(frontApp)
	-- T4289: если Safari перехватил фокус при создании окна — вернуть его
	-- приложению владельца.
	if frontApp is not "" and frontApp is not "Safari" then
		try
			tell application "System Events" to set frontmost of application process frontApp to true
		end try
	end if
end restoreFront

on run argv
	set cmd to item 1 of argv
	set substr to item 2 of argv
	set arg3 to item 3 of argv
	set regfile to item 4 of argv
	set regId to my readText(regfile)
	set winId to 0
	try
		set winId to regId as integer
	end try
	-- T4289: помним, чей фокус был до нас, чтобы вернуть его, если Safari
	-- перехватит фокус при создании окна
	set frontApp to ""
	try
		tell application "System Events" to set frontApp to name of first application process whose frontmost is true
	end try
	tell application "Safari"
		-- 1) реестр: окно по id (переживает ErrorPage и смену URL)
		set agentWin to missing value
		if winId > 0 then
			try
				set agentWin to window id winId
			end try
		end if
		-- 2) fallback: окно, чья вкладка совпадает по URL — только скрытое/
		-- миниатюризированное. Фикс T4751: вкладка владельца с совпавшим
		-- URL (домен задачи) иначе попадает в окно агента и перезатирается.
		if agentWin is missing value then
			repeat with w in windows
				try
					set wHidden to false
					try
						set wHidden to (not (visible of w)) or (miniaturized of w)
					end try
					if wHidden then
						repeat with tb in tabs of w
							if URL of tb contains substr then
								set agentWin to w
								exit repeat
							end if
						end repeat
					end if
				end try
				if agentWin is not missing value then exit repeat
			end repeat
		end if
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
			-- по реестру. Фикс T4751 (23.12): Safari ПЕРЕИСПОЛЬЗУЕТ id окон —
			-- протухший id в реестре может указывать на свежее окно владельца.
			-- Закрываем по id ТОЛЬКО скрытое/миниатюризированное окно (свои
			-- окна агент всегда прячет). Совпадение URL вкладки признаком
			-- «своести» НЕ служит: у владельца может быть вкладка с тем же
			-- доменом, что ключ задачи. Иначе — только чистим реестр.
			if winId > 0 then
				set owned to false
				try
					set owned to (not (visible of window id winId)) or (miniaturized of window id winId)
				end try
				if owned then
					do shell script "rm -f " & quoted form of regfile
					try
						close (every window whose id is winId)
					end try
					-- T4289: фоновый Safari молча игнорирует close (проверено
					-- пробой 22.12) — если окно ещё живо: activate -> close ->
					-- вернуть фокус прежнему приложению
					set stillThere to false
					try
						set w to window id winId
						set stillThere to true
					end try
					if stillThere then
						try
							activate
							delay 0.2
							close (every window whose id is winId)
						end try
						my restoreFront(frontApp)
						set stillThere to false
						try
							set w to window id winId
							set stillThere to true
						end try
					end if
					if stillThere then
						-- зомби-окно (0 вкладок, safari-resource) закрыться не может —
						-- прячем от владельца (T3689): миниатюризация + невидимость
						try
							set miniaturized of window id winId to true
						end try
						try
							set visible of window id winId to false
						end try
						return "closed:" & closed_n & " hidden:1"
					end if
					set closed_n to closed_n + 1
				else
					-- id в реестре указывает не на наше окно — окно НЕ трогаем
					do shell script "rm -f " & quoted form of regfile
				end if
			end if
			-- по URL — ТОЛЬКО в скрытых/миниатюризированных окнах (окна агентов).
			-- Фикс T4751: раньше обходились ВСЕ окна, и вкладка владельца,
			-- совпавшая подстрокой ключа (домен задачи), закрывалась сама.
			repeat 10 times
				set found to false
				repeat with w in windows
					try
						set wHidden to false
						try
							set wHidden to (not (visible of w)) or (miniaturized of w)
						end try
						if wHidden then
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
						end if
					end try
				end repeat
				if not found then exit repeat
			end repeat
			return "closed:" & closed_n
		else if cmd is "nav" then
			set targetUrl to arg3
			if agentWin is missing value then
				-- T445: своё окно агента (не front window владельца);
				-- T4289: создаётся скрытым, фокус возвращается владельцу.
				set agentDoc to make new document
				-- T4289: опрос id с шагом 0.1с вместо delay 0.5 — окно скрыто
				-- через ~0.4с после создания (мелькание минимизировано)
				set newId to 0
				repeat 20 times
					delay 0.1
					try
						set newId to id of (first window whose its document is agentDoc)
						exit repeat
					end try
				end repeat
				set agentWin to window id newId
				-- T4289: скрыть окно СРАЗУ, до любых операций с вкладками
				my hideAgentWin(agentWin)
				my restoreFront(frontApp)
				-- 12.11: make new document оставляет пустую вкладку (favorites) —
				-- именно из неё растут «пустые окна»; агентская вкладка всегда в конце.
				try
					if (count of tabs of agentWin) > 1 then close (tab 1 of agentWin)
				end try
				do shell script "echo $(( $(date +%s) + 1800 )) " & newId & " >> state/logs/safari-agent-windows.log"
				do shell script "echo " & newId & " > " & quoted form of regfile
				set agentTab to tab (count of tabs of agentWin) of agentWin
				try
					set URL of agentTab to targetUrl
				end try
			else
				-- окно уже есть: навигируем ЕГО, новых окон не создаём (T3689)
				set agentTab to missing value
				try
					repeat with tb in tabs of agentWin
						if URL of tb contains substr then
							set agentTab to tb
							exit repeat
						end if
					end repeat
				end try
				if agentTab is missing value then
					-- ErrorPage/сменившийся URL: работаем с первой вкладкой окна
					set agentTab to tab 1 of agentWin
				end if
				set curUrl to ""
				try
					set curUrl to URL of agentTab as text
				end try
				if curUrl is not targetUrl then
					try
						set URL of agentTab to targetUrl
					end try
				end if
			end if
			-- ждём завершения загрузки (в т.ч. после nav)
			repeat 20 times
				delay 1
				try
					set loadState to do JavaScript "String(document.readyState)" in agentTab
					if loadState is "complete" then exit repeat
				end try
			end repeat
			delay 1
			set finUrl to ""
			try
				set finUrl to URL of agentTab as text
			end try
			return "NAV " & finUrl
		else if cmd is "js" then
			set jsCode to read (POSIX file arg3) as «class utf8»
			if agentWin is missing value then
				-- окна нет: создаём (та же дисциплина, что и nav)
				set agentDoc to make new document
				-- T4289: опрос id с шагом 0.1с вместо delay 0.5 — окно скрыто
				-- через ~0.4с после создания (мелькание минимизировано)
				set newId to 0
				repeat 20 times
					delay 0.1
					try
						set newId to id of (first window whose its document is agentDoc)
						exit repeat
					end try
				end repeat
				set agentWin to window id newId
				-- T4289: скрыть окно СРАЗУ, до операций с вкладками
				my hideAgentWin(agentWin)
				my restoreFront(frontApp)
				try
					if (count of tabs of agentWin) > 1 then close (tab 1 of agentWin)
				end try
				do shell script "echo $(( $(date +%s) + 1800 )) " & newId & " >> state/logs/safari-agent-windows.log"
				do shell script "echo " & newId & " > " & quoted form of regfile
				-- старый контракт: ключ является URL первой страницы
				if substr starts with "http" then
					try
						set URL of tab 1 of agentWin to substr
					end try
				end if
			end if
			-- вкладка: совпадающая по URL, иначе первая вкладка окна
			-- (реестр по id выживает после safari-resource:/ErrorPage.html)
			set agentTab to missing value
			repeat with tb in tabs of agentWin
				try
					if URL of tb contains substr then
						set agentTab to tb
						exit repeat
					end if
				end try
			end repeat
			if agentTab is missing value then set agentTab to tab 1 of agentWin
			try
				set isComplete to do JavaScript "String(document.readyState)" in agentTab
			on error
				set isComplete to ""
			end try
			if isComplete is not "complete" then
				do JavaScript "location.reload()" in agentTab
				repeat 20 times
					delay 1
					set loadState to do JavaScript "String(document.readyState)" in agentTab
					if loadState is "complete" then exit repeat
				end repeat
			end if
			delay 2
			return do JavaScript jsCode in agentTab
		end if
		return "unknown cmd"
	end tell
end run
AS
