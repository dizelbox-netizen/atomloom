"""Offline derivative with a durable notification. No new trading permission."""
from pathlib import Path
from runpy import run_path
import difflib
import json
import subprocess
import sys

HERE=Path(__file__).resolve().parent
bench=run_path(str(HERE/'bench.py'))
previous,base,prev,stage,ensure,source_id,DOC=(bench[k] for k in ('previous','base','prev','stage','ensure','source_id','DOC'))


def prepare(w):
    src=stage.stage(w/'review')
    ensure(source_id(prev['inventory'](src))==stage.SOURCE,'source')
    previous['candidate'](src)
    patch=(w/'rebind.patch').read_bytes()
    ensure(patch==(DOC/'rebind.patch').read_bytes(),'rebind patch')
    subprocess.run(['git','apply','--whitespace=error','-'],input=patch,cwd=src,check=True)
    original=prev['inventory'](src)
    ensure(source_id(original)==json.loads((DOC/'checks.json').read_bytes())['source'],'bound source')
    before={'engine_formula_review.go':''}
    (src/'engine_formula_review.go').write_bytes((HERE/'review.go.in').read_bytes())

    def edit(name,old,new):
        f=src/name
        text=f.read_text()
        before.setdefault(name,text)
        ensure(text.count(old)==1,name+' target')
        f.write_text(text.replace(old,new))

    edit('engine_ledger.go','type ledgerPos struct {','type ledgerPos struct {\n formulaReview formulaReminder')
    edit('engine_runtime_settings.go','e.RestoreState()','e.RestoreState()\n e.restoreReminders()')
    edit('engine_position_reference.go','validSnapshot := snapshot.Validate(now) == nil','''validSnapshot := snapshot.Validate(now) == nil
    account:=""
    if validSnapshot && snapshot.AccountID!="" && adaptiveSourceHash([]byte(snapshot.AccountID))==submissionAccountSHA256(e.br) {
        account=adaptiveSourceHash([]byte(snapshot.AccountID))
    }''')
    edit('engine_position_reference.go','view.Exit = e.positionExitViewLocked(p, view.Reference != "", in)',
         '''view.Exit = e.positionExitViewLocked(p, view.Reference != "", in)
        } else if view.Reference!="" && account!="" {
            view.Exit=e.formulaReviewLocked(account,p.Ticker,local)''')
    edit('engine_position_reference.go','if v.Life == math.MaxUint64 {','''if p:=e.ledger[ticker]; p!=nil { p.formulaReview=formulaReminder{} }
        if v.Life == math.MaxUint64 {''')
    edit('engine_orders.go','if skip, err := e.prepareFormulaRepriceSerial(ctx, &a);','''defer func(ticker string,plan *formulaReprice){e.attachReminder(ticker,plan.review)}(a.Ticker,a.formulaReprice)
        if skip, err := e.prepareFormulaRepriceSerial(ctx, &a);''')
    f='engine_formula_reprice.go'
    edit(f,'"tradertip/internal/broker"','"tradertip/internal/broker"\n "tradertip/internal/researchstore"')
    edit(f,'type formulaReprice struct {','type formulaReprice struct {\n review formulaReminder')
    edit(f,'&formulaReprice{w, w.OrderID, p.entryDecision.ID, w.PositionLifeID != life}',
         '&formulaReprice{order:w, orderID:w.OrderID, entryID:p.entryDecision.ID, restored:w.PositionLifeID != life}')
    edit(f,'e.mu.Lock()\n\tp, w := e.formulaRepriceTargetLocked(*a, a.reductionBook)',
         '''account:=submissionAccountSHA256(e.br)
    e.mu.Lock()
    reminder:=e.reminderLocked(account,a.Ticker)
    p, w := e.formulaRepriceTargetLocked(*a, a.reductionBook)''')
    edit(f,'if err := e.cancelOrderSerialContext(ctx, w,','''if reminder.digest=="" || researchstore.ReplaceCheckpoint(reminder.file,[]byte(reminder.digest))!=nil {
        return false,fmt.Errorf("не удалось сохранить напоминание о выходе по формуле")
    }
    if ctx.Err()!=nil || account!=submissionAccountSHA256(e.br) {return false,positionReferenceError()}
    e.mu.Lock()
    p,w=e.formulaRepriceTargetLocked(*a,a.reductionBook)
    valid=w!=nil && w==plan.order && w.OrderID==plan.orderID && p.entryDecision.ID==plan.entryID &&
        e.reminderLocked(account,a.Ticker)==reminder && e.checkPositionActionLocked(*a)==nil &&
        e.checkAccountingUncertaintyLocked(a.Ticker)==nil
    e.mu.Unlock()
    if !valid {return false,positionReferenceError()}
    plan.review=reminder
    if err := e.cancelOrderSerialContext(ctx, w,''')
    ui='webui/assets/position_protection.js'
    edit(ui,'if (!exit) return "";','''if (!exit) return "";
    if (current && exit.state === "review" && Number.isSafeInteger(exit.remaining) && exit.remaining > 0) {
      return '<small class="d-block text-warning-emphasis position-exit">' +
        escape("Выход по формуле не завершён · осталось " + exit.remaining + " шт.") +
        (exit.reason ? '<span class="d-block">' + escape(exit.reason) + '</span>' : "") + '</small>';
    }''')
    edit('webui/assets/profit_watch.js','if(verified&&lock?.state==="off")','''if(verified && view?.exit?.state==="review"){
      const x=view.exit;
      const confirmed=Number.isSafeInteger(x.remaining)&&x.remaining>0&&x.remaining===p.qty;
      const message=confirmed?"Выход по формуле не завершён · осталось "+x.remaining+" шт.":"Выход требует сверки";
      return '<article><strong>'+esc(p.ticker)+'</strong><div class="pw-action text-warning-emphasis">'+
        esc(message)+'</div>'+(confirmed&&x.reason?'<small>'+esc(x.reason)+'</small>':"")+'</article>';
    }
    if(verified&&lock?.state==="off")''')
    subprocess.run(['gofmt','-w',*(n for n in before if n.endswith('.go'))],cwd=src,check=True)
    now=prev['inventory'](src)
    ensure({f for f in now if original.get(f)!=now[f]}==set(before),'source drift')
    changes=''.join(''.join(difflib.unified_diff(data.splitlines(True),(src/f).read_text().splitlines(True),
             'a/'+f if data else '/dev/null','b/'+f)) for f,data in before.items())
    (w/'review.patch').write_text(changes)
    code=prev['compile_program'](src,base['env'](),w/'review.dashboard')
    ensure(code!=(w/'bound/code').read_text(),'identical dashboard')
    (src.parent/'code').write_text(code)
    (src.parent/'inventory').write_text(source_id(now))
    print('Версия с предупреждением собрана.',flush=True)


if __name__=='__main__':
    prepare(base['workspace']())
