"""Isolated r807 replay with recorded M1 inputs and a synthetic broker. No trading access."""
import json
import os
from pathlib import Path
import re
import shutil
import subprocess
import sys
import tempfile

HERE = Path(__file__).resolve().parent
sys.path.insert(0, str(HERE.parent / 'protection_costs'))
import check
from check import audit, ensure, write

BASE = check.DOC
COVER = HERE.parent / 'protection_coverage'
PATCHES = (audit.baseline.HERE/'protection.patch', audit.HERE/'cycle.patch', HERE/'quotes.patch')


def build(root):
    audit.checked(audit.RELEASE/'dashboard-r807-source.tar.gz', audit.SOURCE_ARCHIVE)
    for target in ('original', 'patched'):
        folder = root / target
        folder.mkdir()
        tree = audit.stage(folder/'reader')
        if target == 'patched':
            for patch in PATCHES:
                subprocess.run(['git', 'apply', '--whitespace=error', str(patch)], cwd=tree, check=True)
            for stem in ('coverage', 'coverage_test'):
                shutil.copyfile(COVER/(stem+'.go.in'), tree/('guard_'+stem+'.go'))
        shutil.copyfile(check.HERE/'week_test.go.in', tree/'proactive_week_test.go')
        if target == 'patched':
            subprocess.run(['go','vet','-p','2','-mod=readonly','.'], cwd=tree, env=audit.baseline.ENV,
                           check=True, timeout=600)
        subprocess.run(['go','test','-c','-race','-trimpath','-p','2','-mod=readonly','-o',
                        str(folder/'replay.test'),'.'], cwd=tree, env=audit.baseline.ENV, check=True, timeout=600)
        print(target,'ready',flush=True)
    return tree


def regression(folder):
    tests = (HERE/'tests.list').read_text().split()
    ensure(tests == sorted(set(tests)) and all(re.fullmatch(r'Test\w+',s) for s in tests),'suite')
    policy = f'(version 1)(allow default)(deny network*)(deny file-write* (require-not (subpath "{folder}")))'
    p = subprocess.run(['/usr/bin/sandbox-exec','-p',policy,str(folder/'replay.test'),'-test.v',
                        '-test.run=^('+'|'.join(tests)+')$', '-test.timeout=4m'],
                       cwd=folder, env=dict(PATH='/usr/bin:/bin', GOMAXPROCS='2',TMPDIR=str(folder)),
                       capture_output=True,text=True,timeout=260)
    results = p.stdout+p.stderr
    passed = re.findall(r'(?m)^\s*--- PASS: (Test\S+) ',results)
    issues = re.findall(r'(?m)^\s*--- (?:FAIL|SKIP): (Test\w+)', results)
    ensure(p.returncode == 0 and not issues and 'DATA RACE' not in results, 'suite failed '+str(issues))
    ensure('PRIVATE_TRANSPORT_MARKER' not in results,'unsafe diagnostics')
    ensure(sorted(s for s in passed if '/' not in s)==tests and len(set(passed))==len(passed),'test coverage')
    rows = {k:{} for k in ('book','candle','panel','outcome')}
    for line in p.stdout.splitlines():
        kind, _, pair = line.partition(' ')
        if kind not in rows:
            continue
        name,raw = pair.split(' ',1)
        ensure(re.fullmatch(r'[a-z_]+',name) and name not in rows[kind],'duplicate')
        value = json.loads(raw) if kind in ('book','panel') else raw
        rows[kind][name] = value
    data = dict(stand='synthetic', executionAuthorized=False,validatedOOS=False,installed=False,
                functions=len(tests),passed=len(passed),
                focused=sum(x.startswith('TestProtection') for x in passed), **rows)
    validate(data)
    return data


def validate(data):
    ensure(data['stand']=='synthetic' and not any(data[k] for k in ('executionAuthorized','validatedOOS','installed')),
           'execution gate')
    ensure(data['functions']==len((HERE/'tests.list').read_text().split()) and data['focused']==112,'partial test run')
    books, candles, panels = (data[k] for k in ('book','candle','panel'))
    ensure(len(books)==37 and len(candles)==19 and len(panels)==56,'partial fixtures')
    ensure(data['outcome']==dict(unknown='placement_unknown',refused='placement_refused',transport='placement_refused'),
           'wrong placement result')
    for name,record in panels.items():
        ensure(set(record)=={'cycle','cycleMessage'},'unexpected fields')
        c = record['cycle']
        g = c['labGuard']
        ensure(c['stage']=='position_protection' and c['state']=='completed' and
               c['startedAt'].startswith('2030-11-05T') and c['finishedAt'].startswith('2030-11-05T')
               and g['recorded'] and g['observed']==1, 'incomplete cycle')
        ensure(g['candidates'] <= g['minutes'] <= g['priced'] <= 1, 'counts')
        msg = record['cycleMessage']
        ensure('Позиции проверены' not in msg and 'проверка M1 в этом цикле' in msg and
               ('требует сверки' in msg)==(name=='book_unknown')==(c.get('placementUnknown',0)==1),'misleading status')
        ensure(c['placementErrors']==int(name in ('book_unknown','book_refused')) and
               c['placementReturnedOK']==int(name in ('book_stop','book_single_limit','book_profit','book_recovery_sale')) and
               c['placementAttempts']==c['placementErrors']+c['placementReturnedOK'], 'bad outcome')
    for name, row in books.items():
        c = panels['book_'+name]['cycle']
        g = row['Guard']
        ensure(c['labGuard']==g and c['placementAttempts']==row['Sales']<=1,'order discrepancy')
        ensure(row['Reads'] in (1,2) and row['Reads']==g.get('bookRetries',0)+1 and
               row['Reads']==1+int(row['Retry'] in ('unavailable','deadline')) and
               not (g['accountRetried'] and row['Retry']),'retry budget')
        ensure((row['State']!='observed')==(g.get('bookIssues',0)==1),'book issue')
        if name in ('rate_limit','denied','cancelled','opaque','mixed','manual','over_budget','account_retry'):
            ensure(row['Reads']==1 and not row['Sales'],'unexpected retry')
        if name in ('retry','rpc_deadline'):
            ensure(row['Reads']==2 and g['minutes']==1 and not row['Sales'],'lost recovery')
        if row['State']!='observed':
            ensure(not row['Sales'] and not g['priced'],'unsafe price')
    for key,code in candles.items():
        c = panels['candle_'+key]['cycle']
        g = c['labGuard']
        ensure(code=={'late':'deadline','opaque':'unconfirmed','bad_id':'unconfirmed','no_reader':'reader'}.get(key,key)
               and g['candleIssues']==1 and not g['minutes'] and not c['placementAttempts'],'bad candle')
    ensure('PRIVATE_TRANSPORT_MARKER' not in json.dumps(data), 'private data')


def replay(root):
    dest=root/'compare'
    dest.mkdir()
    check.analyze(root,dest)
    matched = ['trace.json','bid.json','results.json','summary.json','weekly.csv','index.html']
    for name in matched:
        ensure((BASE/name).read_bytes()==(dest/name).read_bytes(), 'week changed '+name)
    return matched


def render(tree, data, target):
    ui = (tree/'webui/index.html').read_text()
    body = (HERE/'demo.html.in').read_text()
    parts = {'DECISION':(tree/'webui/assets/cycle_decision.js').read_text(),
             'PANELS':json.dumps(dict(panel=data['panel'],outcome=data['outcome']),ensure_ascii=False,sort_keys=True)}
    for name,start,end in [('HOLD','function tradingEntryHold(orders){','function renderTradingStatus('),
                           ('ORDERS','function renderOrderDiagnostics(o){','function validRecordedOrder(row){')]:
        ensure(ui.count(start)==ui.count(end)==1, 'order UI changed')
        parts[name] = ui[ui.index(start):ui.index(end)]
    for name,value in parts.items():
        key = '@@'+name+'@@'
        ensure(body.count(key)==1 and '</script' not in value.lower(),'unexpected content')
        body=body.replace(key,value)
    target.write_text(body)


if __name__=='__main__':
    os.umask(0o077)
    out=Path(sys.argv[1]).resolve()
    if sys.argv[2:]==['--verify']:
        data=json.loads((out/'proof.json').read_bytes())
        validate(data)
        ensure(data['passed']>data['functions'] and len(data['matched'])==6,'proof')
        print('Прошли',data['passed'],'тестов и подтестов. Проверено',len(data['panel']),'сценариев API.')
    else:
        ensure(len(sys.argv)==2 and out.is_dir() and not (out/'proof.json').exists(),'new result directory required')
        with tempfile.TemporaryDirectory(dir='/private/tmp',prefix='tt-quote-proof.') as tmp:
            root=Path(tmp)
            tree=build(root)
            data=regression(root/'patched')
            print(data['passed'],'passed',flush=True)
            data['matched']=replay(root)
            render(tree,data,out/'index.html')
            write(out/'proof.json',data)
