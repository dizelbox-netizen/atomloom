"""Join the two sides of each completed sale in memory. Persist intervals, never identifiers."""
from hashlib import sha256
import json
from pathlib import Path
import sys

sys.path.insert(0, str(Path(__file__).resolve().parent))
from receipts import D, FILLS, LAB, SEC, SUMMARY, checked, clock, ensure, ns, publish, stamp


def one(items):
    matches = list(items)
    ensure(len(matches) == 1, 'missing or ambiguous link')
    return matches[0]


def load():
    data = LAB / 'runtime01/data'
    ensure(data.resolve() == data, 'unexpected runtime directory')
    folder = one(d for d in data.iterdir() if not d.name.startswith('.') and d.resolve() == d and
                 d.is_dir() and (d/'engine_state.json.sell-benchmarks.jsonl').is_file())
    journals = []
    for name in ('sell-benchmarks', 'submissions', 'fills'):
        p = checked(folder / ('engine_state.json.' + name + '.jsonl'))
        raw = p.read_bytes()
        ensure(raw.endswith(b'\n') and p.stat().st_size == len(raw), 'incomplete journal')
        journals.append([json.loads(line, parse_float=D) for line in raw.splitlines()])
    return journals


def bind(row, trace, books, submissions, fills):
    sale = row['sale']
    candidate, attempt, returned, fill = [ns(sale[k]) for k in ('candidate', 'attempt', 'returned', 'fill')]
    symbol, qty = row['ticker'], row['qty']
    cycle = one(s for s in trace['cycles'] if s.get('order'))
    ensure(cycle['index'] == trace['index'] == row['index'] and cycle['execution_candidates'] == candidate and
           cycle['order'] == [['placement_attempt', attempt], ['placement_returned_success', returned]],
           'decision clocks')
    filled = one(x for x in fills if not x['buy'] and ns(x['at']) == fill and x['ticker'] == symbol)
    order = filled['order']
    key = order['order_id']
    ensure(key and order['ticker'] == symbol and not order['buy'] and
           order['requested_shares'] == qty == order['cumulative_shares'] == filled['shares'] and
           abs(filled['price'] - D(row['price'])) < D('0.000000001') and filled['fee_source'] == 'broker' and
           abs(order['cumulative_notional'] - qty*D(row['price'])) < D('0.000000001') and
           filled['fee'] == order['cumulative_commission'], 'fill')
    finish = one(x for x in submissions if x.get('brokerOrderId') == key and x['done'])
    journal = [x for x in submissions if x['id'] == finish['id']]
    ensure(len(journal) == 2 and not journal[0]['done'] and journal[1] == finish, 'submission sequence')
    start = journal[0]
    receipt = one(x for x in books if x['brokerOrderSHA256'] == sha256(key.encode()).hexdigest())
    request = receipt['request']
    ensure(receipt['schema'] == 'tradertip-sandbox-sell-benchmark-v1' and start['brokerBound'] and
           request == start['request'] and request['requestId'] == start['id'] and start['id'] and
           start['accountSHA256'] and start['accountSHA256'] == receipt['accountSHA256'] and
           start['ticker'] == finish['ticker'] == request['ticker'] == symbol and
           not request['isBuy'] and request['shares'] == qty and 0 <= request['limit'] <= D(row['price']) and
           (request['limit'] == 0) == (row['kind'] == 'stop'), 'order identity or price')
    quote = receipt['quote']
    book = quote['Book']
    sent, got, exchange = ns(book['RequestedAt']), ns(book['ReceivedAt']), ns(quote['At'])
    intent, guard, response, done = map(ns, (start['at'], receipt['guardAt'], receipt['responseAt'], finish['at']))
    ensure(book['Ticker'] == symbol and book['FIGI'] and book['InstrumentUID'] and
           book['Depth'] == book['BidLevels'] == book['AskLevels'] == 1 and
           min(book['BidLots'], book['AskLots'], book['LotSize']) > 0 and 0 < quote['Bid'] < quote['Ask'] and
           sent <= got <= guard and exchange <= got and guard-exchange <= 15*SEC, 'book')
    ensure(candidate <= attempt <= intent <= guard <= response <= fill <= done <= returned <= cycle['cycle_end'],
           'nonmonotonic sale')
    if row['kind'] == 'profitLock':
        ensure(cycle['after_rebalance'] <= sent and got <= candidate, 'protective quote timing')
    def ms(value):
        return format(D(value)/1_000_000, 'f')
    return dict(index=row['index'], ticker=symbol, kind=row['kind'], qty=qty, net=row['net'],
                attemptMSK=stamp(attempt), bid=quote['Bid'], bidShares=book['BidLots']*book['LotSize'],
                limit=request['limit'], price=D(row['price']), quoteAgeMs=ms(guard-exchange),
                quoteReceivedToGuardMs=ms(guard-got), candidateToAttemptMs=ms(attempt-candidate),
                attemptToIntentMs=ms(intent-attempt), intentToGuardMs=ms(guard-intent),
                guardToResponseMs=ms(response-guard), attemptToResponseMs=ms(response-attempt),
                responseToFillMs=ms(fill-response), fillToDoneMs=ms(done-fill), doneToReturnMs=ms(returned-done),
                attemptToReturnMs=ms(returned-attempt), marginMinMs=ms(attempt+15*SEC-response),
                marginMaxMs=ms(intent+15*SEC-response))


def result():
    orders = json.loads(FILLS.read_bytes())['rows']
    traces = clock['readgz'](SUMMARY)['positions']
    journals = load()
    out = [bind(r, tr, *journals) for r, tr in zip(orders, traces, strict=True)]
    ensure([x['index'] for x in out] == list(range(1, 21)) and
           len({x['attemptMSK'] for x in out}) == 20, 'unexpected positions')
    return clock['csv_bytes'](out)


if __name__ == '__main__':
    ensure(sys.argv[1:] in ([], ['--save']), 'usage')
    publish('sales.csv', result(), bool(sys.argv[1:]))
