"""Replay the full audit against the frozen minute files, with an independent SMA20."""
import csv
from datetime import timedelta
from decimal import Decimal
import gzip
import io
from pathlib import Path
import sys
from unittest.mock import patch

sys.path.insert(0,str(Path(__file__).resolve().parent))
from morning_replay import DOC, PROTOCOL, ensure, workspace
sys.path.insert(0,str(Path(__file__).resolve().parent.parent/"protection_before"))
import review


def trend(bars, at):
    ensure(at.utcoffset()==timedelta(hours=3) and at.hour>=10 and not at.second and not at.microsecond, 'time')
    day = at.date().isoformat()+'T'
    end = at.replace(minute=at.minute//5*5).isoformat()
    # Iterate real prints, not the simulator's zero-volume grid. ISO timestamps
    # are Moscow local minutes. Keep only the last print of each closed M5.
    buckets = {}
    for stamp,row in bars.items():
        if not stamp.startswith(day) or stamp>=end or row[4]<=0:
            continue
        ensure(stamp.endswith(':00+03:00') and row[3]>0,'raw quote')
        bucket=stamp[:13],int(stamp[14:16])//5
        if bucket not in buckets or buckets[bucket][0]<stamp:
            buckets[bucket]=stamp,row[3]
    if len(buckets)<20:
        return 'insufficient'
    total=0.
    for k in sorted(buckets)[-20:]:
        last=buckets[k][1]
        total+=last
    return 'above' if last>total/20 else 'not_above'


def read(data):
    return list(csv.DictReader(io.StringIO(data.decode())))


def prior_equivalence(payload):
    old = read(gzip.decompress((review.DOC/'purchases.csv.gz').read_bytes()))
    new = read(gzip.decompress(payload['purchases.csv.gz']))
    fields = ('period','delay','cost','ticker','strategy','at')
    def key(r):
        return tuple(r[k] for k in fields)
    extra = {key(r):r['state'] for r in read(gzip.decompress((review.DOC/'morning-entries.csv.gz').read_bytes()))}
    ensure(len(extra)==1169,'morning extension')
    for row in old:
        if row['mode']=='baseline' and row['state']=='insufficient':
            row['state']=extra.pop(key(row))
    def baseline(rows):
        return [r for r in rows if r['mode']=='baseline']
    ensure(not extra and baseline(old)==baseline(new) and len(baseline(new))==3216,'original entries or morning state')
    expected = {(r['period'],r['delay'],r['cost']):r['remainingNet']
                for r in read((review.DOC/'morning.csv').read_bytes()) if r['window']=='extended'}
    for row in read(payload['comparison.csv']):
        ensure(Decimal(row['fixedNet'])==Decimal(expected.pop((row['period'],row['delay'],row['cost']))),'static result')
    ensure(not expected,'not all scenarios')


def run(root):
    with patch.object(review,'trend',trend), patch.object(review,'DOC',DOC), patch.object(review,'PROTOCOL',PROTOCOL):
        payload=review.run(root)
    prior_equivalence(payload)
    return payload


def save(payload):
    ensure(sys.argv[1:] in ([],['--save']), 'usage')
    for name,content in payload.items():
        if sys.argv[1:]:
            with (DOC/name).open('xb') as out:
                out.write(content)
        else:
            ensure((DOC/name).read_bytes()==content, 'changed '+name)


if __name__=='__main__':
    save(run(workspace()))
