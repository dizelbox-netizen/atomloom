"""Apply only to a newly verified, isolated r807 copy with the priority experiment."""
from pathlib import Path
import subprocess

HERE=Path(__file__).resolve().parent


def apply(src):
    def edit(file,edits):
        path=src/(file+'.go')
        text=path.read_text()
        for old,new in edits:
            if text.count(old)!=1:
                raise ValueError('different source: '+file)
            text=text.replace(old,new)
        path.write_text(text)
    edit('engine',[('type Action struct {','type Action struct {\n\tlabProtectionEntry string')])
    edit('engine_lab_profit_lock',[('preserveLimit: true, Reason: reason','preserveLimit: true, labProtectionEntry: decision, Reason: reason')])
    edit('engine_orders',[
        ('e.recordSellBenchmark(a, request, heldBeforeSubmission, receipt, guardAt, responseAt)',
         '''e.recordSellBenchmark(a, request, heldBeforeSubmission, receipt, guardAt, responseAt)
    if a.labProtectionEntry != "" && (st == statusWorking || st == statusPartial) {
        e.recordProtectionLink(a, request, receipt)
    }''')])
    edit('engine_formula_reprice',[
        ('orderID, entryID string','orderID, entryID string\n restored bool'),
        ('a.formulaReprice = &formulaReprice{w, w.OrderID, p.entryDecision.ID}', '''life:=e.positionLifeLocked(a.Ticker)
    if life=="" {return false}
    a.formulaReprice = &formulaReprice{w, w.OrderID, p.entryDecision.ID,w.PositionLifeID!=life}'''),
        ('a.PositionLifeID = w.PositionLifeID','a.PositionLifeID = life'),
        ('w.PositionLifeID != e.positionLifeLocked(a.Ticker) ||',''),
        ('w.Price > a.Price*(1+staleSellGap) ||','w.PositionLifeID == e.positionLifeLocked(a.Ticker) && w.Price > a.Price*(1+staleSellGap) ||'),
        ('plan := a.formulaReprice','''plan := a.formulaReprice
    if plan.restored && !e.verifyProtectionLink(ctx,*a) {
        return false,fmt.Errorf("cannot verify restored protective sale; keeping current order")
    }''')])
    # Do not fall through to legacy cancellation for a restored order that
    # failed eligibility (including a manual limit, missing bid or short book).
    edit('engine_cycle',[('skip, note := e.dedupeWorkingContext(ctx, a, pos[a.Ticker])',
        '''skip,note:=true,"ожидается сверка продажи после перезапуска"
                if !e.restoredFormulaConflict(*a) {
                    skip, note = e.dedupeWorkingContext(ctx, a, pos[a.Ticker])
                }''')])
    (src/'engine_protection_link.go').write_bytes((HERE/'link.go.in').read_bytes())
    files=['engine','engine_lab_profit_lock','engine_orders','engine_cycle','engine_formula_reprice','engine_protection_link']
    subprocess.run(['gofmt','-w',*(n+'.go' for n in files)],cwd=src,check=True)
    return files
