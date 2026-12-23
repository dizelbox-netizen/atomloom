"""Independent tick model, component closure and tiny exhaustive pair proof."""
from fractions import Fraction


def reference(x):
    d=x["durations"]; by_step={}
    if d:
        width=len(d[0]); running=[None]*width; next_job=0; finished=0
        for tick in range(1+sum(map(sum,d))):
            for j in reversed(range(width)):
                if running[j] is None:continue
                i,done=running[j]
                if tick<done or j+1<width and running[j+1] is not None:continue
                by_step[i,j]["departure_decimal"]=str(tick)
                running[j]=None
                if j+1<width:
                    until=tick+d[i][j+1];running[j+1]=(i,until)
                    by_step[i,j+1]=dict(job=i,stage=j+1,start_decimal=str(tick),complete_decimal=str(until))
                else:finished+=1
            if running[0] is None and next_job<len(d):
                i=next_job;next_job+=1;until=tick+d[i][0];running[0]=(i,until)
                by_step[i,0]=dict(job=i,stage=0,start_decimal=str(tick),complete_decimal=str(until))
            if finished==len(d):break
        assert finished==len(d)
    pipeline=[by_step[k] for k in sorted(by_step)]

    grid=x["grid"]; pending={(y,j) for y,row in enumerate(grid) for j,v in enumerate(row) if v}
    regions=[]
    while pending:
        reached={min(pending)}
        while True:
            more={p for p in pending-reached if any(abs(p[0]-q[0])+abs(p[1]-q[1])==1 for q in reached)}
            if not more:break
            reached |= more
        pending-=reached
        top,left=map(min,zip(*reached));bottom,right=map(max,zip(*reached))
        adjacent=sum(abs(y-a)+abs(j-b)==1 for y,j in reached for a,b in reached)
        regions.append(dict(top=top,left=left,bottom=bottom+1,right=right+1,cells=len(reached),
                            perimeter=4*len(reached)-adjacent))

    w=x["weights"];work=x["work"];fairness=[]
    for owner,weight in enumerate(w):
        prefix=[sum(v["units"] for v in work[:i] if v["owner"]==owner)-
                Fraction(sum(v["units"] for v in work[:i])*weight,sum(w)) for i in range(len(work)+1)]
        lo,hi=min(prefix),max(prefix)
        fairness.append(dict(owner=owner,min_rational=str(lo),min_prefix=prefix.index(lo),
                             max_rational=str(hi),max_prefix=prefix.index(hi)))

    end=x["origin"];blocks=[]
    for i,size in sorted(enumerate(x["sizes"]),key=lambda v:(-v[1],v[0])):
        offset=-(-end//size)*size
        blocks.append(dict(ordinal=i,size=size,offset_decimal=str(offset)))
        end=offset+size

    a,b=x["baseline"],x["shifted"]
    schedules=[tuple(map(sum,zip(a,b[k:]+b[:k]))) for k in range(len(b))]
    peak,k=min((max(s),i) for i,s in enumerate(schedules))
    phase=dict(shift=k,peak_at=schedules[k].index(peak),peak_decimal=str(peak))

    values,limit=x["values"],x["limit"]
    def maximum(indices):
        if len(indices)<2:return 0
        i,*rest=indices
        return max([maximum(rest)]+[1+maximum([k for k in rest if k!=j])
                                   for j in rest if values[i]+values[j]<=limit])
    ordinals=sorted(range(len(values)),key=lambda i:(values[i],i));pairs=[]
    while len(ordinals)>1:
        largest=ordinals.pop()
        if values[ordinals[0]]+values[largest]<=limit:
            a,b=sorted((ordinals.pop(0),largest))
            pairs.append(dict(left=a,right=b))
    assert len(pairs)==maximum(list(range(len(values))))
    return dict(pipeline=pipeline,regions=regions,fairness=fairness,layout=dict(end_decimal=str(end),blocks=blocks),
                phase=phase,pairs=pairs)
