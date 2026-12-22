"""Reproduce historical profile failures on sealed sandbox source archives."""
import json
import os
from pathlib import Path
import re
import runpy
import shutil
import signal
import sys
import tempfile

HERE=Path(__file__).resolve().parent
proof=runpy.run_path(str(HERE.parent/'protection_controls/proof.py'))
stage,reader,ensure=proof['stage'],proof['reader'],proof['ensure']
build_environment=proof['previous']['candidate']['build_environment']
PINS={
    758:('f8c5d26d0aab76dc882cbb44d1479f1e8ca0bb5bef993168b6999c2440c24a83','9da88ef30ec928be1a21b9ebda3c7874d9d6b7b8c850b49754adf9c1d49d90d8'),
    763:('273a1b4c3de070e36b39211b542ef516116598e2eeddcfa43d6abe4d2df0136c','e3df9485cb839cd006968cfa82c4de3072d5fb8e027021feaf574c8e2d317801'),
    768:('7739d72ce6fba7110cddeac867ccc5ea1cf713b629621a5ad699d8a7129271f2','f55b15d1935f24b54fe9f1123a7a92703769a78ac8cae697b53fc2d40ef89f87'),
    769:('ae7ccc86d76cff0fccbd8ed47bf30ab4888da771cc84dc780432b33a5cef8cfe','0761d3ccd4e0d7fc8c07b84e24a2bc22ba7477d8867cbf99a998dde1e2b6ab29'),
    770:('d3660f62625bfcfc281d8fa5f83e056a461593af121736f4e16eea384e87ec4c','fee8bc02bd919e87d0021316bb77a6a69335b92b7e0775547e9d010d5bf61c68'),
    771:('110cf44b4d932c88deaae99a0262ca1868bbdab8e17dd5e8b719dcee95409ac9','d1f0ded81d8544618de9f76b8abf02d728f81cbf5903dad96ae0a25e51e415f5'),
    791:('2a620a0dec9d581dd1b735b45fd02ac396f4aade27c3e6f0a0a37298dbe0a5ee','780bba9037a2d5ceb9d9f0b333a194d80bb9e66f997c36e843fd4a5ffefe9b97'),
    807:('d7b48a5bf30ad679cd424a7654193669950ad63880319fdd1905f28b3c976bf1','5e82ef3bbefd686502844252af10ea35c656981295791970955318f517d8adff'),
}


def trial(root,version,env):
    manifest,archive=PINS[version]
    ensure(shutil.disk_usage(root).free>4*2**30,'space')
    with tempfile.TemporaryDirectory(dir=root,prefix='trial-') as name:
        work=Path(name)
        src=work/'source'
        src.mkdir()
        stage.unpack(src,'r'+str(version),manifest,archive)
        shutil.copyfile(HERE/'archive_test.go.in',src/'historical_profile_test.go')
        binary=work/'archive.test'
        reader.compile_offline(src,['test','-c','-race','-trimpath','-ldflags=-s -w','-p','2','-mod=readonly',
                                    '-o',str(binary),'.'],env)
        sandbox=work/'temp'
        sandbox.mkdir()
        output=proof['run_test'](binary,sandbox,'^TestArchivedProfileContract$',manifest,write=True)
        row,=re.findall(r'(?m)^archive (true|false) (true|false) (true|false) (\d+) (\d+)$',output)
        declared,classified,broken=(word=='true' for word in row[:3])
        n,fixed=map(int,row[3:])
        ensure(declared==(version>=768) and classified==(version>=771) and broken==(768<=version<=770),'unexpected contract')
        ensure(n==(4 if declared else 2) and fixed==(4 if broken else 0),'incomplete exercise')
        ensure(not list(sandbox.iterdir()),'sandbox files remain')
    ensure(not work.exists(),'archive trial remains')
    print('r'+str(version),'сбоев',n if broken else 0,'после добавления поля успешно',fixed,flush=True)
    return dict(revision=version,source=manifest,archive=archive,declared=declared,classified=classified,
                cases=n,failed=n if broken else 0,restored=fixed)


def run(root,env):
    ensure(shutil.disk_usage(root).free>6*2**30,'space')
    results=[trial(root,i,env) for i in PINS]
    return dict(results=results,race=True,executionAuthorized=False,validatedOOS=False,installed=False)


if __name__=='__main__':
    for sig in (signal.SIGHUP,signal.SIGTERM):
        signal.signal(sig,proof['previous']['candidate']['proof']['PREVIOUS']['PREVIOUS']['interrupt'])
    with tempfile.TemporaryDirectory(dir='/private/tmp',prefix='tt-profile-archive.') as tmp:
        root=Path(tmp)
        report=run(root,build_environment(root,dict(reader.audit.baseline.ENV,CGO_ENABLED='1')))
    ensure(not root.exists(),'directory remains')
    proof['write'](Path(sys.argv[1])/'archive.json',report)
