"""Local synthetic package tests. Run inside tools/clean_build.py."""
import os
from pathlib import Path
import shutil
import subprocess
import sys
import unittest

sys.path.insert(0,str(Path(__file__).resolve().parent))
import go_cache_packages as packages


class Classify(unittest.TestCase):
    def test_components(self):
        for name in (b'notatomloom/internal',b'abc/tradertip-demo',b'x/atomloom.ex',b'',
                     b'other[atomloom/pkg]',b'example.org/mytradertip'):
            self.assertEqual(packages.project(name),'')
        self.assertEqual(packages.project(b'example.org/atomloom/lib'),'atomloom')
        self.assertEqual(packages.project(b'tradertip/lib'),'tradertip')

    def test_compile(self):
        work=Path(os.environ['TT_BUILD_DIR']).resolve()
        self.assertEqual(work,Path(os.environ['GOCACHE']).parent)
        tree=work/'inputs'
        tree.mkdir()
        compiler=shutil.which('go')
        env={k:os.environ[k] for k in ('PATH','GOCACHE','GOTMPDIR','TMPDIR')}
        env.update(GOENV='off',GOTOOLCHAIN='local',GOAUTH='off',GOPROXY='off',GOWORK='off',GO111MODULE='off')
        def build(name,source='package sample\nfunc Data() int { return 1 }',imports=()):
            (tree/'sample.go').write_text(source+'\n')
            out=tree/('p'+str(len(list(tree.glob('*.a'))))+'.a')
            data=''.join(f'packagefile {k}={v}\n' for k,v in imports)
            (tree/'deps').write_text(data)
            subprocess.run(['/usr/bin/sandbox-exec','-p','(version 1)(allow default)(deny network*)',compiler,
                'tool','compile','-pack','-p',name,'-importcfg','deps','-o',str(out),'sample.go'],
                cwd=tree,env=env,check=True,timeout=30)
            return out
        def identify(item):
            with item.open('rb') as f:
                return packages.identify(f.fileno(),item.stat().st_size)
        for module in ('example.org/atomloom/lib','tradertip/internal/lib','example.org/notatomloom/lib'):
            with self.subTest(module=module):
                pkg=build(module)
                caller=build('main',f'package main\nimport "{module}"\nfunc main() {{ println(sample.Data()) }}',
                             [(module,pkg)])
                key=packages.project(module.encode())
                self.assertEqual(identify(pkg),'defined_'+key if key else 'otherArchive')
                self.assertEqual(identify(caller),'imports_'+key if key else 'otherArchive')
        sample=tree/'sample.go'
        self.assertEqual(identify(sample),'nonArchive')
        sample.write_bytes(b'!<arch>\n'+b'0'*60)
        self.assertEqual(identify(sample),'unknownHeader')


if __name__=='__main__':
    unittest.main()
