"""Check real portfolio projections and the next independent emergency exit."""
import subprocess


def install(src):
    f=src/'transition_test.go'
    text=f.read_text()

    def sub(old,new):
        nonlocal text
        if text.count(old)!=1:
            raise ValueError(old)
        text=text.replace(old,new)

    sub('type priorityRecord struct {','type priorityRecord struct {\n Review,StopFilled int')
    sub('type priorityAccount struct {','type priorityAccount struct {\n StopFilled int')
    sub('if b.active() || b.Old.ID != "" && b.Verified == 0', '''if b.mode=="new-stop-expire" && b.phase=="check" {
        if b.active() || b.replacementActive() || b.NewQty!=2 || b.quantity!=3 || b.Orders!=3 || b.Verified==0 ||
            b.Replacement.Status!="отменена" || r.Limit!=0 || r.Shares!=3 || b.bid!=97.90 {b.t.Fatal("unsafe stop")}
        b.StopFilled=r.Shares
        b.Orders++
        return b.cashSandbox.SubmitOrder(r)
    }
    if b.active() || b.Old.ID != "" && b.Verified == 0''')
    sub('case "new-partial", "new-partial-expire":','case "new-partial", "new-partial-expire","new-stop-expire":')
    sub('case "missing-link":','''case "reminder-unwritable":
        if os.WriteFile(b.path+".formula-review",[]byte("blocked"),0600)!=nil {b.t.Fatal("failed to create obstacle")}
    case "missing-link":''')
    sub('add(10, 5, 100, 100, 100, 100)','''last:=100.0
        if phase=="check" && mode=="new-stop-expire" {last=97.90}
        add(10,5,100,100,last,last)''')
    if text.count('cycle(10, 100)')!=2:
        raise ValueError('cycle')
    text=text.replace('cycle(10, 100)','cycle(10,last)')
    sub('float64(d.NewFilled)*b.NewBid','float64(d.NewFilled)*b.NewBid+float64(b.StopFilled)*97.90')
    sub('d.Qty+d.NewFilled+d.OldFilled','d.Qty+d.NewFilled+d.OldFilled+b.StopFilled')
    sub('newReason := ""','''newReason := ""
    formulaRow:=len(rows)-1
    if b.StopFilled>0 {formulaRow=5}''')
    sub('} else if id != rows[len(rows)-1].BrokerOrderID || f.CumulativeShares != d.NewFilled {',
        '''} else if b.StopFilled>0 && id==rows[7].BrokerOrderID {
            if f.CumulativeShares!=3 || priorityReason(f.LastFillReason)!="stop" || rows[6].Request.Limit!=0 {t.Fatal("stop fill")}
            newReason="stop"
        } else if id != rows[formulaRow].BrokerOrderID || f.CumulativeShares != d.NewFilled {''')
    sub('newReason = priorityReason(f.LastFillReason)','''if b.StopFilled==0 {newReason = priorityReason(f.LastFillReason)
        } else if priorityReason(f.LastFillReason)!="formula" {t.Fatal("partial reason")}''')
    sub('d.LocalQty = pos.Qty','''d.LocalQty = pos.Qty
    d.StopFilled=b.StopFilled
    basis:=e.positionPublicationBasis()
    snap,err:=b.workflowTestBroker.AccountSnapshot()
    if err!=nil {t.Fatal("snapshot")}
    get:=func(s broker.AccountSnapshot) int {
      v:=e.publishPositionReferences(s,basis,time.Now())["SBER"]
      if v.Exit==nil || v.Exit.State!="review" {return 0}
      if v.Reference=="" || v.Exit.Remaining<=0 || v.Exit.Remaining!=d.Qty || v.Exit.Reason!="Проверьте заявки и исполнения у брокера." ||
          b.active() || b.replacementActive() || d.Frozen || d.Suspended { t.Fatal("misleading review") }
      return v.Exit.Remaining
    }
    d.Review=get(snap)
    if d.Review>0 {
      foreign:=snap;foreign.AccountID="other"
      stale:=snap; stale.RetrievedAt=stale.RetrievedAt.Add(-time.Hour)
      if get(foreign)!=0 || get(stale)!=0 {t.Fatal("account or TTL")}
      e.mu.Lock()
      p:=e.ledger["SBER"]
      original:=p.entryTime
      p.entryTime=original.Add(-time.Second)
      e.mu.Unlock()
      if get(snap)!=0 {t.Fatal("reused position")}
      e.mu.Lock()
      p.entryTime=original
      e.pending=append(e.pending,&PendingOrder{Ticker:"SBER",Status:statusProposed})
      e.mu.Unlock()
      if get(snap)!=0 { t.Fatal("pending proposal") }
      e.mu.Lock()
      e.pending=e.pending[:len(e.pending)-1]
      e.mu.Unlock()
      if get(snap)!=d.Review {t.Fatal("lost warning")}
    }''')
    f.write_text(text)
    subprocess.run(['gofmt','-w',f.name],cwd=src,check=True)
