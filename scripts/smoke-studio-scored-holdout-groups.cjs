const assert=require('node:assert/strict'),fs=require('node:fs'),vm=require('node:vm');
const {webcrypto,createHash}=require('node:crypto'),path=require('node:path');
const [asset,dir]=process.argv.slice(2);
const js=fs.readFileSync(asset,'utf8');
const part=(a,b)=>js.slice(js.indexOf(a),js.indexOf(b));
const nodes=new Map(), browser={};
let sends=0;
class Node {
  constructor(){this.events={};this.children=[];this.files=[];this.value='';this.open=true;this.hidden=true;}
  addEventListener(n,f){this.events[n]=f;}
  append(node){this.children.push(node);}
  replaceChildren(){this.children=[];}
  setAttribute(){}
  removeAttribute(){}
}
const el=id=>{if(!nodes.has(id))nodes.set(id,new Node());return nodes.get(id);};
const ctx={el,document:{createElement:()=>new Node()},crypto:webcrypto,TextEncoder,TextDecoder,Uint8Array,URL,
  window:{addEventListener:(n,f)=>browser[n]=f},location:{hash:'#compose'},
  isReceiptPin:v=>typeof v==='string'&&/^[a-f0-9]{64}$/.test(v),fetch(){sends++;throw Error('unexpected');}};
vm.runInNewContext(part('async function exactReplayUTF8(','function hubReviewKey(')+
  part('function scoredHoldoutGroupsReceipt(','const exportPair ='),ctx);
const panel=el('lab-behavior-viewer'),form=el('lab-behavior-form'),pick=el('lab-behavior-file'),
  pin=el('lab-behavior-pin'),status=el('lab-behavior-status'),result=el('lab-behavior-result');
const raw=name=>fs.readFileSync(path.join(dir,name+'.json'));
const pack=(bytes,read=async()=>Uint8Array.from(bytes).buffer)=>({size:bytes.length,arrayBuffer:read});
const submit=()=>form.events.submit({preventDefault(){}});
const select=(bytes,p='')=>{pick.files=[pack(bytes)];pin.value=p;};
const visible=()=>result.children.map(node=>node.textContent).join(' ');
const closed=v=>Buffer.from(JSON.stringify(v)+'\n');
(async()=>{
  for (const [name,overall,pooled,fails,warning] of [
    ['pooled-passes-group-fails','не пройдена','порог пройден',1,true],
    ['all-groups-pass','пройдена','порог пройден',0,false],
    ['pooled-fails','не пройдена','порог не пройден',2,false],
  ]) {
    const bytes=raw(name);
    select(bytes,createHash('sha256').update(bytes).digest('hex'));
    await submit();
    assert(!result.hidden && status.textContent.includes('байты совпадают'));
    assert.equal(result.children[0].textContent,'Проверка по группам '+overall);
    assert.equal(result.children[1].textContent,'Средний балл по всем случаям: '+pooled+'.');
    assert.equal(result.children[2].textContent,`Групп ниже порога: ${fails} из 2. Случаев: 6.`);
    assert.equal(result.children.some(node=>node.className==='studio-warning'),warning);
    assert(!visible().includes(JSON.parse(bytes).artifact_sha256));
  }
  const current=raw('pooled-passes-group-fails');
  const parsed=JSON.parse(current);
  for(const invalid of [
    closed({...parsed, extra: 'private-case'}),
    closed({...parsed, cases:3}),closed({...parsed, cases:65}),closed({...parsed,groups:4}),
    closed({...parsed,failing_groups:2}),closed({...parsed,failing_groups:0,pooled_passed:false}),
    closed({...parsed,status:'passed'}),closed({...parsed,pooled_passed:1}),
    closed({...parsed,plan_sha256:'private-case'}),Buffer.from(current.toString().replace('"schema":1','"schema":1,"schema":1')),
    Buffer.from(current.toString().replace('"cases":6','"cases":6.0')),Buffer.alloc(8193,32),
  ]) {
    select(invalid);await submit();assert(result.hidden && result.children.length===0);
    assert(!status.textContent.includes('private-case'));
  }
  select(current,'0'.repeat(64));await submit();assert(result.hidden && status.textContent.includes('не совпал'));
  let release;
  select(current);
  pick.files=[pack(current,()=>new Promise(r=>{release=r;}))];
  const pending=submit();
  panel.open=false;panel.events.toggle();release(Uint8Array.from(current).buffer);
  await pending;assert(result.hidden && status.textContent === "Отчёт ещё не открыт.");
  panel.open=true;
  const behavior={status:'validation_behavior',cases:1,candidates:['a','b'].map(c=>({status:'draft',plan_hash:c.repeat(64),
    static_steps:1,correct:1,wrong:0,failed:0,class:0})),classes:[{members:[0,1]}],witnesses:[]};
  select(closed(behavior));await submit();assert(!result.hidden && visible().includes('Кандидаты по порядку'));
  const relations={schema:1,status:'blind_relations',pairs:1,comparable:true,candidates:[1,2].map(candidate=>({
    candidate,passed:1,mismatch:0,incomplete:0,results:[{pair:1,status:'pass'}],native_calls:2}))};
  select(closed(relations));await submit();assert(!result.hidden && visible().includes('Проверка парных условий'));
  ctx.location.hash='#catalog';browser.hashchange({newURL:'http://127.0.0.1/#catalog'});
  assert(result.hidden && status.textContent === "Отчёт ещё не открыт.");
  assert.equal(sends,0);
  console.log('Lab group report: actual native three outcomes, closed malformed/cap/digest refusal, existing two modes, stale reset and no request.');
})().catch(error=>{console.error(error);process.exitCode=1;});
