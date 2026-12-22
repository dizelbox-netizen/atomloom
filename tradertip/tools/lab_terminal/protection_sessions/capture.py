"""Compile the archived r807 minute check in a private directory and compare byte for byte."""
from pathlib import Path
from hashlib import sha256
import sys,json,gzip,subprocess,shutil,os,re

HERE=Path(__file__).resolve().parent
sys.path[:0]=[str(HERE),str(HERE.parent/'proactive_week')]
from windows import DOC,book,ensure
from review import ROOT
from exposure import minutes
from engine_replay import ENV,stage,RELEASE,SOURCE_ARCHIVE
from tools.lab_terminal.storage.stage import checked

RAW=ROOT/'ai_strategy_data/raw'
ARCHIVE=RAW/'moex-tqbr-schedule'
DAYS=['2026-12-%02d'%i for i in range(14,21)]


def manifest():
    base=ARCHIVE/'receipts'
    data={}
    for day in DAYS:
        folder=base/day.replace('-','/')
        names=[]
        for path in sorted(folder.glob('[a-f0-9]*.json')):
            ensure(path.resolve()==path and re.fullmatch('[a-f0-9]{64}',path.stem),'receipt path')
            names.append(path.stem)
        data[day]=names
    ensure(sum(map(len,data.values()))==344,'unexpected receipt set')
    return data


def collect(work):
    ensure(work.name.startswith('build-') and Path(ENV['GOCACHE'])==work/'cache','private cache')
    checked(RELEASE/'dashboard-r807-source.tar.gz',SOURCE_ARCHIVE)
    tree=stage(work/'r807')
    shutil.copyfile(HERE/'replay.go.in',tree/'protection_session_receipt_test.go')
    shutil.copyfile(HERE.parent/'proactive_week/week_test.go.in',tree/'week_test.go')
    exe=work/'replay.test'
    subprocess.run(['go','test','-c','-race','-trimpath','-p','2','-mod=readonly','-o',str(exe),'.'],
                   cwd=tree,env=ENV,timeout=550,check=True)
    print('Собрана проверка расписания r807',flush=True)
    payload=dict(Root=str(RAW),Pins=manifest(),
        Slots=[dict(Symbol=p['ticker'],End=t.isoformat(),Until=end.isoformat()) for p in book()
               for t,end in minutes(p['begin'],p['end'])])
    policy='(version 1)(allow default)(deny network*)(deny file-write*)'
    run=subprocess.run(['/usr/bin/sandbox-exec','-p',policy,str(exe),'-test.run=^TestProtectionSessionReceiptReplay$',
                        '-test.timeout=3m','-test.v'],input=json.dumps(payload).encode(),
                        capture_output=True,timeout=215,cwd=work,env=dict(PATH='/usr/bin:/bin',GOMAXPROCS='2',TMPDIR=str(work)))
    lines=run.stdout.splitlines()
    ensure(run.returncode==0 and any(s.startswith(b'--- PASS: TestProtectionSessionReceiptReplay ') for s in lines),
           'schedule replay failed '+str([s[:180] for s in lines if b'protection_session_receipt_test.go:' in s][:3]))
    [body]=[s[8:] for s in lines if s.startswith(b'windows ')]
    ensure(len(json.loads(body))==5805,'slot count')
    return gzip.compress(body,mtime=0),json.dumps(payload['Pins'],indent=1).encode()+b'\n'


if __name__=='__main__':
    data,pins=collect(Path(os.environ['TT_BUILD_DIR']))
    for name,raw in [('decisions.json.gz',data),('receipts.json',pins)]:
        file=DOC/name
        if file.exists():
            ensure(file.read_bytes()==raw,'simulation changed')
        else:
            with file.open('xb') as f:
                f.write(raw)
    print('Сверены 344 квитанции и 5 805 интервалов',sha256(data).hexdigest())
    from signals import compare
    compare(Path(os.environ['TT_BUILD_DIR']))
