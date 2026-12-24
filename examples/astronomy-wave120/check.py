"""Independent synthetic saved astronomy-observation arithmetic; no telescope/vehicle control."""
from pathlib import Path
from fractions import Fraction as F
from statistics import median
from itertools import product
import json,sys,tempfile,hashlib,subprocess,random
ROOT=Path(__file__).resolve().parent
OPS=[
 ('fold','astro.phase_fold_weighted_bins_int',dict(observations='records',epoch='int64',period='int64',bins='int64'),'s120Fold'),
 ('box','astro.training_box_depth_holdout_int',dict(training='records',holdout='records',candidates='records',minimum_count='int64'),'s120Box'),
 ('coverage','astro.periodic_window_exposure_coverage_int',dict(exposures='records',epoch='int64',period='int64',duration='int64',start='int64',end='int64'),'s120Coverage'),
 ('aperture','astro.aperture_mean_background_photometry_int',dict(pixels='array',variances='array',source_mask='array',background_mask='array'),'s120Aperture'),
 ('annulus','astro.annular_median_mad_background_int',dict(pixels='array',eligible='array',center_x='int64',center_y='int64',inner_squared='int64',outer_squared='int64',clip_mad='int64'),'s120Annulus'),
 ('calibration','astro.bias_dark_flat_correct_saved_frames_int',dict(science='array',bias='array',dark='array',flat='array',exposure_numerator='int64',exposure_denominator='int64',flat_reference='int64'),'s120Calibration'),
 ('difference','astro.difference_saved_frames_known_offset_int',dict(reference='array',moving='array',offset_x='int64',offset_y='int64',scale_numerator='int64',scale_denominator='int64'),'s120Difference'),
 ('angular','astro.catalogue_signed_angular_similarity_int',dict(query='array',catalogue='records'),'s120Angular'),
 ('width','astro.spectral_equivalent_width_trapezoids_int',dict(samples='records'),'s120Width'),
 ('centroid','astro.spectral_excess_centroid_shift_int',dict(samples='records',lower='int64',upper='int64',rest='int64',kind='string'),'s120Centroid'),
 ('coadd','astro.coadd_saved_aligned_inverse_variance_int',dict(frames='records'),'s120Coadd')]
def exact(a,b):
    assert type(a) is type(b),(a,b)
    if isinstance(a,dict):
        assert a.keys()==b.keys()
        for k in a:exact(a[k],b[k])
    elif isinstance(a,list):
        assert len(a)==len(b)
        for x,y in zip(a,b):exact(x,y)
    else:assert a==b,(a,b)
def w(x):return None if x is None else str(x)
def obs(t,f,w=1):return dict(tick=t,flux=f,weight=w)
def phase(t,e,p):return F((t-e)%p,p)
def mean(a):
    x=[r for r in a if r['flux'] is not None]
    return F(sum(r['flux']*r['weight'] for r in x),sum(r['weight'] for r in x)) if x else None
def fold(d):
    a=d['observations'];k=d['bins'];ph=[phase(x['tick'],d['epoch'],d['period']) for x in a];b=[int(p*k) for p in ph];out=[]
    for i in range(k):
        z=[x for j,x in enumerate(a) if b[j]==i];m=[x for x in z if x['flux'] is not None];out.append(dict(bin=i,measured=len(m),missing=len(z)-len(m),weight=sum(x['weight'] for x in m),mean=w(mean(z))))
    return dict(observations=[dict(ordinal=i,phase=w(p),bin=b[i]) for i,p in enumerate(ph)],bins=out)
def candidate(p,e,o,w):return dict(period=p,epoch=e,offset=o,width=w)
def split(a,c):
    i=[x for x in a if phase(x['tick'],c['epoch']+c['offset'],c['period'])<F(c['width'],c['period'])]
    o=[x for x in a if x not in i]
    return i,o
def stats(i,o):
    a=[x for x in i if x['flux'] is not None];b=[x for x in o if x['flux'] is not None]
    return dict(inside=len(a),outside=len(b),inside_missing=len(i)-len(a),outside_missing=len(o)-len(b))
def sse(a,m):return sum(x['weight']*(x['flux']-m)**2 for x in a if x['flux'] is not None)
def box(d):
    t=d['training'];rows=[];eligible=[]
    for j,c in enumerate(d['candidates']):
        i,o=split(t,c);s=stats(i,o);im,om=mean(i),mean(o);depth=None if im is None or om is None else om-im;ok=depth is not None and depth>0 and min(s['inside'],s['outside'])>=d['minimum_count'];gain=None
        if ok:
            gain=sse(t,mean(t))-sse(i,im)-sse(o,om);eligible.append((gain,j,im,om))
        rows.append(dict(ordinal=j,**s,inside_mean=w(im),outside_mean=w(om),depth=w(depth),eligible=ok,improvement=w(gain)))
    if not eligible:return dict(candidates=rows,status='no_eligible',selected=None,holdout=None)
    best=max(x[0] for x in eligible);a=[x for x in eligible if x[0]==best]
    if len(a)>1:return dict(candidates=rows,status='tie',selected=None,holdout=None)
    _,j,im,om=a[0];i,o=split(d['holdout'],d['candidates'][j]);s=stats(i,o);depth=None if mean(i) is None or mean(o) is None else mean(o)-mean(i);fixed=baseline=delta=None
    if s['inside']+s['outside']:
        fixed=sse(i,im)+sse(o,om);baseline=sse(i+o,mean(t));delta=baseline-fixed
    return dict(candidates=rows,status='selected',selected=j,holdout=dict(**s,fixed_training_sse=w(fixed),training_null_sse=w(baseline),improvement=w(delta),observed_depth=w(depth)))
def exp(a,b):return dict(start=a,end=b)
def coverage(d):
    l,r,p,ep,z=d['start'],d['end'],d['period'],d['epoch'],d['duration'];observed=set().union(*(set(range(a['start'],a['end'])) for a in d['exposures']));windows={}
    for t in range(l,r):
        k=(t-ep)//p;start=ep+k*p
        if t-start<z:windows.setdefault(start,[]).append(t)
    out=[];total=covered=0
    for s,a in sorted(windows.items()):
        c=len(set(a)&observed);total+=len(a);covered+=c;out.append(dict(window_start=s,start=min(a),end=max(a)+1,covered_ticks=c,fraction=str(F(c,len(a)))))
    return dict(windows=out,modeled_ticks=total,covered_ticks=covered,fraction=w(F(covered,total) if total else None))
def aperture(d):
    p,v=d['pixels'],d['variances'];s=[];b=[];sm=bm=0
    for y,x in product(range(len(p)),range(len(p[0]))):
        a=d['source_mask'][y][x];z=d['background_mask'][y][x]
        if not a and not z:continue
        if p[y][x] is None:sm+=a;bm+=z;continue
        (s if a else b).append((p[y][x],v[y][x]))
    ss=sum(x[0] for x in s);sky=F(sum(x[0] for x in b),len(b)) if b else None;net=None if not s or sky is None else ss-len(s)*sky;var=None if net is None or any(z is None for _,z in s+b) else sum(z for _,z in s)+F(len(s)**2*sum(z for _,z in b),len(b)**2)
    return dict(source_measured=len(s),source_missing=sm,background_measured=len(b),background_missing=bm,source_sum=ss,background_mean=w(sky),net_flux=w(net),independent_variance=w(var))
def annulus(d):
    p=d['pixels'];a=[];missing=0
    for y,x in product(range(len(p)),range(len(p[0]))):
        if not d['eligible'][y][x] or not d['inner_squared']<=(x-d['center_x'])**2+(y-d['center_y'])**2<d['outer_squared']:continue
        if p[y][x] is None:missing+=1
        else:a.append(([y,x],F(p[y][x])))
    med=median([v for _,v in a]) if a else None;mad=median([abs(v-med) for _,v in a]) if a else None;kept=[(i,v) for i,v in a if abs(v-med)<=mad*d['clip_mad']] if a else []
    return dict(measured=len(a),missing=missing,median=w(med),mad=w(mad),retained_pixels=[i for i,_ in kept],clipped_background=w(median([v for _,v in kept]) if kept else None))
def calibration(d):
    g=[d[k] for k in ['science','bias','dark','flat']];rows=[];issues=[]
    for y in range(len(g[0])):
        row=[]
        for x in range(len(g[0][0])):
            s,b,dk,f=[a[y][x] for a in g];z=None
            if None in (s,b,dk,f):issues.append(dict(row=y,column=x,reason='missing'))
            elif f<=0:issues.append(dict(row=y,column=x,reason='nonpositive_flat'))
            else:z=(s-b-dk*F(d['exposure_numerator'],d['exposure_denominator']))*F(d['flat_reference'],f)
            row.append(w(z))
        rows.append(row)
    return dict(corrected=rows,issues=issues)
def difference(d):
    a,b=d['reference'],d['moving'];s=F(d['scale_numerator'],d['scale_denominator']);out=[];overlap=0;v=[]
    for y,row in enumerate(a):
        z=[]
        for x,p in enumerate(row):
            xx=x-d['offset_x'];yy=y-d['offset_y'];q=None
            if 0<=yy<len(b) and 0<=xx<len(b[0]):
                overlap+=1
                if p is not None and b[yy][xx] is not None:q=p-b[yy][xx]*s;v.append(q)
            z.append(w(q))
        out.append(z)
    sq=sum((x*x for x in v),F(0));return dict(difference=out,overlap_pixels=overlap,measured_pixels=len(v),sum=str(sum(v,F(0))),squared_sum=str(sq),mean_squared=w(sq/len(v) if v else None))
def angular(d):
    q=d['query'];rows=[]
    for i,x in enumerate(d['catalogue']):
        v=x['vector'];dot=sum(a*b for a,b in zip(q,v));sgn=(dot>0)-(dot<0);s=F(dot*dot,sum(a*a for a in q)*sum(b*b for b in v));rows.append((sgn,s,i,x['id']))
    rows.sort(key=lambda z:(-z[0],-z[1] if z[0]>=0 else z[1],z[2]))
    return dict(ranked=[dict(id=id,ordinal=i,sign=sgn,cosine_squared=str(s)) for sgn,s,i,id in rows])
def sample(w,f,c):return dict(wavelength=w,flux=f,continuum=c)
def width(d):
    a=d['samples'];segments=[];total=F(0);covered=0
    for i,(x,y) in enumerate(zip(a,a[1:])):
        if x['flux'] is None or y['flux'] is None:continue
        z=y['wavelength']-x['wavelength'];v=z*(1-(F(x['flux'],x['continuum'])+F(y['flux'],y['continuum']))/2);total+=v;covered+=z;segments.append(dict(left=i,right=i+1,width=str(v)))
    return dict(equivalent_width=w(total if covered else None),covered_wavelength=covered,segments=segments)
def centroid(d):
    a=d['samples'];idx=[];wts=[];missing=0
    for i,x in enumerate(a):
        if not d['lower']<=x['wavelength']<=d['upper']:continue
        if x['flux'] is None:missing+=1;continue
        f=(x['flux']-x['continuum'])*(1 if d['kind']=='emission' else -1)
        if f>0:idx.append(i);wts.append(f)
    n=sum(wts);c=F(sum(a[i]['wavelength']*v for i,v in zip(idx,wts)),n) if n else None
    return dict(indices=idx,missing=missing,weight=n,centroid=w(c),fractional_wavelength_shift=w(c/d['rest']-1 if c is not None else None))
def coadd(d):
    a=d['frames'];out=[];var=[];cnt=[]
    for y in range(len(a[0]['values'])):
        m,v,c=[],[],[]
        for x in range(len(a[0]['values'][0])):
            z=[(f['values'][y][x],f['variances'][y][x]) for f in a];z=[x for x in z if None not in x];p=sum((F(1,b) for _,b in z),F(0));m.append(w(sum(F(a,b) for a,b in z)/p if p else None));v.append(w(1/p if p else None));c.append(len(z))
        out.append(m);var.append(v);cnt.append(c)
    return dict(mean=out,independent_variance=var,contributing_frames=cnt)
FNS=[fold,box,coverage,aperture,annulus,calibration,difference,angular,width,centroid,coadd]
S=[sample(10,10,10),sample(11,8,10),sample(13,6,10),sample(14,None,10),sample(15,10,10)]
PIX=[[1,2,3],[4,20,6],[7,None,9]]
FIX=[
 dict(observations=[obs(-1,10,2),obs(0,2),obs(1,None),obs(4,4,3)],epoch=0,period=4,bins=4),
 dict(training=[obs(0,2),obs(1,10),obs(2,10),obs(3,10),obs(4,2),obs(5,10),obs(6,10),obs(7,10)],holdout=[obs(8,3),obs(9,9),obs(10,9),obs(11,9)],candidates=[candidate(4,0,0,1),candidate(4,0,1,1)],minimum_count=2),
 dict(exposures=[exp(-1,2),exp(1,3),exp(5,7)],epoch=0,period=4,duration=2,start=-2,end=8),
 dict(pixels=PIX,variances=[[1,1,1],[1,4,1],[1,None,1]],source_mask=[[False,False,False],[False,True,False],[False,True,False]],background_mask=[[True,True,False],[False,False,False],[False,False,True]]),
 dict(pixels=PIX,eligible=[[True]*3 for _ in range(3)],center_x=1,center_y=1,inner_squared=1,outer_squared=3,clip_mad=2),
 dict(science=[[20,10],[None,5]],bias=[[2,2],[2,2]],dark=[[4,4],[4,4]],flat=[[5,0],[5,10]],exposure_numerator=1,exposure_denominator=2,flat_reference=10),
 dict(reference=[[1,2,3],[4,None,6]],moving=[[1,2],[3,4]],offset_x=1,offset_y=0,scale_numerator=1,scale_denominator=2),
 dict(query=[1,0,0],catalogue=[dict(id='opposite',vector=[-1,0,0]),dict(id='same',vector=[2,0,0]),dict(id='tilt',vector=[1,1,0]),dict(id='right',vector=[0,1,0])]),
 dict(samples=S),dict(samples=S,lower=10,upper=15,rest=12,kind='absorption'),
 dict(frames=[dict(values=[[2,None],[3,4]],variances=[[1,1],[2,2]]),dict(values=[[4,5],[None,6]],variances=[[3,1],[2,2]])])]
def generated():
    r=random.Random(120)
    for j in range(10):
        yield 0,dict(observations=[obs(i-j,r.choice([None,1,2]),r.randrange(1,4)) for i in range(j%6)],epoch=j%3,period=j%4+1,bins=j%4+1)
        yield 1,dict(FIX[1],holdout=[obs(8+j,2+j),obs(9+j,None),obs(10+j,9)],minimum_count=j%2+1)
        yield 2,dict(exposures=[exp(-2,1),exp(j%4,j%4+2)],epoch=j%3,period=j%4+2,duration=2,start=-3,end=8)
        yield 3,dict(FIX[3],pixels=[[1,2,3],[4,j+2,6],[7,None,9]])
        yield 4,dict(FIX[4],clip_mad=j%4)
        yield 5,dict(FIX[5],exposure_numerator=j%4)
        yield 6,dict(FIX[6],offset_x=j%5-2,offset_y=j%3-1)
        yield 7,dict(query=[1,j%3,0],catalogue=[dict(id=str(i),vector=[i+1,j%3,i%2]) for i in range(j%5)])
        yield 8,dict(samples=[sample(i+1,r.choice([None,1,3,5]),4) for i in range(j%5+1)])
        yield 9,dict(FIX[9],kind='emission' if j%2 else 'absorption')
        yield 10,dict(frames=[dict(values=[[j,None]],variances=[[1,2]]),dict(values=[[2,j]],variances=[[j+1,1]])])
    yield 1,dict(FIX[1],candidates=[candidate(4,0,0,1),candidate(4,4,0,1)])
    yield 3,dict(FIX[3],pixels=[[None,None,3],[4,None,6],[7,None,None]])
    yield 4,dict(FIX[4],inner_squared=4,outer_squared=5)
    yield 7,dict(query=[1,0,0],catalogue=[dict(id='a',vector=[-1,1,0]),dict(id='b',vector=[-1,0,0])])
    yield 10,dict(frames=[dict(values=[[None]],variances=[[1]])])
def refusals():
    c=[dict(period=0),dict(holdout=[obs(0,1)]),dict(duration=0),dict(source_mask=FIX[3]['background_mask']),dict(inner_squared=3,outer_squared=3),dict(flat_reference=0),dict(scale_denominator=0),dict(query=[0,0,0]),dict(samples=[sample(1,1,0)]),dict(rest=0),dict(frames=[dict(values=[[1]],variances=[[0]])])]
    return [(i,dict(FIX[i],**x)) for i,x in enumerate(c)]
def main():
    inp=json.loads((ROOT/'input.json').read_text());expected=json.loads((ROOT/'expected.json').read_text())
    exact(inp,{n+'_'+k:v for (n,_,_,_),d in zip(OPS,FIX) for k,v in d.items()})
    for i,(n,_,_,_) in enumerate(OPS):exact(FNS[i](FIX[i]),expected[n])
    assert expected['fold']['observations'][0]['phase']=='3/4' and expected['fold']['bins'][0]['mean']=='7/2'
    assert expected['box']['selected']==0 and expected['box']['holdout']['improvement']=='24'
    assert expected['coverage']['covered_ticks']==3 and expected['coverage']['modeled_ticks']==4
    assert expected['aperture']['net_flux']=='16' and expected['aperture']['independent_variance']=='13/3'
    assert expected['calibration']['corrected'][0]==['32',None]
    assert [x['id'] for x in expected['angular']['ranked']]==['same','tilt','right','opposite']
    assert expected['width']['equivalent_width']=='7/10'
    assert expected['centroid']['centroid']=='37/3'
    assert expected['coadd']['mean'][0][0]=='5/2' and expected['coadd']['independent_variance'][0][0]=='3/4'
    refs=[(i,d,FNS[i](d)) for i,d in generated()];assert len(refs)==115
    print('Independent finite astronomy observations: 11 fixture +',len(refs),'generated; 11 native refusal fixtures prepared')
    if sys.argv[1:]==['--oracle-only']:return
    cli=Path(sys.argv[1]).resolve();assert hashlib.sha256(cli.read_bytes()).hexdigest()==sys.argv[2]
    def call(*args):return subprocess.run([str(cli),*map(str,args)],capture_output=True,timeout=30)
    with tempfile.TemporaryDirectory(prefix='astronomy120-proof-') as td:
        td=Path(td);i=td/'input.json';j=td/'formula.json';l=td/'formula.loom'
        a=call('run-text',ROOT/'formula.loom','--input',ROOT/'input.json');b=call('run',ROOT/'formula.json','--input',ROOT/'input.json')
        assert a.returncode==b.returncode==0 and not a.stderr and not b.stderr and a.stdout==b.stdout,(a,b);exact(json.loads(a.stdout),expected)
        for ix,d,w,bad in [(ix,d,w,False) for ix,d,w in refs]+[(ix,d,None,True) for ix,d in refusals()]:
            n,op,ports,_=OPS[ix];j.write_text(json.dumps(dict(schema=1,name='astronomy120_'+n,inputs=ports,steps=[dict(id='result',use=op+'@1.0.0',**{'with':{k:dict(ref='inputs.'+k) for k in ports}})],outputs=dict(result=dict(ref='steps.result')))))
            l.write_text('loom 1; formula astronomy120_'+n+'; '+''.join('input '+k+': '+v+'; ' for k,v in ports.items())+'let result = '+op+'@1.0.0('+', '.join(k+'=$inputs.'+k for k in ports)+'); output result=$steps.result;\n');i.write_text(json.dumps(d))
            a=call('run-text',l,'--input',i);b=call('run',j,'--input',i)
            if bad:assert a.returncode and b.returncode and not a.stdout and not b.stdout and a.stderr==b.stderr,(ix,d,a,b)
            else:
                assert a.returncode==b.returncode==0 and not a.stderr and not b.stderr and a.stdout==b.stdout,(ix,d,a,b);exact(json.loads(a.stdout),dict(result=w))
    print('Native dual DSL PASS')
if __name__=='__main__':main()
