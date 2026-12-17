"""Only the isolated research binary sees the new entry rules."""
from pathlib import Path
from protocol_overlay import replace


def install(src):
    fm=src/'internal/formulamarket'
    for name in ('reentry.go','reentry_test.go'):
        (fm/name).write_bytes(Path(__file__).with_name(name+'.txt').read_bytes())
    p=src/'research/2026-12-14-r758-entry-budget/budget.go.txt'
    c=replace(p.read_text(),'type ReplayEntryBudget struct {','type ReplayEntryBudget struct {\n Retry string `json:",omitempty"`')
    c=replace(c,'type ReplayEntryBudgetCounts struct {','type ReplayEntryBudgetCounts struct {\n Retry *retryCounts `json:",omitempty"`')
    p.write_text(replace(c,'return (p.Pullback==','return validRetryMode(p.Retry,p.Pullback) && (p.Pullback=='))
    p=src/'tools/formula_search/build.sh'
    c=replace(p.read_text(),'TestReplayProtection|','TestReplayRetry|TestReplayProtection|')
    p.write_text(replace(c,'Pullback: frozen.Pullback,','Pullback: frozen.Pullback, Retry: frozen.Retry,'))
    p=src/'research/2026-12-14-intraday-shared-account/replay.go'
    p.write_text(replace(p.read_text(),'type frozenSelection struct {','type frozenSelection struct {\n Retry string'))
    p=fm/'minute_screen.go'
    c=replace(p.read_text(),'type minuteAccount struct {','type minuteAccount struct {\n retry retryBook')
    c=replace(c,'account.probe.trace=b.counts.Trace','''account.probe.trace=b.counts.Trace
        if b.policy.Retry!="" && b.counts.Retry==nil {
            b.counts.Retry=&retryCounts{}
            account.retry=retryBook{mode:b.policy.Retry,counts:b.counts.Retry}
        }''')
    c=replace(c,'if expired,err:=a.expiredProtection','pullbackSale:=a.probe.pending.IsPositive()\n    if expired,err:=a.expiredProtection')
    c=replace(c,'a.closed++','a.closed++\n                a.retry.record(i.ticker,at,pullbackSale)')
    c=replace(c,'!held && !dueStructure &&','!held && !dueStructure && account.retry.counts==nil &&')
    c=replace(c,'first:=intradayEntries[0]','''first:=intradayEntries[0]
                    account.retry.decision(retryKey{chosen.ticker,chosenIntraday.number},at,chosenIntraday.structure!=nil)''')
    p.write_text(c)
    p=fm/'minute_intraday_selection.go'
    c=replace(p.read_text(),'candidate := minuteEntryEvaluation{signal: d, intradayRule: rule}', '''if !control && !a.retry.allow(retryKey{i.ticker,rule.number},at,d.Matched && d.Direction>=0 && d.Number>0,false){continue}
            candidate := minuteEntryEvaluation{signal: d, intradayRule: rule}''')
    c=replace(c,'side := float64(order.Side)','''side := float64(order.Side)
                if side>0 && !a.retry.allow(retryKey{i.ticker,rule.number},at,true,true){continue}''')
    for marker, stage, number in (
        ('d, err := rule.decide(input, false)', 'entry', 'rule.number'),
        ('d, err := a.intradayOwner.decide(input, true)', 'exit', 'a.intradayOwner.number'),
        ('order, err := a.structureEntry(rule, i.ticker, at, bars, opening, allowShort)', 'structure', 'rule.number'),
    ):
        c=replace(c,marker,marker+'\n if err!=nil { a.retry.missing(at,i.ticker,"'+stage+'",'+number+',err.Error()) }')
    c=replace(c,'observations.Unavailable += missed','''observations.Unavailable += missed
                if held { a.retry.missing(at,i.ticker,"daily",a.intradayOwner.number,"no daily frame")
                } else { for _,rule:=range view.spec.rules {
                    a.retry.missing(at,i.ticker,"daily",rule.number,"no daily frame")
                } }''')
    p.write_text(c)
