"""Add the same M5 decision to an isolated shared-account replay, preserving the execution model."""
from pathlib import Path
import sys
def change(s,a,b):
    if s.count(a)!=1: raise ValueError(a)
    return s.replace(a,b)
path=Path(sys.argv[1])/'minute_screen.go'
s=path.read_text()
s=change(s,'import (','import (\n  "tradertip/internal/proactive/profitlock"')
s=change(s,'type minuteAccount struct {','type minuteAccount struct {\n    guardPeak float64')
s=change(s,'a.peakNetReturn = math.Inf(-1)','a.peakNetReturn = math.Inf(-1)\n a.guardPeak = math.Inf(-1)')
anchor='if chosen != nil {\n\t\t\tdelay := exitDelay'
s=change(s,anchor,'''// Secondary exit only. Orders still consume future minute volume and
        // pay scenario costs. No additional entry, skip, or intrabar high.
        if chosen==nil && held && !control && !account.short && account.intradayOwner!=nil &&
          account.intradayOwner.structure==nil && !account.active.noTrades &&
          minute%5==0 && i>=4 && at.After(account.opened) {
            rows:=account.active.rows
            valid:=true
            for k:=0;k<5;k++ {
                r:=rows[i-k]
                valid = valid && r.Begin.Equal(at.Add(-time.Duration(k+1)*time.Minute)) && r.Close>0
            }
            if valid {
                mark,issue:=execution.price(account.active.tick, rows[i].Close, false)
                if issue!=nil {return MinuteScore{},issue}
                value:=execution.netReturn(account.openingPrice,account.openingCostPerShare,mark,false)
                account.guardPeak=max(account.guardPeak,value)
                if profitlock.Check(account.guardPeak,value)==profitlock.Triggered {
                    chosen=account.active
                }
            }
        }
        '''+anchor)
path.write_text(s)
