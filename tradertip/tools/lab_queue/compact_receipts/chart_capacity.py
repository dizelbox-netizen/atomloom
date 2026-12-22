"""Upper bound for chart savings using the 14:36 r807 capacity snapshot."""
from contextlib import closing
from fractions import Fraction
import json
from pathlib import Path
import sys

sys.path.insert(0,str(Path(__file__).resolve().parents[3]))
from tools.lab_queue.compact_receipts.chart_schema import DATA,EVIDENCE,REGISTRY,dump,ensure,readonly,sha,wire

SAMPLE = EVIDENCE/'constant-guards-2026-12-20/inactive/capacity-1436.json'
LAST = 69742


def bounds():
    plan = json.loads(SAMPLE.read_bytes())
    recent = plan['recentSample']
    with closing(readonly(REGISTRY)) as src:
        src.execute('PRAGMA query_only=ON')
        rows = src.execute("""WITH latest AS MATERIALIZED (
            SELECT rowid,trial,sha256,length(receipt) AS receipt,ticker='' AS portfolio
            FROM factory_minute_screen WHERE rowid<=? ORDER BY rowid DESC LIMIT 400)
            SELECT l.rowid,l.portfolio,l.receipt,coalesce(length(c.chart),0),length(s.document),
                   l.sha256,coalesce(c.sha256,''),s.sha256
            FROM latest l JOIN trial t ON t.id=l.trial AND t.result_sha256=l.sha256
            JOIN specification s ON t.specification=s.id
            LEFT JOIN factory_minute_chart c ON c.trial=l.trial AND l.sha256=c.result_sha256
            ORDER BY l.rowid DESC""",(LAST,)).fetchall()
    ensure([x[0] for x in rows]==list(range(LAST,LAST-400,-1)) and
           [sum(row[k] for row in rows) for k in (2,3,4)]==
           [recent[k] for k in ('reportBytes','chartBytes','protocolBytes')],'Different recent records')
    projection = {}
    totals = dict.fromkeys(('report','chart','protocol'),Fraction(0))
    for portfolio,scope in enumerate(('instruments','portfolios')):
        size = recent['byScope'][scope]
        steps = plan['minuteSteps'][scope]
        selection = [r for r in rows if r[1]==portfolio]
        columns = {name:sum(row[i] for row in selection) for i,name in enumerate(totals,2)}
        ensure(len(selection)==size['sampleRows'] and sum(columns.values())==size['sampleBytes'],
               'Unexpected distribution')
        projection[scope] = dict(records=len(selection),steps=steps,byComponent=columns)
        for name in totals:
            totals[name] += Fraction(columns[name]*steps,len(selection))
    needed = round(sum(totals.values()))
    headroom = min(recent['freeDiskBytes']-recent['reserveBytes'],recent['uiLimitBytes']-recent['ledgerBytes'])
    ensure(needed==plan['byScopeBytes'] and recent['freePages']==0 and headroom==recent['headroomBytes'] and
           max(0,needed-headroom)==plan['projectedShortfallBytes'],'Capacity snapshot mismatch')
    remaining = round(totals['report']+totals['protocol'])
    return dict(asOf=plan['asOf'],first=rows[-1][0],last=rows[0][0],sampleSHA256=sha(wire(rows)),
                sample=projection,componentBytes={k:round(v) for k,v in totals.items()},
                projectedBytes=needed,spaceAboveReserve=recent['diskAboveReserveBytes'],
                registryHeadroom=recent['uiHeadroomBytes'],shortfallBytes=plan['projectedShortfallBytes'],
                withoutChartBytes=remaining,minGapAtZeroChartCost=max(0,remaining-headroom),
                executionAuthorized=False,validatedOOS=False)


if __name__=='__main__':
    path=Path(sys.argv[1])
    ensure(__debug__ and not path.exists() and not path.is_symlink(),'New output required')
    result=bounds()
    dump(path,result)
    print(result['sample'],result['componentBytes'],result['minGapAtZeroChartCost'])
