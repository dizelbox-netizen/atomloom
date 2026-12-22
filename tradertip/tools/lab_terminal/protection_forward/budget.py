"""Exercise the archived r807 pre-open budget gate in a disposable copy only."""
from pathlib import Path
import json,os,re,subprocess,sys,shutil

HERE=Path(__file__).resolve().parent
sys.path.insert(0,str(HERE.parent/'proactive_week'))
from engine_replay import ENV,stage,RELEASE,SOURCE_ARCHIVE,ensure
import engine_replay as replay
from tools.lab_terminal.storage.stage import checked,SOURCE

TESTS=['TestDashboardDistinguishesPreopenBudgetPreparationFromAnEntryBlock',
       'TestPreparationAndPrecheckRespectProactiveBudget','TestProactiveBudgetRestoreNeedsValuationForItsOwnDay',
       'TestProactiveBudgetBasisChangesAtMoscowMidnight','TestProactiveBudgetSubmissionBlocksEntriesButAllowsReduction',
       'TestDashboardWaitsForCurrentBudgetAfterMidnight','TestLabProfitLock','TestForwardWaitingBudget']
MODES=['submit','rebound_auto','rebound_profit']
# The canned quote clock uses 2030. The actual budget checkpoint uses the
# process clock in Moscow, including when a sale is saved to disk.
WAIT="""day := time.Now().In(at.Location()).Format(time.DateOnly)
            waiting := e.cfg.Proactive
            waiting.BeginDay(day)
            waiting.SetSessionBudget(day, .005, 0)
            verifyWaiting := func() {
                if ok, reason := waiting.EntryBudgetAllowed(); ok || reason != proactive.BudgetValuationPendingReason {
                    t.Fatalf("valuation gate absent at %s, allowed=%v reason=%s", scenario, ok, reason)
                }
                if waiting != e.cfg.Proactive {
                    t.Fatal("controller changed")
                }
            }
            verifyWaiting()
            t.Cleanup(verifyWaiting)
            """


def compare_bars(work,target):
    original=replay.DATA
    base=replay.study(work,False)
    ensure(base==json.loads((original/'trace.json').read_bytes()),'old trace changed')
    book=work/'extended'
    book.mkdir()
    shutil.copyfile(original/'trades.json',book/'trades.json')
    bars=json.loads((original/'minutes.json').read_bytes())
    bars[-1].extend(json.loads((target/'late.json').read_bytes()))
    (book/'minutes.json').write_text(json.dumps(bars))
    replay.DATA=book
    try:
        new=replay.study(work,False)
    finally:
        replay.DATA=original
    ensure(new[:-1]==base[:-1] and new[-1]['Minutes']==226 and not base[-1]['Signal'] and not new[-1]['Signal'],
           'signal or position changed')
    output=target/'extended.json'
    value=(json.dumps(new[-1],indent=2,sort_keys=True)+'\n').encode()
    if output.exists():
        ensure(output.read_bytes()==value,'extended trace changed')
    else:
        with output.open('xb') as f:
            f.write(value)


def run(work,target):
    ensure(Path(ENV['GOCACHE'])==work/'cache' and work.name.startswith('build-'),'isolated build only')
    checked(RELEASE/'dashboard-r807-source.tar.gz',SOURCE_ARCHIVE)
    src=stage(work/'reader')
    shutil.copyfile(replay.HERE/'week_test.go.in',src/'proactive_week_test.go')
    # Copy only the existing test function. The original test remains intact.
    path=src/'engine_lab_profit_lock_test.go'
    text=path.read_text()
    header,fn=text.split('func TestLabProfitLock(t *testing.T) {')
    fn,n=re.subn(r'for _, scenario := range \[\]string\{[^\n]+\} \{',
              'for _, scenario := range []string{'+','.join(map(json.dumps,MODES))+'} {',fn)
    point='got := e.labProfitExits(context.Background(), src, clock, quotes, pos, marks, acts)'
    ensure(n==1 and fn.count(point)==1 and fn.count('e.placeAutomatic(')==2,'test template')
    fn=fn.replace(point,WAIT+point).replace('if err := e.placeAutomatic(', 'verifyWaiting()\n if err := e.placeAutomatic(')
    path.write_text(text+'\nfunc TestForwardWaitingBudget(t *testing.T) {'+fn)
    subprocess.run(['go','test','-c','-race','-trimpath','-p','2','-mod=readonly','-o',str(work/'budget.test'),'.'],
                   cwd=src,env=ENV,check=True,timeout=600)
    print('Собрана проверка r807',flush=True)
    policy=f'(version 1)(allow default)(deny network*)(deny file-write* (require-not (subpath "{work}")))'
    result=subprocess.run(['/usr/bin/sandbox-exec','-p',policy,str(work/'budget.test'),
                    '-test.run=^('+'|'.join(TESTS)+')$','-test.timeout=2m','-test.v'],
                    cwd=work,env=dict(PATH='/usr/bin:/bin',GOMAXPROCS='2',TMPDIR=str(work)),
                    capture_output=True,timeout=135)
    out=result.stdout.decode(errors='replace')
    passed=re.findall(r'(?m)^\s*--- PASS: ([^ ]+) ',out)
    failed=re.findall(r'(?m)^\s*--- (?:SKIP|FAIL): ([^ ]+) ',out)
    ensure(result.returncode==0 and not failed and set(TESTS)=={p for p in passed if '/' not in p}
           and all('TestForwardWaitingBudget/'+m in passed for m in MODES) and 'DATA RACE' not in out,
           'budget regression '+str(failed[:10])+' '+str([x.strip()[:110] for x in out.splitlines() if 'engine_lab_profit_lock_test.go:' in x and 'M1/bid' not in x][:3]))
    (work/'budget.test').rename(work/'replay.test')
    compare_bars(work,target)
    return dict(source=SOURCE,checks=len(passed),tests=TESTS,waitingCases=MODES,race=True,network=False,
                broker='test',executionAuthorized=False,installed=False)


if __name__=='__main__':
    data=run(Path(os.environ['TT_BUILD_DIR']),Path(sys.argv[1]))
    target=Path(sys.argv[1])/'budget.json'
    body=(json.dumps(data,indent=2)+'\n').encode()
    if target.exists():
        ensure(target.read_bytes()==body,'budget result changed')
    else:
        with target.open('xb') as f:
            f.write(body)
    print('Проверок',data['checks'],flush=True)
