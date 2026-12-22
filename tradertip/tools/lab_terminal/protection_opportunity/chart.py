"""Updated, self-contained view of possible exits. Data never leaves the browser."""
import csv
import json
import os
from pathlib import Path
import sys
from decimal import Decimal as D

sys.path.insert(0,str(Path(__file__).resolve().parent))
from opportunity import DOC, read, series, check, tape, evaluate, ensure, summarize, DELAYS

BOX = """
<section id="what">
<div class="hyp">Модель · отдельная продажа всего объёма</div>
<b id="limit"></b>
<p id="bound"></p>
<div id="tries"><div id="two"></div><div id="five"></div></div>
<p id="both"></p>
<button id="step" type="button">К первому снижению на 0,5%</button>
<button id="signal" type="button">К первому сигналу</button>
<p class="muted">Передвиньте ползунок, чтобы проверить другую минуту. Модель использует только известную теперь историю. Реального стакана и места заявки в очереди здесь нет.</p>
</section>"""
STYLES="""
#what{margin:14px 0;padding:14px;background:#f1f6f5;border:1px solid #ccdfd9;border-radius:14px}
#what p{margin:8px 0}
#what .hyp{color:#34625c;font-weight:650;margin-bottom:5px}
#what button{border:1px solid #96b6aa;color:#1b524c;background:white;white-space:normal;margin:4px 4px 0 0;border-radius:8px;max-width:100%;padding:8px;font-size:14px}
#what button:hover{background:#d8ede8}
#tries{display:grid;grid-template-columns:1fr 1fr;gap:9px}
#tries div{background:white;border-radius:8px;padding:10px;font-size:14px;border-top:3px solid #a4622b}
#tries .possible{border-color:#046864}
#what [hidden]{display:none}
@media(max-width:600px){#tries{grid-template-columns:1fr}}
"""
LOGIC="""
function model(i,j){
 const row=data.rows[i], v=position[i], seq=v.events;
 const [limit,two,five]=seq[j];
 out('limit','Лимит '+fmt(limit,3)+' ₽ · безубыточность от '+fmt(v.zero,3)+' ₽');
 out('bound','При доле до 5% оборота для продажи '+row.qty+' шт. нужно минимум '+fmt(20*row.qty,0)+' шт. за минуту.');
 const trial=(id,lag,c)=>{
   const node=get(id);node.className='';
   const start='Через '+lag+' мин · ';
   if(!c){out(id,start+'нет полной минуты с торгами до выхода в тот же день.');return}
   const [state,at,px,vol,net]=c;
   const reason={price:'цена ниже лимита',volume:'мало объёма',both:'не хватает цены и объёма'};
   node.className=state;
   const verdict=state==='possible'?'В модели после комиссий '+money(net)+'.':'Продажа не проходит. '+reason[state]+'.';
   out(id,start+stamp(at)+' · '+fmt(px,3)+' ₽ · '+fmt(vol,0)+' шт. '+verdict);
 };
 trial('two',2,two);trial('five',5,five);
 const jump=(id,at)=>{
    const el=get(id),k=data.minutes[i].findIndex(bar=>bar[0]===at);
    el.hidden=k<0;
    el.onclick=()=>{if(k>=0){get('cursor').value=k;draw()}};
 };
 jump('step',v.first);jump('signal',row.modelAt);
 let summary='';
 if(+row.net<0&&v.first){
   summary='После снижения на 0,5% с '+stamp(v.first)+' ни один выход в модели не покрывал расходы. Моментов, когда при обеих задержках убыток был меньше фактического, — '+v.better+'.';
 }else if(+row.net<0){
   summary='Цена закрытия M1 не снижалась на 0,5% от входа. Моментов с выходом в ноль или лучше при обеих задержках — '+v.nonnegative+'.';
 }else{
   summary='Фактическая прибыль '+money(row.net)+'. Возможные продажи по другим ценам не меняют итог сделки.';
 }
 out('both',summary);
}
"""


def render(dest):
    cases,clocks=series(DOC)
    trades=check.audit.read('trades.json')['cases']
    verdicts=read(DOC/'opportunities.json')['positions']
    html=(check.DOC/'index.html').read_text()
    pos=html.index('const data=')+len('const data=')
    data,length=json.JSONDecoder().raw_decode(html[pos:])
    ensure(data['minutes']==check.audit.read('minutes.json'),'previous graph changed')
    data['minutes']=cases
    dataset=[]
    def compress(trial):
        if trial['state']!='missing':
            return [trial['state'],trial['at'],trial['price'],trial['vol'],trial.get('net')]
    for t,r,b,c,v,missing in zip(trades,data['rows'],cases,clocks,verdicts,data['checks'],strict=True):
        ensure(r['index']==v['index']==t['index'] and r['net']==v['actual']==t['net'] and
               missing==[x['index'] for x in c['unmatched']],'wrong match')
        r.update(minutes=len(b),sameMinute=c['decision'])
        first,zero,events=evaluate(t,b,tape(t,b),False,c)
        all_minutes=summarize(events,DELAYS)
        after=summarize([x for x in events if x['after']],DELAYS)
        if first and D(t['net'])<0:
            ensure(not any(item.get('nonnegative') for x in events if x['after'] for item in x['trials'].values()),
                   'unexpected positive exit')
        ensure(after['better']==v['versions']['last']['after']['both']['better'] and
               all_minutes['nonnegative']==v['versions']['last']['all']['both']['nonnegative'],'chart differs')
        dataset.append(dict(first=first.isoformat() if first else None,zero=zero,better=after['better'],
                            nonnegative=all_minutes['nonnegative'],
                            events=[[x['limit'],compress(x['trials'][2]),compress(x['trials'][5])] for x in events]))
    ensure(sum(r['minutes'] for r in data['rows'])==3931 and sum(r['sameMinute'] for r in data['rows'])==3678,'minutes')
    encode=lambda v:json.dumps(v,default=str,separators=(',',':')).replace('<','\\u003c')
    html=html[:pos]+encode(data)+html[pos+length:]
    for a,b in [('const data=', 'const position='+encode(dataset)+';\nconst data='),
                ('</style>',STYLES+'</style>'),('<p class="muted" id="evidence">', BOX+'<p class="muted" id="evidence">'),
                ('function draw(){',LOGIC+'\nfunction draw(){'),(' svg.onclick=e=>',' model(i,j);\n svg.onclick=e=>'),
                ('14–20 декабря 2026 · 15:32 МСК','14–20 декабря 2026 · 3 931 минута торгов · МСК'),
                ('</footer>','<p>В блоке модели проверяется одна возможная продажа по выбранной минуте независимо от наличия сигнала. Цена рассчитана от последней сделки. Оценка учитывает только полностью завершённую минуту в тот же день до фактического выхода. Сравнивать суммы как доходность стратегии нельзя.</p></footer>')]:
        ensure(html.count(a)==1,'template drift '+a)
        html=html.replace(a,b)
    with (dest/'index.html').open('x') as f:
        f.write(html)
    with (dest/'weekly.csv').open('x',encoding='utf-8-sig',newline='') as f:
        w=csv.DictWriter(f,fieldnames=list(data['rows'][0]),delimiter=';')
        w.writeheader()
        w.writerows(data['rows'])


if __name__=='__main__':
    os.umask(0o077)
    render(Path(sys.argv[1]))
