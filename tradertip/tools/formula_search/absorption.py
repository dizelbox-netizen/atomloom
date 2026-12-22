"""M15 rebound entries on closed bars. No access to orders or account configuration."""
import json
import re

def proposals(symbols):
    names=list(symbols)
    if (isinstance(symbols,str) or len(names)<2 or len(set(names))!=len(names)
        or not all(re.fullmatch('[A-Z0-9]{1,16}',s) for s in names)):
        raise ValueError('expected at least two different stock symbols')
    universe='bars(15, '+', '.join(map(json.dumps,names))+')'
    # The fifth candle is used only to set the prior volume baseline.
    bind=[('minute','clock.hour_msk*60+clock.minute_msk'),
          ('rel','bars.volume/max(lag(sma(bars.volume,4),1),1)'),
          ('turn','when(low(bars.volume,5)>0 and low(bars.low,4)<=lag(bars.open,3)*0.99 '
                  'and bars.close>bars.open and bars.close>=bars.low+0.75*(bars.high-bars.low) '
                  'and rel>=1.5,rel/(1+rel),0)')]
    for wait in (False,True):
        score=('when(bars.close>lag(bars.high,1) and bars.low>=lag(bars.low,1) and bars.volume>0,lag(turn,1),0)'
               if wait else 'turn')
        count=5 if wait else 4
        body=(f'when(minute>=690 and minute<=900 and minute-lag(minute,{count})=={count*15} '
              f'and sumw(when(minute-lag(minute,1)==15,1,0),{count})=={count},{score},0)')
        for label,expression in reversed(bind):
            body=f'let({label},{expression},{body})'
        for trail in (False,True):
            gain=('(position.peak_net_return>=0.015 and position.net_return<=position.peak_net_return-0.004)'
                  if trail else 'position.net_return>=0.015')
            key=('wait' if wait else 'now')+'_'+('trail' if trail else 'fixed')
            yield key,dict(universeFormula=universe,entryFormula='signal(bounded('+body+',0,1))',
                           exitFormula='position.net_return<=-0.01 or clock.hour_msk*60+clock.minute_msk>=1065 or '+gain,
                           formulaSources='{}',atomRegistrySHA256='')
