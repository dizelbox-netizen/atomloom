"""Prepare an offline extension. Enable it only after the independent portfolio controls agree."""
import argparse
import json
import os

from expanded import (HOME, ROOT, SAFE, STATE, PERIODS, DIGEST, checked, read, save, sha, pack, source,
                      programs, execute, settings, replay_scope, calibration_for, offline)


def prepare_config(tag, daily):
    if not DIGEST.fullmatch(daily):
        raise ValueError('invalid daily digest')
    archive = checked(ROOT/'data/archive/lab-minute-panel/terms/daily'/(daily+'.json'), daily)
    folder, identity = programs(tag)
    _, _, cat = source()
    symbols = sorted(set(archive['candles']) - set(cat['symbols']))
    manifest = json.loads(offline(str(folder/'coverage'), '-daily', daily, *symbols))
    if (manifest['DailySHA256'] != daily or sorted(manifest['Verified']) != symbols
            or set(manifest['Missing']) - set(symbols)):
        raise ValueError('incomplete coverage scan')
    pin = sha(pack(manifest))
    save(HOME/(pin+'.json'), manifest)
    cfg = dict(tag=tag, build=identity, manifest=pin, **SAFE)
    settings(cfg)
    return cfg


def controls(cfg):
    binaries, snap, manifest = settings(cfg)
    root = STATE/'comparison/engine-order'
    pointer = read(root/'latest.json')
    if not all(DIGEST.fullmatch(pointer[k]) for k in ('scope','result')):
        raise ValueError('invalid control identifier')
    home = root/pointer['scope']
    report = checked(home/(pointer['result']+'.json'), pointer['result'])
    scope = report['scope']
    if (sha(pack(scope)) != pointer['scope'] or scope['release'] != snap['release']
            or scope['roster'] != snap['sha256'] or scope['tieBreak'] != 'revision'
            or report['source'] != read(root.parent/'latest.json')['sha256']
            or report['source'] != pointer['source'] or report['dataKind'] != 'PREVIOUSLY_VIEWED_HISTORY'
            or any(report[k] is not False or scope[k] is not False for k in SAFE)):
        raise ValueError('stale engine-order baseline')
    out = dict(config=cfg, previous=pointer, controls=[], **SAFE)
    fields = ['Formula','UnconditionalControl','Fills','EntryBudgetCounts','ReplayBudget',
              'Sessions','Warmup','Delay','From','Through']
    with replay_scope():
        for label in ('lab','active'):
            ref = report['portfolios'][label]
            key = ref['selection']
            if not DIGEST.fullmatch(key) or len(ref['receipts']) != len(PERIODS):
                raise ValueError('incomplete control selection')
            selection = checked(home/(key+'.selection.json'), key)
            selection.update(expandedDaily=manifest['DailySHA256'], recentCalendar=False,
                             extendedWarmup=selection.get('extendedWarmup',30), extraCoverage=cfg['manifest'])
            selection.pop('warmupEngine', None)
            selection.pop('extraEngine', None)
            for period, expected in zip(PERIODS, ref['receipts']):
                before = read(home/(key+'.'+period+'.json'))
                if sha(pack(before['data'])) != expected or before['sha256'] != expected:
                    raise ValueError('changed reference receipt')
                after = execute(HOME/'controls', selection, period, engines=binaries)
                if len(before['data']['Runs']) != 2:
                    raise ValueError('incomplete baseline')
                for a,b in zip(before['data']['Runs'],after['Runs']):
                    out['controls'].append(dict(label=label,period=period,delay=a['Delay'],pairs=ref['pairs'],
                        netBefore=a['Formula']['NetRub'],netAfter=b['Formula']['NetRub'],fills=len(b['Fills']or []),
                        differentFields=[k for k in fields if a[k]!=b[k]], source=expected,comparison=sha(pack(after))))
    return out


def check_controls(proof, cfg):
    rows = proof['controls']
    expected = [(name,p,d) for name in ('lab','active') for p in PERIODS for d in (2,5)]
    if (proof['config'] != cfg or any(proof[k] is not False for k in SAFE)
            or [(r['label'],r['period'],r['delay']) for r in rows] != expected
            or any(r['differentFields'] != [] or r['netBefore'] != r['netAfter'] or r['pairs'] < 1
                   or not all(DIGEST.fullmatch(r[k]) for k in ('source','comparison')) for r in rows)):
        raise ValueError('expanded replay differs from controls')


def enable(cfg):
    proof = controls(cfg)
    check_controls(proof, cfg)
    _, snap, _ = settings(cfg)
    calibration = calibration_for(STATE/'comparison/engine-order', snap['release'])
    digest = sha(pack(proof))
    save(HOME/(digest+'.controls.json'), proof)
    save(HOME/'enabled.json', dict(config=cfg, controls=digest, roster=snap['sha256'],
                                  calibration=sha(pack(calibration)), **SAFE))
    return digest


if __name__ == '__main__':
    cli = argparse.ArgumentParser()
    cli.add_argument('tag')
    cli.add_argument('daily')
    cli.add_argument('--enable',action='store_true')
    args = cli.parse_args()
    os.umask(0o077)
    cfg = prepare_config(args.tag, args.daily)
    print(json.dumps(cfg), flush=True)
    if args.enable:
        print('Verified controls:',enable(cfg))
