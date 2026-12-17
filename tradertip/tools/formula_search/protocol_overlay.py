"""Instrument the offline simulator only. Preserve the baseline when no protocol is attached."""
import json
from pathlib import Path
import sys


def replace(source, old, new):
    if source.count(old) != 1:
        raise ValueError(f"unexpected replay source near {old!r}")
    return source.replace(old, new, 1)


def install(folder):
    root = Path.cwd() / "internal/formulamarket"
    overlay = json.loads((folder / "overlay.json").read_bytes())
    intraday = root / "minute_intraday_selection.go"
    code = intraday.read_text()
    code = replace(code, "type MinuteIntradayStrategy struct {", '''type MinuteIntradayStrategy struct {
    EntryWindows map[string]ReplayWindow `json:"entryWindows,omitempty"`''')
    code = replace(code, "type minuteIntradayRule struct {", """type minuteIntradayRule struct {
    window *ReplayWindow""")
    code = replace(code, "type minuteIntradayRoster struct {", """type minuteIntradayRoster struct {
    limited bool""")
    code = replace(code, "for _, item := range selection.Strategies {", """for _, item := range selection.Strategies {
        if err := item.checkWindows(q.Policy); err != nil { return nil,nil,nil,err }""")
    code = replace(code, "short: mode == \"long_short\", structure: plan}", """short: mode == "long_short", structure: plan}
            if w, ok := item.EntryWindows[ticker]; ok {
                rule.window = &w
                roster.limited = roster.limited || w.MaxEntries > 0
            }""")
    for orig in ("for _, rule := range view.spec.rules {",
                 "for _, rule := range a.intradayRoster.structural[i.ticker] {"):
        code = replace(code, orig, orig + "\n                if !a.windowAllows(rule, at) { continue }")
    code += (Path(__file__).parent / "protocol.go.txt").read_text()
    (folder / intraday.name).write_text(code)
    overlay["Replace"][str(intraday)] = str(folder / intraday.name)
    overlay["Replace"][str(root / "research_windows_test.go")] = str(Path(__file__).resolve().parent / "protocol_test.go.txt")
    (folder / "overlay.json").write_text(json.dumps(overlay))

    path = folder / "minute_screen.go"
    code = replace(path.read_text(), "type minuteAccount struct {", """type minuteAccount struct {
    windowEntries map[*minuteIntradayRule]int""")
    code = replace(code, "entryDelay, exitDelay := stress.lag, stress.lag", """clear(account.windowEntries)
    entryDelay, exitDelay := stress.lag, stress.lag""")
    # A cached winner from another cost scenario may already have filled in
    # this one. The immutable candle and underlying expression caches are safe.
    code = replace(code, "cacheEntry := !held && !dueStructure", """cacheEntry := (account.intradayRoster == nil || !account.intradayRoster.limited) && !held && !dueStructure""")
    code = replace(code, "a.entries++", "a.entries++\n                a.recordWindowFill()")
    path.write_text(code)
    path = folder / "replay.go"
    code = replace(path.read_text(), "type frozenSelection struct {", """type frozenSelection struct {
    StudyShortSession bool""")
    code = replace(code, "policy.AllowUnpricedOpen, policy.AllowEmptyWindow = true, true", """if frozen.StudyShortSession {
        policy.EntryUntil, policy.SessionUntil = 860, 868
    }
    policy.AllowUnpricedOpen, policy.AllowEmptyWindow = true, true""")
    path.write_text(code)


if __name__ == "__main__":
    install(Path(sys.argv[1]).resolve())
