"""Only included in temporary offline builds. Never patch a running release."""
from pathlib import Path
from protocol_overlay import replace

TOOLS=Path(__file__).resolve().parent


def apply(code, daily):
    code=replace(code, 'type minuteAccount struct {','type minuteAccount struct {\n probe observedPullback')
    code=replace(code, 'i := a.active\n\topening := a.quantity == 0','''if expired,err:=a.expiredProtection(row,x);expired || err!=nil{return err}
    i := a.active
    opening := a.quantity == 0''')
    if daily:
        code=replace(code,'if dailyFormula && !dailyDecision && !fillDue {',
                     'if dailyFormula && !dailyDecision && !fillDue && (account.probe.trace==nil || account.quantity==0) {')
        code=replace(code, 'if dailyFormula && !dailyDecision || !account.orderAt.IsZero() {','''if dailyFormula && !dailyDecision && (!fillDue || account.studyChoice!=nil && account.studyChoice.chosen=="") && account.orderAt.IsZero() && account.probe.trace!=nil {
            if trigger,err:=account.protect(i,at,execution,exitDelay,p.SessionUntil,false); err!=nil {return MinuteScore{},err
            } else if trigger {account.orderAt=at.Add(exitDelay)}
        }
        if dailyFormula && !dailyDecision || !account.orderAt.IsZero() {''')
    eligible='held && account.probe.trace!=nil'
    if not daily:
        eligible+=' && account.structurePosition==nil'
    return replace(code, 'if chosen != nil {\n\t\t\tdelay := exitDelay', '''if '''+eligible+''' {
            if trigger,err:=account.protect(i,at,execution,exitDelay,p.SessionUntil,chosen!=nil);err!=nil{return MinuteScore{},err
            } else if trigger {chosen=account.active}
        }
        if chosen != nil {
            delay := exitDelay''')


def intervals(code):
    code=replace(code,'type intervalPoint struct {','type intervalPoint struct {\n Trace protectionTrace')
    code=replace(code,'type intervalGroup struct {','type intervalGroup struct {\n mode string')
    code=replace(code,'g := intervalGroup{slots: slots, minutes: minutes}', '''for _,mode:=range []string{"formula","market","limit"} {
                g := intervalGroup{mode:mode,slots: slots, minutes: minutes}''')
    code=replace(code,'groups = append(groups, g)','groups = append(groups, g)\n            }')
    code=replace(code,'a.studyChoice = &x','''a.studyChoice = &x
                row.Trace.Mode=g.mode
                a.probe.trace=&row.Trace''')
    code=replace(code,'a.studyChoice = nil','a.studyChoice = nil\n                a.probe.trace=nil')
    # A same-day sale is not another child buy.
    code=replace(code,'x.minutes == 1 || x.chosen == ""','x.minutes == 1 || x.chosen == "" || x.next == x.minutes')
    code=replace(code,'!a.orderAt.IsZero() && x.chosen != ""','!a.orderAt.IsZero() && x.chosen != "" && x.next < x.minutes && a.quantity == 0')
    return code


def intraday(src,archive):
    import shutil
    pkg=src/'internal/formulamarket'
    lock=Path('internal/proactive/profitlock')
    shutil.copytree(archive/lock,src/lock)
    for name in ['pullback.go','pullback_test.go']:
        shutil.copyfile(TOOLS/(name+'.txt'),pkg/name)
    p=src/'research/2026-12-14-r758-entry-budget/budget.go.txt'
    c=replace(p.read_text(),'type ReplayEntryBudget struct {','type ReplayEntryBudget struct {\n Pullback string `json:",omitempty"`')
    c=replace(c,'type ReplayEntryBudgetCounts struct {','type ReplayEntryBudgetCounts struct {\n Trace *protectionTrace `json:",omitempty"`')
    p.write_text(replace(c,'return validEntryStudy(p.StudyGate)', '''return (p.Pullback==""||p.Pullback=="limit"||p.Pullback=="market") && validEntryStudy(p.StudyGate)'''))
    p=src/'tools/formula_search/build.sh'
    c=replace(p.read_text(),'TestReplayEntryStudy|','TestReplayProtection|TestReplayEntryStudy|')
    p.write_text(replace(c,'StudyGate: frozen.StudyGate,','StudyGate: frozen.StudyGate, Pullback: frozen.Pullback,'))
    p=src/'research/2026-12-14-intraday-shared-account/replay.go'
    p.write_text(replace(p.read_text(),'type frozenSelection struct {','type frozenSelection struct {\n Pullback string'))
    p=pkg/'minute_screen.go'
    c=apply(p.read_text(),False)
    p.write_text(replace(c,'var intradayChecks MinuteFormulaObservations','''if !control && account.entryBudget!=nil {
        b:=account.entryBudget
        if b.counts.Trace==nil {
            mode:=b.policy.Pullback
            if mode=="" {mode="formula"}
            b.counts.Trace=&protectionTrace{Mode:mode}
        }
        account.probe.trace=b.counts.Trace
    }
    var intradayChecks MinuteFormulaObservations'''))
