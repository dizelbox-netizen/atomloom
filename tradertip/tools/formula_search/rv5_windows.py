"""Offline RV5 candidate generation for constant correlation inputs. Never updates Lab."""
import re

# Only the operands and offsets in the registered RV5 feature pairs.
CORRELATIONS = (
    ('abs(rr)', 'vr', 21), ('vr', 'lag(vr,1)', 21),
    ('loc', 'lag(loc,1)', 21), ('rr', 'vr', 34),
    ('rr', 'lag(rr,1)', 34), ('rr', 'lag(loc*vr,1)', 34),
    ('gap', 'body', 34), ('rng', 'body', 34),
)


def guarded_entry(text):
    """Require current and preceding 55 feature values to have defined correlations."""
    first = 'let(a,'
    ready = 'let(ready,when(sa>'
    if not text.startswith('signal(let(rr,') or text.count(first)!=1 or text.count(ready)!=1:
        raise ValueError('Not an RV5 signal')
    left, rest = text.split(first)
    features, end = rest.split('let(sa,')
    if not end.startswith('lag(std(a,55),1),let(sb,lag(std(b,55),1),'):
        raise ValueError('Unknown calibration window')
    if 'corr(' in left+end:
        raise ValueError('Unknown dependency')
    definitions=[]
    masks=[]
    for a,b,period in CORRELATIONS:
        atom=f'corr({a},{b},{period})'
        if atom not in features:
            continue
        suffix=str(len(definitions))
        mask='okcorr'+suffix
        safe='corrvalue'+suffix
        sd1,sd2='corrstdx'+suffix,'corrstdy'+suffix
        leftsd,rightsd=f'std({a},{period})',f'std({b},{period})'
        # For autocorrelation each window must contain a change. Counting
        # changes in n-1 adjacent pairs also works for a constant decimal
        # whose floating-point arithmetic mean has a small rounding error.
        lagged = b == f'lag({a},1)'
        lhs = f'sumw(when({a}!=lag({a},1),1,0),{period-1})' if lagged else leftsd
        rhs = f'lag({sd1},1)' if lagged else rightsd
        valid=f'{sd1}>0 and {sd2}>0'
        # A neutral internal operand is never included as a feature, a label,
        # or a current signal. The validity mask follows all offsets used by A,B.
        definitions.append(f'let({sd1},{lhs},let({sd2},{rhs},let({mask},when({valid},1,0),let({safe},when({mask}>0,{atom},0),')
        if features.count(atom)==2 and atom+'-lag('+atom+',13)' in features:
            masks.extend([mask,f'lag({mask},13)'])
        elif features.count(atom)==1 and ('lag('+atom+'*std(rr,34)/max(std(vr,34),0.000000001),1)') in features:
            masks.append(f'lag({mask},1)')
        elif features.count(atom)==1 and (features.startswith(atom+',let(b,') or features.endswith('let(b,'+atom+',')):
            masks.append(mask)
        else:
            raise ValueError('Unknown correlation offset')
        features=features.replace(atom,safe)
        if not lagged:
            features=features.replace(leftsd,sd1).replace(rightsd,sd2)
    if not masks or 'corr(' in features or re.search(r'let\((okcorr|corrvalue)',text):
        raise ValueError('Unsupported correlation')
    mask = ' and '.join(f'sumw({m},56)==56' for m in masks)
    end=end.replace(ready,'let(ready,when('+mask+' and sa>')
    entry=left+''.join(definitions)+first+features+'let(sa,'+end+'))))'*len(definitions)
    if len(definitions)==2:
        entry=compact_checks(entry)
    if len(entry)>4096:
        raise ValueError('Too long for Lab')
    return entry


def compact_checks(entry):
    """Share positive-value tests, retaining all thresholds and all 1,424 bars."""
    # All arguments are finite at this point. The two rolling lows use
    # the same offsets. min(low(x),low(y)) is low(min(x,y)) on this tape.
    pairs = [
        ('sumw(okcorr0,56)==56 and sumw(lag(okcorr1,1),56)==56',
         'sumw(okcorr0*lag(okcorr1,1),56)==56'),
        ('when(corrstdx0>0 and corrstdy0>0,1,0)', 'when(corrstdx0*corrstdy0>0,1,0)'),
        ('sa>0.000000001 and sb>0.000000001 and abs(za)<=3.5 and abs(zb)<=3.5',
         'min(sa,sb)>0.000000001 and max(abs(za),abs(zb))<=3.5'),
        ('bars.volume>0 and bars.low>0 and bars.close>0 and bars.open>0',
         'min(min(bars.volume,bars.low),min(bars.close,bars.open))>0'),
    ]
    lag=next((n for n in (8,12) if f'lag(ready,{n})>0' in entry),None)
    if lag is None:
        raise ValueError('Unknown training window')
    pairs.append((f'lag(ready,{lag})>0 and low(bars.volume,{lag+1})>0 and low(bars.low,{lag+1})>0 and ep>0 and bars.close>0',
                  f'min(lag(ready,{lag}),min(low(min(bars.volume,bars.low),{lag+1}),min(ep,bars.close)))>0'))
    for original,combined in pairs:
        if entry.count(original)!=1:
            raise ValueError('Unexpected operand or offset')
        entry=entry.replace(original,combined)
    return entry
