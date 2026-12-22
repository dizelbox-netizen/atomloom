"""Run the four shell entry points with a stand-in compiler and no trading data."""
import os
from pathlib import Path
import shutil
import subprocess
import tempfile
import unittest

HERE = Path(__file__).resolve().parent
GO = r'''#!/bin/bash
set -eu
test -z "${GOCACHEPROG:-}"
for folder in "$GOCACHE" "$TMPDIR" "$GOTMPDIR"; do
    [[ $folder == "$SCRATCH/"* && -d $folder ]] || exit 93
    touch "$folder/generated"
done
echo "$GOCACHE" >> "$SCRATCH.log"
if [[ $FAIL == yes ]]; then exit 17; fi
while [[ $# -gt 0 ]]; do
    if [[ $1 == -o ]]; then
        printf '%s\n' '#!/bin/bash' 'test -d "$TMPDIR" || exit 9' 'if [[ $0 == */trial.test ]]; then test "$TT_NUMBERS" == 10,11; fi' > "$2"
        chmod +x "$2"
        break
    fi
    shift
done
'''


class ScriptCleanup(unittest.TestCase):
    def exercise(self, name, formula=False):
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp).resolve()
            work, scratch = root/'work area', root/'temp'
            for folder in (work/'source', work/'bin', scratch, root/'tools'/Path(name).parent):
                folder.mkdir(parents=True)
            (work/'bin/keep').write_text('keep')
            (root/'go').write_text(GO)
            (root/'go').chmod(0o700)
            shutil.copyfile(HERE/name, root/'tools'/name)
            if formula:
                # Standalone copies normally receive their simulator source from
                # the archive. Only the overlay markers matter to this test.
                overlay = root/'research/2026-12-14-r758-entry-budget/overlay.py'
                overlay.parent.mkdir(parents=True)
                overlay.write_text("""from pathlib import Path
import sys
(Path(sys.argv[1])/'replay.go').write_text('''
var structureInputs *formulamarket.MinuteStructureInputs
func main() {
type options struct {
MaxEntriesDay  int
calendar, inventory, scope, err := loadInputs(root, period)
type frozenSelection struct {
policy := calendar.Execution
if universe == "liquid" {
''')
""")
                for extra in ('batch.go.txt', 'extra.go.txt'):
                    (root/'tools/formula_search'/extra).touch()
                command = ['/bin/bash', root/'tools'/name, work/'bin']
            else:
                shutil.copyfile(HERE/'clean_build.py', root/'tools/clean_build.py')
                if 'lab_warmup' in name:
                    (root/'tools/lab_warmup/prepare.py').touch()
                    (root/'tools/lab_warmup/extend.go.txt').touch()
                command = ['/bin/bash', root/'tools'/name, work, '10', '11']
            env = dict(PATH=str(root)+':'+os.environ['PATH'], TMPDIR=str(scratch), SCRATCH=str(scratch),
                       GOCACHE=str(work/'bin'), GOTMPDIR=str(work/'bin'), GOCACHEPROG='forbidden')
            for fail, code in [('yes', 17), ('no', 0)]:
                with self.subTest(fail=fail):
                    p = subprocess.run(command, cwd=root, env=dict(env, FAIL=fail), timeout=25)
                    self.assertEqual(p.returncode, code)
                    self.assertTrue((root/'temp.log').read_text().strip())
                    (root/'temp.log').unlink()
                    self.assertFalse(list(scratch.iterdir()))
                    self.assertFalse(list((work/'source').iterdir()))
                    expected = {'keep'}
                    if formula and not code:
                        expected.update(('replay', 'replay-long', 'replay-extra', 'coverage', 'requirements', 'formula'))
                    self.assertEqual({p.name for p in (work/'bin').iterdir()}, expected)
                    self.assertEqual((work/'bin/keep').read_text(), 'keep')

    def test_formula(self):
        self.exercise('formula_search/build.sh', formula=True)

    def test_warmup(self):
        self.exercise('lab_warmup/run.sh')

    def test_reference(self):
        self.exercise('lab_warmup/build-ref.sh')

    def test_profit_lock(self):
        self.exercise('lab_profit_lock/test.sh')


if __name__ == '__main__':
    unittest.main()
