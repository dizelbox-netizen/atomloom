"""Prepare a compatible host and the next dashboard in scratch space only."""
import json
import os
from pathlib import Path
import shutil
import subprocess
import sys

HERE = Path(__file__).resolve().parent
sys.path.insert(0, str(HERE.parents[1]))
from tools.lab_queue.prepare_pinned_host import PARENT, VERSION, IMPL, identity, require, sha

FILES = {
    'boundary.go': '4547d79f886e5aeccbbf8acac4013eb092f06a10b300976ee86dda85f233cbe2',
    'boundary_test.go': '103a60a0efc374a361719202bb0deff19074607f50d482669faa541f83bc630a',
}


def replace(path, needle, replacement):
    text = path.read_text()
    require(text.count(needle) == 1, 'unrecognized adapter')
    path.write_text(text.replace(needle, replacement))


def stage(source, dest, local):
    require(dest.resolve().is_relative_to(Path('/private/tmp')) and not dest.exists(), 'new scratch folder required')
    before = VERSION if local else PARENT
    require(identity(source) == before, 'sources have changed')
    shutil.copytree(source, dest)
    require(identity(dest) == before, 'failed to clone source')
    library = dest / 'internal/replaycancel'
    library.mkdir()
    for name, pin in FILES.items():
        data = (HERE / 'replay_cancel' / (name + '.txt')).read_bytes()
        require(sha(data) == pin, 'adapter checksum')
        (library / name).write_bytes(data)
    host = dest / 'cmd/minuteworkerhost/main.go'
    replace(host, '"tradertip/internal/minutetrial"', '"tradertip/internal/minutetrial"\n\t"tradertip/internal/replaycancel"')
    replace(host, 'if err := minutetrial.RunWorker(r.Context(), implementation, r.Body, out);',
            'gate := replaycancel.New(r.Context())\n\t\tdefer gate.Close()\n\t\t'
            'if err := minutetrial.RunWorker(gate.Context, implementation, r.Body, gate.Stream(out));')
    if local:
        web = dest / 'web_research_queue_replay.go'
        replace(web, '"tradertip/internal/researchstore"', '"tradertip/internal/replaycancel"\n\t"tradertip/internal/researchstore"')
        replace(web, 'execute := request.Run\n\tif worker != nil {', '''execute := request.Run
    if worker == nil && request.Inputs != nil && plan.Protocol.Execution.CarryPositions {
        execute = func(ctx context.Context) (minutetrial.Report, error) {
            gate := replaycancel.New(ctx)
            defer gate.Close()
            q := request
            q.SessionProgress = gate.Progress(q.SessionProgress)
            q.VerificationProgress = gate.Progress(q.VerificationProgress)
            return q.Run(gate.Context)
        }
    }
    if worker != nil {''')
        subprocess.run(['gofmt', '-w', web], check=True)
    return identity(dest)


def build(work, old, candidate):
    require(work.parent == Path('/private/tmp') and work.is_dir(), 'private folder only')
    base = json.loads((work / 'build/identity.json').read_bytes())
    require(base['byteIdentical'] and base['source'] == PARENT and base['candidateSource'] == VERSION, 'missing preflight')
    env = dict(os.environ, CGO_ENABLED='1', GOENV='off', GOPROXY='off', GOWORK='off', GOMAXPROCS='2')
    out = work / 'guarded'
    out.mkdir()
    for source, local, name in [(old, False, 'pinned'), (candidate, True, 'next')]:
        root = out / name
        source_hash = stage(source, root, local)
        def go(*args):
            return subprocess.check_output(['go', *args], env=env, cwd=root, text=True).strip()
        def verify_package():
            build_id, obj = go('list', '-trimpath', '-mod=readonly', '-export', '-f',
                               '{{.BuildID}}\n{{.Export}}', './internal/minutetrial').splitlines()
            impl = sha(build_id.encode())
            proof = base['candidate' if local else 'original']
            require(impl == proof['implementation'] and build_id == proof['buildID']
                    and sha(Path(obj).read_bytes()) == proof['objectSHA256'], 'minute object changed')
            return impl
        impl = verify_package()
        binary = out / ('dashboard' if local else 'host')
        go('build', '-trimpath', '-mod=readonly', '-buildvcs=false', '-ldflags',
           '-X tradertip/internal/minutetrial.replayBuildSHA256=' + impl, '-o', str(binary),
           '.' if local else './cmd/minuteworkerhost')
        require(subprocess.check_output([binary, '--worker-implementation'], text=True, timeout=12).strip()
                == verify_package() == impl, 'probe failed')
        require(identity(root) == source_hash, 'source changed during build')
        pin = sha(binary.read_bytes())
        base[name] = dict(source=source_hash, binary=pin, implementation=impl)
        if not local:
            require(impl == IMPL, 'incompatible historical host')
            workers = out / 'workers'
            workers.mkdir()
            binary.rename(workers / (impl + '-' + pin + '.host'))
            base['binding'] = dict(implementationSHA256=impl, binarySHA256=pin)
            (workers / (impl + '.host.json')).write_text(json.dumps(base['binding']) + '\n')
        print(name, base[name], flush=True)
    (out / 'identity.json').write_text(json.dumps(base, indent=2) + '\n')


if __name__ == '__main__':
    os.umask(0o077)
    build(*(Path(s).resolve() for s in sys.argv[1:]))
