from pathlib import Path
import sys
src=Path(sys.argv[1]).resolve()
tools=Path(__file__).resolve().parent
p=src/"web_research_queue_replay.go"
t=p.read_text()
def replace(a,b):
    global t
    if t.count(a)!=1:raise ValueError(a[:100])
    t=t.replace(a,b)
replace('historySessions := p.Execution.HistorySessions', '''termsDir := filepath.Join(panel, "terms")
    absencePin, noTrades, absenceErr := labhistory.CurrentMinuteNoTrades(termsDir)
    if absenceErr != nil && !errors.Is(absenceErr, os.ErrNotExist) {
        return labqueue.Result{State: "waiting_data", Message: "Недоступен реестр дат без торгов MOEX.", Cause: absenceErr}
    }
    absences := labHistoryAbsences{days:noTrades}
    splitPin, splitBasis, splitErr := labhistory.CurrentMinuteSplitBasis(termsDir)
    if splitErr == nil && compiled.Allows(splitBasis.Ticker) {
        absences.split = &splitBasis
    }
    historySessions, required := absences.extendedLimit(p.Execution, compiled)''')
replace('days, inputs, reserved := window.Days, window.Inputs, window.Reserved','''if required>0 && historySessions>p.Execution.HistorySessions {
        window,p.Execution.HistorySessions=absences.trim(window,compiled.Symbols(),p.Execution.HistorySessions,required)
    }
    days, inputs, reserved := window.Days, window.Inputs, window.Reserved''')
replace('termsDir := filepath.Join(panel, "terms")\n\tif pin, noTrades, err := labhistory.CurrentMinuteNoTrades(termsDir); err == nil {','if absenceErr == nil {')
replace('p.Execution.NoTradesSHA256 = pin','p.Execution.NoTradesSHA256 = absencePin')
replace('''} else if !errors.Is(err, os.ErrNotExist) {
		return labqueue.Result{State: "waiting_data", Message: "Недоступен реестр дат без торгов MOEX.", Cause: err}
	}''','}')
replace('if pin, basis, err := labhistory.CurrentMinuteSplitBasis(termsDir); err == nil && compiled.Allows(basis.Ticker) && inputs != nil {','if pin,basis:=splitPin,splitBasis; absences.split!=nil && inputs!=nil {')
p.write_text(t)
for name in ['web_research_warmup.go','web_research_warmup_test.go']:
    if (tools/(name+'.txt')).exists():(src/name).write_bytes((tools/(name+'.txt')).read_bytes())
