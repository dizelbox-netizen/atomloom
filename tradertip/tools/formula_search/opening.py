"""Build closed-M5 opening gap experiments supported by the stock r780 engine.

All signals use a fixed Moscow clock. The previous close is an official daily
bar, not the end of a partial intraday replay. No broker or queue operations.
"""
from decimal import Decimal
import json
import re

WINDOWS=(5,15,30)
TYPES=('gap','bounce','confirmed')
LABELS={'gap':'Без отскока в условии','bounce':'Частичный возврат','confirmed':'Возврат четверти и рост M5'}
EPSILON=Decimal('0.000000000001')

def entry(minutes,kind,drop):
    drop=Decimal(str(drop))
    if type(minutes) is not int or minutes not in WINDOWS or kind not in TYPES or not 0<drop<1:
        raise ValueError('Invalid opening condition')
    ago=minutes//5-1
    def first(field):
        return f'lag({field}, {ago})' if ago else field
    op=first('bars.open')
    parts=['clock.hour_msk == 10',f'clock.minute_msk == {minutes}']
    if ago:
        parts.extend([f'{first("clock.hour_msk")} == 10',f'{first("clock.minute_msk")} == 5',
                      f'{first("bars.volume")} > 0'])
    parts.extend(['bars.volume > 0',f'{op} / daily.close - 1 < -{drop:f} - {EPSILON:f}'])
    if kind!='gap':
        parts.extend([f'bars.close > {op}','bars.close < daily.close'])
    if kind=='confirmed':
        parts.extend([f'bars.close >= {op} + (daily.close - {op}) * 0.25','bars.close > bars.open'])
    return ' and '.join(parts)

def idea(tickers,minutes,kind,drop,exit_formula,registry,period):
    symbols=list(tickers)
    if isinstance(tickers,str) or not symbols or len(set(symbols))!=len(symbols) or any(not re.fullmatch('[A-Z0-9-]{1,20}',s) for s in symbols):
        raise ValueError('Invalid instrument list')
    if not re.fullmatch('[a-f0-9]{64}',registry) or not exit_formula.strip():
        raise ValueError('Registry and exit condition required')
    drop=Decimal(str(drop))
    pct=format((drop*100).normalize(),'f')
    title=f'{LABELS[kind]} · снижение больше {pct.replace(".",",")}% · 10:{minutes:02d} МСК'
    return dict(title=title,universeFormula='bars(5,'+','.join(json.dumps(s) for s in symbols)+')',
                entryFormula=entry(minutes,kind,drop),exitFormula=exit_formula,
                formulaSources='{"daily":{"close":"RUB"}}',atomRegistrySHA256=registry,testPeriod=period)

def matches(opening,prior,signal_open,close,drop,kind,has_volume=True):
    """Reference decision on exact exchange prices. No guard constant in the oracle."""
    if kind not in TYPES:raise ValueError(kind)
    opening,prior,signal_open,close,drop=(Decimal(str(x)) for x in (opening,prior,signal_open,close,drop))
    if not has_volume or min(opening,prior,signal_open,close)<=0 or opening>=prior*(1-drop):return False
    if kind=='gap':return True
    if not opening<close<prior:return False
    return kind=='bounce' or (4*(close-opening)>=prior-opening and close>signal_open)

# A buy signal stays in (0,1]. On the intraday portfolio this value ranks
# simultaneous candidates. It must never turn a non-entry into a short signal.
SCORES={
    'room':'1 - bars.close / daily.close',
    'recovery':'(bars.close - bars.open) / (daily.close - bars.open)',
    'turnover':'(bars.close * bars.volume) / (10000000 + bars.close * bars.volume)',
}

def ranked_entry(drop,score):
    """Rank the partial recovery at 10:05 only, while exposing no later price."""
    return f'signal(when({entry(5,"bounce",drop)}, {SCORES[score]}, 0))'
