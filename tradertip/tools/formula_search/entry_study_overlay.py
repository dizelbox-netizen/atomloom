"""Intercept only the flat account's candidates in the temporary research overlay."""
from pathlib import Path
from protocol_overlay import replace


def patch_source(src):
    tools = src/'tools/formula_search'
    dest = src/'internal/formulamarket'
    for name in ('entry_study.go','entry_study_test.go'):
        (dest/name).write_bytes(Path(__file__).with_name(name+'.txt').read_bytes())
    p = src/'research/2026-12-14-r758-entry-budget/budget.go.txt'
    code = replace(p.read_text(),'type ReplayEntryBudget struct {',
                   'type ReplayEntryBudget struct {\n    StudyGate string `json:",omitempty"`')
    code = replace(code,'type ReplayEntryBudgetCounts struct {',
                   'type ReplayEntryBudgetCounts struct {\n    Study *entryStudyStats')
    code = replace(code,'return p.DailyLossFraction >= 0','return validEntryStudy(p.StudyGate) && p.DailyLossFraction >= 0')
    p.write_text(code)
    p = tools/'build.sh'
    code = replace(p.read_text(),'TestReplayWindow|TestReplayRevisionOrder','TestReplayEntryStudy|TestReplayWindow|TestReplayRevisionOrder')
    code = replace(code,'opts.budget = &formulamarket.ReplayEntryBudget{DailyLossFraction:',
                   'opts.budget = &formulamarket.ReplayEntryBudget{StudyGate: frozen.StudyGate, DailyLossFraction:')
    p.write_text(code)
    p = src/'research/2026-12-14-intraday-shared-account/replay.go'
    p.write_text(replace(p.read_text(),'type frozenSelection struct {','type frozenSelection struct {\n    StudyGate string'))
    p = dest/'minute_intraday_selection.go'
    code = replace(p.read_text(),'type minuteIntradayCandidate struct {',
                   'type minuteIntradayCandidate struct {\n    votes entryVotes\n    context entryContext')
    code = replace(code,'var observations MinuteFormulaObservations',
                   'var observations MinuteFormulaObservations\n    var votes entryVotes')
    code = replace(code,'case candidate.signal.Matched && candidate.signal.Direction >= 0:',
                   '''case candidate.signal.Matched && candidate.signal.Direction >= 0:
                if !control {votes.add(view.spec.minutes,candidate.signal.Number)}''')
    code = replace(code,'if side > 0 && candidate.preferredIntraday(long, 1) {',
                   '''if side > 0 {votes.add(rule.formula.Minutes(),side)}
                if side > 0 && candidate.preferredIntraday(long, 1) {''')
    code = replace(code,'chosen.intraday = observations','chosen.votes = votes\n    chosen.intraday = observations')
    p.write_text(code)
    p = dest/'minute_screen.go'
    code = replace(p.read_text(),'type minuteEntryEvaluation struct {',
                   'type minuteEntryEvaluation struct {\n    votes entryVotes')
    code = replace(code,'intradayEntries = append(intradayEntries, minuteIntradayCandidate{','''var context entryContext
                    if !control && account.entryBudget!=nil {
                        context = observedEntryContext(instrument.rows[:i+1:i+1], at)
                        if account.entryBudget.counts.Study==nil {account.entryBudget.counts.Study=&entryStudyStats{}}
                        study := account.entryBudget.counts.Study
                        study.Candidates++
                        if !context.accept(account.entryBudget.policy.StudyGate, evaluation.votes) {
                            study.Rejected++
                            continue
                        }
                    }
                    intradayEntries = append(intradayEntries, minuteIntradayCandidate{
                        context:context, votes:evaluation.votes,''')
    # The budget overlay inserts the admission check just before this marker.
    # Use a different marker so the trace counts only admitted attempts.
    code = replace(code,'account.intradayOwner = chosenIntraday','''account.intradayOwner = chosenIntraday
                if !control && chosenIntraday!=nil && account.entryBudget!=nil {
                    first:=intradayEntries[0]
                    study:=account.entryBudget.counts.Study
                    study.Orders=append(study.Orders,entryObservation{At:at,Ticker:chosen.ticker,Number:chosenIntraday.number,
                        EligibleTickers:len(intradayEntries),Votes:first.votes,Context:first.context})
                }''')
    p.write_text(code)
    record_base_costs(src)


def record_base_costs(src):
    # Reuse the same scorer for normal and doubled costs. Never scale net P/L
    # by a constant: different executions can change the next chosen signal.
    p = src/'research/2026-12-14-intraday-shared-account/replay.go'
    code = replace(p.read_text(),'type runResult struct {','''type runResult struct {
        BaseFills []formulamarket.MinutePortfolioFill
        BaseFormula,BaseControl armResult''')
    code = replace(code,'request.TraceFill = func(fill formulamarket.MinutePortfolioFill) {','''
    baseBooks:=map[string]*closedTradeBook{"formula":newClosedTradeBook(),"unconditional":newClosedTradeBook()}
    var baseFills []formulamarket.MinutePortfolioFill
    request.TraceFill = func(fill formulamarket.MinutePortfolioFill) {
        if fill.Scenario=="base" {
            baseBooks[fill.Arm].record(fill)
            if fill.Arm=="formula" {baseFills=append(baseFills,fill)}
        }''')
    code = replace(code,'return runResult{Period: period,','''baseFormula,err:=scoreArm(report,"formula",baseBooks["formula"],"base")
    if err!=nil {return runResult{},err}
    baseControl,err:=scoreArm(report,"unconditional",baseBooks["unconditional"],"base")
    if err!=nil {return runResult{},err}
    return runResult{Period: period, BaseFormula:baseFormula,BaseControl:baseControl,BaseFills:baseFills,''')
    for name in ('formula','unconditional'):
        marker='scoreArm(report, "'+name+'", books["'+name+'"])'
        code=replace(code,marker,marker[:-1]+',doubleCosts)')
    code=replace(code,'arm string, book *closedTradeBook) (armResult, error)', 'arm string, book *closedTradeBook, scenario string) (armResult, error)')
    for marker in ('report.Totals[doubleCosts][arm]','day.Stressed[doubleCosts]','report.Days, total, doubleCosts, arm,'):
        code=replace(code,marker,marker.replace('doubleCosts','scenario'))
    p.write_text(code)
