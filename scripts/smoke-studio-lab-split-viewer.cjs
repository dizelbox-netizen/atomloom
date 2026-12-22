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
const bytes=fs.readFileSync(dir);
const frozen=el('lab-behavior-frozen-pin');
const pack=(raw,read=async()=>Uint8Array.from(raw).buffer)=>({size:raw.length,arrayBuffer:read});
const submit=()=>form.events.submit({preventDefault(){}});
const visible=()=>result.children.map(node=>node.textContent).join(' ');
const select=(raw,hash='',frozenHash='')=>{pick.files=[pack(raw)];pin.value=hash;frozen.value=frozenHash;pick.events.change();};
const closed=v=>Buffer.from(JSON.stringify(v)+'\n');
const parsed=JSON.parse(bytes);
const digest=createHash('sha256').update(bytes).digest('hex');
(async()=>{
  let reads=0;
  select(bytes);
  pick.files=[pack(bytes,async()=>{reads++;return Uint8Array.from(bytes).buffer;})];
  assert.equal(reads,0);
  assert(result.hidden && status.textContent === "Отчёт ещё не открыт.");
  await submit();
  assert.equal(reads,1);
  assert(!result.hidden && status.textContent.includes('не проверен'));
  select(bytes,digest);await submit();
  assert(!result.hidden && status.textContent.includes('байты совпадают'));
  assert.match(visible(),/Регрессионные тесты.*2 верно.*Улучшений: 0 · регрессий: 0/);
  assert.match(visible(),/Отдельный набор тестов.*1 верно · 1 неверно · 0 сбоев.*Улучшений: 1 · регрессий: 1/);
  assert.match(visible(),/Базовая версия.*Сравниваемая версия/);
  assert.match(visible(),/Сводка из файла: Studio не запускала формулы и не проверяла происхождение отчёта/);
  assert.match(visible(),/победитель не выбран/);
  assert(!visible().includes(parsed.fresh.incumbent.plan_hash));
  assert(!visible().includes(parsed.fresh.candidate.plan_hash));
  for (const invalid of [
    closed({...parsed,extra:'private-marker'}),
    closed({...parsed,fresh:{...parsed.fresh,cases:65}}),
    closed({...parsed,fresh:{...parsed.fresh,improvements:0}}),
    closed({...parsed,fresh:{...parsed.fresh,output_disagreements:1}}),
    closed({...parsed,fresh:{...parsed.fresh,execution_disagreements:1}}),
    closed({...parsed,fresh:{...parsed.fresh,incumbent:{...parsed.fresh.incumbent,plan_hash:'0'.repeat(64)}}}),
    closed({...parsed,fresh:{...parsed.fresh,candidate:{...parsed.fresh.candidate,static_steps:3}}}),
    closed({...parsed,fresh:{...parsed.fresh,incumbent:{...parsed.fresh.incumbent,correct:2}}}),
    Buffer.from(bytes.toString().replace('"cases":2','"cases":2,"cases":2')),
    Buffer.from(bytes.toString().replace('"cases":2','"cases":2.0')),
    Buffer.alloc(8193,32),
  ]) {
    select(invalid);await submit();
    assert(result.hidden && result.children.length===0 && status.textContent.startsWith('Не удалось открыть отчёт.') && !status.textContent.includes('private-marker'));
  }
  select(bytes,'0'.repeat(64));await submit();
  assert(result.hidden && status.textContent.includes('не совпал'));
  select(bytes,digest,'0'.repeat(64));await submit();
  assert(result.hidden && status.textContent.includes('списка'));
  select(bytes);
  let release;
  pick.files=[pack(bytes,()=>new Promise(r=>{release=r;}))];
  const pending=submit();
  browser.hashchange({newURL:'http://127.0.0.1/#catalog'});
  browser.hashchange({newURL:'http://127.0.0.1/#compose'});
  release(Uint8Array.from(bytes).buffer);await pending;
  assert(result.hidden && status.textContent === "Отчёт ещё не открыт.");
  select(bytes);await submit();
  assert(!result.hidden);
  panel.open=false;panel.events.toggle();
  assert(result.hidden && status.textContent === "Отчёт ещё не открыт.");
  assert.equal(sends,0);
  console.log('Lab split viewer: actual stock counts/directions, strict rejection, optional pin, stale read and zero requests.');
})().catch(error=>{console.error(error);process.exitCode=1;});
