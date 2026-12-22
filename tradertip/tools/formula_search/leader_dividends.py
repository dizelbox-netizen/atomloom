"""Compare completed distributions in two archived sources without modifying a live calendar."""
import gzip
import hashlib
import html
import json
import re
from collections import defaultdict
from datetime import date, datetime
from decimal import Decimal as D

def read_page(root, symbol, source):
    if not re.fullmatch('[A-Z0-9]{1,16}',symbol) or source not in ('tbank','smartlab'):
        raise ValueError('unexpected source')
    folder=root/'corporate-actions'/'watchlist-carry'/symbol
    files=list(folder.glob(source+'-*.gz'))
    if len(files)!=1 or files[0].resolve()!=files[0] or not folder.is_relative_to(root):
        raise ValueError('expected one immutable archive for '+symbol)
    page=gzip.decompress(files[0].read_bytes())
    pin=hashlib.sha256(page).hexdigest()
    if not files[0].name.startswith(source+'-'+pin+'.'):
        raise ValueError('bad archive hash')
    return page.decode('utf-8'),pin

def tbank_events(page):
    decoder=json.JSONDecoder(parse_float=D)
    for match in re.finditer(r'\{"reestr":"\d{4}-\d\d-\d\d"',page):
        item,_=decoder.raw_decode(page,match.start())
        if item.get('status')!='ready' or not item.get('lastBuyDate'):
            continue
        div=item.get('dividend') or {}
        if div.get('currency')!='RUB':
            continue
        yield date.fromisoformat(item['lastBuyDate']),date.fromisoformat(item['reestr']),D(div['value'])

def table_events(page,symbol):
    paid=False
    for tr in re.findall(r'<tr\b[^>]*>(.*?)</tr>',page,re.S|re.I):
        text=html.unescape(' '.join(re.sub(r'<[^>]*>',' ',tr).split())).strip()
        if text.startswith(('Выплаченные дивиденды','Ожидаемые дивиденды')):
            paid=text.startswith('Выплаченные')
            continue
        if not paid:continue
        cells=[html.unescape(' '.join(re.sub(r'<[^>]*>',' ',x).split())).strip()
               for x in re.findall(r'<td\b[^>]*>(.*?)</td>',tr,re.S|re.I)]
        if len(cells)<5 or cells[0]!=symbol:continue
        amount=''.join(cells[4].split())
        if not re.fullmatch(r'\d+(?:[.,]\d+)?₽',amount):continue
        if not all(re.fullmatch(r'\d{2}\.\d{2}\.\d{4}',v) for v in cells[1:3]):continue
        yield (datetime.strptime(cells[1],'%d.%m.%Y').date(),datetime.strptime(cells[2],'%d.%m.%Y').date(),
               D(amount[:-1].replace(',','.')))

def match_events(left,right):
    # One entitlement per record date. Ambiguous or contradictory amounts stay unresolved.
    def group(rows):
        mapping=defaultdict(set)
        for last,record,amount in rows:
            if amount>0 and last<=record:
                mapping[record].add((last,amount))
        return mapping
    a,b=group(left),group(right)
    for record in sorted(set(a)&set(b)):
        if len(a[record])==1 and a[record]==b[record]:
            last,amt=next(iter(a[record]))
            yield last,record,amt

def accrual(trade,last,amount):
    # Only use complete closes with no intervening partial sales or conversion.
    if not trade['entry']<=last<trade['exit']:
        return D(0)
    if not trade['shares'] or trade['decisionDay']<=last:
        raise ValueError('original carried quantity not proved')
    if trade['ticker']=='T' and trade['entry']<'2026-04-17'<=last:
        raise ValueError('split requires verified denomination')
    if trade['ticker']=='PLZL' and trade['entry']<'2025-03-27'<=last:
        raise ValueError('split requires verified denomination')
    return D(trade['shares'])*amount
