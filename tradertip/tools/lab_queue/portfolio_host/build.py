"""Build an alternative HTTP/2 host without changing the pinned replay package."""
from pathlib import Path
from hashlib import sha256
import json, os, subprocess, sys

here = Path(__file__).resolve().parent
root = here.parents[2]
verified = root/'docs/ui-audit/evidence/pinned-host-2026-12-15'
release = root/'data/sandbox-tests/SFB1/pilot-20261118/dashboard-release'
work = Path(sys.argv[1]).resolve()
def check(cond, msg):
    if not cond:
        raise ValueError(msg)
def digest(path):
    return sha256(path.read_bytes()).hexdigest()
check(not work.is_relative_to(root) and work.is_dir(), 'use a fresh private build folder')
os.umask(0o077)
env = dict(os.environ, GOMAXPROCS='3', GOENV='off', GOPROXY='off', GOWORK='off', CGO_ENABLED='1')
if not any(work.iterdir()):
    subprocess.run([sys.executable,'-B',verified/'build_host.py',release,work],cwd=root,env=env,check=True)
proof=json.loads((verified/'identity.json').read_bytes())
check(json.loads((work/'identity.json').read_bytes())==proof and digest(work/'rebuilt')==proof['dashboard'] and digest(work/'pinned-host')==proof['host'], 'originals differ')
src=work/'r758'
manifest=json.loads((release/'dashboard-r758-source-files.json').read_bytes())
check(digest(release/'dashboard-r758-source-files.json')==proof['manifest'], 'invalid manifest')
check({str(p.relative_to(src)):digest(p) for p in src.rglob('*') if p.is_file()}==manifest,'source mismatch')
host=src/'cmd/minuteworkerhost'
def go(*args):
    return subprocess.check_output(['go',*args],cwd=src,env=env,text=True).strip()
def check_package():
    build, path=go('list','-trimpath','-mod=readonly','-export','-f','{{.BuildID}}\n{{.Export}}','./internal/minutetrial').splitlines()
    check(build==proof['packageID'] and digest(Path(path))==proof['packageSHA256'],'changed replay object')
check_package()
main=host/'main.go'
body=main.read_text()
needle='out := workerResponse{w}'
check(body.count(needle)==1,'wrong server')
main.write_text(body.replace(needle,'out := &scheduledWriter{ctx: r.Context(), dst: workerResponse{w}, scheduler: pacing}\n\t\tdefer out.yield()'))
for part in ('scheduler','qos_darwin','qos_other','scheduler_test'):
    (host/(part+'.go')).write_bytes((here/(part+'.go.txt')).read_bytes())
check_package()
tests=go('test','-mod=readonly','-race','-count=3','-v','./cmd/minuteworkerhost')
(work/'tests.log').write_text(tests+'\n')
print(tests[-500:],flush=True)
binary=work/'scheduled-host'
go('build','-trimpath','-mod=readonly','-buildvcs=false','-ldflags','-X tradertip/internal/minutetrial.replayBuildSHA256='+proof['implementation'],'-o',str(binary),'./cmd/minuteworkerhost')
check_package()
check(subprocess.check_output(['/usr/bin/sandbox-exec','-p','(version 1)(allow default)(deny network*)',binary,'--worker-implementation'],text=True,env={'PATH':'/usr/bin:/bin'}).strip()==proof['implementation'],'probe')
result=dict(proof,scheduledHost=digest(binary),files={p.name:digest(p) for p in host.glob('*.go')},checks=tests.count('--- PASS:'))
(work/'scheduled.json').write_text(json.dumps(result,indent=2)+'\n')
print(result['scheduledHost'],flush=True)
