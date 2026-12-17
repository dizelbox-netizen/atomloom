"""Make new research requests. Never mutate a pinned job or its receipt."""
from hashlib import sha256
import json
from pathlib import Path
import re
import sys

ROOT = Path(__file__).resolve().parents[2]
MANIFEST = ROOT / 'docs/ui-audit/evidence/rv-cache-2026-12-17/trials.json'
TAIL = re.compile(r' and (quality>0\.0005 and \(rc<(?:16|24) or rs>=0\),'
                  r'bounded\(\(quality-0\.0005\)/0\.03,0,1\),0\))(?=\)+$)')


def defer_quality(expression):
    """Evaluate the quality test only when all preceding filters have passed."""
    if expression.count(' and quality>') != 1:
        raise ValueError('unexpected filter')
    revised, count = TAIL.subn(r',when(\1,0)', expression)
    if count != 1 or len(revised) > 4096:
        raise ValueError('unrecognized RV5 tail')
    return revised


def identity(request):
    fields = [request[k] for k in ('Rules', 'Policy', 'warmupSessions', 'Days')]
    return sha256(json.dumps(fields, sort_keys=True, separators=(',', ':')).encode()).hexdigest()


def variants(source, out):
    if out.resolve().is_relative_to(ROOT) or out.exists():
        raise ValueError('expected a new private directory')
    pins = json.loads(MANIFEST.read_bytes())['rv5']
    requests = {}
    for name, pin in pins.items():
        f = source / (name + '.portfolio')
        if f.is_symlink() or f.parent != source:
            raise ValueError('unexpected request path')
        req = json.loads(f.read_bytes())
        if identity(req) != pin:
            raise ValueError('changed rules, policy or calendar')
        req['Rules']['entryFormula'] = defer_quality(req['Rules']['entryFormula'])
        requests[f.name] = req
    out.mkdir(mode=0o700)
    for name, request in requests.items():
        with (out / name).open('x') as f:
            json.dump(request, f, sort_keys=True)


if __name__ == '__main__':
    variants(*(Path(arg).resolve() for arg in sys.argv[1:]))
