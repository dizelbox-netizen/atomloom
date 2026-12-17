"""Require a fresh long signal from the same (rule, ticker) after a guard exit."""
import sys
from pathlib import Path
def change(s,a,b):
    if s.count(a)!=1: raise ValueError(a)
    return s.replace(a,b)
work=Path(sys.argv[1])
p=work/'minute_screen.go'
s=p.read_text()
s=change(s,'guardPeak float64','guardPeak float64\n guardWait map[*minuteIntradayRule]bool')
s=change(s,'profitlock.Triggered {','''profitlock.Triggered {
                    if account.guardWait==nil {account.guardWait=make(map[*minuteIntradayRule]bool)}
                    account.guardWait[account.intradayOwner]=true''')
# This state is private to the cost scenario. Never read a cached answer from a different account.
s=change(s,'cacheEntry := (account.intradayRoster == nil || !account.intradayRoster.limited) &&','cacheEntry := account.intradayRoster == nil &&')
p.write_text(s)
p=work/'minute_intraday_selection.go'
s=change(p.read_text(),'candidate := minuteEntryEvaluation{signal: d, intradayRule: rule}', '''if !control && a.guardWait[rule] {
                if !d.Matched || d.Direction<0 {delete(a.guardWait, rule)}
                continue
            }
            candidate := minuteEntryEvaluation{signal: d, intradayRule: rule}''')
p.write_text(s)
