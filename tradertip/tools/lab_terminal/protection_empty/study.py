"""Stage the cooldown check over the pinned combined-settlement lab, without touching the running service."""
import importlib.util
import json
from pathlib import Path
import re
import shutil
import subprocess
import sys
import tempfile

HERE = Path(__file__).resolve().parent
spec = importlib.util.spec_from_file_location("combined", HERE.parent / "protection_combined/study.py")
combined = importlib.util.module_from_spec(spec)
spec.loader.exec_module(combined)
old, late, stage, ensure = combined.old, combined.late, combined.stage, combined.ensure
DOC = old.EV / 'protection-empty-2026-12-21'
PARENT = json.loads((combined.DOC / 'combined.json').read_bytes())
source, templates = combined.extra, combined.templates


def extend(src):
    source(src)
    test = (src / 'transition_test.go').exists()
    if not test:
        ensure(old.source_id(combined.inventory(src)) == PARENT['source'], 'different base tree')
    subprocess.run(['git', 'apply', '--whitespace=error', str(HERE / 'cycle.patch')], cwd=src, check=True)
    shutil.copyfile(HERE / 'empty.go.in', src / 'engine_lab_empty.go')
    if test:
        shutil.copyfile(HERE / 'empty_test.go.in', src / 'engine_lab_empty_test.go')


def inputs():
    result = templates()
    for p in (HERE/'cycle.patch', HERE/'empty.go.in', HERE/'empty_test.go.in', DOC/'PROTOCOL.md'):
        result['empty/' + p.name] = stage.digest(p.read_bytes())
    return result


combined.extra = extend
late.templates = inputs


def focused(base):
    pins = late.pins(base)
    ensure(pins['source'] != PARENT['source'] and pins['program'] != PARENT['program'], 'wrong candidate')
    names = re.findall(r'^func (TestLabEmpty\w+)\(t \*testing.T\)', (HERE/'empty_test.go.in').read_text(), re.M)
    ensure(names, 'no new cases')
    with tempfile.TemporaryDirectory(dir=base, prefix='empty-') as folder:
        text, cases = old.prior['invoke'](base/'late.test', Path(folder), pins['program'], names, phase='empty')
        ensure('PRIVATE_TRANSPORT_MARKER' not in text and 'DATA RACE' not in text, 'unsafe output')
        print('Проверок с детектором гонок', len(cases), flush=True)
        return sorted(cases)


def run(base):
    passed = focused(base)
    controls = combined.run(base)
    for key in ('accounts', 'extended', 'regressions', 'singleSaleChecks', 'separateFees'):
        ensure(controls[key] == PARENT[key], 'regression ' + key)
    return dict(original=stage.SOURCE, parent=PARENT['program'], protocol=inputs()['empty/PROTOCOL.md'],
                program=controls['program'], source=controls['source'], checks=passed,
                combined=len(controls['accounts']), separate=controls['separateFees'], single=controls['singleSaleChecks'],
                regressions=controls['regressions'], extended=controls['extended'],
                installed=False, network=False, race=True, vet=True, executionAuthorized=False, validatedOOS=False)


if __name__ == '__main__':
    opts = sys.argv[1:]
    ensure(opts in ([], ['--save'], ['build'], ['focus'], ['save'], ['verify']), 'usage')
    if opts in ([], ['--save']):
        old.build()
        old.candidate(old.check())
    base = old.check()
    if opts in ([], ['--save'], ['build']):
        combined.compile_all(base)
    if opts == ['focus']:
        focused(base)
    elif opts != ['build']:
        data = (json.dumps(run(base), sort_keys=True, indent=2)+'\n').encode()
        path = DOC/'checks.json'
        if opts in (['save'], ['--save']):
            with path.open('xb') as handle:
                handle.write(data)
        else:
            ensure(path.read_bytes()==data, 'candidate or test results changed')
        print('Проверки завершены.')
