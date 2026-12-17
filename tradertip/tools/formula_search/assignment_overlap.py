"""Assess duplicate identical rule assignments offline, without changing any live setting."""
from collections import defaultdict
from copy import deepcopy


def unique_assignments(selection):
    """Keep the first engine revision at equal version, instrument and mode.

    The position belongs to the original revision. Removing a different revision
    could alter tie-breaking with third-party rules, even for equal formulas.
    """
    active=selection['strategies']
    if not active or len({r['number'] for r in active})!=len(active) or len({r['idea'] for r in active})!=len(active):
        raise ValueError('empty or ambiguous strategy identities')
    by_key=defaultdict(list)
    for rule in active:
        if (not isinstance(rule['idea'],str) or not rule['idea'].strip() or
                type(rule['number']) is not int or rule['number']<1 or
                not isinstance(rule['version'],str) or not rule['version'].strip() or not rule['modes'] or
                rule.get('replayRevision',rule['idea'])!=rule['idea']):
            raise ValueError('incomplete binding')
        for ticker,mode in rule['modes'].items():
            if not ticker or ticker not in selection['tickers'] or mode not in ('long','long_short'):
                raise ValueError('unknown ticker or side')
            by_key[rule['version'],ticker,mode].append(rule)
    skip=set()
    rows=[]
    for (version,ticker,mode),rules in sorted(by_key.items()):
        preferred,*copies=sorted(rules,key=lambda x:x['idea'])
        for duplicate in copies:
            skip.add((duplicate['number'],ticker))
            rows.append(dict(ticker=ticker,mode=mode,preferred=preferred['number'],
                             duplicate=duplicate['number'],formulaVersion=version))
    reduced=deepcopy(selection)
    kept=[]
    for rule in reduced['strategies']:
        rule['modes']={ticker:mode for ticker,mode in rule['modes'].items() if (rule['number'],ticker) not in skip}
        if rule['modes']:
            kept.append(rule)
    reduced['strategies']=kept
    if sum(len(r['modes']) for r in kept)!=len(by_key):
        raise ValueError('coverage loss')
    return reduced,rows
