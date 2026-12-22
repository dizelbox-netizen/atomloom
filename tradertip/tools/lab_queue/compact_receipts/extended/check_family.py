"""Audit exact member documents and summarize paired RV5 timings."""
import gzip
import json
import math
from pathlib import Path
from statistics import mean
import sys

sys.path.insert(0, str(Path(__file__).resolve().parents[4]))
from tools.lab_queue.compact_receipts.extended.family import (
    GROUP, LIMITS, PROTOCOL, base, canonical, combine, describe, ensure, request, sha, wire)


def split(data):
    decoder = json.JSONDecoder()
    raw = data.decode()
    head = '{"registry":"'+base.REGISTRY+'","rows":['
    ensure(raw.startswith(head), 'Registry mismatch')
    start = len(head)
    parts = []
    for name in GROUP:
        item, end = decoder.raw_decode(raw,start)
        ensure(item['Name']==name, 'Wrong portfolio order')
        parts.append((head+raw[start:end]+']}\n').encode())
        start = end+1
    ensure(combine(parts)==data,'Malformed group response')
    return parts


def report(folder):
    data = json.loads((folder/'build.json').read_bytes())
    ensure(data['passed'] and data['tests']==['Barrier','Cancel','Plan'] and
           data['fixture']==sha(wire(request(2))) and
           data['batch']=='c4928668122c30eb3f9b7a20bb14976be7726b0c65f8a09ea4f11fdd8dd6c3b6'
           and data['race']=='34ba0fd73028647bbc5ccd2a4e25d5696d7c82192c5a59e25bdc80c033ed19b3',
           'Different build or race test')
    details = []
    samples = {}
    sequence = ['serial','parallel','batch','batch','parallel','serial']
    for label, count, order in [('history',328,['batch']),('bench',14,sequence)]:
        measurements = json.loads((folder/(label+'.json')).read_bytes())
        raw = gzip.decompress((folder/(label+'.json.gz')).read_bytes())
        if label=='history':
            ensure(raw==canonical(), 'Original receipts differ')
        parts = split(raw)
        job = request(count)
        rows = measurements['results']
        samples[label] = describe(raw,count)
        ensure(measurements['limits']==LIMITS and measurements['protocol']==PROTOCOL and
               measurements['serial']==base.BINARY and [r['mode'] for r in rows]==order, 'Protocol mismatch')
        for i, record in enumerate(rows,1):
            mode = record['mode']
            ensure(record['count']==count and record['output']==sha(raw) and
                   record['reports']==samples[label], 'Unmatched reports')
            processes = record['processes']
            jobs = [job] if mode=='batch' else [dict(Request=job['Request'], Cases=[c]) for c in job['Cases']]
            outputs = [raw] if mode=='batch' else parts
            for values, q, b in zip(processes,jobs,outputs,strict=True):
                ensure(values['request']==sha(wire(q)) and values['output']==sha(b)
                       and all(math.isfinite(values[k]) and values[k]>0 for k in
                               ('rssBytes','wall','user','system')), 'Process measurement mismatch')
            elapsed = record['wall']
            wall = [p['wall'] for p in processes]
            bound = max(wall) if mode=='parallel' else sum(wall)
            ensure(math.isfinite(elapsed) and elapsed+0.02>=bound and elapsed-bound<2,
                   'Process timing does not agree')
            rss = [p['rssBytes'] for p in processes]
            details.append(dict(sessions=count, run=i, mode=mode, wallSeconds=round(elapsed,3),
                                cpuSeconds=round(sum(p['user']+p['system'] for p in processes),3),
                                maxProcessMiB=round(max(rss)/2**20,2),
                                sumPeaksMiB=round(sum(rss)/2**20,2)))
    avg = {}
    for mode in ('serial','parallel','batch'):
        group = [row for row in details if row['mode']==mode and row['sessions']==14]
        ensure(len(group)==2, 'Missing second pass')
        avg[mode] = {k:round(mean(row[k] for row in group),3) for k in
                     ('wallSeconds','cpuSeconds','maxProcessMiB','sumPeaksMiB')}
    comparisons = {mode:{key:round(100*(1-avg['batch'][key]/avg[mode][key]),2)
                         for key in ('wallSeconds','cpuSeconds')} for mode in ('serial','parallel')}
    return dict(history=details[0],reports=samples,bench=details[1:],means=avg,
                batchReductionPct=comparisons,executionAuthorized=False,validatedOOS=False)


if __name__=='__main__':
    ensure(__debug__, 'Checks disabled')
    result = report(Path(sys.argv[1]))
    base.dump(Path(sys.argv[2]),result)
    print(result['history'], result['means'], result['batchReductionPct'])
