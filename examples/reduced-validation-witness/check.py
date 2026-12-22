"""Offline blind witness fixture; invoke with an explicitly trusted stock CLI."""
import argparse
import hashlib
import json
from pathlib import Path
import subprocess
from tempfile import TemporaryDirectory

RECEIPTS = {
    "single": "9be772a0e2c38a36ca5672670674ed3e9d61995c9b7999af79ca93eda795dae2",
    "double": "5f7c6d2ded9dc701c423d371240dcef2c18c8f2d26edc80bd8b6119dfc4db183",
    "local": "385f5371e92a293a756d78b4a880b261159cae2a54e7594365a465336be26256",
}

def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("stock_cli", type=Path)
    cli = parser.parse_args().stock_cli.resolve(strict=True)
    with TemporaryDirectory(prefix="atomloom-blind-witness-") as directory:
        run_cases(cli, Path(directory))

def run_cases(e, d):
    H = lambda raw: hashlib.sha256(raw).hexdigest()
    J = lambda obj: json.dumps(obj, separators=(",", ":")).encode()
    def write(n,b):
        p=d/n;p.write_bytes(b);return p,H(b)
    def cmd(*args):return subprocess.run([e,*args],capture_output=True,timeout=10)
    prefix='loom 1; formula blind_report; input rows:records; input scope:string; output scope=$inputs.scope; '
    P='records.group_count_compound@1.0.0'; C='records.count@1.0.0'; Q='logic.equal_int64@1.0.0'; O='logic.or@1.0.0'
    def pair(ortho):
        if ortho:return ('bool',[C,Q,O],prefix+'output value=false;',prefix+f'let n={C}(rows=$inputs.rows); let four={Q}(a=$steps.n,b=4); let one={Q}(a=$steps.n,b=1); let d={O}(a=$steps.four,b=$steps.one); output value=$steps.d;')
        return ('int64',[P,C],*[prefix+f'let groups={P}(rows=$inputs.rows,keys={json.dumps(keys)}); let n={C}(rows=$steps.groups); output value=$steps.n;' for keys in (['sku','warehouse'],['sku'])])
    def run(name,items,retained,pairs,ortho=False):
        kind,allow,a,b=pair(ortho)
        contract=write(name+'.contract.json',J(dict(description='opaque-candidate-contract',inputs=dict(rows='records',scope='string'),outputs=dict(scope='string',value=kind),allow=allow)))
        docs=[write(name+f'.{j}.loom',v.encode())[0] for j,v in enumerate([a,b])]
        pins=[]
        for doc in docs:
            q=cmd('contract-text',doc);assert not q.returncode,(q.stderr,q.stdout)
            pins.append(json.loads(q.stdout)['plan_hash'])
        rows=[dict(sku=s,warehouse=w) for s,w in items]
        case=write(name+'.case.json',J(dict(rows=rows,scope='sealed-orthogonal-cardinality' if ortho else 'sealed-distinct-inventory')))
        args=['reduce-validation-witness',*contract,docs[0],pins[0],docs[1],pins[1],'rows',*case]
        q=cmd(*args)
        if retained is None: assert q.returncode and not q.stdout and json.loads(q.stderr)['code']=='conflict',q;return
        expected=dict(schema=1,status='one_row_minimal',contract_sha256=contract[1],case_sha256=case[1],plan_sha256=pins,input_rows=len(rows),pairs=pairs,retained_ordinals=retained)
        assert q.returncode==0 and not q.stderr and json.loads(q.stdout)==expected,(q.stdout,q.stderr,expected)
        for index in [2,4,6,9]:
            bad=list(args);bad[index]='0'*64
            neg=cmd(*bad);assert neg.returncode and not neg.stdout and json.loads(neg.stderr)['code']=='conflict',neg
        if ortho:
            for indices in ([0],[0,1,2],[]):
                inp=write(name+'.subset.json',J(dict(rows=[rows[i] for i in indices],scope='sealed-orthogonal-cardinality')))[0]
                z=[json.loads(cmd('run-text',doc,'--input',inp).stdout) for doc in docs]
                assert z==[dict(scope='sealed-orthogonal-cardinality',value=False),dict(scope='sealed-orthogonal-cardinality',value=len(indices)==1)],z
        out=write(name+'.receipt.json',q.stdout)
        assert out[1]==RECEIPTS[name],(name,out[1])
        print(name,case[1],out[1],pins,retained,pairs)
    single=[('pad-a','N'),('007','North'),('pad-b','W'),('007','South'),('pad-c','E')]
    run('single',single,[1,3],9)
    run('equal',single[:3]+[('007','North')]+single[4:],None,None)
    run('double',[('pair-B','west'),('pad','M'),('pair-A','east'),('pair-B','south'),('pair-A','north')],[2,4],7)
    run('local',[('firth-31','A'),('elm-07','B'),('kiln-59','C'),('umber-12','D')],[0,1,2,3],5,True)


if __name__ == "__main__":
    main()
