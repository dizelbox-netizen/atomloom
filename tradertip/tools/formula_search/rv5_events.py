"""Re-express the verified RV5 correlation mask for the existing Lab compiler.

Only the exact pair of nonnegative finite rolling-count inputs can match.
No thresholds, exits, historical inputs or risk settings change here.
"""

BEFORE = (
    'let(corrstdx0,sumw(when(vr!=lag(vr,1),1,0),20),'
    'let(corrstdy0,lag(corrstdx0,1),'
    'let(okcorr0,when(corrstdx0*corrstdy0>0,1,0),'
    'let(corrvalue0,when(okcorr0>0,corr(vr,lag(vr,1),21),0),'
    'let(corrstdx1,std(rr,34),let(corrstdy1,std(vr,34),'
    'let(okcorr1,when(corrstdx1>0 and corrstdy1>0,1,0),'
    'let(corrvalue1,when(okcorr1>0,corr(rr,vr,34),0),')
AFTER = (BEFORE.replace('let(okcorr0,when(corrstdx0*corrstdy0>0,1,0),','')
         .replace('when(okcorr0>0,','when(corrstdx0*corrstdy0>0,')
         .replace('corrstdx1>0 and corrstdy1>0','min(corrstdx1,corrstdy1)>0'))
COUNT = 'let(ready,when(sumw(okcorr0*lag(okcorr1,1),56)==56 and '
FLAG = 'let(ready,when(sumw(when(corrstdx0*corrstdy0>0 and lag(okcorr1,1)>0,1,0),56)==56 and '


FEATURES = (
    'let(a,rr-lag(corrvalue1*corrstdx1/max(corrstdy1,0.000000001),1)*(vr-lag(sma(vr,34),1)),'
    'let(b,corrvalue0,let(sa,lag(std(a,55),1),let(sb,lag(std(b,55),1),'
    'let(za,(a-lag(median(a,55),1))/max(sa,0.000000001),'
    'let(zb,(b-lag(median(b,55),1))/max(sb,0.000000001),'
    'let(x,bounded(za,-3,3),let(y,bounded(zb,-3,3),')
CONTEXT = BEFORE + FEATURES + COUNT + 'min(sa,sb)>0.000000001 and '


def single_expression(text):
    depth = 0
    for i, char in enumerate(text):
        if char == '(':
            depth += 1
        elif char == ')':
            depth -= 1
            if depth < 0 or (depth == 0 and i != len(text) - 1):
                return False
    return depth == 0


def exact_event(entry):
    """Rewrite the known pair only. The caller must compile both versions."""
    if (not isinstance(entry, str) or not entry.startswith('signal(let(rr,') or
            len(entry) > 4096 or entry.count(CONTEXT) != 1 or
            entry.count('okcorr0') != 3 or entry.count('let(ready,') != 1 or
            not entry.endswith('))))') or not single_expression(entry)):
        raise ValueError('Unexpected RV5 correlation operands or offsets')
    result = entry.replace(BEFORE, AFTER).replace(COUNT, FLAG)[:-1]
    if len(result) > 4096 or 'okcorr0' in result or not single_expression(result):
        raise ValueError('Unexpected expression length or scope')
    return result
