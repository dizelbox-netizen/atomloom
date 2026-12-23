"""Run synthetic Fraction oracle against an already-built stock AtomLoom CLI."""
from fractions import Fraction as F
from pathlib import Path
import json, random, subprocess, sys, tempfile

rng=random.Random(542)
cli=Path(sys.argv[1]).resolve()
low,high=-(1<<63),(1<<63)-1
def ratio(x):
    if x is None: return None
    x=F(x)
    return {"numerator":str(x.numerator),"denominator":str(x.denominator)}
def mean(xs): return sum(xs,F(0))/len(xs)
def corr(x,y):
    mx,my=mean(x),mean(y)
    a,b=[v-mx for v in x],[v-my for v in y]
    xx,yy,xy=sum(v*v for v in a),sum(v*v for v in b),sum(v*w for v,w in zip(a,b))
    return {"count":len(x),"defined":bool(xx and yy),"sign":(xy>0)-(xy<0) if xx and yy else None,
            "r_squared":ratio(xy*xy/(xx*yy) if xx and yy else None)}
def rank(x):return [F(1+sum(v<w for v in x)+sum(v<=w for v in x),2) for w in x]
# rank is (1 + #less + #<=)/2, i.e. average one-based rank.

with tempfile.TemporaryDirectory(prefix="exact-research-oracle-") as tmp:
    p=Path(tmp)
    ncase=0
    def check(name,ports,inputs,want,output="object"):
        global ncase
        op=f"metrics.{name}@1.0.0"
        flow={"schema":1,"name":"probe","inputs":ports,
              "steps":[{"id":"r","use":op,"with":{k:{"ref":"inputs."+k} for k in ports}}],
              "outputs":{"report":{"ref":"steps.r"}}}
        text="loom 1;\nformula probe;\n"+"".join(f"input {k}: {v};\n" for k,v in ports.items())
        text+=f"let r = {op}("+",".join(f"{k}=$inputs.{k}" for k in ports)+");\noutput report=$steps.r;\n"
        j=p/"flow.json";t=p/"flow.loom";f=p/"input.json"
        j.write_text(json.dumps(flow));t.write_text(text);f.write_text(json.dumps(inputs))
        rs=[subprocess.run([cli,cmd,path,"--input",f],capture_output=True,timeout=20)
            for cmd,path in [("run",j),("run-text",t)]]
        assert all(r.returncode==0 for r in rs),[r.stderr for r in rs]
        assert rs[0].stdout==rs[1].stdout
        assert json.loads(rs[0].stdout)=={"report":want},(name,rs[0].stdout,want)
        ncase+=1
    for _ in range(12):
        n=rng.randrange(2,16)
        x=[rng.choice([low,high,-2,-1,0,1,2]) for _ in range(n)]
        y=[rng.choice([low,high,-2,-1,0,1,2]) for _ in range(n)]
        ports={"rows":"records"}
        paired=[{"x":a,"y":b} for a,b in zip(x,y)]
        check("pearson_r_squared_int",ports,{"rows":paired},corr(x,y))
        check("spearman_rank_squared_int",ports,{"rows":paired},corr(rank(x),rank(y)))
        q,scale=1,rng.randrange(2,10)
        loss=[max(F(q,scale)*(a-b),F(scale-q,scale)*(b-a)) for a,b in zip(x,y)]
        check("quantile_loss_int",{**ports,"quantile":"int64","scale":"int64"},
              {"rows":[{"actual":a,"prediction":b} for a,b in zip(x,y)],"quantile":q,"scale":scale},
              {"count":n,"actual_below":sum(a<b for a,b in zip(x,y)),"equal":sum(a==b for a,b in zip(x,y)),
               "actual_above":sum(a>b for a,b in zip(x,y)),"mean_loss":ratio(mean(loss))})
        starts=[min(a,b) for a,b in zip(x,y)];ends=[max(a,b) for a,b in zip(x,y)]
        z=[rng.choice([low,high,-1,0,1]) for _ in range(n)]
        widths=[b-a for a,b in zip(starts,ends)]
        misses=[max(a-v,v-b,0) for a,b,v in zip(starts,ends,z)]
        check("interval_forecast_score_int",{**ports,"alpha":"int64","scale":"int64"},
              {"rows":[{"actual":v,"lower":a,"upper":b} for a,b,v in zip(starts,ends,z)],"alpha":q,"scale":scale},
              {"count":n,"below":sum(v<a for v,a in zip(z,starts)),"covered":sum(a<=v<=b for a,b,v in zip(starts,ends,z)),
               "above":sum(v>b for v,b in zip(z,ends)),"mean_width":ratio(mean(widths)),
               "mean_score":ratio(mean([w+F(2*scale,q)*m for w,m in zip(widths,misses)]))})
        lags=sorted(set([0,n-1,rng.randrange(n)]),reverse=True);mx=mean(x)
        check("autocovariance_int",{"samples":"array","lags":"array"},{"samples":x,"lags":lags},
              [{"lag":l,"pairs":n-l,"autocovariance":ratio(mean([(x[i]-mx)*(x[i+l]-mx) for i in range(n-l)]))} for l in lags])
        k=rng.randrange(2,6);actual=[rng.randrange(k) for _ in range(n)];pred=[rng.randrange(k) for _ in range(n)]
        out=[]
        for c in range(k):
            a,b=actual.count(c),pred.count(c);tp=sum(u==v==c for u,v in zip(actual,pred))
            out.append({"class":c,"support":a,"predicted":b,"true_positive":tp,"precision":ratio(F(tp,b) if b else None),
                        "recall":ratio(F(tp,a) if a else None),"f1":ratio(F(2*tp,a+b) if a+b else None)})
        check("classification_class_scores",{**ports,"class_count":"int64"},
              {"rows":[{"actual":a,"predicted":b} for a,b in zip(actual,pred)],"class_count":k},out)
        scale=high
        probs=[]
        for _ in range(n):
            cuts=[0,*sorted(rng.randrange(scale+1) for _ in range(k-1)),scale]
            probs.append([b-a for a,b in zip(cuts,cuts[1:])])
        brier=[sum((F(p,scale)-(j==a))**2 for j,p in enumerate(scores)) for a,scores in zip(actual,probs)]
        check("multiclass_brier_int",{**ports,"class_count":"int64","scale":"int64"},
              {"rows":[{"actual":a,"scores":s} for a,s in zip(actual,probs)],"class_count":k,"scale":scale},
              {"count":n,"class_count":k,"mean_brier":ratio(mean(brier))})
    print(f"{ncase} synthetic exact oracle cases in both DSL (no inference or external data)")
