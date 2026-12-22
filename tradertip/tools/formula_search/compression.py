"""Long-only M30 compression study. Closed bars only, no access to the broker."""
import json
import re

# Bind new research formulas to a language edition supported by both the
# dashboard compiler and the independently frozen account simulator.
REGISTRY = '63f4562c547ec0c668848ba33b1ed80d3387e2da86d21f1c3d44314d96874d65'
KINDS = ('reference', 'break', 'hold', 'retest')
EXIT = ('position.net_return<=-0.015 or bars.close<lag(low(bars.low,8),1) '
        'or position.age_seconds>=259200')


def rules(kind, symbols):
    if (kind not in KINDS or not symbols or isinstance(symbols, str) or
            len(set(symbols)) != len(symbols) or
            not all(re.fullmatch('[A-Z0-9]+', x) for x in symbols)):
        raise ValueError('invalid setup')
    bindings = [
        ('tod', 'clock.hour_msk*60+clock.minute_msk'),
        ('level', 'lag(high(bars.high,16),1)'),
        ('volbase', 'lag(median(bars.volume,16),1)'),
        ('ratio', 'bars.volume/max(volbase,1)'),
    ]
    pulse = ['tod>=630', 'tod<=1050', 'level>0', 'volbase>0', 'ratio>=1.25',
             'bars.close>level', 'bars.close<=level*1.015', 'bars.high>bars.low',
             '3*(bars.close-bars.low)>=2*(bars.high-bars.low)', 'bars.close>sma(bars.close,80)']
    if kind != 'reference':
        bindings += [('width', 'level-lag(low(bars.low,16),1)'),
                     ('wide', 'lag(high(bars.high,64),1)-lag(low(bars.low,64),1)')]
        pulse += ['width<=wide*0.55', 'width>=level*0.006', 'width<=level*0.04']
    bindings.append(('impulse', 'when('+' and '.join(pulse)+',ratio/(1+ratio),0)'))
    body = 'impulse'
    if kind in ('hold','retest'):
        tests = ['tod<=1050', 'tod==lag(tod,1)+30', 'bars.volume>0', 'lag(impulse,1)>0',
                 'bars.close>lag(level,1)', 'bars.close<=lag(level,1)*1.015']
        tests += (['bars.close>lag(bars.close,1)'] if kind == 'hold' else
                  ['bars.low<=lag(level,1)*1.0025', 'bars.close>bars.open'])
        body = 'when('+' and '.join(tests)+',lag(impulse,1),0)'
    for label, expression in reversed(bindings):
        body = f'let({label},{expression},{body})'
    return dict(universeFormula='bars(30,'+','.join(map(json.dumps, symbols))+')',
                entryFormula='signal('+body+')', exitFormula=EXIT,
                formulaSources='{}', atomRegistrySHA256=REGISTRY)
