"""Independent set/tableau/Cartesian oracles. Run only against pinned local CLI."""
import hashlib,itertools,json,pathlib,random,subprocess,sys,tempfile
root=pathlib.Path(__file__).resolve().parent
oracle_only=sys.argv[1:]==['--oracle-only']
if not oracle_only:
    binary=pathlib.Path(sys.argv[1]).resolve(strict=True)
    assert hashlib.sha256(binary.read_bytes()).hexdigest()==sys.argv[2]

def exact(actual,expected):
    # JSON scalar types are distinct, even Python bool/int and int/float.
    assert type(actual) is type(expected),(actual,expected)
    if isinstance(actual,dict):
        assert actual.keys()==expected.keys(),(actual,expected)
        for k,v in actual.items():exact(v,expected[k])
    elif isinstance(actual,list):
        assert len(actual)==len(expected),(actual,expected)
        for x,y in zip(actual,expected):exact(x,y)
    else:assert actual==expected,(actual,expected)
count=refusals=0

def run(*args,ok=True):
    p=subprocess.run([str(binary),*map(str,args)],capture_output=True,stdin=subprocess.DEVNULL,timeout=30)
    if ok:
        assert p.returncode==0 and not p.stderr,(args,p.returncode,p.stderr)
        return p.stdout
    assert p.returncode!=0 and not p.stdout,(args,p.returncode,p.stdout)

def subsets(fields):
    # Cardinality/numeric mask order, independent Python set representation.
    return [frozenset(fields[i] for i in range(len(fields)) if mask>>i&1) for mask in sorted(range(1<<len(fields)),key=lambda m:(bin(m).count('1'),m))]

def ordered(fields,s): return [x for x in fields if x in s]
def closure(seed,rules):
    z=set(seed)
    while True:
        nxt=z|{r['rhs'] for r in rules if set(r['lhs'])<=z}
        if nxt==z:return frozenset(z)
        z=nxt

def keys(fields,rules):
    supers=[s for s in subsets(fields) if closure(s,rules)>=set(fields)]
    return [s for s in supers if not any(t<s for t in supers)]

def norm(fields,rules):
    ks=keys(fields,rules);prime=set().union(*ks);second=third=bcnf=None
    for key in ks:
        for s in subsets(fields):
            if s<key:
                rhs=ordered(fields,closure(s,rules)-prime)
                if rhs and second is None:second=dict(lhs=ordered(fields,s),rhs=rhs[0],key=ordered(fields,key))
    for s in subsets(fields):
        cl=closure(s,rules)
        if cl>=set(fields):continue
        for rhs in ordered(fields,cl-s):
            if bcnf is None:bcnf=dict(lhs=ordered(fields,s),rhs=rhs)
            if rhs not in prime and third is None:third=dict(lhs=ordered(fields,s),rhs=rhs)
    return dict(keys=[ordered(fields,s) for s in ks],prime_fields=ordered(fields,prime),second_normal_form=second is None,third_normal_form=third is None,bcnf=bcnf is None,second_witness=second,third_witness=third,bcnf_witness=bcnf)

def project(fields,rules,selected):
    sets=[s for s in subsets(fields) if s<=set(selected)];out=[]
    for s in sets:
        for rhs in ordered(fields,(closure(s,rules)&set(selected))-s):
            if not any(rhs in closure(t,rules) for t in sets if t<s):out.append(dict(lhs=ordered(fields,s),rhs=rhs))
    return out

def chase(fields,rules,components):
    # Naive literal tableau substitution; not union-find/bit arithmetic.
    rows=[[('a',j) if f in c else ('b',i,j) for j,f in enumerate(fields)] for i,c in enumerate(components)];merges=0
    while True:
        old=merges
        for rule in rules:
            lhs=[fields.index(f) for f in rule['lhs']];rhs=fields.index(rule['rhs'])
            for i,j in itertools.combinations(range(len(rows)),2):
                if all(rows[i][k]==rows[j][k] for k in lhs) and rows[i][rhs]!=rows[j][rhs]:
                    one,two=sorted((rows[i][rhs],rows[j][rhs]));rows=[[one if symbol==two else symbol for symbol in r] for r in rows];merges+=1
        if merges==old:break
    witness=next((i for i,r in enumerate(rows) if r==[('a',j) for j in range(len(fields))]),None)
    return dict(lossless=witness is not None,witness_component=witness,merges=merges)

def preserve(fields,rules,components):
    # Enumerate all projected nontrivial dependencies, then imply via union.
    projected=[]
    for comp in components:
        for s in subsets(fields):
            if s<=set(comp):
                for rhs in ordered(fields,(closure(s,rules)&set(comp))-s):projected.append(dict(lhs=ordered(fields,s),rhs=rhs))
    out=[]
    for i,r in enumerate(rules):
        reached=closure(r['lhs'],projected);out.append(dict(rule_ordinal=i,preserved=r['rhs'] in reached,reachable=ordered(fields,reached)))
    return dict(preserved=all(r['preserved'] for r in out),rules=out)

def typed_key(values):return json.dumps(values,ensure_ascii=False,separators=(',',':'))
def finite_oracle(fields,rows,components):
    encoded={typed_key([r[k] for k in fields]) for r in rows}
    domains=[{typed_key(r[k]):r[k] for r in rows} for k in fields]
    projections=[{typed_key([r[k] for k in c]) for r in rows} for c in components]
    tuples={typed_key(list(t)) for t in itertools.product(*(d.values() for d in domains)) if all(typed_key([t[fields.index(k)] for k in c]) in p for c,p in zip(components,projections))}
    return encoded,tuples

def assert_finite(name,out,fields,rows,comps):
    source,joined=finite_oracle(fields,rows,comps);missing=joined-source
    if 'multivalued' in name:
        w=out['missing_witness']
        exact(out,dict(satisfied=not missing,source_distinct_count=len(source),required_distinct_count=len(joined),missing_count=len(missing),missing_witness=w))
    else:
        w=out['spurious_witness']
        exact(out,dict(lossless=not missing,source_distinct_count=len(source),join_distinct_count=len(joined),spurious_count=len(missing),spurious_witness=w))
    if missing:
        assert isinstance(w,dict) and set(w)==set(fields) and typed_key([w[k] for k in fields]) in missing
    else:exact(w,None)

collision_fields=['a','b','c']
collision_rows=[dict(a=0,b=v,c=v) for v in (False,0,None)]
collision_components=[['a','b'],['a','c']]
def fixture_oracle():
    d=json.loads((root/'input.json').read_bytes());e=json.loads((root/'expected.json').read_bytes());f=d['fields'];r=d['rules'];n=norm(f,r)
    exact(e['keys'],dict(keys=n['keys'],prime_fields=n['prime_fields']))
    exact(e['normal'],n);exact(e['projection'],project(f,r,d['selected']))
    exact(e['lossless'],chase(f,r,d['components']));exact(e['preservation'],preserve(f,r,d['components']))
    for key,form in [('bcnf','bcnf'),('third','third_normal_form')]:
        cs=e[key]['components'];exact(chase(f,r,cs)['lossless'],True)
        for c in cs:exact(norm(c,project(f,r,c))[form],True)
    exact(preserve(f,r,e['third']['components'])['preserved'],True)
    assert_finite('multivalued',e['mvd'],d['observation_fields'],d['rows'],[['a'],['b','c']])
    assert_finite('join',e['join'],d['observation_fields'],d['rows'],d['observation_components'])
    src,joined=finite_oracle(collision_fields,collision_rows,collision_components)
    exact([len(src),len(joined),len(joined-src)],[3,9,6])
    for unequal in [(False,0),(True,1),(None,0),(0,0.0),([False],[0]),({'a':False},{'a':0})]:
        try:exact(*unequal)
        except AssertionError:pass
        else:raise AssertionError(('type collision',unequal))
    exact([False,0,None],[False,0,None])
fixture_oracle()
if oracle_only:
    print('PASS independent fixture properties, explicit scalar collision 3/9/6, exact comparison self-check; no native CLI executed')
    sys.exit(0)

with tempfile.TemporaryDirectory(prefix='atomloom-relational-wave58-') as tmp:
    p=pathlib.Path(tmp);jf=p/'formula.json';tf=p/'formula.loom';inp=p/'input.json'
    expected=json.loads((root/'expected.json').read_bytes())
    fixture_bytes=[run(cmd,root/name,'--input',root/'input.json') for cmd,name in [('run','formula.json'),('run-text','formula.loom')]]
    assert fixture_bytes[0]==fixture_bytes[1];exact(json.loads(fixture_bytes[0]),expected)
    def atom(name,data,ports,ok=True):
        global count,refusals
        f=dict(schema=1,name='schema_check',inputs=ports,steps=[dict(id='answer',use=name+'@1.0.0',with_={})],outputs={'answer':{'ref':'steps.answer'}})
        f['steps'][0].pop('with_');f['steps'][0]['with']={k:{'ref':'inputs.'+k} for k in ports}
        jf.write_text(json.dumps(f));tf.write_text('loom 1; formula schema_check; '+' '.join(f'input {k}: {v};' for k,v in ports.items())+' let answer = '+name+'@1.0.0('+','.join(k+'=$inputs.'+k for k in ports)+'); output answer=$steps.answer;');inp.write_text(json.dumps(data,ensure_ascii=False))
        results=[run(cmd,file,'--input',inp,ok=ok) for cmd,file in [('run',jf),('run-text',tf)]]
        if not ok:refusals+=1;return
        assert results[0]==results[1],(name,data,results);count+=1;return json.loads(results[0])['answer']
    fdp={'fields':'array','rules':'records'};decp=dict(fdp,components='array');obs={'fields':'array','rows':'records'};rng=random.Random(58019)
    for trial in range(14):
        fields=list('abcd')[:3+trial%2];sets=subsets(fields);pool=[dict(lhs=ordered(fields,s),rhs=x) for s in sets for x in fields];rules=rng.sample(pool,rng.randrange(0,8)) if trial<12 else ([] if trial==12 else [dict(lhs=[],rhs=x) for x in fields]);data=dict(fields=fields,rules=rules);n=norm(fields,rules)
        exact(atom('schema.enumerate_candidate_keys_fd',data,fdp),dict(keys=n['keys'],prime_fields=n['prime_fields']))
        exact(atom('schema.audit_normal_forms_fd',data,fdp),n)
        selected=fields[1:];exact(atom('schema.project_fd_minimal_determinants',dict(data,selected=selected),dict(fdp,selected='array')),project(fields,rules,selected))
        components=[fields[:-1],fields[1:]];cd=dict(data,components=components)
        exact(atom('schema.audit_lossless_fd_decomposition',cd,decp),chase(fields,rules,components))
        exact(atom('schema.audit_fd_dependency_preservation',cd,decp),preserve(fields,rules,components))
        for op,form in [('schema.decompose_bcnf_fd','bcnf'),('schema.synthesize_3nf_fd','third_normal_form')]:
            result=atom(op,data,fdp);cs=result['components'];assert type(cs) is list and all(type(c) is list and all(type(v) is str and v in fields for v in c) for c in cs);exact(chase(fields,rules,cs)['lossless'],True)
            for c in cs:exact(norm(c,project(fields,rules,c))[form],True)
            if form=='third_normal_form':
                assert type(result['added_key_component']) is bool;exact(preserve(fields,rules,cs)['preserved'],True);assert all(closure(s,rules)==closure(s,result['cover']) for s in sets)
    for trial in range(13):
        fields=['a','b','c'];values=[None,False,0,'x',-9223372036854775808,9223372036854775807];rows=[dict(zip(fields,[rng.choice(values[:3]),rng.choice(values),rng.choice(values[:3])])) for _ in range(trial)]
        for comps,name,ports,extra in [([['a','b'],['a','c']],'records.audit_multivalued_dependency',dict(obs,determinant='array',dependent='array'),dict(determinant=['a'],dependent=['b'])),([['a','b'],['b','c'],['a','c']],'records.audit_join_dependency',dict(obs,components='array'),dict(components=[['a','b'],['b','c'],['a','c']]))]:
            out=atom(name,dict(fields=fields,rows=rows,**extra),ports);assert_finite(name,out,fields,rows,comps)
    for name,ports,extra in [('records.audit_multivalued_dependency',dict(obs,determinant='array',dependent='array'),dict(determinant=['a'],dependent=['b'])),('records.audit_join_dependency',dict(obs,components='array'),dict(components=collision_components))]:
        out=atom(name,dict(fields=collision_fields,rows=collision_rows,**extra),ports)
        assert_finite(name,out,collision_fields,collision_rows,collision_components)
    atom('schema.enumerate_candidate_keys_fd',dict(fields=['a','a'],rules=[]),fdp,False)
    atom('schema.audit_normal_forms_fd',dict(fields=['a'],rules=[{'lhs':['a'],'rhs':'b'}]),fdp,False)
    atom('schema.project_fd_minimal_determinants',dict(fields=['a'],rules=[],selected=['b']),dict(fdp,selected='array'),False)
    atom('schema.audit_lossless_fd_decomposition',dict(fields=['a','b'],rules=[],components=[['a']]),decp,False)
    atom('schema.audit_fd_dependency_preservation',dict(fields=['a','b'],rules=[],components=[['a','b'],['b','a']]),decp,False)
    atom('records.audit_multivalued_dependency',dict(fields=['a','b'],rows=[],determinant=['a'],dependent=['a']),dict(obs,determinant='array',dependent='array'),False)
    atom('records.audit_join_dependency',dict(fields=['a','b'],rows=[dict(a=i,b=i) for i in range(256)],components=[['a'],['b']]),dict(obs,components='array'),False)
print(f'PASS exact 9-op dual-DSL composition, {count} independently checked dual-DSL cases and {refusals} whole refusals')
