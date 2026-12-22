"""Extend the pinned priority tests without editing either original fixture."""
from pathlib import Path
import subprocess

HERE=Path(__file__).resolve().parent

def install(src):
    text=(HERE.parent/'protection_priority/priority_test.go.in').read_text()
    def sub(a,b):
        nonlocal text
        if text.count(a)!=1:
            raise RuntimeError('fixture changed at '+a[:55])
        text=text.replace(a,b)
    sub('"tradertip/internal/trades"','"tradertip/internal/trades"\n "tradertip/internal/risk"')
    sub('type priorityAccount struct {','type priorityAccount struct {\n linkExchange')
    sub('b.Orders++\n\t\treturn b.cashSandbox.SubmitOrder(r)', '''b.Orders++
      b.BuyRequest=r
      b.BoughtAt=time.Now()
      o,err:=b.cashSandbox.SubmitOrder(r)
      b.Purchase=*o
      b.Purchase.ExecutionType=broker.OrderTypeLimit
      return o,err''')
    sub('b.requests = append(b.requests, r)','b.ProtectRequest=r; b.PlacedAt=time.Now(); b.requests = append(b.requests, r)')
    sub('b.NewQty, b.NewLimit, b.NewBid = r.Shares, r.Limit, b.bid', '''b.NewQty, b.NewLimit, b.NewBid = r.Shares, r.Limit, b.bid
        if strings.HasPrefix(b.mode,"new-") {return b.stageReplacement(r)}''')
    sub('func (b *priorityBroker) WorkingOrders() ([]broker.Order, error) {','''func (b *priorityBroker) WorkingOrders() ([]broker.Order, error) {
        if b.replacementActive(){return []broker.Order{b.Replacement},nil}''')
    sub('if id == "" || id != o.ID {','''if id!="" && id==b.Replacement.ID {
        x:=b.Replacement
        return &broker.OrderState{Status:x.Status,FilledShares:x.FilledShares,Price:x.FilledPrice,Commission:x.Commission},nil
    }
    if id == "" || id != o.ID {''')
    sub('type priorityRecord struct {','''type priorityRecord struct {
      DayReads,Lookups,Sent,LocalQty int
      Link,NewActive,MissingResponse bool''')
    sub('data, err := os.ReadFile(filepath.Join(dir, "events.jsonl"))','''d.DayReads,d.Lookups,d.Sent,d.NewActive=b.DayReads,b.Lookups,b.Orders,b.replacementActive()
    if b.Old.ID!="" {
      proof,err:=researchstore.ReadFile(e.protectionLinkPath(b.Old.ID),64)
      d.Link=err==nil && len(proof)==64
      if b.phase=="arm" && !d.Link {t.Fatal("unbound initial sale")}
    }
    data, err := os.ReadFile(filepath.Join(dir, "events.jsonl"))''')
    sub('pos := st.Ledger["SBER"]','''pos := st.Ledger["SBER"]
    d.LocalQty=pos.Qty
    lost:=b.mode=="new-lost" && b.Orders==3
    d.MissingResponse=lost
    if lost && (!d.Frozen || pos.Qty!=5 || d.Qty!=0 || d.NewFilled!=5 || d.OldFilled!=0){t.Fatal("lost response was not held")}
    ''')
    sub('pos.Qty != d.Qty || d.Qty > 0','!lost && pos.Qty != d.Qty || pos.Qty > 0')
    sub('if len(rows) != 2*b.Orders {','''if lost {
     if len(rows)!=5 || rows[4].Done || rows[4].Request==nil || rows[4].Request.Shares!=5 || rows[4].Request.Limit!=b.NewLimit ||
      rows[4].Request.IsBuy || !rows[4].BrokerBound || rows[4].DecisionActionID=="" {t.Fatal("unresolved intent")}
     rows=rows[:4]
    } else if len(rows) != 2*b.Orders {''')
    sub('working++\n\t\t\tif p.OrderID != b.Old.ID', '''working++
     if b.replacementActive() {
      if p.OrderID!=b.Replacement.ID || p.IsBuy || p.Filled!=b.NewQty || p.Shares!=b.Replacement.Shares || p.Price!=b.NewLimit ||
       p.CycleID!=rows[4].CycleID || p.DecisionActionID!=rows[4].DecisionActionID {t.Fatal("new reservation")}
      continue
     }
     if p.OrderID != b.Old.ID''')
    sub('(working == 1) != d.Active','(working == 1) != (d.Active || d.NewActive)')
    sub('if seen != 1 || sold != 5-d.Qty || !eq(notional, total) {','''if lost {total=0}
    if seen != 1 || sold != 5-pos.Qty || !eq(notional, total) {''')
    sub('(len(tradesList) == 1) != (d.Qty == 0)','(len(tradesList) == 1) != (pos.Qty == 0)')
    sub('if d.Qty == 0 {','if pos.Qty == 0 {')
    sub('startAccount := phase == "arm" || phase == "signal" && mode != "restart"','''cold:=strings.HasPrefix(mode,"cold-") || mode=="restart"
    mode=strings.TrimPrefix(mode,"cold-")
    startAccount:=phase=="arm" || phase=="signal" && !cold''')
    sub('if phase == "signal" {\n\t\t\tcycle(5, price)','''if phase == "signal" {
        undo:=b.beforeSignal(e)
        cycle(5, price)
        undo()''')
    sub('if phase == "later" && b.active() {','''b.delivery()
      if phase == "later" && b.active() {''')
    (src/'transition_test.go').write_text(text+'\n'+(HERE/'broker.go.in').read_text())
    subprocess.run(['gofmt','-w','transition_test.go'],cwd=src,check=True)
