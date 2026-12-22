"""Read sealed daily journals and retain anonymous, single-minute response times."""
from collections import Counter, defaultdict
from datetime import datetime
from decimal import Decimal as D
import csv
import gzip
from hashlib import sha256
import io
import json
from pathlib import Path
import re
import runpy
import sys
from zoneinfo import ZoneInfo

HERE = Path(__file__).resolve().parent
ROOT = HERE.parents[2]
LAB = ROOT / 'data/sandbox-tests/SFB1'
clock = runpy.run_path(str(HERE.parent / 'protection_clock_bounds/clocked.py'))
c, ns, MIN, SEC = (clock[k] for k in ('c', 'ns', 'MIN', 'NS'))
EV, ensure = c.EV, c.ensure
DOC = EV / 'protection-receipts-2026-12-21'
CAL = clock['SCHEDULE']
SUMMARY = EV / 'protection-gaps-2026-12-21/clocks.json.gz'
FILLS = EV / 'protection-fills-2026-12-20/fills.json'
SCHEMA = 'sandbox-volume-delta-journal-v1'
MSK = ZoneInfo('Europe/Moscow')
BUDGET = 900_000_000


def stamp(t):
    s, rem = divmod(t, SEC)
    return datetime.fromtimestamp(s, MSK).strftime('%Y-%m-%d %H:%M:%S') + f'.{rem:09d}'


def publish(name, data, save):
    path = DOC / name
    if save:
        with path.open('xb') as handle:
            handle.write(data)
    else:
        ensure(data == path.read_bytes(), 'different output ' + name)


def encode(rows):
    return (json.dumps(rows, ensure_ascii=False, sort_keys=True, separators=(',', ':')) + '\n').encode()


def checked(path):
    ensure(path.resolve(strict=True) == path and path.is_file(), 'unexpected input')
    return path


def frame(stream, limit):
    start = stream.tell()
    size = int.from_bytes(stream.read(4), 'big')
    ensure(0 < size <= 128 << 20 and start + size + 36 <= limit, 'invalid record size')
    payload = stream.read(size)
    digest = sha256(payload).digest()
    ensure(stream.read(32) == digest, 'damaged receipt')
    data = payload[33:] if payload[0] == 0 else payload
    with gzip.GzipFile(fileobj=io.BytesIO(data)) as handle:
        raw = handle.read((128 << 20) + 1)
    ensure(0 < len(raw) <= 128 << 20, 'receipt expansion limit')
    return digest, raw


def apply_patch(base, patch):
    drop, keep = patch['Drop'], patch['Keep']
    add = patch['Append'] or []
    ensure(0 <= drop <= len(base) and 0 <= keep <= len(base) - drop and
           (not patch['Nil'] or not (drop or keep or add)), 'broken delta')
    return base[drop:drop+keep] + add


def decode(doc, sources, start):
    h = doc['Header']
    key = (h['Ticker'], h['CodeID'], h['PolicyID'], h['IntervalMinutes'])
    ensure(doc['Schema'] == SCHEMA and h['Environment'] == 'SANDBOX' and h['IntervalMinutes'] == 1
           and h['Status'] in ('NORMALIZED', 'EMPTY', 'REJECTED') and
           not h['LiveAuthorized'] and not h['ExecutionAuthorized'] and
           all(re.fullmatch('[0-9a-f]{64}', s) for s in (doc['ID'], *key[1:3])), 'unexpected M1 header')
    offset = doc['BaseOffset']
    if offset >= 0:
        ensure(offset < start and offset in sources, 'missing M1 base')
        identity, prev_key, depth, base = sources[offset]
        ensure(identity == doc['BaseID'] and prev_key == key and depth+1 == doc['Depth'] <= 32,
               'wrong delta base')
    else:
        ensure(doc['Depth'] == 0 and not doc['BaseID'], 'invalid first frame')
        base = []
    bars = apply_patch(base, doc['Canonical'])
    sources[start] = (doc['ID'], key, doc['Depth'], bars)
    return h, bars


def scan_day(day, wanted):
    directory = LAB / 'closed-candles/receipts' / day
    pointer = checked(directory / 'head.json')
    head = json.loads(pointer.read_bytes())
    path = checked(directory / 'receipts.log')
    limit = head['Offset']
    ensure(head['Schema'] == SCHEMA and limit == path.stat().st_size, 'journal changed')
    chain = bytes(32)
    sources = {}
    entries = []
    with path.open('rb') as stream:
        for _ in range(head['Records']):
            start = stream.tell()
            digest, raw = frame(stream, limit)
            chain = sha256(chain + digest).digest()
            # The pinned Go encoding uses an integer immediately before From.
            # Fail on any layout change instead of silently missing M1 rows.
            match = re.search(rb'"IntervalMinutes":([0-9]+),"From":', raw)
            ensure(match and raw.count(b'"Header":') == 1 and
                   raw.index(b'"IntervalMinutes":') == match.start(), 'unexpected interval field')
            if match[1] != b'1':
                continue
            doc = json.loads(raw, parse_float=D)
            h, bars = decode(doc, sources, start)
            close = ns(h['Through'])
            key = (h['Ticker'], close)
            if key not in wanted or ns(h['From']) != close - MIN:
                continue
            begin, end = ns(h['RequestedAt']), ns(h['ReceivedAt'])
            ensure(begin <= end, 'negative duration')
            value = None
            if h['Status'] == 'NORMALIZED':
                ensure(len(bars) == 1 and ns(bars[0]['Begin']) == close-MIN, 'unexpected candle interval')
                b = bars[0]
                ensure(0 < b['Low'] <= min(b['Open'], b['Close']) <= max(b['Open'], b['Close']) <= b['High']
                       and b['Volume'] >= 0, 'invalid OHLCV')
                value = [str(b['High']), str(b['Close']), b['Volume']]
            entries.append([wanted[key], close, begin, end, h['Status'], value])
        ensure(stream.tell() == limit and chain.hex() == head['Chain'] and
               json.loads(pointer.read_bytes()) == head and path.stat().st_size == limit, 'journal boundary')
    return dict(day=day, frames=head['Records'], m1=len(sources), matches=len(entries)), entries


def capture():
    with gzip.open(CAL / 'minutes.csv.gz', 'rt') as f:
        rows = list(csv.DictReader(f))
    wanted = {(r['ticker'], ns(r['end'])): int(r['index']) for r in rows}
    ensure(len(wanted) == len(rows) == 5805, 'unexpected exposure')
    out = dict(days=[], receipts=[])
    for i in range(14, 21):
        stats, matches = scan_day(f'2026-12-{i}', wanted)
        print(stats, flush=True)
        out['days'].append(stats)
        out['receipts'].extend(matches)
    return gzip.compress(encode(out), mtime=0)


if __name__ == '__main__':
    ensure(sys.argv[1:] in ([], ['--save']), 'usage')
    publish('receipts.json.gz', capture(), bool(sys.argv[1:]))
