"""Counterfactual M15 rules. Keep the original strategy and all order paths untouched."""
from trading_windows import entry_clock

KIND = ('state','mean','break','return')
CASES = [(k, timed, cap) for k in KIND for timed in (False, True)
         for cap in ((False,True) if k=='state' else (False,))]
START,END = 615,860
BASE='signal(bounded((bars.close - sma(bars.close, 24)) / std(bars.close, 24) * 0.5, -1, 1))'
LEAVE='position.net_return > 0.02 or position.net_return < -0.02 or position.age_seconds >= 14400'


def entry(kind,timed):
    if kind not in KIND or type(timed) is not bool:
        raise ValueError('unsupported trigger')
    if kind=='state':
        return BASE
    level='sma(bars.close, 24)'+{'mean':'','break':' + 2 * std(bars.close, 24)',
                                      'return':' - 2 * std(bars.close, 24)'}[kind]
    event=('std(bars.close, 24) > 0 and lag(std(bars.close, 24), 1) > 0 and '
           'bars.close > lag(bars.close, 1) and '
           f'lag(bars.close, 1) <= lag(({level}), 1) and bars.close > ({level})')
    cond='when('+event+', 1, 0)'
    if timed:
        cond=f'when({entry_clock(START,END)}, {cond}, 0)'
    return f'signal({cond})'


def experiment(item,ticker,kind,timed,cap,compile_version):
    if ((kind,timed,cap) not in CASES or type(cap) is not bool or type(timed) is not bool
            or item['number']!=135 or item['rules']['exitFormula']!=LEAVE
            or item['rules']['entryFormula']!=BASE or item['modes']!={ticker:'long'}
            or ticker not in ('VKCO','MAGN') or 'entryWindows' in item
            or compile_version(item['rules'])!=item['version']):
        raise ValueError('wrong baseline or scenario')
    if kind=='state':
        result=dict(item)
        if timed or cap:
            result['entryWindows']={ticker:dict(From=START if timed else 605,
                Until=END if timed else 1112,MaxEntries=int(cap))}
        return result
    rules=dict(item['rules'],entryFormula=entry(kind,timed))
    return dict(number=980135000+CASES.index((kind,timed,cap)),modes=dict(item['modes']),
                rules=rules,version=compile_version(rules),studyOnly=True)


def event_at(kind,timed,minute,closes):
    """Independent reference for decision checks, using 25 consecutive closes."""
    import math
    if kind not in KIND[1:] or type(timed) is not bool or type(minute) is not int or not 0<=minute<1440:
        raise ValueError('invalid event or decision minute')
    if len(closes)!=25 or not all(math.isfinite(x) and x>0 for x in closes):
        raise ValueError('needs 25 positive closes')
    if timed and not START<=minute<=END:return False
    if closes[-1]<=closes[-2]:return False
    def level(rows):
        avg=sum(rows)/len(rows)
        stdev=math.sqrt(sum((p-avg)**2 for p in rows)/len(rows))
        return avg+{'mean':0,'break':2,'return':-2}[kind]*stdev
    if len(set(closes[:-1]))==1 or len(set(closes[1:]))==1:return False
    return closes[-2]<=level(closes[:-1]) and closes[-1]>level(closes[1:])
