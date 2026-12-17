"""Choose an existing, unambiguous raw minute pin without changing any stored bars."""
from datetime import date
from decimal import Decimal
from hashlib import sha256
import json
import re


def exact_pin(root, ticker, day):
    if not re.fullmatch('[A-Z0-9]+', ticker) or date.fromisoformat(day).isoformat() != day:
        raise ValueError('invalid symbol or date')
    directory = root / 'verified' / day.replace('-', '/')
    reference = None
    candidates = []
    for path in sorted(directory.glob(ticker + '-*.txt')):
        pin = path.stem[len(ticker)+1:]
        if not re.fullmatch('[0-9a-f]{64}', pin):
            continue
        if path.is_symlink() or not path.is_file() or not 0 < path.stat().st_size <= 8 << 20:
            raise ValueError('invalid minute source')
        raw = path.read_bytes()
        if sha256(raw).hexdigest() != pin:
            raise ValueError('minute checksum mismatch')
        rows = []
        integer = True
        for line in raw.decode('utf-8').splitlines():
            fields = line.split('\t')
            if (len(fields) != 7 or not fields[0].startswith(day + 'T') or not fields[6].startswith('@raw:')
                    or json.loads(fields[6][5:]) != {'schema':'raw_ohlcv_shares_v2', 'intervalMinutes':1}):
                raise ValueError('missing one-minute share metadata')
            numbers = tuple(Decimal(x) for x in fields[1:6])
            if not all(x.is_finite() for x in numbers) or numbers[-1] < 0 or numbers[-1] != numbers[-1].to_integral_value():
                raise ValueError('non-finite price or invalid share volume')
            integer = integer and bool(re.fullmatch('[0-9]+', fields[5]))
            rows.append((fields[0], *numbers))
        if not rows or (reference is not None and rows != reference):
            raise ValueError('conflicting minute series')
        reference = rows
        candidates.append((not integer, pin))
    if not candidates or min(candidates)[0]:
        raise ValueError('no verified integer volume representation')
    return min(candidates)[1], {'variants':len(candidates), 'minutes':len(reference)}

