"""Optional extension of the offline worker. Never authorize execution from a development replay."""
import fcntl
import time

from expanded import (HOME, STATE, DIGEST, SAFE, checked, read, save, sha, pack, settings, source,
                      run, calibration_for, replay_scope, file_digest)
from expanded_setup import check_controls


def approved():
    setup = read(HOME/'enabled.json')
    cfg = setup['config']
    _, snap, _ = settings(cfg)
    pin = setup['controls']
    if not DIGEST.fullmatch(pin) or any(setup[k] is not False for k in SAFE):
        raise ValueError('invalid expansion approval')
    proof = checked(HOME/(pin+'.controls.json'), pin)
    check_controls(proof, cfg)
    root = STATE/'comparison/engine-order'
    calibration = calibration_for(root, snap['release'])
    previous = proof['previous']
    if not all(DIGEST.fullmatch(previous[k]) for k in ('scope','result')):
        raise ValueError('invalid control reference')
    ref = checked(root/previous['scope']/(previous['result']+'.json'), previous['result'])
    scope = ref['scope']
    if (sha(pack(scope)) != previous['scope'] or scope['release'] != snap['release']
            or scope['roster'] != snap['sha256'] or setup['roster'] != snap['sha256']
            or scope['inputs'] != calibration['inputs'] or setup['calibration'] != sha(pack(calibration))
            or scope['engines'] != calibration['engines'] or scope['tieBreak'] != 'revision'
            or any(ref[k] is not False or scope[k] is not False for k in SAFE)):
        raise ValueError('recheck controls after changing the sandbox snapshot')
    return setup


def progress_state(result):
    states = {w['progress']['state'] for w in result['byWindow'].values()}
    if states - {'complete','waiting','incomplete'}:
        raise ValueError('unexpected review state')
    if 'incomplete' in states or result['unavailable']:
        return 'incomplete'
    return 'waiting' if 'waiting' in states else 'complete'


def background(batch, workers):
    if not (HOME/'enabled.json').is_file():
        return
    if HOME.is_symlink() or (HOME/'batch.lock').is_symlink():
        raise ValueError('unexpected expansion directory')
    with (HOME/'batch.lock').open('a') as lock:
        try:
            fcntl.flock(lock, fcntl.LOCK_EX | fcntl.LOCK_NB)
        except BlockingIOError:
            return
        active = dict(state='running', started=time.time(), **SAFE)
        save(HOME/'status.json', active)
        try:
            setup = approved()
            with replay_scope():
                result = run(setup['config'], batch, workers)
            if setup != approved():
                raise ValueError('expansion settings changed')
            active.update(state=progress_state(result), result=sha(pack(result)), setup=sha(pack(setup)))
        except Exception as exc:
            active.update(state='failed', error=type(exc).__name__)
        save(HOME/'status.json', dict(active, updated=time.time()))
        return active['state']


def summary():
    if not (HOME/'enabled.json').is_file():
        return dict(state='not_configured', **SAFE)
    try:
        status = read(HOME/'status.json')
        if status['state']=='failed':
            return dict(state='failed', updated=status['updated'], error=status['error'], **SAFE)
        if status['state']=='running':
            state = 'running' if time.time()-status['started'] < 1800 else 'interrupted'
            return dict(state=state, started=status['started'], **SAFE)
        setup = approved()
        report = checked(HOME/'latest.json', status['result'])
        scope = report['scope']
        if (sha(pack(setup)) != status['setup'] or scope['config'] != setup['config']
                or scope['roster'] != setup['roster'] or report['sourcePlan'] != source()[0]
                or progress_state(report) != status['state'] or scope['dataKind']!='PREVIOUSLY_VIEWED_HISTORY'
                or any(report[k] is not False or scope[k] is not False for k in SAFE)):
            raise ValueError('expired results')
        windows = {}
        for kind,w in report['byWindow'].items():
            if kind not in ('recent','full') or w['folder'] != sha(pack(scope)):
                raise ValueError('invalid window')
            folder = HOME/kind/w['folder']
            progress = w['progress']
            if (progress['sourcePlan'] != report['sourcePlan'] or any(progress[k] is not False for k in SAFE)
                    or progress['state']=='complete' and file_digest(folder/'review-results.json') != w['ranking']):
                raise ValueError('invalid results')
            windows[kind] = {k:progress[k] for k in ('state','total','done','pending','errors','resumed',
                                                       'candidates','positive','issues')}
        return dict(state=status['state'], updated=status['updated'], byWindow=windows, overlappingWindows=True,
                    excludedFromPrimary=report['primaryExcluded'], missing=len(report['unavailable']), **SAFE)
    except (OSError,ValueError,KeyError,TypeError,AttributeError,IndexError):
        return dict(state='unverified', **SAFE)
