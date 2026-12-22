"""Independent saved cumulative counters: exact Python signed distances."""
from itertools import product
import json

MAX = (1 << 63)-1
MIN = -MAX-1


def oracle(samples, max_gap):
    assert type(max_gap) is int and 0 < max_gap <= MAX and len(samples) <= 1024
    previous, results = {}, []
    for r in samples:
        assert set(r) == {"series","at","generation","value"}
        name, at, g, val = (r[k] for k in ("series","at","generation","value"))
        assert isinstance(name,str) and 0 < len(name.encode()) <= 64
        assert type(at) is type(g) is type(val) is int and MIN <= at <= MAX and 0 <= g <= MAX and 0 <= val <= MAX
        prior = previous.get(name)
        status, delta = "baseline", None
        if prior:
            t, gen, v = prior
            assert at > t and g >= gen and (g != gen or val >= v)
            if g != gen:
                status = "reset"
            elif at-t > max_gap:
                status = "gap"
            else:
                status, delta = "observed", val-v
        previous[name] = (at,g,val)
        assert len(previous) <= 128
        results.append(dict(series=name,at=at,previous_at=prior[0] if prior else None,status=status,delta=delta))
    return results


if __name__ == "__main__":
    def row(s,t,g,v):
        return dict(series=s,at=t,generation=g,value=v)

    one = [row("A",MIN,0,0),row("B",MIN,0,5),row("A",-1,0,MAX),row("B",MAX,1,0),
           row("A",0,0,MAX),row("A",MAX,0,MAX),row("C",MIN,0,0),row("C",MAX,0,1)]
    fixtures = [(one,MAX),([],1)]
    counts = dict(baseline=0,reset=0,gap=0,observed=0,refused=0)
    for t0,t1,g0,g1,v0,v1,limit in product((-2,0),(0,1,3),(0,1),(0,1),(0,1),(0,1),(1,3)):
        s=[row("exhaustive",t0,g0,v0),row("other",MAX,0,0),row("exhaustive",t1,g1,v1)]
        valid = t1>t0 and (g1>g0 or (g1==g0 and v1>=v0))
        if valid:
            got=oracle(s,limit)
            status="reset" if g1>g0 else ("gap" if t1-t0>limit else "observed")
            assert got[-1]["status"] == status
            assert got[-1]["delta"] == (v1-v0 if status=="observed" else None)
            counts[status]+=1
        else:
            try: oracle(s,limit)
            except AssertionError: counts["refused"]+=1
            else: raise AssertionError("expected refusal")
    assert all(counts[k] for k in ("reset","gap","observed","refused"))
    for samples,gap in fixtures:
        data=dict(samples=samples,max_gap=gap)
        print(json.dumps(dict(input=data,expected=oracle(**data))))
