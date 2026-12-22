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
function flat(nodes){return nodes.map(n=>n.textContent+" "+flat(n.children)).join(" ");}
(async()=>{
  for(const [name,state,fraction] of [
    ["five","Преимущество по этому порогу не подтверждено","2/32"],
    ["six","Порог пройден в этом наборе","2/64"],
  ]){
    const bytes=raw(name);
    select(bytes,createHash("sha256").update(bytes).digest("hex"));
    await submit();
    const txt=flat(result.children), report=JSON.parse(bytes);
    assert(!result.hidden && status.textContent.includes("байты совпадают"));
    assert(txt.includes(state) && txt.includes(fraction) && txt.includes("Различий в правильности нет"));
    assert(txt.includes("не рейтинг") && txt.includes("независимость"));
    for(const pin of [report.contract_sha256,report.incumbent_plan_sha256,report.candidates[0].plan_sha256])
      assert(!txt.includes(pin));
  }
  const valid=raw("five"), native=JSON.parse(valid);
  for(const change of [
     x=>x.candidates[1].candidate_index=0, x=>x.candidates[0].wins++,
     x=>x.candidates[0].adjusted_numerator=1,x=>x.candidates[0].tail_numerator=0,
     x=>x.candidates[0].adjusted_denominator=1,x=>x.candidates[0].passes_alpha=true,
     x=>x.candidates[1].evidence="not_established",x=>x.candidates[1].source_sha256=x.incumbent_source_sha256,
     x=>x.candidates[0].plan_sha256=x.candidates[1].plan_sha256,x=>x.family_size=1,
     x=>x.cases_sha256="private-case",x=>x.units=33,x=>x.candidates[0].case="private-case",
   ]){
     const copy=JSON.parse(valid);change(copy);select(closed(copy));await submit();
     assert(result.hidden && !result.children.length && !status.textContent.includes("private-case"));
   }
  for(const invalid of [Buffer.from(valid.toString().replace('"schema":1','"schema":1,"schema":1')),
    Buffer.from(valid.toString().replace('"units":5','"units":5.0')),valid.subarray(0,-1),Buffer.alloc(8193,32)]){
    select(invalid);await submit();assert(result.hidden && !result.children.length);
  }
  select(valid,"0".repeat(64));await submit();assert(result.hidden && status.textContent.includes("не совпал"));
  for(const invalidate of [
     ()=>{panel.open=false;panel.events.toggle();},()=>{select(raw("six"));pick.events.change();},
     ()=>{pin.value="a".repeat(64);pin.events.input();},
     ()=>{ctx.location.hash="#catalog";browser.hashchange({newURL:"http://127.0.0.1/#catalog"});},
   ]){
     panel.open=true;ctx.location.hash="#compose";let release;
     select(valid);
     pick.files=[pack(valid,()=>new Promise(resolve=>{release=resolve;}))];
     const pending=submit();invalidate();release(Uint8Array.from(valid).buffer);
     await pending;assert(result.hidden && status.textContent === "Отчёт ещё не открыт.");
   }
   assert.equal(sends,0);
   console.log("PASS native five-win and six-win receipts, fixed exact arithmetic, forged count/fraction/evidence/pin refusal, stale closure/file/edit/route, no request.");
})().catch(error=>{console.error(error);process.exitCode=1;});
