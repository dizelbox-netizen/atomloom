"""Explicit reuse of a separately verified local procedure without a model."""
from pathlib import Path
import hashlib,json,subprocess,sys
from tempfile import TemporaryDirectory
import atomloom
from replay import run,native,require,ROOT

def digest(p):return hashlib.sha256(p.read_bytes()).hexdigest()

def proof(binary,work):
    original=run(binary,work)
    artifact=work/'pinned-reference.json';pin=digest(artifact)
    review=json.loads((ROOT/'review.json').read_bytes());plan=review['plan_sha256']
    fresh=work/'procedure-fresh.json';fresh.write_bytes((ROOT/'fresh.json').read_bytes())
    require(digest(fresh)==review['fresh_sha256'],'fresh bytes differ from independent review')
    args=[str(binary),'reference-procedure-prepare',str(artifact),pin,str(fresh),review['fresh_sha256'],'--expect-plan',plan,'--id','synthetic-adjustment','--version','1.0.0']
    p=subprocess.run(args,stdin=subprocess.DEVNULL,capture_output=True,timeout=15)
    require(p.returncode==0 and not p.stderr and p.stdout and not p.stdout.endswith(b'\n'),'canonical capsule prepare failed')
    capsule=work/'procedure.json';capsule.write_bytes(p.stdout);capsule_pin=digest(capsule)
    v=json.loads(p.stdout);require(v['reference_sha256']==pin and v['plan_sha256']==plan and v['fresh_sha256']==review['fresh_sha256'] and v['fresh_cases']==2,'wrong capsule metadata')
    require('expected' not in v and 'input' not in v,'raw fresh cases retained')
    # Fresh examples may now be absent; subsequent commands receive only the
    # independently retained capsule/plan pins, not original source data.
    fresh.unlink()
    base=[capsule,'--sha256',capsule_pin,'--expect-plan',plan]
    identity=native(binary,'reference-procedure-inspect',*base)
    require(identity['procedure_sha256']==capsule_pin and identity['document']==json.loads((ROOT/'reviewed-formula.json').read_bytes()),'wrong editable procedure')
    workspace=native(binary,'reference-procedure-workspace',*base,'--sample',ROOT/'workspace-sample.json','--expect-sample',review['workspace_sample_sha256'])
    require(json.loads(workspace['formula'])==identity['document'] and workspace['inputs']==(ROOT/'workspace-sample.json').read_text(),'workspace changed source or sample')
    # Unseen signed extreme exact output, independent integer arithmetic.
    inputs={'before':{'currency':'USD','minor':-9223372036854775808},'after':{'currency':'USD','minor':0},'units':1}
    path=work/'unseen.json';path.write_text(json.dumps(inputs,separators=(',',':')))
    expected={'adjusted':{'currency':'USD','minor':(inputs['before']['minor']-inputs['after']['minor'])*inputs['units']}}
    for name in ('source.json','calibration.json','fresh.json'):
        require(all(row['input']!=inputs for row in json.loads((ROOT/name).read_bytes())),'sample recycled')
    result=native(binary,'reference-procedure-run',*base,'--input',path,'--expect-input',digest(path))
    require(result['outputs']==expected and result['input_sha256']==digest(path) and result['procedure_sha256']==capsule_pin and result['plan_sha256']==plan,'exact unseen procedure failed')
    missing=work/'must-not-open';zero='0'*64
    native(binary,'reference-procedure-run',capsule,'--sha256',zero,'--expect-plan',plan,'--input',missing,'--expect-input',digest(path),rejection='conflict')
    native(binary,'reference-procedure-run',capsule,'--sha256',capsule_pin,'--expect-plan',zero,'--input',missing,'--expect-input',digest(path),rejection='conflict')
    native(binary,'reference-procedure-run',*base,'--input',path,'--expect-input',zero,rejection='conflict')
    tampered=work/'tampered.json';tampered.write_bytes(p.stdout+b' ')
    native(binary,'reference-procedure-run',tampered,'--sha256',digest(tampered),'--expect-plan',plan,'--input',missing,'--expect-input',digest(path),rejection='invalid_input')
    wrong=work/'wrong-fresh.json'
    native(binary,'reference-procedure-prepare',artifact,pin,wrong,digest(wrong),'--expect-plan',plan,'--id','synthetic-adjustment','--version','1.0.0',rejection='invalid_input')
    require(digest(capsule)==capsule_pin,'capsule mutated')
    return {'status':'explicit_pinned_procedure_reused','original':original,'fresh_cases':2,'plan_sha256':plan,'unseen_output':result['outputs'],'fresh_file_removed':True,'model_calls':0}

if __name__=='__main__':
    binary=Path(sys.argv[1]).resolve(strict=True);require(digest(binary)==sys.argv[2],'binary pin mismatch')
    module=Path(atomloom.__file__).resolve();require(module.is_relative_to(Path(sys.prefix).resolve()) and 'site-packages' in module.parts and sys.prefix!=sys.base_prefix,'use installed wheel outside source tree')
    with TemporaryDirectory(prefix='atomloom-reference-procedure-') as work:
        print(json.dumps(proof(binary,Path(work)),sort_keys=True))
