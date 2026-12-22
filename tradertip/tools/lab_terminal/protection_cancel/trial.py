"""Cancellation and conflicting broker responses on private r807 accounts."""
from decimal import Decimal as D
from pathlib import Path
from concurrent.futures import ThreadPoolExecutor
import json
import runpy
import shutil
import subprocess
import tempfile

HERE=Path(__file__).resolve().parent
pending=runpy.run_path(str(HERE.parent/'protection_pending/proof.py'))
co,prev,stage=pending['co'],pending['prev'],pending['stage']
ensure,replace=pending['ensure'],pending['replace']
OWNER=('clean','late','full','delayed','offline','foreign','reprice','refee','nofee','latefee','feeidentity')
EXTERNAL=('listed','higher','behind','price','fee','missing')


def fixture(src):
    pending['fixture'](src,'forward')
    f=src/'transition_test.go'
    s=f.read_text()
    s=replace(s,'if timed := phase == "send" || phase == "settle" || phase == "again"; timed {','''
    if phase=="settle" || phase=="again" {
        b.cancellationStep(t,e,store,account,phase,manual,before)
        return
    }
    if phase=="send" {''')
    s=replace(s,'type stagedBroker struct {','''type stagedBroker struct {
        prior broker.Order
        external bool
        listed, cancels, afterCancel int''')
    i=s.index('func (b *stagedBroker) WorkingOrders()')
    j=s.index('func (b *stagedBroker) OrderState(id string)',i)
    s=s[:i]+'''func (b *stagedBroker) WorkingOrders() ([]broker.Order,error) {
        return b.listProgress()
    }
    '''+s[j:]
    s=replace(s,'b.reads++','''b.reads++
        o,err:=b.addressProgress()
        if err!=nil {return nil,err}''')
    s+='\n'+(HERE/'exchange.go.in').read_text()+'\n'+(HERE/'observe.go.in').read_text()
    proc=subprocess.run(['gofmt'],input=s,text=True,capture_output=True)
    ensure(proc.returncode==0,proc.stderr[:240])
    f.write_text(proc.stdout)


def prepare(root,work,path,manual,code,name):
    price=D('100.70' if path=='peak' else '99.83')
    cash=D('9499.75')+price*2*D('0.9995')
    for binary,phase,mode,receipt in [
            ('reader','buy','control','buy 5 1 5 9499.75000000 1'),
            (name,'arm','control','arm 6 0 5 9499.75000000 2'),
            (name,'send','split_restart_'+manual,f'send 1 3 {cash:.8f} 4 {str(manual=="manual").lower()}')]:
        expected=stage.BINARY if binary=='reader' else code
        answer=co['run_step'](root,work,binary,phase,path,mode,expected)
        ensure(answer==receipt,phase+' receipt')


def examine(root,work,driver,path,manual,kind,code):
    key='_'.join((path,manual,kind))
    result={}
    before=prev['inventory'](work)
    stable=[k for k in before if k.startswith('segment-') or k.endswith(('submissions.jsonl','entry-preflights.jsonl','runtime-settings.json'))]
    ensure(len(stable)>=11,'missing setup evidence')
    for phase in ('settle','again'):
        receipt=co['run_step'](root,work,driver,phase,path,kind+'_restart_'+manual,code)
        ensure(receipt==phase,key+' response')
        snapshot=prev['inventory'](work)
        ensure(all(snapshot[f]==before[f] for f in stable),key+' historical mutation')
        result[phase]=json.loads((work/(phase+'.json')).read_bytes())
    return key,result


def branch(root,name,code,path,manual,kinds):
    # Run a new process at each boundary. Restore each branch to the same
    # absolute account path so native store references never change.
    with tempfile.TemporaryDirectory(dir=root,prefix='cancel-') as tmp:
        base=Path(tmp)
        work=base/'account'
        work.mkdir()
        prepare(root,work,path,manual,code,name)
        saved=base/'saved'
        work.rename(saved)
        before=prev['inventory'](saved)
        out={}
        for kind in kinds:
            ensure(shutil.disk_usage(root).free>4*2**30,'disk reserve')
            shutil.copytree(saved,work)
            ensure(prev['inventory'](work)==before,'prefix copy')
            key,row=examine(root,work,name,path,manual,kind,code)
            out[key]=row
            shutil.rmtree(work)
        ensure(prev['inventory'](saved)==before,'original prefix')
    ensure(not base.exists(),'account remains')
    return out
