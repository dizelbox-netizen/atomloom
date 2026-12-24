"""Independent saved structured DOM synthetic references; no sites or network."""
from pathlib import Path
from itertools import combinations
from collections import Counter,defaultdict
from math import gcd
import hashlib,json,random,subprocess,sys,tempfile
ROOT=Path(__file__).resolve().parent
OPS=[
('bind','html.bind_saved_dom_fields_to_nearest_owner',dict(nodes='records',owners='array',candidates='records'),'d106Bind'),
('repeat','html.group_repeated_sibling_subtree_shapes',dict(nodes='records'),'d106Repeated'),
('predicates','html.minimum_labeled_dom_predicate_conjunction',dict(nodes='records',positive='array',negative='array',predicates='records'),'d106Conjunction'),
('address','html.build_unique_anchor_relative_dom_address',dict(nodes='records',target='int64',anchor_attribute='string'),'d106Address'),
('changes','html.audit_stable_identity_dom_changes',dict(before='records',after='records',identity_attribute='string'),'d106Changes'),
('cardinality','html.audit_owned_field_cardinality_and_uniqueness',dict(owners='array',bindings='records',rules='records'),'d106Cardinality'),
('choice','html.choose_declared_responsive_image_candidate_int',dict(candidates='records',slot_width='int64',dpr_milli='int64'),'d106ImageChoice'),
('image_audit','html.audit_saved_image_descriptor_dimensions_int',dict(observations='records'),'d106ImageAudit'),
('pages','html.audit_saved_pagination_link_graph',dict(start='string',pages='records'),'d106Pages'),
('headers','html.align_saved_hierarchical_header_rows',dict(before='array',after='array',rows='array'),'d106Headers'),
('text','html.normalize_saved_text_runs_with_source_spans',dict(runs='records'),'d106Text')]
def exact(a,b):
    assert type(a) is type(b),(a,b)
    if isinstance(a,dict):
        assert a.keys()==b.keys()
        for k in a:exact(a[k],b[k])
    elif isinstance(a,list):
        assert len(a)==len(b)
        for x,y in zip(a,b):exact(x,y)
    else:assert a==b,(a,b)
def wire(x):return json.dumps(x,sort_keys=True,separators=(',',':'),ensure_ascii=False)
def ancestor(nodes,i):
    out=[]
    while i>=0:out.append(i);i=nodes[i]['parent']
    return out
def bind(d):
    nodes=d['nodes'];owners=set(d['owners']);out=[]
    for i,c in enumerate(d['candidates']):
        paths=ancestor(nodes,c['node']);o=next((n for n in paths if n in owners),None)
        out.append(dict(c,candidate=i,owner=o,distance=paths.index(o) if o is not None else None))
    return dict(bindings=out)
def repeated(d):
    nodes=d['nodes']
    def sig(i):
        # Recursive tree representation independent of bottom-up strings.
        return (nodes[i]['tag'],tuple(sig(j) for j,n in enumerate(nodes) if n['parent']==i))
    def render(s):return s[0]+'('+''.join(render(t) for t in s[1])+')'
    out=[]
    for i in range(len(nodes)):
        groups=defaultdict(list)
        for j,n in enumerate(nodes):
            if n['parent']==i:groups[sig(j)].append(j)
        for k,v in sorted(groups.items(),key=lambda kv:render(kv[0])):
            if len(v)>1:out.append(dict(parent=i,shape=render(k),roots=v))
    return dict(groups=out)
def predicates(d):
    nodes=d['nodes'];pred=d['predicates']
    def match(n,p):
        if p['kind']=='tag':return n['tag']==p['name']
        if p['kind']=='attribute_present':return p['name'] in n['attributes']
        return n['attributes'].get(p['name'])==p['value']
    for k in range(len(pred)+1):
        for ids in sorted(combinations(range(len(pred)),k),key=lambda z:sum(1<<i for i in z)):
            m=[i for i,n in enumerate(nodes) if all(match(n,pred[j]) for j in ids)]
            if set(d['positive'])<=set(m) and not set(d['negative'])&set(m):return dict(found=True,predicates=list(ids),matched_nodes=m)
    return dict(found=False,predicates=None,matched_nodes=None)
def address(d):
    nodes=d['nodes'];target=d['target'];attr=d['anchor_attribute'];counts=Counter(n['attributes'].get(attr) for n in nodes);anc=ancestor(nodes,target)
    chosen=next((i for i in anc if nodes[i]['attributes'].get(attr) and counts[nodes[i]['attributes'][attr]]==1),None)
    anchor=chosen if chosen is not None else 0;path=[]
    for i in reversed(anc[:anc.index(anchor)]):
        n=nodes[i];rank=sum(j<i and v['parent']==n['parent'] and v['tag']==n['tag'] for j,v in enumerate(nodes));path.append(dict(tag=n['tag'],same_tag_index=rank))
    return dict(anchor=anchor,attribute=attr,value=nodes[anchor]['attributes'][attr] if chosen is not None else None,path=path)
def changes(d):
    key=d['identity_attribute'];B,A=d['before'],d['after']
    b={x['attributes'][key]:i for i,x in enumerate(B)};a={x['attributes'][key]:i for i,x in enumerate(A)}
    def parent(ns,i):return ns[ns[i]['parent']]['attributes'][key] if ns[i]['parent']>=0 else None
    common=sorted(b.keys()&a.keys());changed=[];inv=[]
    for k in common:
        x,y=B[b[k]],A[a[k]];p,q=parent(B,b[k]),parent(A,a[k]);attrs=sorted(z for z in x['attributes'].keys()|y['attributes'].keys() if x['attributes'].get(z)!=y['attributes'].get(z))
        if p!=q or x['tag']!=y['tag'] or x['text']!=y['text'] or attrs:changed.append(dict(id=k,before_parent=p,after_parent=q,tag_changed=x['tag']!=y['tag'],text_changed=x['text']!=y['text'],attribute_changes=attrs))
    for i,j in combinations(common,2):
        p=parent(B,b[i])
        if p is not None and p==parent(B,b[j])==parent(A,a[i])==parent(A,a[j]) and (b[i]<b[j])!=(a[i]<a[j]):inv.append(dict(parent=p,first=i,second=j))
    return dict(added=sorted(a.keys()-b.keys()),removed=sorted(b.keys()-a.keys()),changed=changed,sibling_order_inversions=inv)
def cardinality(d):
    bindings=d['bindings'];rules={r['field']:r for r in d['rules']};out=[];dup=[];unowned=sum(x['owner'] is None for x in bindings)
    for i in sorted(d['owners']):
        for f,r in sorted(rules.items()):
            c=sum(x['owner']==i and x['field']==f for x in bindings);out.append(dict(owner=i,field=f,count=c,valid=r['min']<=c<=r['max']))
    for f,r in sorted(rules.items()):
        if not r['unique_across_owners']:continue
        groups=defaultdict(set)
        for x in bindings:
            if x['field']==f and x['owner'] is not None:groups[wire(x['value'])].add(x['owner'])
        dup.extend(dict(field=f,value=json.loads(v),owners=sorted(s)) for v,s in sorted(groups.items()) if len(s)>1)
    return dict(valid=not unowned and all(x['valid'] for x in out) and not dup,unowned_count=unowned,cardinalities=out,cross_owner_duplicates=dup)
def choice(d):
    c=d['candidates'];mode=c[0]['mode'];target=d['dpr_milli']*(d['slot_width'] if mode=='w' else 1)
    def measured(x):return x['value']*(1000 if mode=='w' else 1)
    eligible=[(x['value'],i) for i,x in enumerate(c) if measured(x)>=target]
    i=min(eligible)[1] if eligible else max((x['value'],i) for i,x in enumerate(c))[1]
    return dict(index=i,**c[i],meets_target=measured(c[i])>=target)
def image_audit(d):
    a=d['observations'];rows=[];mismatch=[];unknown=[];desc=defaultdict(list);urls=defaultdict(set);aspects=defaultdict(list)
    for i,x in enumerate(a):
        desc[x['value']].append(i);w,h=x['intrinsic_width'],x['intrinsic_height']
        if w is None:state='unknown';unknown.append(i)
        else:
            urls[x['url']].add((w,h));g=gcd(w,h);aspects[w//g,h//g].append(i)
            state='not_comparable' if x['mode']=='x' else 'match' if w==x['value'] else 'mismatch'
            if state=='mismatch':mismatch.append(i)
        rows.append(dict(ordinal=i,state=state))
    return dict(rows=rows,width_mismatches=mismatch,unknown_dimensions=unknown,duplicate_descriptors=[dict(value=k,ordinals=v) for k,v in sorted(desc.items()) if len(v)>1],conflicting_dimension_urls=sorted(k for k,v in urls.items() if len(v)>1),aspect_groups=[dict(width=w,height=h,ordinals=v) for (w,h),v in sorted(aspects.items())])
def pages(d):
    p={z['id']:z for z in d['pages']};ids=sorted(p);reach={(a,b) for a,x in p.items() for b in x['next'] if b in p}
    # Floyd-Warshall transitive closure, unlike production per-node BFS.
    for k in ids:
        reach|={(a,b) for a in ids for b in ids if (a,k) in reach and (k,b) in reach}
    seen={d['start']}|{b for a,b in reach if a==d['start']}
    missing=[dict(from_=a,to=b) for a in sorted(seen) for b in sorted(p[a]['next']) if b not in p]
    for x in missing:x['from']=x.pop('from_')
    branch=sorted(a for a in seen if len(p[a]['next'])>1);cycle=sorted(a for a in seen if (a,a) in reach);term=sorted(a for a in seen if not p[a]['next']);unreach=sorted(p.keys()-seen)
    counts=defaultdict(Counter)
    for a in seen:
        for c in p[a]['card_ids']:counts[c][a]+=1
    repeated=[dict(card_id=c,occurrences=[dict(page=a,count=k) for a,k in sorted(m.items())]) for c,m in sorted(counts.items()) if sum(m.values())>1]
    return dict(complete_linear_chain=not(missing or branch or cycle or unreach) and len(term)==1,reachable=sorted(seen),unreachable=unreach,missing_targets=missing,branches=branch,cycle_nodes=cycle,terminal_pages=term,repeated_cards=repeated)
def headers(d):
    b,a=d['before'],d['after'];matches=[dict(before=i,after=a.index(p),path=p) for i,p in enumerate(b) if p in a];added=[dict(after=j,path=p) for j,p in enumerate(a) if p not in b];removed=[dict(before=i,path=p) for i,p in enumerate(b) if p not in a]
    return dict(matches=matches,added=added,removed=removed,present_columns=[p in b for p in a],rows=[[r[b.index(p)] if p in b else None for p in a] for r in d['rows']])
def text(d):
    # Exact Unicode White_Space, no Python isspace() extra C0 separators.
    def space(x):return x in '\t\n\v\f\r \u0085\u00a0\u1680\u2028\u2029\u202f\u205f\u3000' or '\u2000'<=x<='\u200a'
    stream=[]
    for i,r in enumerate(d['runs']):
        if r['break_before']:stream.append((' ',None,None,None))
        stream.extend((x,i,r['node'],j) for j,x in enumerate(r['text']))
    words=[];w=[]
    for x,i,n,j in stream:
        if space(x):
            if w:words.append(w);w=[]
        else:w.append((x,i,n,j))
    if w:words.append(w)
    pos=0;tokens=[]
    for w in words:
        s=''.join(x for x,_,_,_ in w);spans=[]
        for _,i,n,j in w:
            if spans and spans[-1]['run']==i and spans[-1]['source_end']==j:spans[-1]['source_end']=j+1
            else:spans.append(dict(run=i,node=n,source_start=j,source_end=j+1))
        tokens.append(dict(text=s,start=pos,end=pos+len(s),spans=spans));pos+=len(s)+1
    return dict(text=' '.join(t['text'] for t in tokens),tokens=tokens)
FNS=[bind,repeated,predicates,address,changes,cardinality,choice,image_audit,pages,headers,text]
def node(p,tag,id,text='',**attrs):return dict(parent=p,tag=tag,attributes=dict(id=id,**attrs),text=text)
N=[node(-1,'main','r'),node(0,'section','a',role='card'),node(1,'h2','x','Alpha'),node(1,'section','b',role='card'),node(3,'h2','y','Beta'),node(0,'section','c',role='card'),node(5,'h2','z','Gamma'),node(0,'aside','Q'),node(7,'div','d'),node(8,'span','s'),node(7,'div','e'),node(10,'span','t')]
A=[node(-1,'main','r'),node(0,'section','c',role='card'),node(1,'h2','z','Gamma'),node(0,'section','a',role='updated'),node(3,'h2','x','Alpha!'),node(0,'section','b',role='card'),node(5,'h2','y','Beta'),node(0,'aside','Q'),node(7,'div','e'),node(8,'span','t'),node(7,'div','d'),node(10,'span','s'),node(0,'footer','new')]
def candidate(n,f,v):return dict(node=n,field=f,value=v)
B=dict(nodes=N,owners=[1,3,5],candidates=[candidate(2,'title','Alpha'),candidate(4,'title','Beta'),candidate(6,'title','Beta'),candidate(0,'title','Outside')])
def pred(k,n,v=''):return dict(kind=k,name=n,value=v)
def image(url,m,v):return dict(url=url,mode=m,value=v)
def observed(url,m,v,w,h):return dict(image(url,m,v),intrinsic_width=w,intrinsic_height=h)
def page(id,next,cards):return dict(id=id,next=next,card_ids=cards)
FIX=[
 B,dict(nodes=N),dict(nodes=N,positive=[1,3,5],negative=[0,2,4,7,8],predicates=[pred('tag','section'),pred('attribute_present','role'),pred('attribute_equals','role','card')]),
 dict(nodes=N,target=4,anchor_attribute='role'),dict(before=N,after=A,identity_attribute='id'),
 dict(owners=B['owners'],bindings=bind(B)['bindings'],rules=[dict(field='title',min=1,max=1,unique_across_owners=True)]),
 dict(candidates=[image('saved-small','w',400),image('saved-medium','w',800),image('saved-large','w',1200)],slot_width=360,dpr_milli=2000),
 dict(observations=[observed('same','w',400,400,200),observed('same','w',800,700,350),observed('unknown','w',800,None,None),observed('other','w',1200,1200,600)]),
 dict(start='p1',pages=[page('p1',['p2','missing'],['A','A']),page('p2',['p1','p3'],['B','A']),page('p3',[],['C']),page('isolated',[],['D'])]),
 dict(before=[['Price','min'],['Price','max'],['Name']],after=[['Name'],['Price','max'],['New']],rows=[[3,5,'x'],[None,9,'y']]),
 dict(runs=[dict(node=2,text='  Hello',break_before=False),dict(node=3,text='🌟 world\u00a0',break_before=False),dict(node=4,text='line',break_before=True),dict(node=5,text='\n end ',break_before=False)])
]
def generated():
    rnd=random.Random(106)
    for j in range(10):
        n=[node(-1,'main','r'),node(0,'div','a',role='x'),node(1,'span','b',str(j)),node(0,'div','c',role='x'),node(3,'span','d',str(j+1))]
        b=dict(nodes=n,owners=[1,3],candidates=[candidate(2,'v',j%2),candidate(4,'v',j%3)])
        yield 0,b;yield 1,dict(nodes=n)
        yield 2,dict(nodes=n,positive=[1,3],negative=[0,2,4],predicates=[pred('tag','div'),pred('attribute_present','role'),pred('attribute_equals','role','y')])
        yield 3,dict(nodes=n,target=j%5,anchor_attribute='role' if j%2 else 'id')
        a=[node(-1,'main','r'),node(0,'div','c',role='x'),node(1,'span','d',str(j+1)),node(0,'div','a',role='x'),node(3,'span','b',str(j+2))]
        yield 4,dict(before=n,after=a,identity_attribute='id')
        yield 5,dict(owners=b['owners'],bindings=bind(b)['bindings'],rules=[dict(field='v',min=1,max=1,unique_across_owners=bool(j%2))])
        mode='w' if j%2 else 'x';yield 6,dict(candidates=[image('a',mode,400),image('b',mode,1000)],slot_width=2+j,dpr_milli=500+j*100)
        yield 7,dict(observations=[observed('a',mode,400,400,200),observed('a',mode,1000,1000 if j%2 else 800,500)])
        yield 8,dict(start='a',pages=[page('a',['b'] if j%2 else ['b','x'],['q']),page('b',['a'] if j%3 else [],['q','r'])])
        yield 9,dict(before=[['a'],['b','z']],after=[['b','z'],['a']] if j%2 else [['a'],['c']],rows=[[j,None]])
        yield 10,dict(runs=[dict(node=0,text='a\t' if j%2 else 'a',break_before=False),dict(node=1,text='🙂b',break_before=bool(j%3)),dict(node=2,text='\u2003z',break_before=False)])
    yield 2,dict(nodes=N,positive=[1],negative=[],predicates=[])
    yield 2,dict(nodes=N,positive=[1],negative=[3],predicates=[pred('tag','section')])
    yield 6,dict(candidates=[image('a','w',100),image('b','w',200)],slot_width=1000,dpr_milli=2000)
    yield 7,dict(observations=[observed('a','x',1000,400,200)])
    yield 8,dict(start='a',pages=[page('a',['b'],['x']),page('b',[],['x'])])
    yield 10,dict(runs=[dict(node=0,text=' \u2003 ',break_before=True),dict(node=1,text='',break_before=False)])
def refusals():
    return [
        (0,dict(nodes=N,owners=[1],candidates=[candidate(99,'title','x')])),
        (1,dict(nodes=[node(0,'main','r')])),
        (2,dict(nodes=N,positive=[1],negative=[1],predicates=[])),
        (3,dict(nodes=N,target=99,anchor_attribute='id')),
        (4,dict(before=[node(-1,'main','r'),node(0,'div','r')],after=A,identity_attribute='id')),
        (5,dict(owners=[5],bindings=bind(B)['bindings'],rules=[dict(field='title',min=1,max=1,unique_across_owners=True)])),
        (6,dict(candidates=[image('a','w',1),image('b','x',1)],slot_width=1,dpr_milli=1)),
        (7,dict(observations=[observed('a','w',2,None,4)])),
        (8,dict(start='a',pages=[page('b',[],[])])),
        (9,dict(before=[['a'],['a']],after=[['b']],rows=[])),
        (10,dict(runs=[dict(node=128,text='x',break_before=False)])),
    ]
def main():
    inp=json.loads((ROOT/'input.json').read_text());expected=json.loads((ROOT/'expected.json').read_text())
    exact(inp,{n+'_'+k:v for (n,_,_,_),d in zip(OPS,FIX) for k,v in d.items() if (n,k)!=('cardinality','bindings')})
    for i,(n,_,_,_) in enumerate(OPS):exact(FNS[i](FIX[i]),expected[n])
    assert [x['owner'] for x in expected['bind']['bindings']]==[1,3,5,None]
    assert expected['repeat']['groups']==[dict(parent=7,shape='div(span())',roots=[8,10])]
    assert expected['predicates']['predicates']==[0] and expected['cardinality']['cross_owner_duplicates']==[dict(field='title',value='Beta',owners=[3,5])]
    assert expected['choice']['index']==1 and expected['image_audit']['width_mismatches']==[1]
    assert expected['pages']['cycle_nodes']==['p1','p2'] and expected['headers']['present_columns']==[True,True,False]
    assert expected['text']['tokens'][0]['end']==6 and len(expected['text']['tokens'][0]['spans'])==2
    refs=[(i,d,FNS[i](d)) for i,d in generated()];assert len(refs)==116
    print('Independent saved structured DOM references: 11 fixture +',len(refs),'generated; 11 native refusal fixtures prepared')
    if sys.argv[1:]==['--oracle-only']:return
    cli=Path(sys.argv[1]).resolve();assert hashlib.sha256(cli.read_bytes()).hexdigest()==sys.argv[2]
    def call(*args):return subprocess.run([str(cli),*map(str,args)],capture_output=True,timeout=30)
    with tempfile.TemporaryDirectory(prefix='dom106-proof-') as td:
        td=Path(td);i=td/'input.json';j=td/'formula.json';l=td/'formula.loom'
        a=call('run-text',ROOT/'formula.loom','--input',ROOT/'input.json');b=call('run',ROOT/'formula.json','--input',ROOT/'input.json')
        assert a.returncode==b.returncode==0 and not a.stderr and not b.stderr and a.stdout==b.stdout,(a,b);exact(json.loads(a.stdout),expected)
        for ix,d,w,bad in [(ix,d,w,False) for ix,d,w in refs]+[(ix,d,None,True) for ix,d in refusals()]:
            n,op,ports,_=OPS[ix];j.write_text(json.dumps(dict(schema=1,name='dom_'+n,inputs=ports,steps=[dict(id='result',use=op+'@1.0.0',**{'with':{k:dict(ref='inputs.'+k) for k in ports}})],outputs=dict(result=dict(ref='steps.result')))))
            l.write_text('loom 1; formula dom_'+n+'; '+''.join('input '+k+': '+v+'; ' for k,v in ports.items())+'let result = '+op+'@1.0.0('+', '.join(k+'=$inputs.'+k for k in ports)+'); output result=$steps.result;\n');i.write_text(json.dumps(d))
            a=call('run-text',l,'--input',i);b=call('run',j,'--input',i)
            if bad:assert a.returncode and b.returncode and not a.stdout and not b.stdout and a.stderr==b.stderr,(ix,d,a,b)
            else:
                assert a.returncode==b.returncode==0 and not a.stderr and not b.stderr and a.stdout==b.stdout,(ix,d,a,b);exact(json.loads(a.stdout),dict(result=w))
    print('Native dual DSL PASS')
if __name__=='__main__':main()
