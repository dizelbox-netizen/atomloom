"""Independent bounded structured wire/profile oracles, synthetic values only."""
from pathlib import Path
from urllib.parse import quote
import json,copy,random,sys,tempfile,hashlib,subprocess
ROOT=Path(__file__).resolve().parent
OPS=[
 ('encode_query','api.encode_declared_structured_query',dict(rules='records',values='object'),'w126EncodeQuery'),
 ('bind_query','api.bind_declared_structured_query',dict(rules='records',wire='string'),'w126BindQuery'),
 ('encode_path','api.encode_declared_structured_path_segment',dict(rule='object',input='object'),'w126EncodePath'),
 ('bind_path','api.bind_declared_structured_path_segment',dict(rule='object',wire='string'),'w126BindPath'),
 ('encode_header','api.encode_declared_simple_header_collection',dict(rule='object',input='object'),'w126EncodeHeader'),
 ('bind_header','api.bind_declared_simple_header_collection',dict(rule='object',wire='string'),'w126BindHeader'),
 ('collisions','api.audit_declared_query_name_collisions',dict(rules='records'),'w126Collision'),
 ('expression','api.evaluate_saved_link_runtime_expression',dict(exchange='object',expression='string'),'w126Expression'),
 ('compare','api.compare_declared_structured_parameter_wire_contracts',dict(before='records',after='records',witnesses='array'),'w126Compare'),
 ('graphql_input','api.coerce_declared_graphql_input_values',dict(schema='object',values='object'),'w126GraphInput'),
 ('graphql_null','api.audit_declared_graphql_null_propagation',dict(declarations='records',error_paths='array',envelope='object'),'w126GraphNull')]
def exact(a,b):
    assert type(a) is type(b),(a,b)
    if isinstance(a,dict):
        assert a.keys()==b.keys(),(a,b)
        for k in a:exact(a[k],b[k])
    elif isinstance(a,list):
        assert len(a)==len(b),(a,b)
        for x,y in zip(a,b):exact(x,y)
    else:assert a==b,(a,b)
def rule(name,kind,item='',fields=None,style='form',explode=False,required=True):
    return dict(name=name,style=style,kind=kind,item=item,fields={} if fields is None else fields,explode=explode,required=required)
def esc(s):return quote(s,safe='-._~',encoding='utf-8')
def scalar(v,k):
    if k=='string' and type(v) is str:return v
    if k=='int64' and type(v) is int and -(1<<63)<=v<(1<<63):return str(v)
    if k=='bool' and type(v) is bool:return 'true' if v else 'false'
    raise ValueError('not admitted')
def logical_tokens(r,v):
    if r['kind']=='scalar':return [scalar(v,r['item'])]
    if r['kind']=='array':
        if type(v) is not list or not v:raise ValueError('not admitted')
        return [scalar(x,r['item']) for x in v]
    if type(v) is not dict or set(v)!=set(r['fields']):raise ValueError('not admitted')
    return [s for k in sorted(v) for s in (k,scalar(v[k],r['fields'][k]))]
def query_wire(rs,vs):
    if any(k not in [r['name'] for r in rs] for k in vs):raise ValueError('unknown')
    pairs=[]
    for r in rs:
        n,k,style,expl=r['name'],r['kind'],r['style'],r['explode']
        if n not in vs:
            if r['required']:raise ValueError('absent')
            continue
        t=logical_tokens(r,vs[n]);forbid={'spaceDelimited':' ','pipeDelimited':'|'}.get(style)
        if forbid and any(forbid in x for x in t):raise ValueError('delimiter')
        q=[esc(x) for x in t]
        if style=='deepObject':pairs.extend((n+'['+key+']',val) for key,val in zip(t[::2],q[1::2]))
        elif k=='object' and expl:pairs.extend(zip(t[::2],q[1::2]))
        elif k=='array' and expl:pairs.extend((n,x) for x in q)
        else:pairs.append((n,{'spaceDelimited':'%20','pipeDelimited':'%7C'}.get(style,',').join(q)))
    return '&'.join(esc(k)+'='+v for k,v in pairs)
def single_wire(r,v,loc):
    k,style,expl=r['kind'],r['style'],r['explode'];t=logical_tokens(r,v);q=t if loc=='header' else [esc(x) for x in t]
    if style=='matrix':
        if k=='array' and expl:return ''.join(';'+esc(r['name'])+'='+x for x in q)
        if k=='object' and expl:return ''.join(';'+a+'='+b for a,b in zip(q[::2],q[1::2]))
        return ';'+esc(r['name'])+'='+','.join(q)
    sep='.' if style=='label' and expl else ','
    x=sep.join(a+'='+b for a,b in zip(q[::2],q[1::2])) if k=='object' and expl else sep.join(q)
    return ('.' if style=='label' else '')+x
def collisions(rs):
    owned={}
    for r in rs:
        if r['style']=='deepObject':names=[r['name']+'['+k+']' for k in r['fields']]
        elif r['kind']=='object' and r['explode']:names=list(r['fields'])
        else:names=[r['name']]
        for n in names:owned.setdefault(n,[]).append(r['name'])
    out=[dict(wire_name=k,owners=sorted(v)) for k,v in sorted(owned.items()) if len(v)>1]
    return dict(unambiguous=not out,collisions=out)
def lookup(v,path):
    for k in path:
        if isinstance(v,dict) and type(k) is str and k in v:v=v[k]
        elif isinstance(v,list) and (type(k) is int or (type(k) is str and k.isdigit() and str(int(k))==k)) and 0<=int(k)<len(v):v=v[int(k)]
        else:return False,None
    return True,v
def expression(d):
    e=d['exchange'];x=d['expression']
    if x=='$method':p=['request','method']
    elif x=='$statusCode':p=['response','status']
    elif '.body#' in x:
        pref,ptr=x[1:].split('#',1);p=pref.split('.')+([q.replace('~1','/').replace('~0','~') for q in ptr[1:].split('/')] if ptr else [])
    else:p=x[1:].split('.',2)
    found,val=lookup(e,p);return dict(found=found,value=val)
def compare(d):
    out=[];bn=an=bok=aok=0
    for i,v in enumerate(d['witnesses']):
        try:b=query_wire(d['before'],v)
        except ValueError:b=None
        try:a=query_wire(d['after'],v)
        except ValueError:a=None
        eq=b is not None and a is not None and b==a
        bn+=b is not None;an+=a is not None;bok+=eq;aok+=eq
        out.append(dict(ordinal=i,before_wire=b,after_wire=a,before_to_after=eq if b is not None else None,after_to_before=eq if a is not None else None,same_wire=eq if a is not None and b is not None else None))
    return dict(witnesses=out,before_admitted=bn,after_admitted=an,before_to_after_count=bok,after_to_before_count=aok,all_before_to_after=bok==bn if bn else None,all_after_to_before=aok==an if an else None)
def gql_scalar(k,n=False):return dict(kind='scalar',nullable=n,scalar=k)
def gql_list(t,n=False):return dict(kind='list',nullable=n,element=t)
def gql_obj(fields,n=False):return dict(kind='object',nullable=n,fields=fields)
def field(t,**kw):return dict(type=t,**kw)
def gql_input(d):
    defaults=[];single=[]
    def val(t,v,path):
        if v is None:
            assert t['nullable'];return None
        k=t['kind']
        if k=='scalar':
            if t['scalar']=='ID' and type(v) is int:return str(v)
            return v
        if k=='enum':assert v in t['values'];return v
        if k=='list':
            if type(v) is not list:single.append(path);v=[v]
            return [val(t['element'],x,path+'/'+str(i)) for i,x in enumerate(v)]
        out={}
        for key,f in sorted(t['fields'].items()):
            p=path+'/'+key
            if key in v:x=v[key]
            elif 'default' in f:defaults.append(p);x=f['default']
            else:assert f['type']['nullable'];continue
            out[key]=val(f['type'],x,p)
        return out
    out=val(d['schema'],d['values'],'');return dict(values=out,defaulted_paths=defaults,singleton_paths=single)
def gql_null(d):
    nulls={tuple(x['path']):x['nullable'] for x in d['declarations']};results=[]
    for i,p in enumerate(d['error_paths']):
        target=next(tuple(p[:j]) for j in range(len(p),-1,-1) if nulls[tuple(p[:j])])
        observed=None;status='missing'
        for j in range(len(target)+1):
            found,v=lookup(d['envelope']['data'],target[:j])
            if not found:break
            if v is None:observed=list(target[:j]);status='null_at_target' if j==len(target) else 'covered_by_null_ancestor';break
            if j==len(target):status='not_null'
        results.append(dict(ordinal=i,error_path=p,bubble_target=list(target),observed_null_path=observed,status=status,consistent=observed is not None))
    return dict(consistent=all(x['consistent'] for x in results),errors=results)
Q=[rule('ids','array','int64',explode=True),rule('filter','object',fields={'active':'bool','tag':'string'},style='deepObject',explode=True),rule('sort','array','string',style='pipeDelimited',required=False),rule('note','scalar','string',required=False)]
QV={'ids':[-(1<<63),(1<<63)-1],'filter':{'active':False,'tag':'a&b, c'},'sort':['x,y','space ok'],'note':''}
P=rule('places','array','string',style='label',explode=True);PV=['north east','x,y']
PB=rule('params','object',fields={'flag':'bool','num':'int64'},style='matrix',explode=True);PBV={'flag':False,'num':-7}
H=rule('h','object',fields={'active':'bool','n':'int64'},style='simple',explode=True);HV={'active':False,'n':-8}
C=[rule('filter','object',fields={'id':'string','tag':'string'},explode=True),rule('id','array','int64',explode=True)]
EX={'request':{'path':{'id':7},'query':{'page':1},'header':{'x-demo':'hello'},'method':'GET','body':None},'response':{'status':200,'header':{},'body':{'data':[{'x':None}]}}}
BE=[rule('ids','array','int64',explode=True,required=False)];AF=[rule('ids','array','int64',required=False)]
GSC=gql_obj({'id':field(gql_scalar('ID')),'items':field(gql_list(gql_scalar('Int'))),'mode':field(dict(kind='enum',nullable=False,values=['fast','slow']),default='fast'),'optional':field(gql_scalar('String',True)),'explicit':field(gql_scalar('String',True))})
GV={'id':42,'items':7,'explicit':None}
D=[dict(path=[],nullable=True),dict(path=['data'],nullable=True),dict(path=['data','items'],nullable=False),dict(path=['data','items',0],nullable=False),dict(path=['data','items',0,'name'],nullable=False),dict(path=['other'],nullable=True)]
FIX=[
 dict(rules=Q,values=QV),dict(rules=Q,wire=query_wire(Q,QV)),
 dict(rule=P,input={'value':PV}),dict(rule=PB,wire=single_wire(PB,PBV,'path')),
 dict(rule=H,input={'value':HV}),dict(rule=H,wire=single_wire(H,HV,'header')),
 dict(rules=C),dict(exchange=EX,expression='$response.body#/data/0/x'),
 dict(before=BE,after=AF,witnesses=[{'ids':[1]},{'ids':[1,2]},{},{'ids':None}]),
 dict(schema=GSC,values=GV),dict(declarations=D,error_paths=[['data','items',0,'name'],['other']],envelope={'data':{'data':None,'other':'unexpected'}})]
# For inverse positive cases, expected typed values independently generated from
# canonical Python encoder, never from Go or a decoder mirroring its implementation.
def fixture_expected():
    return [dict(wire=query_wire(Q,QV)),dict(values=QV),dict(wire=single_wire(P,PV,'path')),dict(value=PBV),dict(wire=single_wire(H,HV,'header')),dict(value=HV),collisions(C),expression(FIX[7]),compare(FIX[8]),gql_input(FIX[9]),gql_null(FIX[10])]
def generated():
    rng=random.Random(126)
    for j in range(10):
        q=[rule('a','array','string',style=['form','spaceDelimited','pipeDelimited'][j%3],explode=(j%3==0 and j%2==0)),rule('obj','object',fields={'x':'int64','z':'bool'},style='deepObject' if j%2 else 'form',explode=(j%2==1))]
        v={'a':[str(j)+'&x', 'кириллица', 'x,y'],'obj':{'x':rng.randrange(-1000,1000),'z':bool(j%2)}}
        wire=query_wire(q,v);yield 0,dict(rules=q,values=v),dict(wire=wire);yield 1,dict(rules=q,wire=wire),dict(values=v)
        pr=rule('a','object' if j%2 else 'array','' if j%2 else 'string',fields={'a':'bool','b':'int64'} if j%2 else {},style=['simple','label','matrix'][j%3],explode=bool(j%2))
        pv={'a':bool(j%3),'b':-j} if j%2 else ['x,y','t'+str(j)]
        wire=single_wire(pr,pv,'path');yield 2,dict(rule=pr,input={'value':pv}),dict(wire=wire);yield 3,dict(rule=pr,wire=wire),dict(value=pv)
        hr=rule('header','array' if j%2 else 'object','string' if j%2 else '',fields={} if j%2 else {'active':'bool','n':'int64'},style='simple',explode=bool(j%3))
        hv=['a-b',str(j)] if j%2 else {'active':bool(j%2),'n':j}
        wire=single_wire(hr,hv,'header');yield 4,dict(rule=hr,input={'value':hv}),dict(wire=wire);yield 5,dict(rule=hr,wire=wire),dict(value=hv)
        rules=C if j%2 else [rule('obj','object',fields={'id':'string'},style='deepObject',explode=True),rule('id','scalar','int64')]
        d=dict(rules=rules);yield 6,d,collisions(rules)
        d=dict(exchange=EX,expression=['$request.path.id','$request.query.page','$request.header.x-demo','$response.header.nope','$method','$statusCode','$request.body#','$request.body#/absent','$response.body#/data/0/x','$response.body#/data/9/x'][j]);yield 7,d,expression(d)
        d=dict(before=BE,after=AF,witnesses=[{'ids':[j]},{'ids':[j,j+1]},{},{'ids':[]},{'ids':True}]);yield 8,d,compare(d)
        d=dict(schema=GSC,values={'id':str(j) if j%2 else j,'items':[j,-j] if j%2 else j,'explicit':None});yield 9,d,gql_input(d)
        data=[{'data':None,'other':None},None,{'data':{'items':[{'name':'x'}]},'other':None},{'data':{'items':[]}},{}][j%5]
        d=dict(declarations=D,error_paths=[['data','items',0,'name'],['other']],envelope={'data':data});yield 10,d,gql_null(d)
    # Additional independent contrasting profiles, including literal percent
    # delimiters, empty strings, nested defaults and null ancestor evidence.
    r=[rule('obj','object',fields={'a':'string','z':'bool'},explode=True),rule('items','array','string',explode=True)]
    v={'obj':{'a':'','z':True},'items':['','literal%20','+']}
    q=query_wire(r,v);yield 0,dict(rules=r,values=v),dict(wire=q);yield 1,dict(rules=r,wire=q),dict(values=v)
    pr=rule('items','array','string',style='matrix',explode=True);pv=['x;y','a=b','comma,']
    wire=single_wire(pr,pv,'path');yield 2,dict(rule=pr,input={'value':pv}),dict(wire=wire);yield 3,dict(rule=pr,wire=wire),dict(value=pv)
    hr=rule('h','object',fields={'a':'string','z':'bool'},style='simple');hv={'a':'token-7','z':True}
    wire=single_wire(hr,hv,'header');yield 4,dict(rule=hr,input={'value':hv}),dict(wire=wire);yield 5,dict(rule=hr,wire=wire),dict(value=hv)
    ex={'request':{},'response':{'body':{'a/b':{'~key':[None,17]}}}}
    for ptr in ('$response.body#/a~1b/~0key/0','$response.body#/a~1b/~0key/1','$response.body#/a~1b/~0key/01'):
        d=dict(exchange=ex,expression=ptr);yield 7,d,expression(d)
    nested=gql_obj({'inner':field(gql_obj({'n':field(gql_scalar('Int'),default=0),'unset':field(gql_scalar('String',True))}),default={}),
                    'ids':field(gql_list(gql_scalar('ID'))),'raw':field(gql_scalar('String',True))})
    d=dict(schema=nested,values={'ids':(1<<63)-1,'raw':None});yield 9,d,gql_input(d)
    decl=[dict(path=[],nullable=True),dict(path=['list'],nullable=False),dict(path=['list',0],nullable=True),dict(path=['list',0,'value'],nullable=False)]
    for data in ({'list':[None]},None):
        d=dict(declarations=decl,error_paths=[['list',0,'value']],envelope={'data':data});yield 10,d,gql_null(d)
def boundary_wire(extra=''):
    r=[rule('a','array','string'),rule('b','array','string')]
    v={'a':[' '*256]*64,'b':[' '*256]*21+[' '*55+'xx'+extra]}
    w=query_wire(r,v)
    assert len(w)==65536+len(extra)
    assert w=='a='+','.join(['%20'*256]*64)+'&b='+','.join(['%20'*256]*21+['%20'*55+'xx'+extra])
    return r,v,w

# Separate boundary generator keeps existing reference ordinals unchanged.
def boundaries():
    r,v,w=boundary_wire()
    yield 0,dict(rules=r,values=v),dict(wire=w)
    yield 1,dict(rules=r,wire=w),dict(values=v)
    for side in ('request','response'):
        d=dict(exchange={'request':{'header':{}},'response':{'header':{}}},expression='$'+side+'.header.'+'a'*256)
        yield 7,d,expression(d)

def refusals():
    r,v,w=boundary_wire('x')
    return [
      (0,dict(rules=r,values=v)),
      (1,dict(rules=r,wire=w)),
      (7,dict(exchange={'request':{'header':{}},'response':{'header':{}}},expression='$request.header.'+'a'*257)),
      (7,dict(exchange={'request':{'header':{}},'response':{'header':{}}},expression='$response.header.'+'a'*257)),
      (0,dict(rules=C,values={'filter':{'id':'x','tag':'y'},'id':[1]})),
      (0,dict(rules=[rule('a','array','string',style='spaceDelimited')],values={'a':['a b']})),
      (1,dict(rules=[rule('a','array','string')],wire='a=%2c')),
      (1,dict(rules=Q,wire=query_wire(Q,QV)+'&ids=1')),
      (2,dict(rule=rule('a','array','string',style='label',explode=True),input={'value':['x.y']})),
      (3,dict(rule=PB,wire=';num=-7;flag=false')),
      (4,dict(rule=H,input={'value':{'active':False,'n':'8'}})),
      (5,dict(rule=H,wire='n=-8,active=false')),
      (6,dict(rules=[rule('dup','scalar','int64')]*2)),
      (7,dict(exchange=EX,expression='$response.body#/bad~2')),
      (8,dict(before=C,after=AF,witnesses=[{}])),
      (9,dict(schema=GSC,values={'id':1,'items':2147483648})),
      (9,dict(schema=GSC,values={'id':1,'items':2,'mode':None})),
      (10,dict(declarations=D[1:],error_paths=[['other']],envelope={'data':None}))]
def main():
    inp=json.loads((ROOT/'input.json').read_text());expected=json.loads((ROOT/'expected.json').read_text())
    exact(inp,{n+'_'+k:v for (n,_,_,_),d in zip(OPS,FIX) for k,v in d.items()})
    for (n,_,_,_),v in zip(OPS,fixture_expected()):exact(v,expected[n])
    assert expected['encode_query']['wire'].startswith('ids=-9223372036854775808&ids=9223372036854775807&filter%5Bactive%5D=false')
    assert expected['collisions']==dict(unambiguous=False,collisions=[dict(wire_name='id',owners=['filter','id'])])
    assert expected['expression']==dict(found=True,value=None)
    assert expected['compare']['before_to_after_count']==2 and expected['compare']['after_to_before_count']==2
    assert expected['graphql_input']['values']==dict(id='42',items=[7],mode='fast',explicit=None)
    assert expected['graphql_null']['errors'][0]['bubble_target']==['data'] and not expected['graphql_null']['consistent']
    refs=list(generated())+list(boundaries());assert len(refs)==126
    # Independent semantic checks on generated encodings and typed inverse inputs.
    for j in range(0,110,11):
        enc,dec=refs[j],refs[j+1];assert enc[2]['wire']==dec[1]['wire'];exact(enc[1]['values'],dec[2]['values'])
        for off in (2,4):enc,dec=refs[j+off],refs[j+off+1];assert enc[2]['wire']==dec[1]['wire'];exact(enc[1]['input']['value'],dec[2]['value'])
    print(f'Independent API wire profiles: 11 fixture + {len(refs)} generated; {len(refusals())} native refusals prepared')
    if sys.argv[1:]==['--oracle-only']:return
    cli=Path(sys.argv[1]).resolve();assert hashlib.sha256(cli.read_bytes()).hexdigest()==sys.argv[2]
    def call(*args):return subprocess.run([str(cli),*map(str,args)],capture_output=True,timeout=30)
    with tempfile.TemporaryDirectory(prefix='apiwire126-proof-') as td:
        td=Path(td);i=td/'input.json';j=td/'formula.json';l=td/'formula.loom'
        a=call('run-text',ROOT/'formula.loom','--input',ROOT/'input.json');b=call('run',ROOT/'formula.json','--input',ROOT/'input.json')
        assert a.returncode==b.returncode==0 and not a.stderr and not b.stderr and a.stdout==b.stdout,(a,b);exact(json.loads(a.stdout),expected)
        for ix,d,w,bad in [(ix,d,w,False) for ix,d,w in refs]+[(ix,d,None,True) for ix,d in refusals()]:
            n,op,ports,_=OPS[ix];j.write_text(json.dumps(dict(schema=1,name='apiwire126_'+n,inputs=ports,steps=[dict(id='result',use=op+'@1.0.0',**{'with':{k:dict(ref='inputs.'+k) for k in ports}})],outputs=dict(result=dict(ref='steps.result')))))
            l.write_text('loom 1; formula apiwire126_'+n+'; '+''.join('input '+k+': '+v+'; ' for k,v in ports.items())+'let result = '+op+'@1.0.0('+', '.join(k+'=$inputs.'+k for k in ports)+'); output result=$steps.result;\n');i.write_text(json.dumps(d))
            a=call('run-text',l,'--input',i);b=call('run',j,'--input',i)
            if bad:assert a.returncode and b.returncode and not a.stdout and not b.stdout and a.stderr==b.stderr,(ix,d,a,b)
            else:assert a.returncode==b.returncode==0 and not a.stderr and not b.stderr and a.stdout==b.stdout,(ix,d,a,b);exact(json.loads(a.stdout),dict(result=w))
    print('Native dual DSL PASS')
if __name__=='__main__':main()
