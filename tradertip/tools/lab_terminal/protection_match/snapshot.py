"""Bound the December investigation to its original week across midnight. GET only."""
import json,sys
from pathlib import Path
from datetime import datetime
ROOT=Path(__file__).resolve().parents[3]
sys.path.insert(0,str(ROOT))
from tools.lab_terminal.decision_audit.audit import MSK,at,cash,check_journal,ensure,get,source,summarize
from tools.lab_terminal.storage.stage import SOURCE
from tools.lab_terminal.proactive_week.weekly_capture import START

END=at('2026-12-21T00:00:00+03:00')
DOC=ROOT/'docs/ui-audit/evidence/protection-match-2026-12-21'


def group(opened,closed,now):
    ensure(opened<=closed<=now,'invalid execution times')
    if opened<START:
        return 'before'
    if closed<END:
        return 'week'
    return 'new' if opened>=END else 'carried'


def snapshot():
    ensure(source()==SOURCE,'source changed')
    portfolio=get('portfolio?poll=1')
    trades=get('analytics/trades')
    check_journal(trades,get('analytics?group=strategy'))
    now=datetime.now(MSK)
    ensure(now>=END and portfolio['sandbox'] and portfolio['live'] and at(portfolio['validUntil'])>now,'sandbox unavailable')
    week=[]
    new=carried=0
    for t in trades:
        if t['strategy'].startswith('Sandbox QA '):
            continue
        k=group(at(t['entryTime']),at(t['exitTime']),now)
        if k=='week':
            week.append(cash(t))
        new+=k=='new'
        carried+=k=='carried'
    ref=json.loads((DOC/'sandbox.json').read_bytes())
    totals=json.loads(json.dumps(summarize(week),default=str))
    ensure(totals==ref['week'] and END==at(ref['exclusiveEnd']) and source()==SOURCE==ref['source'],'week or release changed')
    return dict(checked=now.isoformat(),environment='SANDBOX',marketValue=portfolio['deposit'],
                openPositions=len(portfolio['positions'] or []),exclusiveEnd=END.isoformat(),week=totals,
                sinceBoundaryClosed=new,carriedClosed=carried,executionAuthorized=False,validatedOOS=False)


if __name__=='__main__':
    ensure(not sys.argv[1:],'no arguments')
    print(json.dumps(snapshot(),indent=2))
