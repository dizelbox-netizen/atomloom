"""Build/test a fresh r807 with network isolated during execution. No ledger or credentials."""
import json
from hashlib import sha256
import os
from pathlib import Path
import shutil
import subprocess
import sys
import tempfile

HERE=Path(__file__).resolve().parent
sys.path.insert(0,str(HERE))
from weekly_capture import ROOT, DATA, ensure, write
from tools.lab_terminal.storage.stage import stage, RELEASE, SOURCE_ARCHIVE

EXTRA=['TestLabMinuteDeadline','TestLabEvidenceRoundTrip','TestLabRecentSale','TestLabProtectionSettings',
       'TestLabProtectionThresholds','TestLabRebuySettingsAndMissingJournal',
       'TestDecisionAuditRetainsUnsentSandboxConfirmations','TestDecisionAuditSealedRoundtripAndNoOverwrite']
ENV=dict(os.environ,GOENV='off',GOWORK='off',GOAUTH='off',GOPROXY='off',GOMAXPROCS='2',
         GOTOOLCHAIN='local',TT_OFFLINE='1')


def build(root, change=False):
    archive=RELEASE/'dashboard-r807-source.tar.gz'
    ensure(sha256(archive.read_bytes()).hexdigest()==SOURCE_ARCHIVE,'r807 required')
    tree=stage(root/'reader')
    shutil.copyfile(HERE/'week_test.go.in',tree/'proactive_week_test.go')
    if change:
        subprocess.run(['git','apply','--whitespace=error',str(HERE/'protection.patch')],cwd=tree,check=True)
    subprocess.run(['go','test','-c','-race','-trimpath','-p','2','-mod=readonly','-o',str(root/'replay.test'),'.'],
                   cwd=tree,env=ENV,check=True,timeout=600)
    return tree


def study(root,change):
    trades=json.loads((DATA/'trades.json').read_bytes())['cases']
    bars=json.loads((DATA/'minutes.json').read_bytes())
    payload=[dict(Opened=t['opened'],Closed=t['closed'],Paid=float(t['paid']),Qty=t['qty'],Tick=float(t['tick']),
                 Bars=[dict(End=end,High=float(h),Close=float(c)) for end,h,c,v in seq])
             for t,seq in zip(trades,bars,strict=True)]
    names=['TestWeekTrace','TestLabProfitLock']+(EXTRA if change else [])
    profile=f'(version 1)(allow default)(deny network*)(deny file-write* (require-not (subpath "{root}")))'
    proc=subprocess.run(['/usr/bin/sandbox-exec','-p',profile,str(root/'replay.test'),
                         '-test.run=^('+'|'.join(names)+')$','-test.timeout=3m','-test.v'],
                        cwd=root,env=dict(PATH='/usr/bin:/bin',GOMAXPROCS='2',TMPDIR=str(root)),
                        input=json.dumps(payload).encode(),capture_output=True,timeout=200)
    out=proc.stdout.decode(errors='replace')
    errors=[l[:155] for l in out.splitlines() if '--- FAIL:' in l or '_test.go:' in l and 'M1/bid' not in l]
    ensure(proc.returncode==0 and all('--- PASS: '+name+' ' in out for name in names),
           'Check failed '+str(errors[-12:]))
    row,=[json.loads(s.removeprefix('week ')) for s in out.splitlines() if s.startswith('week ')]
    ensure([r['Minutes'] for r in row]==list(map(len,bars)),'missing minutes')
    print('engine tests',out.count('--- PASS:'),'minutes',sum(map(len,bars)),flush=True)
    return row


if __name__=='__main__':
    os.umask(0o077)
    with tempfile.TemporaryDirectory(dir='/private/tmp',prefix='tt-protection.') as d:
        root=Path(d)
        ensure(sys.argv[2:] in ([],['patched']),'specify output and optional patched')
        change=bool(sys.argv[2:])
        build(root,change)
        write(Path(sys.argv[1]),study(root,change))
