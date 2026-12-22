"""Render the 16 aggregate comparisons offline using the paired study's controls."""
from pathlib import Path
import csv,json,sys

HERE=Path(__file__).resolve().parent


def render(root):
    def load(name):
        with (root/name).open() as f:
            rows=list(csv.DictReader(f))
        result={'/'.join(r[k] for k in ('mode','period','delay','cost')):r for r in rows}
        if len(result)!=16 or len(rows)!=16:
            raise ValueError('scenario count')
        return result
    effects=load('effects.csv')
    cash=load('cash.csv')
    data=json.dumps({k:{**v,**cash[k]} for k,v in effects.items()},separators=(',',':'))
    shared=(HERE.parent/'protection_match/template.html').read_text()
    head=shared.split('<h1>')[0].replace('Как изменился результат после ранней продажи','Как изменились прибыль и потери')
    form='<form'+shared.split('<form')[1].split('</form>')[0]+'</form>'
    view=(HERE/'view.html').read_text()
    return (head+view.replace('@@form@@',form).replace('@@data@@',data.replace('<',r'\u003c'))).encode()


if __name__=='__main__':
    root=Path(sys.argv[1])
    page=render(root)
    destination=root/'index.html'
    if sys.argv[2:]==['--save']:
        with destination.open('xb') as f:
            f.write(page)
    elif sys.argv[2:] or page!=destination.read_bytes():
        raise ValueError('different page')
