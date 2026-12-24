from pathlib import Path
import hashlib,json,subprocess,sys
P=Path(__file__).resolve().parent
B=Path(sys.argv[1]).resolve()
assert hashlib.sha256(B.read_bytes()).hexdigest()==sys.argv[2]
def evaluate(rule,env):
 if isinstance(rule,int):return rule
 if isinstance(rule,str):return env[rule]
 op,a,b=rule;a=evaluate(a,env);b=evaluate(b,env)
 return {'greater':lambda:a>b,'less':lambda:a<b,'equal_int64':lambda:a==b,'and':lambda:a and b,'add':lambda:a+b,'multiply':lambda:a*b}[op]()
def oracle(rows,rule,fee,initial):
 prev=None;prior=False;wealth=peak=initial;maxdd=0;streak=0;hist={f'{f}{i}':0 for f in 'chlov' for i in range(1,5)};out=[]
 for b in rows:
  eligible=prev is not None and b['start']==prev;trade=eligible and prior and b['session_ok'];u=int(trade)
  env={**hist,**b,'checked_close':b['close']};nxt=eligible and b['session_ok'] and streak>=4 and b['volume']>0 and evaluate(rule,env)
  streak=streak+1 if eligible and b['session_ok'] else int(b['session_ok'])
  for f,k in zip('chlov',['close','high','low','open','volume']):
   for i in range(4,1,-1):hist[f+str(i)]=hist[f+str(i-1)]
   hist[f+'1']=b[k]
  gross=(b['close']-b['open'])*u;cost=2*fee*u;net=gross-cost;wealth+=net;peak=max(peak,wealth);dd=peak-wealth;maxdd=max(maxdd,dd)
  reason='first_observation' if prev is None else ('gap_no_fill' if not eligible else ('prior_signal_true' if trade else 'not_admitted_or_no_signal'))
  out.append(dict(bar=b,decision_signal=prior,eligible=eligible,units_during=u,reason=reason,gross_delta=gross,cost=cost,net_delta=net,wealth=wealth,peak=peak,drawdown=dd,max_drawdown=maxdd,seen=True,prev_end=b['end'],prior_signal=nxt,capital_required=(b['open']+2*fee)*u,position_before=0,position_after=0,entry_cost=fee,exit_cost=fee,streak=streak,**hist));prior=nxt;prev=b['end']
 return out

m=json.loads((P/"candidates.json").read_text());inp=json.loads((P/"input.json").read_text());expected=json.loads((P/"expected.json").read_text())
for c in m:
    f=P/c["file"];assert hashlib.sha256(f.read_bytes()).hexdigest()==c["sha256"]
    q=subprocess.run([str(B),"run-text",str(f),"--input",str(P/"input.json")],capture_output=True,check=True,timeout=30)
    obj=json.loads(q.stdout);obj=obj["outputs"] if "outputs" in obj else obj
    assert obj==expected[c["id"]]
    assert obj["ledger"]==oracle(inp["bars"],c["expression"],inp["entry_cost"],inp["initial_wealth"])
print("20 exact synthetic native formula outputs and independent oracle PASS")
