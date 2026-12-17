"""Generate research variants for the audited median-reversion family only."""
import re

def defined_reversion(text):
    """A degenerate price distribution cannot qualify as an extreme observation."""
    sizes=set(re.findall(r'1\.4826\*mad\(bars\.close,(\d+)\)',text))
    if len(sizes)!=1:
        raise ValueError('unknown MAD window')
    n=sizes.pop()
    if not 2<=int(n)<=512:
        raise ValueError('unsupported window')
    scale=f'mad(bars.close,{n})'
    z=f'((bars.close-median(bars.close,{n}))/(1.4826*{scale}))'
    travel=f'sumw(abs(bars.close-lag(bars.close,1)),{n})'
    efficiency=f'(abs(bars.close-lag(bars.close,{n}))/{travel})'
    # Zero is a neutral deviation. An undefined path efficiency must fail
    # the low-efficiency test, even if a future feature uses a different span.
    directional=text.startswith('signal(when(')
    expected=3 if directional else 1
    comparison=f'abs({z}) >= ' if directional else z+' <= -'
    limits=re.findall(re.escape(comparison)+r'([0-9.]+)(?=,|$)',text)
    ratios=re.findall(re.escape(efficiency)+r' <= ([0-9.]+) and ',text)
    if (not (directional or text.startswith('(clock.hour_msk >= ')) or ' or ' in text or
        text.count(z)!=expected or text.count(scale)!=expected or text.count(efficiency)!=1 or
        len(limits)!=1 or float(limits[0])<=0 or len(ratios)!=1 or not 0<float(ratios[0])<1):
        raise ValueError('different entry semantics')
    candidate=text.replace(z,f'when({scale}>0,{z},0)').replace(efficiency,f'when({travel}>0,{efficiency},1)')
    if len(candidate)>4096:
        raise ValueError('formula length')
    return candidate
