"""Compare the same price rules before and after applying the recorded timing constraints."""
import json,sys,os,shutil
from pathlib import Path
from hashlib import sha256
sys.path.insert(0,str(Path(__file__).resolve().parent))
from analyze import rows,table,DATA,PRIOR,DOC,ensure,load,at
import engine_replay as replay


def compare(work):
    ensure(sha256((DOC/'REPLAY.md').read_bytes()).hexdigest()=='bf2c31b6ab6ade7ed8860b7c4d2d9bc3df23dbe387db9e1666915f607ef9057b','plan')
    info,_=rows()
    eligible={(r['index'],at(r['end'])):r for r in info if r['traded']}
    bars=load(DATA/'minutes.json')[0]
    bars[-1]+=load(PRIOR/'late.json')[0]
    base=load(DATA/'trace.json')[0]
    base[-1]=load(PRIOR/'extended.json')[0]
    result=[]
    for label,keep in [('all',lambda r:True),('calendar',lambda r:r['eligibleNs']>0),
                       ('overlap',lambda r:r['eligibleCycle']),('inside',lambda r:r['contained'])]:
        selected=[[v for v in group if keep(eligible[i,at(v[0])])] for i,group in enumerate(bars,1)]
        dest=work/label
        dest.mkdir()
        shutil.copyfile(DATA/'trades.json',dest/'trades.json')
        (dest/'minutes.json').write_text(json.dumps(selected))
        replay.DATA=dest
        try:
            trace=replay.study(work,False)
        finally:
            replay.DATA=DATA
        ensure(label!='all' or trace==base,'changed reference')
        for i,(x,y) in enumerate(zip(base,trace,strict=True),1):
            def first(row):
                return row['Signal'],row['First'].get('signal','')
            old,before=first(x)
            signal,when=first(y)
            result.append(dict(index=i,mode=label,minutes=y['Minutes'],original=old,originalAt=before,
                               signal=signal,signalAt=when,changed=int(first(x)!=first(y))))
    file=DOC/'signals.csv'
    raw=table(result)
    if file.exists():
        ensure(file.read_bytes()==raw,'signals changed')
    else:
        with file.open('xb') as out:
            out.write(raw)
    print('Проверены первые сигналы на четырёх наборах минут.',flush=True)
