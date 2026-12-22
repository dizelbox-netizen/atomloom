"""Candidate entry rewrites for the fixed December registry cohort only."""
from tools.formula_search.rv5_windows import CORRELATIONS


def replace(text, before, after):
    if text.count(before) != 1:
        raise ValueError('Missing or ambiguous operand')
    return text.replace(before, after)


def change(term, width):
    # n-1 adjacent comparisons cover exactly the n operands, including
    # constant nonbinary floats for which the mean may round differently.
    return f'sumw(when({term}!=lag({term},1),1,0),{width-1})>0'


def available(x, y, n):
    return change(x,n)+' and '+change(y,n)


def rv5(entry):
    # All 36 cases use one distinct correlation, either directly or as a
    # difference with the same feature 13 bars ago.
    left, rest = entry.split('let(a,')
    features, tail = rest.split('let(sa,')
    if 'corr(' in left+tail or tail.count('lag(ready,')!=1 or tail.count('when(ready>0')!=1:
        raise ValueError('Unexpected RV5 dependency')
    for x,y,n in CORRELATIONS:
        stat = f'corr({x},{y},{n})'
        if stat not in features:
            continue
        if features.startswith(f'{stat}-lag({stat},13),let(b,') and features.count('corr(')==2:
            gate = 'sumw(okstat,56)==56 and sumw(lag(okstat,13),56)==56'
        elif features.count('corr(')==1 and (features.startswith(stat+',let(b,') or
                                              features.endswith('let(b,'+stat+',')):
            gate = 'sumw(okstat,56)==56'
        else:
            raise ValueError('Unknown RV5 lag')
        mask = available(x,y,n)
        use = features.replace(stat,'safestat')
        tail = replace(tail,'let(ready,when(sa>',f'let(ready,when({gate} and sa>')
        return (left+f'let(okstat,when({mask},1,0),let(safestat,when(okstat>0,{stat},0),'
                +'let(a,'+use+'let(sa,'+tail+'))')
    raise ValueError('Unknown RV5 correlation')


RAW = {
    'corr(rr,lag(rv,1),34)': available('rr','lag(rv,1)',34),
    'lag(corr(rr,lag(rr,1),34),1)*rr': available('lag(rr,1)','lag(rr,2)',34),
    'corr(rr,lag(rv,1),34)-corr(rv,lag(rr,1),34)':
        available('rr','lag(rv,1)',34)+' and '+available('rv','lag(rr,1)',34),
    'corr(inc,lag(wk,1),34)': available('inc','lag(wk,1)',34),
    '(lag(corr(rr,lag(rr,2),34),1)-lag(corr(rr,lag(rr,1),34),1)*lag(corr(rr,lag(rr,1),34),1))*lag(rr,1)':
        available('lag(rr,1)','lag(rr,2)',34)+' and '+change('lag(rr,3)',34),
    'slope(lc,21)*r_squared(lc,21)': change('lc',21)
}
CONTEXT = 'when(corr(rr,lag(rr,1),34)>0,1,0)'


def calibrated(entry):
    raw = entry.split('let(raw,')[1].split(',let(scale,')[0]
    context = entry.split('let(ctx,')[1].split(',let(state,')[0]
    if (entry.count('corr(') != raw.count('corr(')+context.count('corr(') or
            entry.count('r_squared(') != raw.count('r_squared(')):
        raise ValueError('Unexpected external dependency')
    gates = []
    if 'corr(' in raw or 'r_squared(' in raw:
        if raw not in RAW:
            raise ValueError('Unknown normalized statistic')
        entry = replace(entry,'let(raw,'+raw+',',
                        f'let(okraw,when({RAW[raw]},1,0),let(raw,when(okraw>0,{raw},0),')+')'
        gates.append('sumw(okraw,56)==56')
    if 'corr(' in context:
        if context != CONTEXT:
            raise ValueError('Unknown context')
        mask = available('rr','lag(rr,1)',34)
        entry = replace(entry,'let(ctx,'+context+',',
                        f'let(okctx,when({mask},1,0),let(ctx,when(okctx>0,{context},0),')+')'
        gates.append('okctx>0')
    if not gates:
        raise ValueError('No eligible statistic')
    mask = ' and '.join(gates)
    entry = replace(entry,'let(valid,when(lag(tod,4)',
                    f'let(okinput,when({mask},1,0),let(valid,when(lag(okinput,4)>0 and lag(tod,4)')+')'
    return replace(entry,'when(tod>=630 and tod<=960','when(okinput>0 and tod>=630 and tod<=960')


def candidate(entry):
    if any(term in entry for term in ('okstat','safestat','okctx','okraw','okinput')):
        raise ValueError('Guarded input')
    if entry.startswith('signal(let(rr,'):
        new = rv5(entry)
    elif entry.startswith('signal(let(tod,') and entry.count('let(raw,')==entry.count('let(ctx,')==1:
        new = calibrated(entry)
    else:
        raise ValueError('Unknown family')
    if len(new)>4096 or new.count('(')!=new.count(')'):
        raise ValueError('Expression size or structure')
    return new


def shifted(entry):
    """Shift both arguments. lag(corr(...),1) also evaluates the current correlation."""
    result = candidate(entry)
    before = 'lag(corr(rr,lag(rr,1),34),1)'
    second = 'lag(corr(rr,lag(rr,2),34),1)'
    if (result.count(before), result.count(second)) not in ((1,0),(2,1)):
        raise ValueError('Not a supported lagged correlation')
    return result.replace(before,'corr(lag(rr,1),lag(rr,2),34)').replace(
        second,'corr(lag(rr,1),lag(rr,3),34)')
