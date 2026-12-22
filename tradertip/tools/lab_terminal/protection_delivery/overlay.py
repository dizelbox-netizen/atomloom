"""Apply the adapter and order checks only after verifying the prior build."""
from pathlib import Path
import subprocess

HERE=Path(__file__).resolve().parent
LOST=HERE.parent/'protection_lost'


def install(src):
    before={}

    def edit(f,a,b):
        path=src/f
        text=path.read_text()
        before.setdefault(f,text)
        if text.count(a)!=1:
            raise ValueError(f+' target '+a[:55])
        path.write_text(text.replace(a,b))

    # The working-order query already exports order type. Preserve the same
    # wire type on both other routes, without inferring it from a price.
    pkg='internal/broker/'
    edit(pkg+'order_contract.go','return Order{ID: s.OrderId, Ticker: ticker,','''out:=Order{ID: s.OrderId, Ticker: ticker,''')
    edit(pkg+'order_contract.go','QuantityConvention: convention}, nil','''QuantityConvention: convention}
    switch s.OrderType {
    case pb.OrderType_ORDER_TYPE_LIMIT:out.ExecutionType=OrderTypeLimit
    case pb.OrderType_ORDER_TYPE_MARKET:out.ExecutionType=OrderTypeMarket
    }
    return out,nil''')

    # Reuse only the transport changes from the earlier loss experiment.
    for file in ('sandbox_day_orders','submission_lookup','tinkoff'):
        f=pkg+file+'.go'
        before[f]=(src/f).read_text()
    data=(LOST/'recovery.patch').read_text()
    patch=data[data.index('--- a/internal/broker/'):data.index('--- a/web_reconciliation.go')]
    subprocess.run(['git','apply','--whitespace=error','-'],input=patch.encode(),cwd=src,check=True)
    f=pkg+'sandbox_sale_recovery.go'
    before[f]=''
    module=(LOST/'recovery.go.in').read_text()
    module=module[:module.index('// ReadSandboxSaleEvidence')]+module[module.index('// WithSandboxSaleLookup'):]
    (src/f).write_text(module)
    edit(f,'// Both broker routes must independently return the very same final execution.',
         '// Both broker routes must independently return the same cumulative execution.')
    edit(f,'found.Order.Status != StatusFilled || found.Order.Commission == nil',
         'found.Order.ExecutionType!=OrderTypeLimit || found.Order.Commission == nil')
    edit(f,'found.Order.FilledShares != r.Shares','found.Order.FilledShares<=0 || found.Order.FilledShares>r.Shares')
    edit(f,'''row.OrderType != sent.OrderType || row.ExecutionReportStatus != pb.OrderExecutionReportStatus_EXECUTION_REPORT_STATUS_FILL ||
		row.LotsRequested != sent.Quantity || row.LotsExecuted != sent.Quantity ||
		!exactSandboxSale(row, r.Shares, ref.info.Lot, sent.Price) || account != t.accID''',
         '''row.OrderType != sent.OrderType || row.LotsRequested != sent.Quantity ||
            !confirmedSaleAmount(row,ref.info.Lot,sent.Price) || account != t.accID''')
    # No partial without a complete set of individually identified fills.
    # A rejected order cannot carry executions. Never turn it into a cancel.
    edit(f,'// The day reader has already validated', '''func confirmedSaleAmount(row *pb.OrderState,lot int,limit *pb.Quotation)bool{
        switch row.ExecutionReportStatus {
        case pb.OrderExecutionReportStatus_EXECUTION_REPORT_STATUS_FILL:
            if row.LotsExecuted!=row.LotsRequested{return false}
        case pb.OrderExecutionReportStatus_EXECUTION_REPORT_STATUS_PARTIALLYFILL,
             pb.OrderExecutionReportStatus_EXECUTION_REPORT_STATUS_CANCELLED:
            if row.LotsExecuted<=0 || row.LotsExecuted>=row.LotsRequested || len(row.Stages)==0 {return false}
        default:return false
        }
        qty,err:=checkedLotShares(row.LotsExecuted,lot)
        return err==nil && qty>0 && exactSandboxSale(row,qty,lot,limit)
    }

    // The day reader has already validated''')
    edit(f,'type sandboxSaleLookupKey struct{}','''type sandboxSaleLookupKey struct{}
    type precedingSaleKey struct{}
    func WithReplacementLookup(ctx context.Context, request OrderRequest, previous string) context.Context {
        if previous=="" || previous==request.RequestID {return ctx}
        return context.WithValue(WithSandboxSaleLookup(ctx,request),precedingSaleKey{},previous)
    }''')
    edit(f,'if row == nil || row.OrderRequestId', '''previous,_:=ctx.Value(precedingSaleKey{}).(string)
    if row == nil || row.OrderId==previous || row.OrderRequestId''')

    f='engine_formula_reprice.go'
    edit(f,'plan.review = reminder','''// A day and two point reads may consume much of the quote lifetime.
    // Sample the same instrument again after all slow checks and persistence.
    prior:=a.reductionBook
    requested:=time.Now()
    latest,err:=broker.ReadQuote(ctx,e.br,a.Ticker)
    now:=time.Now()
    if err!=nil || ctx.Err()!=nil || latest.TopOfBookIssue(a.Ticker,now)!="" ||
        !latest.Book.MatchReceipt(a.Ticker,requested,now) || latest.At.Before(prior.At) ||
        latest.Book.FIGI!=prior.Book.FIGI || latest.Book.InstrumentUID!=prior.Book.InstrumentUID ||
        latest.Book.LotSize!=prior.Book.LotSize || account!=submissionAccountSHA256(e.br){
        return false,fmt.Errorf("не подтверждён свежий спрос для замены защиты")
    }
    e.mu.Lock()
    p,w=e.formulaRepriceTargetLocked(*a,&latest)
    valid=w!=nil && w==plan.order && w.OrderID==plan.orderID && p.entryDecision.ID==plan.entryID &&
        e.reminderLocked(account,a.Ticker)==reminder && e.checkPositionActionLocked(*a)==nil &&
        e.checkAccountingUncertaintyLocked(a.Ticker)==nil
    e.mu.Unlock()
    if !valid || ctx.Err()!=nil || prior.TopOfBookIssue(a.Ticker,time.Now())!="" ||
        latest.TopOfBookIssue(a.Ticker,time.Now())!="" {return false,positionReferenceError()}
    a.reductionBook=&latest
    plan.review = reminder''')
    edit(f,'a.Shares = p.qty','''if a.reductionBook.TopOfBookIssue(a.Ticker,time.Now())!=""{
        return false,fmt.Errorf("истёк срок котировки после отмены, сверьте остаток")
    }
    a.Shares = p.qty''')

    f='engine_submission_guard.go'
    edit(f,'order, err = b.SubmitOrderContext(submitCtx, request)','''if plan:=a.formulaReprice; plan!=nil && e.sandboxFormulaMode() && e.cfg.SandboxLabProfitLock &&
           plan.review.digest!="" && plan.entryID!="" && a.automaticExecution && a.preserveLimit && a.reductionBook!=nil &&
           a.positionRequired && a.positionAccepted && a.PositionLifeID!="" && !a.Short && !a.Cover && !a.IsBuy &&
           a.Shares==heldBefore && a.Shares==request.Shares && a.Price==request.Limit &&
           a.decisionOrigin.ActionID!="" && validDecisionCorrelation(a.decisionOrigin) {
            submitCtx=broker.WithReplacementLookup(submitCtx,request,plan.orderID)
        }
        order, err = b.SubmitOrderContext(submitCtx, request)''')
    edit(f,'if err := e.checkAccountingOrderEvidence(a, basis, stage+"_end"); err != nil {','''if a.formulaReprice!=nil && (a.reductionBook==nil || a.reductionBook.TopOfBookIssue(a.Ticker,time.Now())!="" ||
            a.reductionBook.Bid<limit || !a.preserveLimit || limit<=0){
            return errors.New("устарела котировка перед повторной продажей по формуле")
        }
        if err := e.checkAccountingOrderEvidence(a, basis, stage+"_end"); err != nil {''')
    subprocess.run(['gofmt','-w',*before],cwd=src,check=True)
    return before
