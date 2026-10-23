#!/usr/bin/env python3
"""Выполнить JS во фронт-вкладке Safari через osascript (мост server /api/bridge/exec).

Использование (не из песочницы! через /api/bridge/exec):
    python3 scripts/safari_js.py '<js>' [--url <url>] [--nav-delay <сек>] [--dump [N]]
    python3 scripts/safari_js.py '<js>' --url "<url>" --nav-delay 9 --dump 4000
"""
import json
import subprocess
import sys

def _read_js(argv):
    """JS: либо инлайн-аргумент (1-й), либо --file <путь>."""
    if "--file" in argv:
        p = argv[argv.index("--file") + 1]
        return open(p, encoding="utf-8").read().strip()
    # иначе: если первый аргумент не флаг — это инлайн JS
    if argv and not argv[0].startswith("--"):
        return argv[0]
    return "document.title"


JS = _read_js(sys.argv[1:])


def esc(s: str) -> str:
    """Экранировать строку для вставки в AppleScript-строку (внутри двойных кавычек)."""
    return s.replace("\\", "\\\\").replace('"', '\\"').replace("\n", "\\n")


def main() -> None:
    url = None
    nav_delay = 0
    dump = 0
    new_tab = False
    i = 1
    while i < len(sys.argv):
        a = sys.argv[i]
        if a == "--new-tab":
            new_tab = True
            i += 1
        elif a == "--file":
            i += 2  # путь JS уже прочитан в _read_js
        elif a == "--url" and i + 1 < len(sys.argv):
            url = sys.argv[i + 1]
            i += 2
        elif a == "--nav-delay" and i + 1 < len(sys.argv):
            nav_delay = int(sys.argv[i + 1])
            i += 2
        elif a == "--dump":
            dump = int(sys.argv[i + 1]) if i + 1 < len(sys.argv) and sys.argv[i + 1].isdigit() else 4000
            i += 2 if dump > 0 else 1
        else:
            i += 1

    # Вся логика внутри JS: JSON.stringify с title/url/r/text — чтобы не возиться
    # с конкатенацией строк на стороне AppleScript (там только один do JavaScript).
    js_all = (
        "JSON.stringify((function(){"
        "var r=\"\";"
        "try{r=(" + JS + ")}catch(e){r=\"ERR:\"+e.message}"
        "var obj={title:document.title,url:location.href,r:r};"
        + (("try{obj.text=document.body?document.body.innerText:''}catch(e){obj.text='ERR:'+e.message};"
            f"if(obj.text&&obj.text.length>{dump})obj.text=obj.text.substring(0,{dump});") if dump else "")
        + "return obj;"
        "})())"
    )

    activate_yandex = "--activate-yandex" in sys.argv
    activate_avito = "--activate-avito" in sys.argv
    lines = ["tell application \"Safari\""]
    if activate_yandex or activate_avito:
        # найти вкладку нужного сервиса и сделать её текущей в её окне;
        # приоритет — YC-вкладке со страницей /access (права доступа)
        primer = (
            '    if (URL of t) starts with "https://console.yandex.cloud" then'
            if activate_yandex else
            '    if (URL of t) contains "avito.ru" then'
        )
        lines.append("set done to false")
        lines.append("set bestTab to missing value")
        lines.append("set bestWin to missing value")
        lines.append("repeat with w in windows")
        lines.append("  repeat with t in tabs of w")
        lines.append(primer)
        lines.append("      if bestTab is missing value then")
        lines.append("        set bestTab to t")
        lines.append("        set bestWin to w")
        lines.append("      end if")
        if activate_yandex:
            lines.append('      if (URL of t) contains "/access" then')
            lines.append("        set bestTab to t")
            lines.append("        set bestWin to w")
            lines.append("      end if")
        lines.append("    end if")
        lines.append("  end repeat")
        lines.append("end repeat")
        lines.append("if bestTab is not missing value then")
        lines.append("  set current tab of bestWin to bestTab")
        lines.append("  set index of bestWin to 1")
        lines.append("end if")
        if url:
            lines.append(f'set URL of bestTab to "{esc(url)}"')
            if nav_delay:
                lines.append(f"delay {nav_delay}")
    elif url and new_tab:
        # новая вкладка в активном окне + сделать её текущей
        lines.append("if (count of windows) is 0 then")
        lines.append("    make new document")
        lines.append("end if")
        lines.append(
            f'set newTab to make new tab at end of tabs of front window'
        )
        lines.append(f'set URL of newTab to "{esc(url)}"')
        lines.append(f"set current tab of front window to newTab")
        if nav_delay:
            lines.append(f"delay {nav_delay}")
        # после навигации перечитываем front document (SPA может открыть вкладку сам)
        lines.append("set theDoc to front document")
    elif url:
        lines.append(f'set URL of front document to "{esc(url)}"')
        if nav_delay:
            lines.append(f"delay {nav_delay}")
    if activate_yandex or activate_avito:
        lines.append('set r to (do JavaScript "' + esc(js_all) + '" in bestTab)')
    else:
        lines.append('set r to (do JavaScript "' + esc(js_all) + '" in front document)')
    lines.append("return r")
    lines.append("end tell")
    script = "\n".join(lines)

    try:
        out = subprocess.run(["osascript", "-e", script],
                             capture_output=True, text=True, timeout=90)
    except subprocess.TimeoutExpired:
        print(json.dumps({"ok": False, "error": "osascript timeout"}))
        sys.exit(1)

    if out.returncode != 0:
        print(json.dumps({"ok": False, "error": out.stderr.strip() or out.stdout.strip()}))
        sys.exit(1)

    result = out.stdout.strip()
    try:
        data = json.loads(result)
    except json.JSONDecodeError:
        # osascript может вернуть что-то не-JSON — распечатаем сырое
        print(json.dumps({"ok": True, "raw": result}))
    else:
        print(json.dumps(data, ensure_ascii=False))


if __name__ == "__main__":
    main()
