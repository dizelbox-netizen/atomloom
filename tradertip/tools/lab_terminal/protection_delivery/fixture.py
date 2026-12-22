"""Reuse the synthetic account. Only transport messages and faults are added."""
from pathlib import Path
import subprocess

HERE=Path(__file__).resolve().parent
LOST=HERE.parent/'protection_lost'


def install(src):
    def sub(before,after):
        nonlocal text
        if text.count(before)!=1:
            raise ValueError(before)
        text=text.replace(before,after)
    text=(LOST/'venue.go.in').read_text()
    sub('if o.FilledShares != req.Shares || o.Price != req.Limit','if o.FilledShares<1 || o.FilledShares>req.Shares || o.FilledShares%lot!=0 || o.Price != req.Limit')
    sub('switch fault {\n\t\tcase "different_client":','''if o.FilledShares<req.Shares {
        v.State.LotsExecuted=int64(o.FilledShares/lot)
        v.State.Stages[0].Quantity=v.State.LotsExecuted
        v.State.ExecutionReportStatus=pb.OrderExecutionReportStatus_EXECUTION_REPORT_STATUS_PARTIALLYFILL
        if o.Status=="отменена" {v.State.ExecutionReportStatus=pb.OrderExecutionReportStatus_EXECUTION_REPORT_STATUS_CANCELLED}
    }
    switch fault {
    case "malformed-reject":
        v.State.ExecutionReportStatus=pb.OrderExecutionReportStatus_EXECUTION_REPORT_STATUS_REJECTED
    case "actual-reject":
        return &investgo.PostOrderResponse{PostOrderResponse:&pb.PostOrderResponse{
            OrderRequestId:req.RequestID,Figi:"test",Direction:q.Direction,OrderType:q.OrderType,
            LotsRequested:q.Quantity,ExecutionReportStatus:pb.OrderExecutionReportStatus_EXECUTION_REPORT_STATUS_REJECTED}},nil
    case "reuse":v.State.OrderId="previous-order"
    case "different_client":''')
    sub('if o.FilledShares<1', 'if fault!="actual-reject" && (o.FilledShares<1')
    sub('o.ID == "" {','o.ID == "") {')
    sub('v.State = &pb.OrderState{','if o.Commission==nil {zero:=0.;o.Commission=&zero}; v.State = &pb.OrderState{')
    sub('case "lag":','case "lag":')
    sub('case "changed_fee":','''case "newer":
        x.LotsExecuted++
        x.Stages[0].Quantity++
    case "changed_fee":''')
    venue=src/'internal/broker/delivery_fixture.go'
    venue.write_text(text+'\n'+(HERE/'native.go.in').read_text())
    f=src/'transition_test.go'
    text=f.read_text()
    extra='Posts,ByRequest,ByDay,ByExchange,Requotes int; Unresolved,DayTyped,LookupTyped bool'
    for kind in ('priorityRecord','priorityAccount'):
        token='type '+kind+' struct {'
        sub(token,token+'\n'+extra)
    sub('d.StopFilled = b.StopFilled','''d.StopFilled = b.StopFilled
      d.Posts,d.ByRequest,d.ByDay,d.ByExchange,d.Requotes=b.Posts,b.ByRequest,b.ByDay,b.ByExchange,b.Requotes
      d.Unresolved,d.DayTyped,d.LookupTyped=b.Unresolved,b.DayTyped,b.LookupTyped''')
    sub('b.DayReads++','''b.DayReads++
        if b.nativePair(){
            day,err:=b.pairClient().ReadSandboxDayOrders(ctx,through)
            b.DayTyped=err==nil && len(day.Rows)==2 && day.Rows[0].Order!=nil && day.Rows[1].Order!=nil &&
                day.Rows[0].Order.ExecutionType==broker.OrderTypeLimit && day.Rows[1].Order.ExecutionType==broker.OrderTypeLimit
            return day,err
        }''')
    sub('b.Lookups++','''b.Lookups++
        if b.nativePair() || b.mode=="point-only" {
           point,err:=b.pairClient().LookupSubmission(ctx,r)
           b.LookupTyped=(b.Lookups==1 || b.LookupTyped) && err==nil && point.Order.ExecutionType==broker.OrderTypeLimit
           return point,err
        }''')
    sub('return []broker.Order{b.Old}, nil','''if b.nativePair(){return b.pairClient().WorkingOrders()}
        return []broker.Order{b.Old}, nil''')
    sub('q, err := b.cashSandbox.Quote(ticker)','''q, err := b.cashSandbox.Quote(ticker)
      if b.phase=="signal" && b.active() && b.Lookups==2 {
          b.Requotes++
          switch b.mode {
          case "bid-fell": q.Bid=100.30
          case "bid-rose": q.Bid=100.68;q.Ask=100.69
          case "bid-thin": q.Book.BidLots=1
          case "bid-stale": q.At=q.At.Add(-16*time.Second)
          case "bid-clock": q.Book.RequestedAt=q.Book.RequestedAt.Add(-time.Second)
          case "bid-other": q.Book.InstrumentUID="different"
          case "bid-lot": q.Book.LotSize=5
          case "bid-error":return broker.Quote{},context.DeadlineExceeded
          case "bid-timeout":time.Sleep(16*time.Second)
          }
      }''')
    sub('case "lookup-late":','''case "lookup-slow":time.Sleep(13*time.Second)
        case "lookup-late":''')
    sub('b.Cancels++','''b.Cancels++
        if b.mode=="cancel-slow" {time.Sleep(16*time.Second)}''')
    sub('case "new-delay", "new-expire":','''case "new-delay", "new-expire":
    case "new-wire-actual-reject": b.Replacement.Status=broker.StatusRejected
    case "new-wire-fill":b.advanceNew(b.quantity)''')
    sub('b.t.Fatal("unknown replacement mode")','''if !strings.HasPrefix(b.mode,"new-wire-"){b.t.Fatal("unknown replacement mode")}
        b.advanceNew(2)
        if b.mode=="new-wire-cancel" {b.Replacement.Status="отменена"}''')
    sub('if b.phase != "later" || !b.replacementActive() {','''if b.Unresolved {return}
    if b.phase != "later" || !b.replacementActive() {''')
    sub('lost := b.mode == "new-lost" && b.Orders == 3','''rejected:=b.mode=="new-wire-actual-reject" && b.Orders==3
    lost:=b.mode=="new-lost" && b.Orders==3 || b.Unresolved && !rejected''')
    sub('pos.Qty != 5 || d.Qty != 0 || d.NewFilled != 5','pos.Qty != 5 || d.Qty+d.NewFilled!=5 || d.NewFilled<=0')
    sub('z.BrokerOrderID != "exchange-"+r.ID','''(rejected && i==4 && z.BrokerOrderID!="" || (!rejected || i!=4) && z.BrokerOrderID != "exchange-"+r.ID)''')
    sub('if b.replacementActive() {\n\t\t\t\tif p.OrderID','''if b.replacementActive() {
                if lost {
                    if !d.Frozen || p.OrderID!=b.Replacement.ID || p.IsBuy || p.Filled!=2 || p.Shares!=5 || p.Price!=b.NewLimit {t.Fatal("unknown reservation")}
                    continue
                }
                if p.OrderID''')
    f.write_text(text+'\n'+(HERE/'dispatch.go.in').read_text())
    subprocess.run(['gofmt','-w',str(f),str(venue)],cwd=src,check=True)
