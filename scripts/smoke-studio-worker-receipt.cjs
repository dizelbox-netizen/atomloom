const assert = require('node:assert/strict'), fs = require('node:fs'), vm = require('node:vm');
const {webcrypto,createHash} = require('node:crypto');
const src = fs.readFileSync(process.argv[2],'utf8');
const section = (a,b) => { const i=src.indexOf(a), j=src.indexOf(b,i); assert(i>=0 && j>i); return src.slice(i,j); };
class Node {
  constructor(){ this.events={}; this.children=[]; this.files=[]; this.value=''; this.open=true; this.hidden=true; }
  addEventListener(n,f){ this.events[n]=f; }
  append(...v){ this.children.push(...v); }
  replaceChildren(){ this.children=[]; }
  setAttribute(){}
  removeAttribute(){}
  reset(){}
}
const nodes = new Map(), handlers = {};
const el = id => { if (!nodes.has(id)) nodes.set(id,new Node()); return nodes.get(id); };
let network = 0, reads = 0;
const ctx={el,document:{createElement:()=>new Node()},window:{addEventListener:(n,f)=>handlers[n]=f},
  location:{hash:'#compose'},URL,Uint8Array,TextEncoder,TextDecoder,crypto:webcrypto,
  isReceiptPin:v=>/^[0-9a-f]{64}$/.test(v),fetch(){network++;throw Error('network');}};
vm.runInNewContext(section('async function exactReplayUTF8(', 'function hubReviewKey(')+
  section('function workerJobReceiptMetadata(', 'const watchView ='),ctx);
const panel = el('worker-receipt-viewer'), form = el('worker-receipt-form'), pick=el('worker-receipt-file');
const pin=el('worker-receipt-pin'), status=el('worker-receipt-status'), values=el('worker-receipt-values');
const waiting='{"status":"retrying","attempt":1,"max_attempts":2,"code":"temporary","timing":"retry_waiting","deadline":"2026-12-20T00:00:02Z"}\n';
const due=waiting.replace('retry_waiting','retry_due');
const running='{"status":"running","attempt":1,"max_attempts":2,"timing":"lease_expired","deadline":"2026-12-20T00:00:01Z"}\n';
const success='{"status":"succeeded","attempt":2,"max_attempts":2}\n';
const digest=raw=>createHash('sha256').update(raw).digest('hex');
const pack=(raw,rd=async()=>Uint8Array.from(Buffer.from(raw)).buffer)=>({size:Buffer.byteLength(raw),arrayBuffer(){reads++;return rd();}});
const select=(raw, hash='', rd)=>{ pick.files=[pack(raw,rd)]; pin.value=hash; pick.events.change(); };
const submit=()=>form.events.submit({preventDefault(){}});
const shown=()=>values.children.map(n=>n.textContent).join(' ');
(async()=>{
  select(waiting);
  assert.equal(reads,0);
  await submit();
  assert(!values.hidden && /Срок повтора ещё не наступил/.test(shown()));
  select(due,digest(due)); await submit();
  assert(!values.hidden && /Срок повтора наступил/.test(shown()) && status.textContent.includes('SHA-256 совпал'));
  for (const raw of [running,running.replace('"timing":"lease_expired",',''),success,
    '{"status":"queued","attempt":0,"max_attempts":16}\n','{"status":"canceled","attempt":0,"max_attempts":1}\n',
    '{"status":"rejected","attempt":0,"max_attempts":1,"code":"unknown_outcome"}\n',
    due.replace('2026-12-20T00:00:02Z','2000-02-29T23:59:59.000000001Z')]) {
    select(raw); await submit(); assert(!values.hidden,status.textContent);
  }
  for (const raw of [
    due.replace('"attempt":1','"attempt":2'),due.replace('"attempt":1','"attempt":1.0'),
    due.replace('"attempt":1','"attempt":1,"attempt":1'),due.replace('retry_due','lease_expired'),
    due.replace('temporary','PRIVATE_MARKER'),due.replace('temporary','failed'),
    due.replace('2026-12-20','1900-02-29'),due.replace('02Z','02.10Z'),due.replace('02Z','02+00:00'),
    success.replace('2}','2,"token":"PRIVATE_MARKER"}'),success.trimEnd(),success+'\n',
    success.replace('2}','17}'), '{"data":{},"token":"PRIVATE_MARKER"}\n', ' '.repeat(4097)]) {
    select(raw); await submit(); assert(values.hidden && !shown().includes('PRIVATE_MARKER') && !status.textContent.includes('PRIVATE_MARKER'));
  }
  select(success,'0'.repeat(64)); await submit(); assert(values.hidden && status.textContent.includes('не совпал'));
  let release;
  select(due,'',()=>new Promise(r=>{ release=r; }));
  const pending=submit();
  handlers.hashchange({newURL:'http://127.0.0.1/#catalog'});
  handlers.hashchange({newURL:'http://127.0.0.1/#compose'});
  release(Uint8Array.from(Buffer.from(due)).buffer); await pending;
  assert(values.hidden && status.textContent==='Отчёт ещё не открыт.');
  select(success); await submit();
  panel.open=false; panel.events.toggle();
  assert(values.hidden && values.children.length===0 && network===0);
  console.log('Worker report viewer: stock-test wire, exact date/attempt/status validation, SHA, stale, no requests');
})().catch(e=>{console.error(e);process.exitCode=1;});
