"""Bounded, lossless reader and transactional gzip fallback for Lab minute charts.

Market prices stay in the caller's ledger.  There is no fallback to running a
strategy when a stored chart or one of its dependencies fails authentication.
"""
import gzip
import hashlib
import json
import re
from itertools import zip_longest
import zlib

MAX_BYTES = 8 << 20
TAG = b'TTG1'
HEX = re.compile(rb'[0-9a-f]{64}')


def _check(ok, reason):
    if not ok:
        raise ValueError(reason)


def _verified(data, pin):
    _check(isinstance(data, bytes) and 0 < len(data) <= MAX_BYTES, 'invalid chart length')
    if data.startswith(b'\x1f\x8b'):
        try:
            reader = zlib.decompressobj(16 + zlib.MAX_WBITS)
            data = reader.decompress(data, MAX_BYTES + 1)
            _check(reader.eof and not reader.unused_data and not reader.unconsumed_tail
                   and len(data) <= MAX_BYTES, 'invalid gzip stream')
        except zlib.error as exc:
            raise ValueError('corrupt gzip stream') from exc
    _check(hashlib.sha256(data).hexdigest() == pin, 'chart checksum mismatch')
    return data


def _bad_number(_):
    raise ValueError('non-finite chart number')


def _array(text, start):
    # Keep each original JSON slice. Re-encoding floating point numbers in
    # Python can change an exponent, a negative zero or a large integer.
    decoder = json.JSONDecoder(parse_constant=_bad_number)
    while True:
        value, end = decoder.raw_decode(text, start)
        yield value, text[start:end]
        if text[end:end+1] == ']':
            _check(end == len(text)-1, 'trailing chart content')
            return
        _check(text[end:end+1] == ',', 'invalid day separator')
        start = end+1


def _join(grid, delta):
    payload, fills = grid.decode('utf-8'), delta.decode('utf-8')
    pos = payload.find(',"days":[')
    _check(payload.startswith('{"ticker":') and pos > 0 and payload.endswith(']}')
           and fills.startswith('['), 'invalid chart layout')
    pos += len(',"days":[')
    days = _array(payload[:-1], pos)
    actions = _array(fills, 1)
    result = [payload[:pos]]
    count = 0
    for candle, orders in zip_longest(days, actions):
        _check(candle is not None and orders is not None, 'different chart calendars')
        day, original = candle
        trades, encoded = orders
        count += 1
        _check(count <= 366 and isinstance(day, dict) and 'fills' not in day
               and (trades is None or isinstance(trades, dict)), 'invalid calendar or fills')
        if trades:
            # Go's MinuteChartDay writes fills after prices and before missing.
            where = original.find(',"missing":')
            if where < 0:
                where = len(original)-1
            original = original[:where] + ',"fills":' + encoded + original[where:]
        if count > 1:
            result.append(',')
        result.append(original)
    result.append(']}')
    return ''.join(result).encode('utf-8')


def chart_bytes(db, blob, pin):
    """Return only verified bytes for a JSON, gzip or TTG1 chart."""
    _check(isinstance(blob, bytes) and 0 < len(blob) <= MAX_BYTES, 'invalid chart')
    if not blob.startswith(TAG):
        raw = _verified(blob, pin)
    else:
        key, delta = blob[4:68], blob[68:132]
        _check(HEX.fullmatch(key) and HEX.fullmatch(delta), 'invalid grid key')
        changes = _verified(blob[132:], delta.decode('ascii'))
        row = db.execute('''SELECT payload FROM factory_minute_prices
                            WHERE sha256=? AND length(payload) BETWEEN 1 AND ?''',
                         (key.decode('ascii'), MAX_BYTES)).fetchone()
        _check(row is not None, 'missing price grid')
        grid = _verified(row[0], key.decode('ascii'))
        raw = _verified(_join(grid, changes), pin)
    _check(isinstance(json.loads(raw, parse_constant=_bad_number), dict), 'invalid chart JSON')
    return raw


def restore_gzip(db, trials):
    """Restore one explicit batch for legacy readers. No deletion of grids.

    Must be called with a writer transaction, after disabling shared writes.
    A savepoint makes the entire batch retryable even if the caller handles
    the exception inside a larger transaction. No global connection or paths.
    """
    _check(db.in_transaction, 'begin a transaction first')
    db.execute('SAVEPOINT restore_chart_batch')
    changed = 0
    try:
        for trial in trials:
            row = db.execute('''SELECT c.chart,c.sha256,c.result_sha256 FROM factory_minute_chart c
                 JOIN factory_minute_screen s ON s.trial=c.trial AND s.sha256=c.result_sha256
                 JOIN trial t ON t.id=s.trial AND t.result_sha256=s.sha256
                 WHERE c.trial=? AND length(c.chart) BETWEEN 1 AND ?''', (trial, MAX_BYTES)).fetchone()
            _check(row is not None, 'chart or linked receipt missing')
            data, pin, receipt = row
            raw = chart_bytes(db, data, pin)
            if not data.startswith(TAG):
                continue
            packed = gzip.compress(raw, compresslevel=1, mtime=0)
            _check(_verified(packed, pin) == raw, 'gzip round-trip failed')
            touched = db.execute('''UPDATE factory_minute_chart SET chart=? WHERE trial=?
                 AND sha256=? AND result_sha256=? AND chart=?''',
                                 (packed, trial, pin, receipt, data)).rowcount
            _check(touched == 1, 'chart changed during rollback')
            changed += 1
    except BaseException:
        db.execute('ROLLBACK TO restore_chart_batch')
        raise
    finally:
        db.execute('RELEASE restore_chart_batch')
    return changed

