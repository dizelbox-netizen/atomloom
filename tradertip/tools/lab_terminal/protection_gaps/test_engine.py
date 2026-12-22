"""Test only on a temporary copy. No sandbox runtime data or network in test processes."""
from pathlib import Path
import json
import os
import shutil
import subprocess
import sys

HERE = Path(__file__).resolve().parent
CY = HERE.parent/'protection_cycle'
sys.path.insert(0, str(CY))
import audit
from audit import baseline, stage, checked, RELEASE, SOURCE_ARCHIVE, ensure


def run(work):
    ensure(work.is_absolute() and work.name.startswith('build-') and
           Path(os.environ['GOCACHE']) == work/'cache' and shutil.disk_usage(work).free > 6*2**30,
           'run via tools/clean_build.py with free space')
    checked(RELEASE/'dashboard-r807-source.tar.gz', SOURCE_ARCHIVE)
    tree = stage(work/'reader')
    for patch in (baseline.HERE/'protection.patch', CY/'cycle.patch', HERE/'snapshot.patch'):
        subprocess.run(['git', 'apply', '--whitespace=error', str(patch)], cwd=tree, check=True)
    check = subprocess.check_output(['gofmt', '-l', 'engine_lab_guard.go', 'engine_lab_guard_test.go'], cwd=tree)
    ensure(not check.strip(), 'format patched files')
    shutil.copyfile(baseline.HERE/'week_test.go.in', tree/'proactive_week_test.go')
    subprocess.run(['go','test','-c','-race','-trimpath','-p','2','-mod=readonly',
                    '-o',str(work/'replay.test'),'.'], cwd=tree,env=baseline.ENV,check=True,timeout=600)
    print('Сборка для тестового брокера завершена.', flush=True)
    result = audit.compare(work)
    ensure(result['priceTraceUnchanged'] and result['changed'] == [] and
           result['suite']['guard'] == 76 and result['suite']['checks'] == 235, 'regression')
    subprocess.run(['go','vet','-p','2','-mod=readonly','.'],cwd=tree,env=baseline.ENV,check=True,timeout=360)
    return dict(result['suite'], vet=True, referenceMinutes=result['full'], priceTraceUnchanged=True)


if __name__ == '__main__':
    out = run(Path(os.environ['TT_BUILD_DIR']))
    print(json.dumps(out))
