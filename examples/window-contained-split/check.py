"""Compare text and portable CLI bytes with an independent exact oracle."""
from pathlib import Path
from tempfile import TemporaryDirectory
import json
import runpy
import subprocess
import sys

HERE = Path(__file__).resolve().parent


def check(binary, scratch):
    oracle = runpy.run_path(str(HERE/'oracle.py'))['oracle']
    flow, portable, inputs = HERE/'flow.loom', scratch/'portable.json', scratch/'inputs.json'
    source_inputs = (HERE/'input.json').read_bytes()
    sample = json.loads(source_inputs)
    assert json.loads((HERE/'workspace.json').read_bytes()) == dict(
        format='atomloom.studio.workspace', version=1, formula=flow.read_bytes().decode(),
        inputs=source_inputs.decode())
    expected = json.loads((HERE/'expected.json').read_bytes())
    assert oracle(sample) == expected
    assert [expected[n] for n in ('train_count','holdout_count','excluded_count')] == [2,2,5]

    def cli(*args, bad=False):
        p = subprocess.run([binary, *args], cwd=scratch, capture_output=True,
                           stdin=subprocess.DEVNULL, timeout=15)
        if bad:
            assert p.returncode == 1 and not p.stdout, 'expected a no-output refusal'
        else:
            assert p.returncode == 0 and not p.stderr, p.stderr
        return p.stdout
    portable.write_bytes(cli('compile-text',flow))

    def run(data,bad=False):
        if bad:
            try:
                oracle(data)
            except AssertionError:
                pass
            else:
                raise AssertionError('oracle accepted negative')
        inputs.write_text(json.dumps(data),encoding='utf-8')
        a = cli('run-text',flow,'--input',inputs,bad=bad)
        b = cli('run',portable,'--input',inputs,bad=bad)
        assert a==b
        if not bad:
            out=json.loads(a)
            assert out==oracle(data)
            return out

    assert run(sample)==expected
    assert run(dict(sample,rows=sample['rows'][::-1]))['assignments']==expected['assignments'][::-1]
    assert run(dict(sample,rows=[]))==dict(assignments=[],train_count=0,holdout_count=0,excluded_count=0)
    touching=dict(sample,train_end=0,holdout_start=0,rows=[
        dict(id='train',start=-1,end=0),dict(id='holdout',start=0,end=1),dict(id='cross',start=-1,end=1)])
    assert [r['disposition'] for r in run(touching)['assignments']]==['train','holdout','excluded']
    first=sample['rows'][0]
    for bad in (dict(sample,holdout_start=-3),dict(sample,train_start=-2),
                dict(sample,rows=[first,first]),dict(sample,rows=[first,dict(id='late',start=4,end=4)]),
                dict(sample,rows=[first,dict(id='late',start=False,end=4)]),
                dict(sample,rows=[dict(first,id=f'r{i}') for i in range(65)])):
        run(bad,True)

if __name__=='__main__':
    if len(sys.argv)!=2 or not Path(sys.argv[1]).is_absolute():
        raise SystemExit('usage: check.py /absolute/path/to/atomloom')
    with TemporaryDirectory(prefix='atomloom-window-split-') as folder:
        check(Path(sys.argv[1]),Path(folder))
    print('Window-contained split: four ordered parity checks and six no-output refusals.')
