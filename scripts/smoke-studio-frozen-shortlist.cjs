'use strict';
const assert=require('node:assert/strict'),fs=require('node:fs'),vm=require('node:vm');
const {webcrypto,createHash}=require('node:crypto'),path=require('node:path');
const [asset,dir]=process.argv.slice(2);
const js=fs.readFileSync(asset,'utf8');
const part=(a,b)=>{
  const i=js.indexOf(a),j=js.indexOf(b,i);
  assert(i>=0&&j>i);
  return js.slice(i,j);
};
const nodes=new Map(),browser={};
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
const panel=el('lab-behavior-viewer'),form=el('lab-behavior-form'),file=el('lab-behavior-file'),
  pin=el('lab-behavior-pin'),fp=el('lab-behavior-frozen-pin'),status=el('lab-behavior-status'),result=el('lab-behavior-result');
const read=name=>fs.readFileSync(path.join(dir,name+'.json'));
const sha=bytes=>createHash('sha256').update(bytes).digest('hex');
const frozen=read('frozen'),receipt=read('confirmation'),legacy=read('legacy');
const frozenPin=sha(frozen), receiptPin=sha(receipt);
const report=JSON.parse(receipt);
assert.equal(report.frozen_sha256,frozenPin);
const {frozen_sha256,...rest}=report;
assert.deepEqual(rest,JSON.parse(legacy));
const pack=(bytes,read=async()=>Uint8Array.from(bytes).buffer)=>({size:bytes.length,arrayBuffer:read});
const submit=()=>form.events.submit({preventDefault(){}});
const set=(bytes,expectedReport='',expectedFrozen='')=>{
  file.files=[pack(bytes)];pin.value=expectedReport;fp.value=expectedFrozen;
};
const flat=ns=>ns.map(n=>(n.textContent??'')+' '+flat(n.children)).join(' ');
const blank=()=>assert(result.hidden&&!result.children.length);
(async()=>{
  set(receipt,receiptPin,frozenPin); await submit();
  assert(!result.hidden&&status.textContent.includes('байты совпадают'));
  const rendered=flat(result.children);
  assert(rendered.includes(frozenPin)&&rendered.includes('Сам файл списка не открыт'));
  assert(rendered.includes('2/64')&&rendered.includes('Различий в правильности нет'));
  for(const other of [report.contract_sha256,report.cases_sha256,report.incumbent_plan_sha256,receiptPin,
    ...report.candidates.flatMap(c=>[c.source_sha256,c.plan_sha256])]) assert(!rendered.includes(other));
  for(const [rp,fp] of [[receiptPin,''],['',frozenPin],['','']]) {
    set(receipt,rp,fp);await submit();
    assert(!result.hidden);const text=flat(result.children);
    assert(!text.includes(frozenPin)&&text.includes('Отпечаток списка скрыт'));
  }
  set(legacy,sha(legacy));await submit();
  assert(!result.hidden&&!flat(result.children).includes('зафиксированного списка'));
  const zero='0'.repeat(64);
  for(const [bytes,rp,fr] of [
    [receipt,receiptPin,zero],[receipt,zero,frozenPin],[legacy,sha(legacy),frozenPin],
    [Buffer.from(receipt.toString().replace(frozenPin,zero)),null,frozenPin],
    [Buffer.from(receipt.toString().replace('"frozen_sha256":','"frozen_sha256":"'+frozenPin+'","frozen_sha256":')),null,frozenPin],
    [Buffer.from(receipt.toString().replace('"frozen_sha256":','"secret":"private-fixture","frozen_sha256":')),null,frozenPin],
    [receipt.subarray(0,-1),null,frozenPin]
  ]) {
    set(bytes,rp??sha(bytes),fr);await submit();blank();
    assert(!status.textContent.includes('private-fixture')&&!status.textContent.includes(frozenPin));
  }
  for(const invalidate of [()=>{fp.value=zero;fp.events.input();},
    ()=>{pin.value=zero;pin.events.input();},()=>{panel.open=false;panel.events.toggle();},
    ()=>{file.files=[];file.events.change();},()=>{ctx.location.hash='#editor';browser.hashchange({newURL:'http://127.0.0.1/#editor'});}]) {
    panel.open=true;ctx.location.hash='#compose';
    let release;set(receipt,receiptPin,frozenPin);file.files=[pack(receipt,()=>new Promise(resolve=>{release=resolve;}))];
    const pending=submit();invalidate();release(Uint8Array.from(receipt).buffer);await pending;blank();assert.equal(status.textContent,"Отчёт ещё не открыт.");
  }
  assert.equal(sends,0);
  console.log('PASS native frozen report exact canonical shape, independent dual pin, omissions/redaction, legacy, stale, no requests.');
})().catch(e=>{console.error(e);process.exitCode=1;});
