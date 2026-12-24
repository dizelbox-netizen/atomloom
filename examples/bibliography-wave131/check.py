"""Exact independent finite scholarly metadata references. Invented records only."""
from pathlib import Path
from fractions import Fraction as F
from itertools import combinations
from collections import Counter,defaultdict
import hashlib,json,random,re,sys,subprocess,tempfile
ROOT=Path(__file__).resolve().parent
OPS=[
 ('identifiers','bibliography.audit_declared_identifier_checksums',dict(identifiers='records'),'b131Identifiers'),
 ('indices','bibliography.finite_cited_core_indices_int',dict(counts='array'),'b131Indices'),
 ('age','bibliography.observed_citation_age_coverage_int',dict(works='records',citations='records',cutoff_year='int64',age_starts='array'),'b131Age'),
 ('credit','bibliography.fractional_paper_citation_credit_int',dict(papers='records'),'b131Credit'),
 ('normalize','bibliography.reference_field_year_normalization_int',dict(reference='records',targets='records'),'b131Normalize'),
 ('cocitation','bibliography.fractional_cocitation_pair_support',dict(papers='records'),'b131Cocitation'),
 ('coupling','bibliography.inverse_frequency_weighted_coupling',dict(papers='records'),'b131Coupling'),
 ('overlap','bibliography.classify_declared_citation_author_overlap',dict(works='records',citations='records'),'b131Overlap'),
 ('diversity','bibliography.rao_stirling_reference_diversity_int',dict(categories='array',distances='array',observations='array'),'b131Diversity'),
 ('disruption','bibliography.finite_citation_disruption_contrast_int',dict(papers='records',focal='string',end_year='int64'),'b131Disruption'),
 ('review','bibliography.corrected_review_study_overlap',dict(reviews='records'),'b131Review')]
def exact(a,b):
    assert type(a) is type(b),(a,b)
    if type(a) is dict:
        assert a.keys()==b.keys(),(a,b)
        for k in a:exact(a[k],b[k])
    elif type(a) is list:
        assert len(a)==len(b),(a,b)
        for x,y in zip(a,b):exact(x,y)
    else:assert a==b,(a,b)
def ratio(n,d):return str(F(n,d)) if d else None
def identifier(kind,s):
    patterns=dict(isbn10=r'[0-9]{9}[0-9X]',isbn13=r'97[89][0-9]{10}',issn=r'[0-9]{4}-[0-9]{3}[0-9X]',orcid=r'[0-9]{4}-[0-9]{4}-[0-9]{4}-[0-9]{3}[0-9X]')
    if not re.fullmatch(patterns[kind],s):return False,None
    n=[10 if x=='X' else int(x) for x in s.replace('-','')]
    if kind=='orcid':
        # Unrolled ISO 7064 MOD 11-2 polynomial; independent of iterative recurrence.
        check=(12-sum(x*2**(15-j) for j,x in enumerate(n[:-1]))%11)%11==n[-1]
    elif kind=='isbn13':check=(sum(n[::2])+3*sum(n[1::2]))%10==0
    else:check=sum(x*(len(n)-j) for j,x in enumerate(n))%11==0
    return True,check
def identifiers(d):
    out=[]
    for j,r in enumerate(d['identifiers']):
        shape,valid=identifier(r['kind'],r['value']);out.append(dict(ordinal=j,shape_valid=shape,checksum_valid=valid))
    return dict(identifiers=out)
def indices(d):
    a=d['counts'];order=sorted(range(len(a)),key=lambda j:(-a[j],j))
    h=max([0]+[j for j in range(1,len(a)+1) if sum(x>=j for x in a)>=j])
    g=max([0]+[j for j in range(1,len(a)+1) if sum(a[i] for i in order[:j])>=j*j])
    core=sum(a[i] for i in order[:h])
    return dict(h=h,g=g,h_core_ordinals=order[:h],h_core_citations=str(core),h_core_excess=str(core-h*h),total_citations=str(sum(a)))
def age(d):
    years={r['id']:r['year'] for r in d['works']};states=Counter();counts=Counter();out=[];starts=d['age_starts']
    for j,r in enumerate(d['citations']):
        x,y=r['citing'],r['cited'];a,k=None,None
        if x not in years or y not in years:s='unknown_endpoint'
        elif years[x] is None or years[y] is None:s='unknown_year'
        elif max(years[x],years[y])>d['cutoff_year']:s='after_cutoff'
        elif years[x]<years[y]:s='chronology_conflict'
        else:
            s='observed';a=years[x]-years[y];k=max(j for j,n in enumerate(starts) if n<=a);counts[k]+=1
        states[s]+=1;out.append(dict(ordinal=j,status=s,age=a,bin=k))
    bins=[dict(start=x,end=starts[j+1] if j+1<len(starts) else None,count=counts[j]) for j,x in enumerate(starts)]
    return {**{s+'_count':states[s] for s in ('observed','unknown_endpoint','unknown_year','after_cutoff','chronology_conflict')},'bins':bins,'citations':out}
def credit(d):
    ps=d['papers'];names=sorted({x for p in ps for x in p['authors']})
    out=[dict(author=x,paper_credit=str(sum((F(1,len(p['authors'])) for p in ps if x in p['authors']),F())),citation_credit=str(sum((F(p['citations'],len(p['authors'])) for p in ps if x in p['authors']),F()))) for x in names]
    assert sum(F(x['paper_credit']) for x in out)==len(ps)
    assert sum(F(x['citation_credit']) for x in out)==sum(p['citations'] for p in ps)
    return dict(authors=out,paper_count=len(ps),citation_count=str(sum(p['citations'] for p in ps)))
def normalize(d):
    out=[]
    for t in d['targets']:
        a=[r['citations'] for r in d['reference'] if (r['field'],r['year'])==(t['field'],t['year'])];n=t['citations'];m=F(sum(a),len(a)) if a else None
        rank=F(sum(F(1) if x<n else F(1,2) if x==n else F(0) for x in a),len(a)) if a else None
        out.append(dict(id=t['id'],reference_count=len(a),reference_mean=None if m is None else str(m),ratio=str(F(n)/m) if m else None,midrank_fraction=None if rank is None else str(rank)))
    return dict(targets=out)
def cocitation(d):
    ps=[set(x['references']) for x in d['papers']];refs=sorted(set().union(*ps));out=[]
    for a,b in combinations(refs,2):
        supporting=[s for s in ps if {a,b}<=s]
        if supporting:out.append(dict(left=a,right=b,count=len(supporting),fractional_support=str(sum((F(1,len(s)*(len(s)-1)//2) for s in supporting),F()))))
    eligible=sum(len(x)>=2 for x in ps)
    assert sum(F(x['fractional_support']) for x in out)==eligible
    return dict(eligible_paper_count=eligible,pairs=out)
def coupling(d):
    ps=d['papers'];df=Counter(x for p in ps for x in p['references']);out=[]
    for a,b in combinations(ps,2):
        x,y=set(a['references']),set(b['references']);common=sorted(x&y)
        dot=sum((F(1,df[r]**2) for r in common),F());norm1=sum((F(1,df[r]**2) for r in x),F());norm2=sum((F(1,df[r]**2) for r in y),F())
        out.append(dict(left=a['id'],right=b['id'],common_references=common,weighted_squared_cosine=str(dot**2/(norm1*norm2)) if norm1 and norm2 else None))
    return dict(pairs=out)
def overlap(d):
    authors={p['id']:p['authors'] for p in d['works']};out=[];stats=Counter()
    for j,q in enumerate(d['citations']):
        a,b=authors.get(q['citing']),authors.get(q['cited'])
        if a is None or b is None:n=None;s='unknown'
        else:n=sorted(set(a)&set(b));s='overlap' if n else 'disjoint'
        stats[s]+=1;out.append(dict(ordinal=j,status=s,common_authors=n))
    return dict(overlap_count=stats['overlap'],disjoint_count=stats['disjoint'],unknown_count=stats['unknown'],citations=out)
def diversity(d):
    cats=d['categories'];obs=d['observations'];n=len(obs);matrix=d['distances'];rows=[dict(category=x,count=obs.count(x)) for x in cats]
    # Brute ordered pair of observed references; no aggregated implementation.
    r=ratio(sum(matrix[cats.index(x)][cats.index(y)] for x in obs for y in obs),n*n)
    sim=ratio(sum(x!=y for x in obs for y in obs),n*n)
    return dict(counts=rows,rao_stirling=r,simpson_complement=sim)
def disruption(d):
    f=next(p for p in d['papers'] if p['id']==d['focal']);prev=set(f['references']);states=Counter();rows=[]
    for p in d['papers']:
        if p['id']==f['id']:continue
        if not f['year']<p['year']<=d['end_year']:states['outside']+=1;continue
        rs=set(p['references']);s={ (True,True):'both',(True,False):'focal_only',(False,True):'predecessor_only',(False,False):'neither'}[f['id'] in rs,bool(rs&prev)]
        states[s]+=1;rows.append(dict(id=p['id'],status=s))
    return {**{k:states[k] for k in ('focal_only','both','predecessor_only','neither','outside')},'contrast':ratio(states['focal_only']-states['both'],states['focal_only']+states['both']+states['predecessor_only']),'papers':rows}
def review(d):
    known=[p for p in d['reviews'] if p['studies'] is not None];unknown=[p['id'] for p in d['reviews'] if p['studies'] is None];n=len(known);allids={s for p in known for s in p['studies']};r=len(allids);total=sum(len(p['studies']) for p in known)
    pairs=[dict(left=a['id'],right=b['id'],common_count=len(set(a['studies'])&set(b['studies'])),union_count=len(set(a['studies'])|set(b['studies']))) for a,b in combinations(known,2)]
    return dict(known_review_count=n,unknown_reviews=unknown,unique_studies=r,inclusion_count=total,corrected_covered_area=ratio(total-r,r*(n-1)),pairs=pairs)
def edge(x,y):return dict(citing=x,cited=y)
def paper(x,r):return dict(id=x,references=r)
def row(x,f,y,c):return dict(id=x,field=f,year=y,citations=c)
ID=[dict(kind='isbn10',value='0000000000'),dict(kind='isbn13',value='9780000000002'),dict(kind='issn',value='0000-0000'),dict(kind='orcid',value='0000-0000-0000-0001'),dict(kind='orcid',value='0000-0000-0000-0002'),dict(kind='isbn10',value='bad')]
WORK=[dict(id='a',year=2020),dict(id='b',year=2022),dict(id='c',year=None),dict(id='d',year=2026)]
ED=[edge('b','a'),edge('a','b'),edge('d','a'),edge('c','a'),edge('z','a')]
CP=[dict(id='x',authors=['u','v'],citations=5),dict(id='y',authors=['u'],citations=2),dict(id='z',authors=['v','w','u'],citations=7)]
RS=[row('r1','A',2020,2),row('r2','A',2020,6),row('r3','B',2020,0)]
TS=[row('t1','A',2020,6),row('t2','B',2020,1),row('t3','C',2024,7)]
PS=[paper('p1',['a','b','c']),paper('p2',['b','c']),paper('p3',['a']),paper('p4',[])]
AW=[dict(id='a',authors=['u','v']),dict(id='b',authors=['u','w']),dict(id='c',authors=['z']),dict(id='d',authors=None)]
AE=[edge('a','b'),edge('b','c'),edge('a','d'),edge('a','unknown')]
DP=[dict(paper('f',['r1','r2']),year=2020),dict(paper('a',['f']),year=2021),dict(paper('b',['r1','f']),year=2022),dict(paper('c',['r2']),year=2023),dict(paper('d',[]),year=2023),dict(paper('e',['f']),year=2024)]
RV=[dict(id='r1',studies=['a','b']),dict(id='r2',studies=['b','c']),dict(id='r3',studies=None),dict(id='r4',studies=['a'])]
FIX=[dict(identifiers=ID),dict(counts=[6,4,4,1,0]),dict(works=WORK,citations=ED,cutoff_year=2024,age_starts=[0,2,5]),dict(papers=CP),dict(reference=RS,targets=TS),dict(papers=PS),dict(papers=PS),dict(works=AW,citations=AE),dict(categories=['a','b','c'],distances=[[0,2,7],[2,0,3],[7,3,0]],observations=['a','b','b','c']),dict(papers=DP,focal='f',end_year=2023),dict(reviews=RV)]
REF=[identifiers,indices,age,credit,normalize,cocitation,coupling,overlap,diversity,disruption,review]
def fixture_expected():return {op[0]:ref(d) for op,ref,d in zip(OPS,REF,FIX)}
def generated():
    r=random.Random(131)
    for j in range(10):
        n=str(j);ids=[dict(kind='isbn10',value='000000000'+n),dict(kind='isbn13',value='978000000000'+n),dict(kind='issn',value='0000-000'+n),dict(kind='orcid',value='0000-0000-0000-000'+n)]
        count=[r.randrange(12) for _ in range(j+1)]
        refs=[row('r'+str(k),'A',2020,r.randrange(12)) for k in range(j+1)]
        pts=[paper('p'+str(k),r.sample(['a','b','c','d','e'],r.randrange(6))) for k in range(j%5+1)]
        div=dict(categories=['a','b','c'],distances=[[0,j,5],[j,0,2],[5,2,0]],observations=[r.choice(['a','b','c']) for _ in range(j)])
        tests=[dict(identifiers=ids),dict(counts=count),dict(FIX[2],cutoff_year=2020+j%7,age_starts=[0,1,3]),dict(papers=[dict(id='p'+str(k),authors=r.sample(['a','b','c'],r.randrange(1,4)),citations=r.randrange(12)) for k in range(j+1)]),dict(reference=refs,targets=TS),dict(papers=pts),dict(papers=pts),dict(FIX[7],citations=AE[:j%5]),div,dict(FIX[9],end_year=2020+j%5),dict(reviews=[dict(id='r'+str(k),studies=None if (j+k)%4==0 else r.sample(['a','b','c','d'],r.randrange(5))) for k in range(j%5+1)])]
        for ix,d in enumerate(tests):yield ix,d,REF[ix](d)
    for ix,d in [(1,dict(counts=[(1<<63)-1]*3)),(1,dict(counts=[])),(2,dict(works=[],citations=[],cutoff_year=9999,age_starts=[0])),(3,dict(papers=[dict(id='x',authors=['a','b','c'],citations=(1<<63)-1)])),(4,dict(reference=[row('r','A',2020,(1<<63)-1)],targets=[row('t','A',2020,(1<<63)-1)])),(5,dict(papers=[])),(6,dict(papers=[])),(8,dict(categories=['a','b'],distances=[[0,(1<<63)-1],[(1<<63)-1,0]],observations=['a','b','a'])),(10,dict(reviews=[])),(10,dict(reviews=[dict(id='a',studies=['s'])]))]:
        yield ix,d,REF[ix](d)
def refusals():
    return [
    (0,dict(identifiers=[dict(kind='unsupported',value='123')]),'Invalid'),
    (0,dict(identifiers=[dict(kind='isbn10',value='')]),'Invalid'),
    (1,dict(counts=[True]),'Invalid'),(1,dict(counts=[-1]),'Invalid'),(1,dict(counts=[0]*513),'Limit'),
    (2,dict(FIX[2],age_starts=[1,2]),'Invalid'),(2,dict(FIX[2],works=[WORK[0],WORK[0]]),'Conflict'),(2,dict(FIX[2],citations=[ED[0],ED[0]]),'Conflict'),
    (3,dict(papers=[dict(id='a',authors=[],citations=1)]),'Invalid'),(3,dict(papers=[dict(id='a',authors=['u','u'],citations=1)]),'Conflict'),
    (4,dict(reference=RS,targets=[RS[0]]),'Conflict'),(4,dict(reference=RS,targets=[row('x','A',0,1)]),'Invalid'),
    (5,dict(papers=[paper('x',['a','a'])]),'Conflict'),(5,dict(papers=[paper('x',['x'])]),'Conflict'),
    (6,dict(papers=[paper('p'+str(j),[]) for j in range(65)]),'Limit'),
    (7,dict(works=[dict(id='a',authors=[])],citations=[]),'Invalid'),(7,dict(works=AW,citations=[edge('a','a')]),'Conflict'),
    (8,dict(categories=['a','b'],distances=[[0,1],[2,0]],observations=[]),'Invalid'),(8,dict(categories=['a'],distances=[[0]],observations=['b']),'Invalid'),
    (9,dict(FIX[9],focal='absent'),'Invalid'),(9,dict(FIX[9],end_year=2019),'Invalid'),(9,dict(FIX[9],papers=DP+[dict(paper('early',['f']),year=2019)]),'Conflict'),
    (10,dict(reviews=[dict(id='r',studies=['s','s'])]),'Conflict'),(10,dict(reviews=[dict(id='r',studies=None),dict(id='r',studies=[])]),'Conflict')]
def main():
    inp=json.loads((ROOT/'input.json').read_text());expected=json.loads((ROOT/'expected.json').read_text());exact(inp,{n+'_'+k:v for (n,_,_,_),d in zip(OPS,FIX) for k,v in d.items()});exact(expected,fixture_expected())
    assert expected['indices']['h']==3 and expected['indices']['g']==3
    assert expected['age']['observed_count']==1 and expected['age']['unknown_endpoint_count']==1 and expected['age']['unknown_year_count']==1
    assert expected['normalize']['targets'][0]['ratio']=='3/2' and expected['normalize']['targets'][0]['midrank_fraction']=='3/4'
    assert expected['disruption']['contrast']=='0' and expected['review']['corrected_covered_area']=='1/3'
    refs=list(generated());assert len(refs)==120
    print(f'Independent scholarly metadata references: 11 fixture + {len(refs)} generated; {len(refusals())} refusal cases prepared')
    if sys.argv[1:]==['--oracle-only']:return
    cli=Path(sys.argv[1]).resolve();assert hashlib.sha256(cli.read_bytes()).hexdigest()==sys.argv[2]
    def call(*args):return subprocess.run([str(cli),*map(str,args)],capture_output=True,timeout=30)
    with tempfile.TemporaryDirectory(prefix='bibliography131-proof-') as td:
        td=Path(td);i=td/'input.json';j=td/'formula.json';l=td/'formula.loom'
        a=call('run-text',ROOT/'formula.loom','--input',ROOT/'input.json');b=call('run',ROOT/'formula.json','--input',ROOT/'input.json')
        assert a.returncode==b.returncode==0 and not a.stderr and not b.stderr and a.stdout==b.stdout,(a,b);exact(json.loads(a.stdout),expected)
        for ix,d,w,bad in [(ix,d,w,False) for ix,d,w in refs]+[(ix,d,None,True) for ix,d,_ in refusals()]:
            n,op,ports,_=OPS[ix];j.write_text(json.dumps(dict(schema=1,name='bibliography131_'+n,inputs=ports,steps=[dict(id='result',use=op+'@1.0.0',**{'with':{k:dict(ref='inputs.'+k) for k in ports}})],outputs=dict(result=dict(ref='steps.result')))))
            l.write_text('loom 1; formula bibliography131_'+n+'; '+''.join('input '+k+': '+v+'; ' for k,v in ports.items())+'let result = '+op+'@1.0.0('+', '.join(k+'=$inputs.'+k for k in ports)+'); output result=$steps.result;\n');i.write_text(json.dumps(d))
            a=call('run-text',l,'--input',i);b=call('run',j,'--input',i)
            if bad:assert a.returncode and b.returncode and not a.stdout and not b.stdout and a.stderr==b.stderr,(ix,d,a,b)
            else:assert a.returncode==b.returncode==0 and not a.stderr and not b.stderr and a.stdout==b.stdout,(ix,d,a,b);exact(json.loads(a.stdout),dict(result=w))
    print('Native dual DSL PASS')
if __name__=='__main__':main()
