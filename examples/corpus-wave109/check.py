"""Independent finite synthetic corpus references; no external/private documents."""
from pathlib import Path
from itertools import combinations,product
from collections import Counter,defaultdict
from fractions import Fraction as F
import hashlib,json,random,subprocess,sys,tempfile
ROOT=Path(__file__).resolve().parent
OPS=[
('slop','records.query_ordered_slop_phrase_alignments_int',dict(documents='records',query='array',max_slop='int64'),'c109Slop'),
('align','records.align_weighted_ordered_query_units_int',dict(documents='records',units='records',max_span='int64'),'c109Align'),
('boolean','records.evaluate_partial_boolean_term_query',dict(documents='records',query='object'),'c109Boolean'),
('bm25f','records.rank_bm25f_explicit_field_idf_int',dict(documents='records',fields='records',weights='records',k1_num='int64',k1_den='int64'),'c109BM25F'),
('dirichlet','records.rank_dirichlet_query_likelihood_int',dict(documents='records',query='array',mu='int64'),'c109Dirichlet'),
('mmr','records.rerank_maximal_marginal_relevance_int',dict(documents='records',relevance='records',lambda_num='int64',lambda_den='int64',count='int64'),'c109MMR'),
('cluster','records.cluster_document_shingles_complete_link_int',dict(documents='records',shingle_size='int64',threshold_num='int64',threshold_den='int64'),'c109Cluster'),
('lcs','text.audit_all_optimal_token_lcs_alignment_support',dict(left='array',right='array'),'c109LCS'),
('anchors','records.find_shortest_corpus_unique_token_anchors',dict(documents='records',max_length='int64'),'c109Anchors'),
('citations','records.audit_saved_token_citation_offsets',dict(documents='records',citations='records'),'c109Citations'),
('evidence','records.audit_declared_claim_evidence_family_coverage',dict(claims='records',evidence='records'),'c109Evidence')]
def exact(a,b):
    assert type(a) is type(b),(a,b)
    if isinstance(a,dict):
        assert a.keys()==b.keys()
        for k in a:exact(a[k],b[k])
    elif isinstance(a,list):
        assert len(a)==len(b)
        for x,y in zip(a,b):exact(x,y)
    else:assert a==b,(a,b)
def doc(id,tokens):return dict(id=id,tokens=tokens)
def slop(d):
    out=[];q=d['query']
    for x in sorted(d['documents'],key=lambda x:x['id']):
        groups=defaultdict(list)
        for p in combinations(range(len(x['tokens'])),len(q)):
            if [x['tokens'][i] for i in p]==q and p[-1]-p[0]+1-len(q)<=d['max_slop']:groups[p[0],p[-1]+1].append(p)
        for (a,b),z in sorted(groups.items()):out.append(dict(document_id=x['id'],start=a,end=b,alignment_count=str(len(z)),positions=list(min(z))))
    return dict(spans=out)
def align(d):
    out=[]
    for x in sorted(d['documents'],key=lambda x:x['id']):
        z=[];t=x['tokens'];units=d['units']
        domains=[([ -1] if not u['required'] else [])+[i for i,s in enumerate(t) if s in u['alternatives']] for u in units]
        for p in product(*domains):
            used=[i for i in p if i>=0]
            if used!=sorted(set(used)):continue
            width=used[-1]-used[0]+1 if used else 0
            if width>d['max_span']:continue
            w=sum(u['weight'] for u,i in zip(units,p) if i>=0);z.append((-w,width,p,used))
        if not z:out.append(dict(document_id=x['id'],found=False,score=None,positions=None,start=None,end=None))
        else:w,_,p,u=min(z);out.append(dict(document_id=x['id'],found=True,score=-w,positions=list(p),start=u[0] if u else None,end=u[-1]+1 if u else None))
    return dict(documents=out)
def boolean(d):
    def terms(q):return {q['term']} if 'term'in q else set().union(*(terms(x) for x in q['args']))
    ts=sorted(terms(d['query']))
    def ev(q,m):
        if 'term'in q:return m.get(q['term'],'unknown')
        vals=[ev(x,m) for x in q['args']]
        if q['op']=='not':return {'true':'false','false':'true','unknown':'unknown'}[vals[0]]
        if q['op']=='and':return 'false' if 'false'in vals else 'true' if all(x=='true' for x in vals) else 'unknown'
        return 'true' if 'true'in vals else 'false' if all(x=='false' for x in vals) else 'unknown'
    out=[]
    for x in sorted(d['documents'],key=lambda x:x['id']):
        m={t:'true' for t in x['present']};m.update({t:'false' for t in x['absent']})
        out.append(dict(document_id=x['id'],truth=ev(d['query'],m),terms=[dict(term=t,truth=m.get(t,'unknown')) for t in ts]))
    return dict(documents=out)
def bm25f(d):
    fields={r['field']:(F(r['weight_num'],r['weight_den']),F(r['b_num'],r['b_den'])) for r in d['fields']};avg={f:F(sum(len(x['fields'][f]) for x in d['documents']),len(d['documents'])) for f in fields};k=F(d['k1_num'],d['k1_den']);out=[]
    for x in d['documents']:
        ts=[];total=F(0)
        for r in sorted(d['weights'],key=lambda r:r['term']):
            t=r['term'];tf=sum(w*F(x['fields'][f].count(t))/(1-b+b*len(x['fields'][f])/avg[f]) for f,(w,b) in fields.items() if t in x['fields'][f]);c=F(r['numerator'],r['denominator'])*(k+1)*tf/(k+tf);total+=c;ts.append(dict(term=t,normalized_tf=str(tf),contribution=str(c)))
        out.append((-total,x['id'],ts))
    return dict(ranking=[dict(document_id=i,score=str(-s),terms=t) for s,i,t in sorted(out)])
def dirichlet(d):
    counts=Counter(t for x in d['documents'] for t in x['tokens']);total=sum(counts.values());mu=d['mu'];out=[]
    for x in d['documents']:
        p=F(1)
        for t in d['query']:p*=F(x['tokens'].count(t)+mu*F(counts[t],total),len(x['tokens'])+mu)
        out.append((-p,x['id']))
    return dict(ranking=[dict(document_id=i,score=str(-p)) for p,i in sorted(out)])
def jac(a,b):return F(len(a&b),len(a|b)) if a|b else F(0)
def mmr(d):
    docs={x['id']:set(x['tokens']) for x in d['documents']};rel={r['id']:F(r['numerator'],r['denominator']) for r in d['relevance']};lam=F(d['lambda_num'],d['lambda_den']);out=[];seen=[]
    while len(seen)<d['count']:
        z=[]
        for id,t in docs.items():
            if id in seen:continue
            red=max((jac(t,docs[j]) for j in seen),default=F(0));z.append((-(lam*rel[id]-(1-lam)*red),id,red))
        v,id,red=min(z);seen.append(id);out.append(dict(document_id=id,score=str(-v),max_redundancy=str(red)))
    return dict(ranking=out)
def cluster(d):
    k=d['shingle_size'];s={x['id']:{tuple(x['tokens'][i:i+k]) for i in range(len(x['tokens'])-k+1)} for x in d['documents']};clusters=[(i,) for i in sorted(s)];history=[];threshold=F(d['threshold_num'],d['threshold_den'])
    while len(clusters)>1:
        z=[]
        for a,b in combinations(clusters,2):
            v=min(jac(s[x],s[y]) for x in a for y in b)
            if v>=threshold:z.append((-v,a,b))
        if not z:break
        v,a,b=min(z);history.append(dict(left=list(a),right=list(b),similarity=str(-v)));clusters=sorted([x for x in clusters if x!=a and x!=b]+[tuple(sorted(a+b))])
    return dict(clusters=[list(x) for x in clusters],merges=history)
def lcs(d):
    a,b=d['left'],d['right'];z=[]
    for k in range(min(len(a),len(b)),-1,-1):
        for i in combinations(range(len(a)),k):
            for j in combinations(range(len(b)),k):
                if [a[x] for x in i]==[b[x] for x in j]:z.append(tuple(zip(i,j)))
        if z:break
    c=Counter(p for x in z for p in x)
    return dict(length=k,alignment_count=str(len(z)),possible_pairs=[dict(left=i,right=j,alignment_count=str(n),mandatory=n==len(z)) for (i,j),n in sorted(c.items())])
def anchors(d):
    docs=sorted(d['documents'],key=lambda x:x['id']);out=[]
    for x in docs:
        t=x['tokens']
        for i in range(len(t)):
            hit=None
            for j in range(i+1,min(len(t),i+d['max_length'])+1):
                q=t[i:j]
                if sum(y['tokens'][k:k+len(q)]==q for y in docs for k in range(len(y['tokens'])-len(q)+1))==1:hit=j;break
            out.append(dict(document_id=x['id'],start=i,end=hit,tokens=t[i:hit] if hit is not None else None))
    return dict(anchors=out)
def citations(d):
    docs={x['id']:x['tokens'] for x in d['documents']};out=[]
    for c in d['citations']:
        t=docs.get(c['document']);q=c['tokens'];matches=[]
        if t is None:offset=state='missing_document'
        else:
            matches=[i for i in range(len(t)-len(q)+1) if t[i:i+len(q)]==q]
            offset='out_of_range' if c['end']>len(t) or c['start']>len(t) else 'exact' if t[c['start']:c['end']]==q else 'mismatch'
            state='verified' if offset=='exact' else 'relocated_unique' if len(matches)==1 else 'ambiguous' if len(matches)>1 else 'not_found'
        out.append(dict(id=c['id'],document=c['document'],offset_status=offset,state=state,match_starts=matches))
    return dict(citations=out)
def evidence(d):
    out=[]
    for claim in sorted(d['claims'],key=lambda x:x['id']):
        rows=[];missing=[];conflict=False
        for q in sorted(claim['requirements']):
            m=defaultdict(list)
            for e in d['evidence']:
                if e['claim']==claim['id'] and e['requirement']==q:m[e['family']].append(e)
            families=[dict(family=f,documents=sorted({x['document'] for x in v}),states=sorted({x['status'] for x in v}),observations=[dict(document=a,status=b) for a,b in sorted({(x['document'],x['status']) for x in v})]) for f,v in sorted(m.items())]
            def find(s):return [x['family'] for x in families if s in x['states']]
            support,contradict,unknown=find('support'),find('contradict'),find('unknown')
            if not support:missing.append(q)
            if contradict:conflict=True
            rows.append(dict(requirement=q,support_families=support,contradict_families=contradict,unknown_families=unknown,conflicting_families=sorted(set(support)&set(contradict)),families=families))
        out.append(dict(claim=claim['id'],all_requirements_have_declared_support=not missing,has_declared_contradiction=conflict,requirements_without_support=missing,requirements=rows))
    return dict(claims=out)
FNS=[slop,align,boolean,bm25f,dirichlet,mmr,cluster,lcs,anchors,citations,evidence]
D=[doc('A',['alpha','x','beta','beta','gamma']),doc('B',['alpha','beta','gamma']),doc('C',['beta','gamma','delta']),doc('D',[])]
def unit(a,r,w):return dict(alternatives=a,required=r,weight=w)
def field(f,wn,wd,bn,bd):return dict(field=f,weight_num=wn,weight_den=wd,b_num=bn,b_den=bd)
def weight(t,n,d):return dict(term=t,numerator=n,denominator=d)
def relevance(id,n,d):return dict(id=id,numerator=n,denominator=d)
def citation(id,doc,a,b,t):return dict(id=id,document=doc,start=a,end=b,tokens=t)
def ev(c,q,d,f,s):return dict(claim=c,requirement=q,document=d,family=f,status=s)
FIX=[
 dict(documents=D,query=['alpha','beta','gamma'],max_slop=2),
 dict(documents=D,units=[unit(['alpha'],True,2),unit(['x','beta'],False,3),unit(['gamma'],True,1)],max_span=4),
 dict(documents=[dict(id='A',present=['a'],absent=['b']),dict(id='B',present=['b'],absent=[]),dict(id='C',present=[],absent=['a'])],query=dict(op='and',args=[dict(term='a'),dict(op='not',args=[dict(term='b')])])),
 dict(documents=[dict(id='A',fields={'title':['alpha'],'body':['alpha','beta','beta']}),dict(id='B',fields={'title':['beta'],'body':['alpha']}),dict(id='C',fields={'title':[],'body':[]})],fields=[field('title',2,1,1,2),field('body',1,1,1,2)],weights=[weight('alpha',1,1),weight('beta',2,1)],k1_num=1,k1_den=1),
 dict(documents=D,query=['alpha','beta','beta'],mu=3),
 dict(documents=D,relevance=[relevance('A',9,10),relevance('B',8,10),relevance('C',7,10),relevance('D',1,10)],lambda_num=1,lambda_den=2,count=3),
 dict(documents=D,shingle_size=1,threshold_num=1,threshold_den=2),
 dict(left=['a','a','b'],right=['a','b']),
 dict(documents=D,max_length=3),
 dict(documents=D,citations=[citation('ok','B',0,2,['alpha','beta']),citation('stale','B',0,1,['gamma']),citation('amb','A',0,1,['beta']),citation('missing','Z',0,1,['a'])]),
 dict(claims=[dict(id='claim',requirements=['date','amount','place'])],evidence=[ev('claim','date','A','F1','support'),ev('claim','date','B','F1','support'),ev('claim','date','C','F1','contradict'),ev('claim','amount','D','F2','support'),ev('claim','place','E','F3','unknown')])
]
def generated():
    r=random.Random(109)
    for j in range(10):
        d=[doc(str(i),[r.choice(['a','b','c']) for _ in range(4)]) for i in range(3)]
        yield 0,dict(documents=d,query=['a','b'],max_slop=j%3)
        yield 1,dict(documents=d,units=[unit(['a','c'],True,1),unit(['b'],False,j%3),unit(['c'],False,2)],max_span=3)
        yield 2,dict(documents=[dict(id='A',present=['a'] if j%2 else [],absent=[]),dict(id='B',present=[],absent=['b'])],query=dict(op='or',args=[dict(term='a'),dict(op='not',args=[dict(term='b')])]))
        yield 3,dict(documents=[dict(id=x['id'],fields={'title':x['tokens'][:2],'body':x['tokens'][2:]}) for x in d],fields=[field('title',2,1,1,2),field('body',1,1,1,1)],weights=[weight('a',1,1),weight('b',2,1)],k1_num=1,k1_den=2)
        yield 4,dict(documents=d,query=['a','b' if j%2 else 'z'],mu=j+1)
        yield 5,dict(documents=d,relevance=[relevance(x['id'],r.randrange(5),4) for x in d],lambda_num=j%3,lambda_den=2,count=2)
        yield 6,dict(documents=d,shingle_size=1+j%2,threshold_num=j%3,threshold_den=2)
        yield 7,dict(left=d[0]['tokens'],right=d[1]['tokens'])
        yield 8,dict(documents=d,max_length=3)
        yield 9,dict(documents=d,citations=[citation('c','0',j%5,j%5+1,['a'])])
        yield 10,dict(claims=[dict(id='x',requirements=['a','b'])],evidence=[ev('x','a','d','f','support'),ev('x','a','e','f','contradict' if j%2 else 'support'),ev('x','b','q','g','unknown')])
    yield 0,dict(documents=[doc('a',['a','b','b','c'])],query=['a','b','c'],max_slop=1)
    yield 1,dict(documents=[doc('a',[])],units=[unit(['a'],False,0)],max_span=1)
    yield 6,dict(documents=[doc('a',['x','y']),doc('b',['y','z']),doc('c',['z','w'])],shingle_size=1,threshold_num=1,threshold_den=3)
    yield 7,dict(left=[],right=['a'])
    yield 8,dict(documents=[doc('a',['x','x']),doc('b',['x'])],max_length=2)
def refusals():return [
    (0,dict(documents=D,query=[],max_slop=1)),
    (1,dict(documents=D,units=[unit(['a','a'],True,1)],max_span=3)),
    (2,dict(documents=[dict(id='a',present=['x'],absent=['x'])],query=dict(term='x'))),
    (3,dict(FIX[3],k1_num=0)),
    (4,dict(documents=[doc('a',[])],query=['a'],mu=1)),
    (5,dict(FIX[5],lambda_num=2,lambda_den=1)),
    (6,dict(documents=D,shingle_size=0,threshold_num=1,threshold_den=2)),
    (7,dict(left=['a']*33,right=['a'])),
    (8,dict(documents=D,max_length=17)),
    (9,dict(documents=D,citations=[citation('a','A',2,1,['a'])])),
    (10,dict(claims=[dict(id='x',requirements=['a'])],evidence=[ev('x','b','d','f','support')]))
]
def main():
    inp=json.loads((ROOT/'input.json').read_text());expected=json.loads((ROOT/'expected.json').read_text())
    exact(inp,{n+'_'+k:v for (n,_,_,_),d in zip(OPS,FIX) for k,v in d.items()})
    for i,(n,_,_,_) in enumerate(OPS):exact(FNS[i](FIX[i]),expected[n])
    assert expected['slop']['spans'][0]['alignment_count']=='2' and expected['align']['documents'][1]['score']==6
    assert [x['truth'] for x in expected['boolean']['documents']]==['true','false','false']
    assert expected['bm25f']['ranking'][0]['score']=='21728/6061' and expected['dirichlet']['ranking'][0]['document_id']=='B'
    assert [x['document_id'] for x in expected['mmr']['ranking']]==['A','C','D'] and expected['cluster']['clusters']==[['A','B'],['C'],['D']]
    assert expected['lcs']['alignment_count']=='2' and expected['lcs']['possible_pairs'][-1]['mandatory']
    assert expected['anchors']['anchors'][0]['tokens']==['alpha','x'] and expected['citations']['citations'][2]['state']=='ambiguous'
    assert expected['evidence']['claims'][0]['requirements_without_support']==['place'] and expected['evidence']['claims'][0]['has_declared_contradiction']
    refs=[(i,d,FNS[i](d)) for i,d in generated()];assert len(refs)==115
    print('Independent finite corpus references: 11 fixture +',len(refs),'generated; 11 native refusal fixtures prepared')
    if sys.argv[1:]==['--oracle-only']:return
    cli=Path(sys.argv[1]).resolve();assert hashlib.sha256(cli.read_bytes()).hexdigest()==sys.argv[2]
    def call(*args):return subprocess.run([str(cli),*map(str,args)],capture_output=True,timeout=30)
    with tempfile.TemporaryDirectory(prefix='corpus109-proof-') as td:
        td=Path(td);i=td/'input.json';j=td/'formula.json';l=td/'formula.loom'
        a=call('run-text',ROOT/'formula.loom','--input',ROOT/'input.json');b=call('run',ROOT/'formula.json','--input',ROOT/'input.json')
        assert a.returncode==b.returncode==0 and not a.stderr and not b.stderr and a.stdout==b.stdout,(a,b);exact(json.loads(a.stdout),expected)
        for ix,d,w,bad in [(ix,d,w,False) for ix,d,w in refs]+[(ix,d,None,True) for ix,d in refusals()]:
            n,op,ports,_=OPS[ix];j.write_text(json.dumps(dict(schema=1,name='corpus_'+n,inputs=ports,steps=[dict(id='result',use=op+'@1.0.0',**{'with':{k:dict(ref='inputs.'+k) for k in ports}})],outputs=dict(result=dict(ref='steps.result')))))
            l.write_text('loom 1; formula corpus_'+n+'; '+''.join('input '+k+': '+v+'; ' for k,v in ports.items())+'let result = '+op+'@1.0.0('+', '.join(k+'=$inputs.'+k for k in ports)+'); output result=$steps.result;\n');i.write_text(json.dumps(d))
            a=call('run-text',l,'--input',i);b=call('run',j,'--input',i)
            if bad:assert a.returncode and b.returncode and not a.stdout and not b.stdout and a.stderr==b.stderr,(ix,d,a,b)
            else:
                assert a.returncode==b.returncode==0 and not a.stderr and not b.stderr and a.stdout==b.stdout,(ix,d,a,b);exact(json.loads(a.stdout),dict(result=w))
    print('Native dual DSL PASS')
if __name__=='__main__':main()
