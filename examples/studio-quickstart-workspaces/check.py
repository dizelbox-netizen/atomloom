"""Independent semantic verifier for four synthetic Studio teaching workspaces.
Does not claim browser UI coverage. Supply trusted CLI path and digest.
"""
import hashlib,json,subprocess,sys,tempfile
from pathlib import Path

if not __debug__ or len(sys.argv)!=3:raise SystemExit("usage: python -B check.py CLI EXPECTED_CLI_SHA256")
cli=Path(sys.argv[1]).resolve(strict=True)
assert hashlib.sha256(cli.read_bytes()).hexdigest()==sys.argv[2]
root=Path(__file__).resolve().parent.parent
names=['studio-nested-step-values','studio-parallel-step-values','studio-selected-table','studio-named-output-edit']
L=-2**63;M=2**63-1
def expected(name,inputs,variant=''):
    if name=='studio-nested-step-values':
        return dict(left=dict(value=inputs['left']),right=dict(value=inputs['right']))
    if name=='studio-parallel-step-values':
        return dict(result=dict(main=dict(value=inputs['low']),source_b=dict(value=inputs['high'])))
    if name=='studio-selected-table':
        return dict(next=sorted(inputs['rows'],key=lambda item:item['id']))
    key='second' if variant=='-edited' else 'first'
    return dict(result=dict(main=dict(value=inputs[key].strip(' \t\r\n')),sibling=dict(value=inputs['sibling'].strip(' \t\r\n'))))

fixtures={}
for name in names:
    p=root/name;x=json.loads((p/'input.json').read_text());fixtures[name]=x
    assert expected(name,x)==json.loads((p/'expected.json').read_text())
    ws=json.loads((p/'workspace.json').read_text());assert ws==dict(format='atomloom.studio.workspace',version=1,formula=(p/'flow.loom').read_text(),inputs=(p/'input.json').read_text())
named=root/names[3];original=(named/'flow.loom').read_text()
anchor='  output value = $steps.first;';assert original.count(anchor)==1
inserted=original.replace(anchor,'  let inserted = text.trim@1.0.0(text=$inputs.second);\n'+anchor)
assert inserted==(named/'flow-inserted.loom').read_text()
assert inserted.replace(anchor,'  output value = $steps.inserted;')==(named/'flow-edited.loom').read_text()
for suffix in ('-inserted','-edited'):
    assert expected(names[3],fixtures[names[3]],suffix)==json.loads((named/f'expected{suffix}.json').read_text())

def call(*args):
    return subprocess.run([str(cli),*map(str,args)],stdin=subprocess.DEVNULL,capture_output=True,timeout=30)
cases=[
    (names[0],'',fixtures[names[0]]),(names[0],'',dict(left=L,right=M)),(names[0],'',dict(left=M,right=L)),
    (names[1],'',fixtures[names[1]]),(names[1],'',dict(low=9,high=-3)),(names[1],'',dict(low=M,high=L)),
    (names[2],'',fixtures[names[2]]),(names[2],'',dict(rows=list(reversed(fixtures[names[2]]['rows'])))),
    (names[2],'',dict(rows=[dict(id='Z',exact=1,nested={'label':'é'},blank_or_null=None),dict(id='A',exact=M,blank_or_null='',active=False)])),
    (names[3],'',fixtures[names[3]]),(names[3],'-inserted',fixtures[names[3]]),(names[3],'-edited',fixtures[names[3]]),
    (names[3],'-edited',dict(first=' first ',second='\tновое\n',sibling=' untouched ')),
    (names[3],'-inserted',dict(first=' first ',second='\tновое\n',sibling=' untouched '))]
bad=[
    (names[0],'',dict(left='17',right=1)),(names[0],'',dict(left=0)),
    (names[1],'',dict(low=1,high=False)),(names[1],'',dict(low=1.5,high=0)),
    (names[2],'',dict(rows='not records')),(names[2],'',dict(rows=[dict(id='ok'),{}])),
    (names[3],'',dict(first='one',second=True,sibling='stable')),(names[3],'-edited',dict(first='one',second='two'))]
with tempfile.TemporaryDirectory() as td:
    inp=Path(td)/'input.json'
    for name in names:
        p=root/name
        for source in p.glob('flow*.loom'):
            result=call('compile-text',source)
            assert result.returncode==0 and not result.stderr and json.loads(result.stdout)==json.loads(Path(str(source)+'.json').read_text()),(source,result.stdout,result.stderr)
    for name,suffix,x in cases:
        p=root/name;src=p/f'flow{suffix}.loom';inp.write_text(json.dumps(x,ensure_ascii=False))
        a,b=call('run-text',src,'--input',inp),call('run',Path(str(src)+'.json'),'--input',inp)
        assert a.returncode==b.returncode==0 and not a.stderr and not b.stderr,(name,suffix,a.stderr,b.stderr)
        assert a.stdout==b.stdout and json.loads(a.stdout)==expected(name,x,suffix),(name,suffix,a.stdout,expected(name,x,suffix))
    for name,suffix,x in bad:
        p=root/name;src=p/f'flow{suffix}.loom';inp.write_text(json.dumps(x))
        a,b=call('run-text',src,'--input',inp),call('run',Path(str(src)+'.json'),'--input',inp)
        assert a.returncode==b.returncode==1 and not a.stdout and not b.stdout,(name,suffix,a.returncode,b.returncode,a.stdout,b.stdout)
    for name in names:
        p=root/name;w=p/'workspace.json';h=hashlib.sha256(w.read_bytes()).hexdigest()
        c=call('check-workspace',w,'--expect-workspace',h);assert c.returncode==0 and not c.stderr,(name,c.stderr)
        plan=json.loads(c.stdout)['plan_hash']
        a=call('run-workspace',w,'--expect-plan',plan,'--expect-workspace',h)
        assert a.returncode==0 and not a.stderr and json.loads(a.stdout)==expected(name,fixtures[name]),(name,a.stdout,a.stderr)
        for stale in (call('run-workspace',w,'--expect-plan','0'*64,'--expect-workspace',h),call('run-workspace',w,'--expect-plan',plan,'--expect-workspace','0'*64)):
            assert stale.returncode!=0 and not stale.stdout
        assert hashlib.sha256(w.read_bytes()).hexdigest()==h
print(f'PASS {len(cases)} exact / {len(bad)} whole refusals, 6 semantic compiles, four byte-pinned Workspaces and stale-pin refusals')
