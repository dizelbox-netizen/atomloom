"""On each full minute following a fill, consider the traded high then the final print."""
from pathlib import Path
import sys
p=Path(sys.argv[1])/'minute_screen.go'
s=p.read_text()
assert s.count('// Secondary exit only.')==1
a=s.index('// Secondary exit only.')
b=s.index('if chosen != nil {\n\t\t\tdelay := exitDelay',a)
s=s[:a]+'''if chosen==nil && held && !control && !account.short && account.intradayOwner!=nil &&
          account.intradayOwner.structure==nil && !account.active.noTrades && at.After(account.opened) {
            row:=account.active.rows[i]
            if row.Volume>0 && row.Close>0 && row.High>=row.Close && row.Begin.Equal(at.Add(-time.Minute)) && !row.Begin.Before(account.opened) {
                mark,issue:=execution.price(account.active.tick,row.Close,false)
                if issue!=nil {return MinuteScore{},issue}
                value:=execution.netReturn(account.openingPrice,account.openingCostPerShare,mark,false)
                account.guardPeak=max(account.guardPeak,row.High)
                if profitlock.Pullback(account.openingPrice.InexactFloat64(),account.guardPeak,row.Close,account.active.tick,value)==profitlock.Triggered {
                    chosen=account.active
                }
            }
        }
        '''+s[b:]
p.write_text(s)
