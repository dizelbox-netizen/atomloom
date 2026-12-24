"""Independent references for finite saved editor protocol. No editor/server access."""
from pathlib import Path
import hashlib,json,random,re,sys,subprocess,tempfile,copy
ROOT=Path(__file__).resolve().parent
OPS=[
 ('decode_frames','lsp.decode_saved_content_length_frames',dict(wire='string'),'w129FrameDecode'),
 ('encode_frames','lsp.encode_saved_content_length_frames',dict(bodies='array'),'w129FrameEncode'),
 ('positions','lsp.resolve_saved_line_positions',dict(text='string',encoding='string',positions='records'),'w129Position'),
 ('offsets','lsp.resolve_saved_byte_offsets',dict(text='string',encoding='string',offsets='array'),'w129Offset'),
 ('changes','lsp.replay_saved_versioned_document_changes',dict(text='string',base_sha256='string',encoding='string',version='int64',updates='records'),'w129Changes'),
 ('edits','lsp.apply_saved_simultaneous_text_edits',dict(text='string',base_sha256='string',encoding='string',edits='records'),'w129Edits'),
 ('decode_tokens','lsp.decode_saved_semantic_token_data',dict(text='string',encoding='string',legend='object',data='array'),'w129TokenDecode'),
 ('encode_tokens','lsp.encode_saved_semantic_token_data',dict(text='string',encoding='string',legend='object',tokens='records'),'w129TokenEncode'),
 ('delta','lsp.apply_saved_semantic_token_delta',dict(text='string',encoding='string',legend='object',data='array',base_sha256='string',edits='records'),'w129TokenDelta'),
 ('symbols','lsp.audit_saved_document_symbol_hierarchy',dict(text='string',encoding='string',symbols='records',cursor='object'),'w129Symbols'),
 ('diagnostics','lsp.reconcile_saved_diagnostic_ranges',dict(text='string',base_sha256='string',encoding='string',edits='records',diagnostics='records'),'w129Diagnostics')]
def exact(a,b):
    assert type(a) is type(b),(a,b)
    if type(a) is dict:
        assert a.keys()==b.keys()
        for k in a:exact(a[k],b[k])
    elif type(a) is list:
        assert len(a)==len(b)
        for x,y in zip(a,b):exact(x,y)
    else:assert a==b,(a,b)
def sha(s):return hashlib.sha256(s.encode()).hexdigest()
def vsha(v):return sha(json.dumps(v,separators=(',',':')))
def encframe(bodies):return dict(wire=''.join(f'Content-Length: {len(x.encode())}\r\n\r\n{x}' for x in bodies))
def decframe(wire):
    w=wire.encode();out=[];p=0
    while p<len(w):
        m=re.match(br'Content-Length: ([1-9][0-9]*)\r\n\r\n',w[p:]);n=int(m[1]);start=p+m.end()
        body=w[start:start+n].decode();json.loads(body);out.append(dict(body=body,body_offset=start,length=n,sha256=sha(body)));p=start+n
    assert p==len(w)
    return dict(frames=out)
def units(s,e):return len(s.encode('utf-8')) if e=='utf8' else len(s.encode('utf-16-le'))//2 if e=='utf16' else len(s)
def pos(l,c):return dict(line=l,character=c)
def rg(l,c,ll,cc):return dict(start=pos(l,c),end=pos(ll,cc))
def index(t,e):
    # Enumerate scalar boundaries using independent Python slicing/encoding.
    fwd={};rev={};prefix=0
    for j,s in enumerate(re.split(r'(?<=\n)',t)):
        bare=s[:-2] if s.endswith('\r\n') else s[:-1] if s.endswith('\n') else s
        for x in range(len(bare)+1):
            co=units(bare[:x],e);b=prefix+len(bare[:x].encode())
            fwd[j,co]=b;rev[b]=pos(j,co)
        prefix+=len(s.encode())
    return fwd,rev
def at(t,e,p):return index(t,e)[0][p['line'],p['character']]
def span(t,e,r):return at(t,e,r['start']),at(t,e,r['end'])
def p_ref(d):return dict(offsets=[at(d['text'],d['encoding'],p) for p in d['positions']],text_sha256=sha(d['text']))
def o_ref(d):return dict(positions=[index(d['text'],d['encoding'])[1][q] for q in d['offsets']],text_sha256=sha(d['text']))
def simultaneous(t,e,edits):
    ss=sorted((*(span(t,e,q['range'])),j,q['text']) for j,q in enumerate(edits))
    b=t.encode()
    for a,z,j,s in reversed(ss):b=b[:a]+s.encode()+b[z:]
    return b.decode(),ss
def edits_ref(d):
    t,ss=simultaneous(d['text'],d['encoding'],d['edits'])
    return dict(text=t,sha256=sha(t),base_order=[x[2] for x in ss])
def changes_ref(d):
    t=d['text'];trace=[];ver=d['version']
    for u in d['updates']:
        for q in u['changes']:
            if 'range' in q:t,_=simultaneous(t,d['encoding'],[q])
            else:t=q['text']
        ver=u['version'];trace.append(dict(version=ver,sha256=sha(t)))
    return dict(text=t,sha256=sha(t),version=ver,updates=trace)
def decode_tokens(data):
    l=c=0;out=[]
    for dl,dc,n,ty,mod in zip(data[::5],data[1::5],data[2::5],data[3::5],data[4::5]):
        c=dc if dl else c+dc;l+=dl
        out.append(dict(line=l,character=c,length=n,type=ty,modifiers=mod))
    return dict(tokens=out,data_sha256=vsha(data))
def encode_tokens(tokens):
    prev=(0,0);out=[]
    for q in tokens:
        l,c=q['line'],q['character'];out.extend([l-prev[0],c if l!=prev[0] else c-prev[1],q['length'],q['type'],q['modifiers']]);prev=l,c
    return dict(data=out,data_sha256=vsha(out))
def delta_ref(d):
    out=d['data'][:]
    for q in sorted(d['edits'],key=lambda q:q['start'],reverse=True):out[q['start']:q['start']+q['delete_count']]=q['data']
    return dict(data=out,**decode_tokens(out))
def symbols_ref(d):
    t,e=d['text'],d['encoding'];ss=d['symbols'];cursor=at(t,e,d['cursor'])
    rr=[span(t,e,q['range']) for q in ss];sel=[span(t,e,q['selection_range']) for q in ss];issues=[]
    for j,(a,b) in enumerate(rr):
        p=ss[j]['parent'];sa,sb=sel[j]
        if sa<a or sb>b:issues.append(dict(kind='selection_outside_symbol',ordinal=j,other=-1))
        if p>=0 and (a<rr[p][0] or b>rr[p][1]):issues.append(dict(kind='child_outside_parent',ordinal=j,other=p))
        for h in range(j):
            if ss[h]['parent']==p and max(a,rr[h][0])<min(b,rr[h][1]):issues.append(dict(kind='sibling_overlap',ordinal=j,other=h))
    path=[j for j,(a,b) in enumerate(rr) if a<=cursor<b] if not issues else []
    return dict(consistent=not issues,issues=issues,cursor_path=path)
def diag_ref(d):
    t,e=d['text'],d['encoding'];after,ss=simultaneous(t,e,d['edits']);rev=index(after,e)[1];out=[]
    for j,q in enumerate(d['diagnostics']):
        a,b=span(t,e,q['range']);status='unchanged_range_translated';r=None
        if any(a<x<b if x==y else max(a,x)<min(b,y) for x,y,_,s in ss):status='intersecting_edit'
        else:
            shift=sum(len(s.encode())-(y-x) for x,y,_,s in ss if y<=a)
            if a+shift not in rev or b+shift not in rev:status='boundary_changed'
            else:
                assert t.encode()[a:b]==after.encode()[a+shift:b+shift]
                r=dict(start=rev[a+shift],end=rev[b+shift])
        out.append(dict(ordinal=j,status=status,range=r))
    return dict(text_sha256=sha(after),diagnostics=out)
BODIES=['{"jsonrpc":"2.0","id":9223372036854775807,"result":"привет"}','[{"jsonrpc":"2.0","method":"example"}]']
T='A😀\r\nβx\nend';E='utf16'
ED=[dict(range=rg(1,0,1,1),text='γγ'),dict(range=rg(0,0,0,0),text='!')]
UP=[dict(version=8,changes=[dict(range=rg(0,1,0,3),text='Ω',range_length=2),dict(range=rg(0,2,0,2),text='!')]),dict(version=10,changes=[dict(range=rg(1,0,1,2),text='z')])]
TT='ab😀c\nx yz';LEG=dict(types=['word','symbol'],modifiers=['decl','local'])
DATA=[0,0,2,0,1,0,2,2,1,0,1,0,1,0,2,0,2,2,0,3]
ST='root:\n  a\n  b\n';SYM=[dict(name='root',parent=-1,range=rg(0,0,3,0),selection_range=rg(0,0,0,4)),dict(name='a',parent=0,range=rg(1,2,1,3),selection_range=rg(1,2,1,3)),dict(name='b',parent=0,range=rg(2,2,2,3),selection_range=rg(2,2,2,3))]
FIX=[
 dict(wire=encframe(BODIES)['wire']),dict(bodies=BODIES),
 dict(text=T,encoding=E,positions=[pos(0,0),pos(0,1),pos(0,3),pos(1,0),pos(2,3)]),
 dict(text=T,encoding=E,offsets=[0,1,5,7,14]),
 dict(text=T,base_sha256=sha(T),encoding=E,version=7,updates=UP),
 dict(text=T,base_sha256=sha(T),encoding=E,edits=ED),
 dict(text=TT,encoding=E,legend=LEG,data=DATA),
 dict(text=TT,encoding=E,legend=LEG,tokens=decode_tokens(DATA)['tokens']),
 dict(text=TT,encoding=E,legend=LEG,data=DATA,base_sha256=vsha(DATA),edits=[dict(start=19,delete_count=1,data=[1]),dict(start=3,delete_count=1,data=[1])]),
 dict(text=ST,encoding=E,symbols=SYM,cursor=pos(2,2)),
 dict(text=T,base_sha256=sha(T),encoding=E,edits=ED,diagnostics=[dict(range=rg(0,1,0,3)),dict(range=rg(1,0,1,1)),dict(range=rg(2,0,2,3))])]
REF=[lambda d:decframe(d['wire']),lambda d:encframe(d['bodies']),p_ref,o_ref,changes_ref,edits_ref,lambda d:decode_tokens(d['data']),lambda d:encode_tokens(d['tokens']),delta_ref,symbols_ref,diag_ref]
def fixture_expected():return {op[0]:ref(d) for op,ref,d in zip(OPS,REF,FIX)}
def generated():
    rnd=random.Random(129)
    for j in range(10):
        bodies=[json.dumps(dict(jsonrpc='2.0',id=j,result=s),ensure_ascii=False) for s in ('😀','Русский','a&b')]
        for ix,d in [(0,dict(wire=encframe(bodies)['wire'])),(1,dict(bodies=bodies))]:yield ix,d,REF[ix](d)
        e=['utf8','utf16','utf32'][j%3]
        t=''.join(rnd.choice('abβ😀') for _ in range(6))+'\r\n'+''.join(rnd.choice('aβ😀') for _ in range(5))+'\n'
        fw,rv=index(t,e);pp=[pos(*k) for k in fw];oo=list(rv)
        for ix,d in [(2,dict(text=t,encoding=e,positions=pp)),(3,dict(text=t,encoding=e,offsets=oo))]:yield ix,d,REF[ix](d)
        a=next(k[1] for k in fw if k[0]==0 and k[1]>0)
        updates=[dict(version=2,changes=[dict(range=rg(0,0,0,a),text='X'),dict(range=rg(0,1,0,1),text='😀')])]
        edits=[dict(range=rg(1,0,1,0),text='!'),dict(range=rg(0,0,0,a),text='Z')]
        for ix,d in [(4,dict(text=t,encoding=e,base_sha256=sha(t),version=1,updates=updates)),(5,dict(text=t,encoding=e,base_sha256=sha(t),edits=edits))]:yield ix,d,REF[ix](d)
        txt='abcd\nxyz';data=[0,0,1,j%2,0,0,1,1,1,j%4,1,0,2,0,1]
        for ix,d in [(6,dict(text=txt,encoding=e,legend=LEG,data=data)),(7,dict(text=txt,encoding=e,legend=LEG,tokens=decode_tokens(data)['tokens'])),(8,dict(text=txt,encoding=e,legend=LEG,data=data,base_sha256=vsha(data),edits=[dict(start=3,delete_count=1,data=[1-j%2])]))]:yield ix,d,REF[ix](d)
        sy=copy.deepcopy(SYM)
        if j%2:sy[2]['range']=rg(1,2,2,3)
        d=dict(text=ST,encoding=e,symbols=sy,cursor=pos(j%2+1,2));yield 9,d,REF[9](d)
        ends=max(k[1] for k in fw if k[0]==1)
        d=dict(text=t,encoding=e,base_sha256=sha(t),edits=edits,diagnostics=[dict(range=rg(0,0,0,a)),dict(range=rg(1,0,1,ends))]);yield 10,d,REF[10](d)
    # Exact CRLF interior refusal tested separately; empty document/tokens/frames allowed.
    for ix,d in [(0,dict(wire='')),(1,dict(bodies=[])),(2,dict(text='',encoding='utf16',positions=[pos(0,0)])),(3,dict(text='',encoding='utf32',offsets=[0])),(6,dict(text='',encoding='utf8',legend=LEG,data=[])),(7,dict(text='',encoding='utf8',legend=LEG,tokens=[]))]:
        yield ix,d,REF[ix](d)
def mixed_body_cases():
    # The same two violations, with reverse insertion order and the names
    # swapped. A separate Python traversal checks which one wins.
    wide=[0]*4096
    cases=[(json.dumps(dict(b=wide,a='\ufffd')), 'Invalid'),(json.dumps(dict(b='\ufffd',a=wide)), 'Limit')]
    def reference(body):
        count=0
        def walk(x,depth):
            nonlocal count
            count+=1
            if count>4096 or depth>24:raise ValueError('Limit')
            if type(x) is str:
                if '\ufffd' in x:raise ValueError('Invalid')
            elif type(x) is dict:
                for key in sorted(x):
                    if '\ufffd' in key:raise ValueError('Invalid')
                    walk(x[key],depth+1)
            elif type(x) is list:
                for v in x:walk(v,depth+1)
        try:walk(json.loads(body),0)
        except ValueError as e:return str(e)
        return None
    for body,code in cases:
        assert '\ufffd' not in body and '\\ufffd' in body
        for _ in range(50):assert reference(body)==code
        yield 1,dict(bodies=[body]),code
        yield 0,dict(wire=encframe([body])['wire']),code

def refusals():
    # Explicit malformed and cap probes, with expected whole refusal class for direct tests.
    return [
    (0,dict(wire='Content-Length: 02\r\n\r\n{}'),'Invalid'),
    (0,dict(wire='Content-Length: 2\r\n\r\n{'),'Invalid'),
    (0,dict(wire='Content-Length: 2\r\nContent-Type: x\r\n\r\n{}'),'Invalid'),
    (1,dict(bodies=['{"x":1,"x":2}']),'Invalid'),
    (1,dict(bodies=['{"x":"\\ud800"}']),'Invalid'),
    (1,dict(bodies=['{}']*65),'Limit'),
    (2,dict(text='😀',encoding='utf16',positions=[pos(0,1)]),'Invalid'),
    (2,dict(text='a\rb',encoding='utf8',positions=[]),'Invalid'),
    (3,dict(text='a\r\nb',encoding='utf16',offsets=[2]),'Invalid'),
    (3,dict(text='β',encoding='utf8',offsets=[1]),'Invalid'),
    (4,dict(FIX[4],base_sha256='0'*64),'Conflict'),
    (4,dict(FIX[4],updates=[dict(version=7,changes=[dict(text='new')])]),'Conflict'),
    (4,dict(FIX[4],updates=[dict(version=8,changes=[dict(range=rg(0,1,0,3),text='Ω',range_length=1)])]),'Conflict'),
    (5,dict(FIX[5],edits=[ED[1],ED[1]]),'Conflict'),
    (5,dict(FIX[5],edits=[dict(range=rg(0,0,0,3),text='X'),dict(range=rg(0,1,0,3),text='Q')]),'Conflict'),
    (5,dict(FIX[5],edits=[dict(range=rg(0,0,0,0),text='\r')]),'Invalid'),
    (6,dict(FIX[6],data=[0,0,1,0]),'Invalid'),
    (6,dict(FIX[6],data=[0,0,2,0,4]),'Invalid'),
    (6,dict(FIX[6],data=[0,0,2,0,1,0,1,1,0,0]),'Conflict'),
    (6,dict(FIX[6],data=[0,2,1,0,0]),'Invalid'),
    (7,dict(FIX[7],tokens=list(reversed(FIX[7]['tokens']))),'Conflict'),
    (8,dict(FIX[8],base_sha256='0'*64),'Conflict'),
    (8,dict(FIX[8],edits=[dict(start=0,delete_count=1,data=[])]),'Invalid'),
    (8,dict(FIX[8],edits=[dict(start=0,delete_count=1,data=[0])]*2),'Conflict'),
    (9,dict(FIX[9],symbols=[dict(SYM[0],parent=0)]),'Invalid'),
    (10,dict(FIX[10],diagnostics=[dict(range=rg(0,0,0,0))]),'Invalid')]+list(mixed_body_cases())
def main():
    inp=json.loads((ROOT/'input.json').read_text());expected=json.loads((ROOT/'expected.json').read_text());exact(inp,{n+'_'+k:v for (n,_,_,_),d in zip(OPS,FIX) for k,v in d.items()});exact(expected,fixture_expected())
    assert expected['positions']['offsets']==[0,1,5,7,14]
    assert expected['changes']['text']=='AΩ!\r\nz\nend'
    assert expected['edits']['text']=='!A😀\r\nγγx\nend'
    assert expected['symbols']['cursor_path']==[0,2]
    assert [q['status'] for q in expected['diagnostics']['diagnostics']]==['unchanged_range_translated','intersecting_edit','unchanged_range_translated']
    refs=list(generated());assert len(refs)==116
    print(f'Independent saved-editor references: 11 fixture + {len(refs)} generated, {len(refusals())} refusal cases prepared')
    if sys.argv[1:]==['--oracle-only']:return
    cli=Path(sys.argv[1]).resolve();assert hashlib.sha256(cli.read_bytes()).hexdigest()==sys.argv[2]
    def call(*args):return subprocess.run([str(cli),*map(str,args)],capture_output=True,timeout=30)
    with tempfile.TemporaryDirectory(prefix='editor129-proof-') as td:
        td=Path(td);i=td/'input.json';j=td/'formula.json';l=td/'formula.loom'
        a=call('run-text',ROOT/'formula.loom','--input',ROOT/'input.json');b=call('run',ROOT/'formula.json','--input',ROOT/'input.json')
        assert a.returncode==b.returncode==0 and not a.stderr and not b.stderr and a.stdout==b.stdout,(a,b);exact(json.loads(a.stdout),expected)
        for ix,d,w,bad in [(ix,d,w,False) for ix,d,w in refs]+[(ix,d,None,True) for ix,d,_ in refusals()]:
            n,op,ports,_=OPS[ix];j.write_text(json.dumps(dict(schema=1,name='editor129_'+n,inputs=ports,steps=[dict(id='result',use=op+'@1.0.0',**{'with':{k:dict(ref='inputs.'+k) for k in ports}})],outputs=dict(result=dict(ref='steps.result')))))
            l.write_text('loom 1; formula editor129_'+n+'; '+''.join('input '+k+': '+v+'; ' for k,v in ports.items())+'let result = '+op+'@1.0.0('+', '.join(k+'=$inputs.'+k for k in ports)+'); output result=$steps.result;\n');i.write_text(json.dumps(d))
            a=call('run-text',l,'--input',i);b=call('run',j,'--input',i)
            if bad:assert a.returncode and b.returncode and not a.stdout and not b.stdout and a.stderr==b.stderr,(ix,d,a,b)
            else:assert a.returncode==b.returncode==0 and not a.stderr and not b.stderr and a.stdout==b.stdout,(ix,d,a,b);exact(json.loads(a.stdout),dict(result=w))
    print('Native dual DSL PASS')
if __name__=='__main__':main()
