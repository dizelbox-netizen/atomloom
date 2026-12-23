"""Independent integer paper ledger oracle, synthetic saved bars only."""
import copy, hashlib, json, random, subprocess, sys, tempfile
from pathlib import Path

cli=Path(sys.argv[1]).resolve()
assert hashlib.sha256(cli.read_bytes()).hexdigest()==sys.argv[2]
here=Path(__file__).resolve().parent
LIMIT=10**12

def oracle(inp):
    wealth=inp["initial_wealth"]
    entry,exit=inp["entry_cost"],inp["exit_cost"]
    if not (0<=wealth<=LIMIT and 0<=entry<=LIMIT and 0<=exit<=LIMIT and len(inp["bars"])<=64):
        raise ValueError("settings")
    initial=dict(seen=False,prev_end=0,prior_signal=False,max_drawdown=0,position_before=0,position_after=0,
                 wealth=wealth,peak=wealth,entry_cost=entry,exit_cost=exit)
    peak=wealth;max_dd=0;previous=None;ledger=[]
    for bar in inp["bars"]:
        if set(bar)!={"start","end","open","high","low","close"} or any(type(v) is not int for v in bar.values()):
            raise ValueError("shape")
        start,end,opening,high,low,closing=(bar[k] for k in ("start","end","open","high","low","close"))
        if not (start<end and -LIMIT<=low<=opening<=high<=LIMIT and low<=closing<=high):
            raise ValueError("bar")
        if previous and start<previous["end"]:raise ValueError("overlap")
        signal=bool(previous and previous["close"]>previous["open"])
        contiguous=bool(previous and start==previous["end"])
        trade=int(contiguous and signal)
        reserve=(max(opening,0)+entry+exit)*trade
        if trade and wealth<reserve:raise ValueError("capital")
        reason="first_observation" if previous is None else "gap_no_fill" if not contiguous else "prior_bullish" if trade else "prior_not_bullish"
        gross=(closing-opening)*trade;fee=(entry+exit)*trade;net=gross-fee
        wealth+=net;peak=max(peak,wealth);dd=peak-wealth;max_dd=max(max_dd,dd)
        ledger.append(dict(initial,bar=bar,decision_signal=signal,eligible=contiguous,units_during=trade,
            reason=reason,gross_delta=gross,cost=fee,net_delta=net,wealth=wealth,peak=peak,drawdown=dd,max_drawdown=max_dd,
            seen=True,prev_end=end,prior_signal=closing>opening,capital_required=reserve))
        previous=bar
    return dict(initial_state=initial,ledger=ledger)

def bar(start,end,op,cl):
    return dict(start=start,end=end,open=op,high=max(op,cl),low=min(op,cl),close=cl)

def input_for(rows,wealth=10**9,entry=2,exit=1):
    return dict(bars=rows,initial_wealth=wealth,entry_cost=entry,exit_cost=exit)

with tempfile.TemporaryDirectory(prefix="paper-bar-proof-") as tmp:
    root=Path(tmp)
    source=here/"flow.loom"
    def call(*args):
        return subprocess.run([str(cli),*map(str,args)],capture_output=True,timeout=30)
    c=call("compile-text",source);assert c.returncode==0 and not c.stderr,c.stderr
    compiled=root/"flow.json";compiled.write_bytes(c.stdout)
    assert c.stdout==(here/"flow.loom.json").read_bytes(),"canonical formula drift"
    exact=refusals=0
    def check(inp,reject=False):
        i=root/"input.json";i.write_text(json.dumps(inp,separators=(",",":")),encoding="utf8")
        a,b=call("run-text",source,"--input",i),call("run",compiled,"--input",i)
        if reject:
            try:oracle(inp)
            except ValueError:pass
            else:raise AssertionError("oracle accepted invalid fixture")
            assert a.returncode and b.returncode and not a.stdout and not b.stdout and a.stderr==b.stderr,(a.stdout,a.stderr,b.stderr)
            return None
        want=oracle(inp)
        assert a.returncode==b.returncode==0 and not a.stderr and not b.stderr and a.stdout==b.stdout and json.loads(a.stdout)==want,(a.stdout,a.stderr,b.stderr)
        return want

    saved=json.loads((here/"input.json").read_text())
    result=check(saved);exact+=1
    assert result==json.loads((here/"expected.json").read_text())
    assert [r["wealth"] for r in result["ledger"]]==[1000,1005,996,996,996,997]
    assert [r["units_during"] for r in result["ledger"]]==[0,1,1,0,0,1]
    fixed=[
        input_for([]),
        input_for([bar(-10,-9,-1,1)],wealth=0,entry=0,exit=0),
        input_for([bar(-2,-1,0,1),bar(1,2,100,1000)],wealth=0,entry=0,exit=0),
        input_for([bar(-(2**63),-(2**63)+1,-LIMIT,-LIMIT+1),bar(-(2**63)+1,-(2**63)+2,-LIMIT,LIMIT),
                   bar(2**63-3,2**63-2,LIMIT,LIMIT-1),bar(2**63-2,2**63-1,-LIMIT,-LIMIT+1)],wealth=LIMIT,entry=0,exit=0),
        input_for([bar(i,i+1,-1,0) for i in range(64)],wealth=0,entry=0,exit=0),
        input_for([bar(0,1,0,1),bar(1,2,10,-10),bar(2,3,1,2)],wealth=10,entry=0,exit=0),
    ]
    for inp in fixed:check(inp);exact+=1
    prefix=input_for([bar(0,1,1,2),bar(1,2,3,4)],wealth=100)
    altered=copy.deepcopy(prefix);altered["bars"][1]=bar(1,2,3,-5)
    a,b=check(prefix),check(altered);exact+=2
    assert a["ledger"][0]==b["ledger"][0]
    assert (a["ledger"][1]["units_during"],a["ledger"][1]["decision_signal"],a["ledger"][1]["reason"])==(b["ledger"][1]["units_during"],b["ledger"][1]["decision_signal"],b["ledger"][1]["reason"])
    rng=random.Random(1418)
    for _ in range(18):
        at=rng.randint(-100,100);rows=[]
        for j in range(rng.randint(2,15)):
            op,cl=rng.randint(-500,500),rng.randint(-500,500);end=at+rng.randint(1,4)
            rows.append(bar(at,end,op,cl));at=end+rng.choice([0,0,1,3])
        check(input_for(rows,wealth=100000,entry=rng.randrange(10),exit=rng.randrange(10)));exact+=1
    invalid=[
        input_for([bar(0,0,1,2)]),
        input_for([bar(1,3,1,2),bar(2,4,1,2)]),
        input_for([bar(5,6,1,2),bar(0,1,1,2)]),
        input_for([{**bar(0,1,1,2),"extra":0}]),
        input_for([{**bar(0,1,1,2),"open":True}]),
        input_for([{**bar(0,1,1,2),"high":1}]),
        input_for([{**bar(0,1,1,2),"low":2}]),
        input_for([bar(0,1,LIMIT,LIMIT+1)]),
        input_for([bar(0,1,-LIMIT-1,-LIMIT)]),
        input_for([],wealth=-1),
        input_for([],wealth=LIMIT+1),
        input_for([],entry=-1),
        input_for([],exit=LIMIT+1),
        input_for([bar(i,i+1,1,2) for i in range(65)]),
        input_for([bar(0,1,1,2),bar(1,2,100,110)],wealth=100,entry=1,exit=1),
        input_for([bar(0,1,1,2),bar(1,2,3,4),{**bar(2,3,1,2),"extra":0}]),
    ]
    for inp in invalid:check(inp,True);refusals+=1
    print(f"PASS {exact} exact independent integer ledgers + {refusals} whole refusals, both DSL")
