"""Independent synthetic citation/family/finite relation reference and optional native gate."""
from pathlib import Path
from itertools import combinations
import copy,hashlib,json,subprocess,sys,tempfile
ROOT=Path(__file__).resolve().parent
def load(n):return json.loads((ROOT/n).read_text())
def exact(a,b):
    assert type(a) is type(b),(a,b)
    if isinstance(a,dict):
        assert a.keys()==b.keys()
        for k in a:exact(a[k],b[k])
    elif isinstance(a,list):
        assert len(a)==len(b),(a,b)
        for p,q in zip(a,b):exact(p,q)
    else:assert a==b,(a,b)
def triple(r):return tuple(r[k] for k in ('subject','predicate','object'))
def wire(t):return dict(zip(('subject','predicate','object'),t))
def coverage(claims,rows):
    reqs={c['id']:set(c['requirements']) for c in claims};assert len(reqs)==len(claims)
    fam_by_doc={};m={}
    for a in rows:
        c,q,d,f,s=(a[k] for k in ('claim','requirement','document','family','status'))
        assert c in reqs and q in reqs[c] and s in ('support','contradict','unknown')
        assert fam_by_doc.setdefault(d,f)==f
        m.setdefault((c,q),{}).setdefault(f,set()).add((d,s))
    out=[]
    for c,qs in sorted(reqs.items()):
        requirements=[];missing=[];contradiction=False
        for q in sorted(qs):
            groups=m.get((c,q),{});status={s:[] for s in ('support','contradict','unknown')};conflicts=[];families=[]
            for f,pairs in sorted(groups.items()):
                states=sorted({s for _,s in pairs})
                for s in states:status[s].append(f)
                if 'support' in states and 'contradict' in states:conflicts.append(f)
                families.append(dict(family=f,documents=sorted({d for d,_ in pairs}),states=states,observations=[dict(document=d,status=s) for d,s in sorted(pairs)]))
            if not status['support']:missing.append(q)
            contradiction|=bool(status['contradict'])
            requirements.append(dict(requirement=q,support_families=status['support'],contradict_families=status['contradict'],unknown_families=status['unknown'],conflicting_families=conflicts,families=families))
        out.append(dict(claim=c,all_requirements_have_declared_support=not missing,has_declared_contradiction=contradiction,requirements_without_support=missing,requirements=requirements))
    return dict(claims=out)
def reference(I):
    docs={r['id']:r['tokens'] for r in I['documents']};assert len(docs)==len(I['documents'])
    citations=[];seen=set()
    for q in I['citations']:
        assert q['id'] not in seen;seen.add(q['id']);a,b=q['start'],q['end'];quote=q['tokens'];assert 0<=a<=b and quote
        d=docs.get(q['document']);matches=[]
        if d is None:offset=state='missing_document'
        else:
            matches=[j for j in range(len(d)-len(quote)+1) if d[j:j+len(quote)]==quote]
            offset='out_of_range' if b>len(d) else 'exact' if d[a:b]==quote else 'mismatch'
            state='verified' if offset=='exact' else 'relocated_unique' if len(matches)==1 else 'ambiguous' if len(matches)>1 else 'not_found'
        citations.append(dict(id=q['id'],document=q['document'],offset_status=offset,state=state,match_starts=matches))
    verified={(q['id'],q['document']) for q in citations if q['state']=='verified'}
    good=[q for q in I['annotations'] if (q['citation_id'],q['document']) in verified]
    held=[q for q in I['annotations'] if (q['citation_id'],q['document']) not in verified]
    full=coverage(I['claims'],I['annotations']);covered=coverage(I['claims'],good)
    link=lambda r:tuple(r[k] for k in ('citation_id','document','claim','requirement'))
    support={link(r) for r in good if r['status']=='support'}
    admitted=[r for r in I['fact_links'] if link(r) in support];excluded=[r for r in I['fact_links'] if link(r) not in support]
    facts=list(map(triple,admitted));assert len(facts)==len(set(facts))
    rules=I['rules'];assert len(rules)==len({r['id'] for r in rules})
    assert all(r['kind'] in ('copy','inverse','compose') and bool(r['right'])==(r['kind']=='compose') for r in rules)
    def derive(base):
        known={t:(0,None,()) for t in base};round=0
        while True:
            round+=1;proposals={}
            for x in rules:
                for a,p,b in known:
                    if p!=x['left']:continue
                    left=(a,p,b);k=x['kind']
                    if k=='copy':new=[((a,x['output'],b),(left,))]
                    elif k=='inverse':new=[((b,x['output'],a),(left,))]
                    else:new=[((a,x['output'],c),(left,(s,q,c))) for s,q,c in known if s==b and q==x['right']]
                    for t,premises in new:
                        if t not in known:proposals.setdefault(t,[]).append((x['id'],premises))
            if not proposals:return known
            for t,q in proposals.items():
                r,p=min(q);known[t]=(round,r,p)
    full_facts=derive(facts);closure=dict(facts=[dict(triple=wire(t),round=r,rule=op,premises=[wire(p) for p in prem]) for t,(r,op,prem) in sorted(full_facts.items())])
    subsets=sorted((frozenset(c) for n in range(len(facts)+1) for c in combinations(range(len(facts)),n)),key=lambda c:(len(c),sum(1<<n for n in c)))
    allset=frozenset(range(len(facts)));closures={s:derive([facts[n] for n in sorted(s)]) for s in subsets}
    target=triple(I['target']);found=[s for s in subsets if target in closures[s]]
    minimal=[sorted(s) for s in found if not any(t<s for t in found)]
    forbidden={triple(r) for r in I['forbidden']};assert forbidden
    violated=lambda s:sorted(forbidden&closures[s].keys())
    core=allset
    if violated(core):
        for j in range(len(facts)):
            s=core-{j}
            if violated(s):core=s
    else:core=frozenset()
    repair=next(s for s in subsets if not violated(allset-s))
    return dict(citation_audit=dict(citations=citations),verified_annotations=good,held_annotations=held,all_declared_coverage=full,verified_citation_coverage=covered,admitted_fact_links=admitted,excluded_fact_links=excluded,declared_base=list(map(wire,facts)),closure=closure,minimal_supports=dict(found=bool(minimal),supports=minimal),inconsistency_core=dict(consistent=not violated(allset),core=sorted(core),violated=list(map(wire,violated(core)))),repair_suggestion=dict(removed=sorted(repair),retained=sorted(allset-repair),deletion_count=len(repair)))
def bad_cases(I):
    x=copy.deepcopy(I);x['documents'].append(x['documents'][0]);yield 'duplicate_document',x
    x=copy.deepcopy(I);x['citations'].append(x['citations'][0]);yield 'duplicate_citation',x
    x=copy.deepcopy(I);a=dict(x['annotations'][0],family='conflicting-family');x['annotations'].append(a);yield 'inconsistent_document_family',x
    x=copy.deepcopy(I);x['annotations'][0]['requirement']='unknown-requirement';yield 'undeclared_requirement',x
    x=copy.deepcopy(I);x['fact_links'].append(x['fact_links'][0]);yield 'duplicate_admitted_fact',x
    x=copy.deepcopy(I);x['rules'][0]['kind']='unsupported';yield 'invalid_rule',x
def oracle():
    I=load('input.json');a=reference(I);exact(a,load('expected.json'))
    st={q['id']:q['state'] for q in a['citation_audit']['citations']}
    assert st['q-d']=='relocated_unique' and st['q-e']=='ambiguous' and st['q-f']=='missing_document'
    assert len(a['held_annotations'])==3 and len(a['excluded_fact_links'])==2
    row=a['verified_citation_coverage']['claims'][0];assert row['requirements_without_support']==['countercheck'] and row['has_declared_contradiction']
    rr={q['requirement']:q for q in row['requirements']}
    assert rr['first-link']['support_families']==['family-1'] and rr['first-link']['contradict_families']==['family-2']
    assert rr['countercheck']['unknown_families']==['family-3'] and rr['second-link']['support_families']==['family-7','family-8']
    assert a['minimal_supports']==dict(found=True,supports=[[2],[0,1]]) and a['inconsistency_core']['core']==[2]
    assert a['repair_suggestion']==dict(removed=[0,2],retained=[1],deletion_count=2)
    for n,x in bad_cases(I):
        try:reference(x)
        except AssertionError:pass
        else:raise AssertionError(n)
    print('PASS 12 exact synthetic evidence/declared relation outputs and six independent adverse refusals; native pending')
    return I
def main():
    I=oracle()
    if sys.argv[1:]==['--oracle-only']:return
    assert len(sys.argv)==3
    cli=Path(sys.argv[1]).resolve();assert hashlib.sha256(cli.read_bytes()).hexdigest()==sys.argv[2]
    def call(fmt,path):return subprocess.run([str(cli),'run-text' if fmt=='loom' else 'run',str(ROOT/('formula.'+fmt)),'--input',str(path)],capture_output=True,timeout=30)
    a,b=[call(f,ROOT/'input.json') for f in ('loom','json')]
    assert a.returncode==b.returncode==0 and not a.stderr and not b.stderr and a.stdout==b.stdout,(a,b);exact(json.loads(a.stdout),load('expected.json'))
    with tempfile.TemporaryDirectory(prefix='evidence-relation-check-') as td:
        p=Path(td)/'bad.json'
        for n,x in bad_cases(I):
            p.write_text(json.dumps(x));a,b=[call(f,p) for f in ('loom','json')]
            assert a.returncode and b.returncode and not a.stdout and not b.stdout and a.stderr==b.stderr,(n,a,b)
    print('native dual DSL + 6 whole refusals PASS')
if __name__=='__main__':main()
