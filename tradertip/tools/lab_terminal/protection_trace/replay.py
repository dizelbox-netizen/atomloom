"""Exercise the integrated Sandbox protection, diagnostics and settlement reader offline."""
from pathlib import Path
from hashlib import sha256
import json
import os
import re
import shutil
import subprocess
import sys

HERE = Path(__file__).resolve().parent
CY = HERE.parent/'protection_cycle'
sys.path[:0] = [str(CY),str(HERE.parent/'protection_forward'),str(HERE.parent/'protection_fills')]
import audit
from audit import baseline, checked, RELEASE, SOURCE_ARCHIVE, ensure
import reader
from weekly_capture import START
import events

DOC = baseline.DATA.parent/'protection-trace-2026-12-21'
PINS = {
    34763541: ('98d0a37b4f6a953b52f17d6628425893a28c1c42e82b8c4a0a131ad79721b017',630),
    150025316: ('e2657842868d727ecda35a93a5ccfb0c85fe9c8e60938b06144ca1fa1951c482',2442),
}
NAMES = ['TestLabShareHistory','TestLabShareCoverage',
         'TestLabTraceClock','TestLabTraceIncomplete','TestLabTraceWriteFailure','TestLabTraceInvalid',
         'TestDecisionAuditPreservesCycleWithUnavailableInstrument','TestDecisionAuditFullCycleUsesEffectiveConfiguration',
         'TestLabProtectionLossPause','TestLabProtectionRecoverySettings']


def build(work):
    ensure(work.is_absolute() and work.name.startswith('build-') and
           Path(os.environ['GOCACHE']) == work/'cache' and shutil.disk_usage(work).free > 6*2**30,
           'use tools/clean_build.py with free space')
    checked(RELEASE/'dashboard-r807-source.tar.gz', SOURCE_ARCHIVE)
    # Preserve quote retries, separate uncertain execution, verified fill
    # matching and strict historical coverage checks in the same binary.
    tree = reader.stage(work)
    # A legacy row has neither field. Removing the checks alone is covered
    # separately as a corrupt extension in TestLabTraceInvalid.
    old = tree/'guard_coverage_test.go'
    fixture = old.read_text()
    marker = 'r.LabProtection = nil'
    ensure(fixture.count(marker)==1 and re.search(r'case "old_format":\s+r\.LabProtection = nil',fixture),
           'unexpected legacy fixture')
    old.write_text(fixture.replace(marker,'r.LabProtection, r.LabTiming = nil, nil'))
    for stem in ('shares','shares_test'):
        shutil.copyfile(HERE/(stem+'.go.in'),tree/('guard_'+stem+'.go'))
    code=tree/'guard_coverage.go'
    body=code.read_text()
    struct='type protectionCoverage struct {'
    compare='if s.Qty != x.Shares || c.decision.At.Before(s.Entered) {'
    ensure(body.count(struct)==body.count(compare)==1,'coverage reader changed')
    body=body.replace(struct,struct+'\n\thistory *shareHistory')
    body=body.replace(compare,'''if a.history != nil {
        if event.LabTiming==nil || event.LabTiming.Account==nil {return fmt.Errorf("no timed account")}
        qty,ok:=a.history.stable(event.LabTiming.Account.Started,x.At)
        if !ok {return fmt.Errorf("ambiguous holding")}
        s.Qty=qty
    }
    '''+compare)
    code.write_text(body)
    subprocess.run(['gofmt','-w','guard_coverage.go'],cwd=tree,check=True)
    for patch in (HERE.parent/'protection_gaps/snapshot.patch', HERE/'trace.patch'):
        subprocess.run(['git','apply','--whitespace=error',str(patch)], cwd=tree, check=True)
    files = re.findall(r'(?m)^\+\+\+ b/([a-z_]+\.go)$',(HERE/'trace.patch').read_text())
    ensure(len(files)==11 and not subprocess.check_output(
        ['gofmt','-l',*files,'guard_shares.go','guard_shares_test.go'], cwd=tree).strip(),'patch format')
    shutil.copyfile(baseline.HERE/'week_test.go.in', tree/'proactive_week_test.go')
    subprocess.run(['go','test','-c','-race','-trimpath','-p','2','-mod=readonly',
                    '-o',str(work/'replay.test'),'.'], cwd=tree, env=baseline.ENV, check=True, timeout=600)
    print('Сборка завершена.',flush=True)
    return tree


def invoke(work, names, data=None):
    policy = f'(version 1)(allow default)(deny network*)(deny file-write* (require-not (subpath "{work}")))'
    env = dict(PATH='/usr/bin:/bin', GOMAXPROCS='2', TMPDIR=str(work))
    if data:
        env['TT_TRACE_ARCHIVE']='1'
    cmd = ['/usr/bin/sandbox-exec','-p',policy,str(work/'replay.test'),
           '-test.run=^('+'|'.join(names)+')$','-test.timeout=12m','-test.v']
    proc = subprocess.run(cmd,cwd=work,env=env,input=data or b'',capture_output=True,timeout=760)
    output = proc.stdout.decode(errors='replace')
    passed = re.findall(r'(?m)^\s*--- PASS: ([^ ]+) ',output)
    failed = re.findall(r'(?m)^\s*--- (?:FAIL|SKIP): ([a-zA-Z0-9_/]+) ',output)
    ensure(proc.returncode==0 and not failed and {n for n in passed if '/' not in n}==set(names)
           and b'DATA RACE' not in proc.stderr and b'PRIVATE_TRANSPORT_MARKER' not in proc.stdout+proc.stderr,
           'failed or skipped '+str(failed[:6]))
    return passed,output


def check_archives(work):
    seen = {}
    for f,(_,_,size) in events.inventory(RELEASE,START).items():
        if size not in PINS:
            continue
        pin,frames=PINS[size]
        data=f.read_bytes()
        if sha256(data).hexdigest()!=pin:
            continue
        ensure(size not in seen,'repeated archive')
        passed,out=invoke(work,['TestLabTraceArchive'],data)
        ensure(len(passed)==1 and f'archived {frames} 1 3' in out.splitlines(),'archive totals')
        seen[size]=frames
        print('Сверены события из архива',frames,flush=True)
    ensure(seen.keys()==PINS.keys(),'missing archived segment')
    return sorted(seen.values())


def run(work):
    tree=build(work)
    passed,_=invoke(work,NAMES)
    print('Проверки журнала',len(passed),flush=True)
    suite=(HERE.parent/'protection_quotes/tests.list').read_text().split()
    ensure(len(suite)==161 and len(set(suite))==161 and
           all(re.fullmatch(r'Test[A-Za-z0-9_]+',name) for name in suite),'suite changed')
    complete,output=invoke(work,sorted(set(suite+['TestLabCashGuard','TestCoverageOnSealedData'])))
    panels=[json.loads(line.split(' ',2)[2]) for line in output.splitlines() if line.startswith('panel ')]
    ensure(len(panels)==56 and all(p['cycle']['labGuard']['traceStored'] and
               p['cycle']['labGuard']['decisionCaptured'] and p['cycle']['labGuard']['recorded']
               for p in panels),'partial order status')
    ensure(sum(s.startswith('TestCoverageOnSealedData/') for s in complete)==28 and
           sum(s.startswith('TestLabCashGuard/') for s in complete)==29,'incomplete settlement tests')
    print('Проверки стакана, свечей и учёта', len(complete),flush=True)
    prior=audit.compare(work)
    ensure(prior['priceTraceUnchanged'] and not prior['changed'] and prior['suite']['checks']==235
           and prior['suite']['guard']==76,'price or guard regression')
    print('Сверены предыдущие тесты и ценовые сигналы.',flush=True)
    archives=check_archives(work)
    subprocess.run(['go','vet','-race','-trimpath','-p','2','-mod=readonly','.'],cwd=tree,env=baseline.ENV,check=True,timeout=420)
    return dict(archiveFrames=archives,extraTests=NAMES,extraChecks=sorted(passed),prior=prior['suite'],
                integratedChecks=len(complete),panelCases=len(panels),
                uniqueWithExtra=len(set(complete+passed)),coverageCases=28,settlementCases=29,
                race=True,vet=True,network=False,referenceMinutes=prior['full'],sameSignals=True,
                executionAuthorized=False,installed=False)


if __name__=='__main__':
    report=run(Path(os.environ['TT_BUILD_DIR']))
    value=json.dumps(report,indent=2,sort_keys=True).encode()+b'\n'
    out=DOC/'integrated.json'
    if sys.argv[1:]==['--save']:
        with out.open('xb') as f:
            f.write(value)
    else:
        ensure(not sys.argv[1:] and value==out.read_bytes(),'different test result')
    print('Проверки и go vet прошли.')
