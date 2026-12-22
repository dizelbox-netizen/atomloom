const assert=require("node:assert/strict"),fs=require("node:fs"),vm=require("node:vm");
const {webcrypto,createHash}=require("node:crypto");
const js=fs.readFileSync(process.argv[2],"utf8"),bytes=fs.readFileSync(process.argv[3]);
function part(a,b){const x=js.indexOf(a),y=js.indexOf(b,x);assert(x>=0&&y>x);return js.slice(x,y);}
const nodes=new Map(), browser={};
class Node {
  constructor(){this.events={};this.children=[];this.files=[];this.value="";this.open=true;this.hidden=true;}
  addEventListener(k,v){this.events[k]=v;}
  append(n){this.children.push(n);}
  replaceChildren(){this.children=[];}
  setAttribute(){}
  removeAttribute(){}
}
const el=id=>{if(!nodes.has(id))nodes.set(id,new Node());return nodes.get(id);};
const ctx={el,document:{createElement:()=>new Node()},crypto:webcrypto,TextEncoder,TextDecoder,Uint8Array,URL,
  window:{addEventListener:(n,f)=>browser[n]=f},location:{hash:"#compose"},
  isReceiptPin:v=>typeof v==="string"&&/^[a-f0-9]{64}$/.test(v),fetch(){assert.fail("network request");}};
vm.runInNewContext(part("async function exactReplayUTF8(","function hubReviewKey(")+part("function uniqueCaptureJSON(","const historyChanges")+
  part("function galleryFields(","function galleryText(")+part("function scoredHoldoutGroupsReceipt(","const exportPair ="),ctx);
const viewer=el("lab-behavior-viewer"),file=el("lab-behavior-file"),form=el("lab-behavior-form"),pin=el("lab-behavior-pin"),
  frozen=el("lab-behavior-frozen-pin"),status=el("lab-behavior-status"),out=el("lab-behavior-result");
const hash=b=>createHash("sha256").update(b).digest("hex");
const fileOf=(b,read=async()=>Uint8Array.from(b).buffer)=>({size:b.length,arrayBuffer:read});
const submit=()=>form.events.submit({preventDefault(){}});
function select(b,p=hash(b),f="",read){file.files=[fileOf(b,read)];pin.value=p;frozen.value=f;file.events.change();}
const visible=(n=out)=>[n.textContent??"",...n.children.flatMap(c=>visible(c))].join(" ");
const parsed=JSON.parse(bytes);
const render=v=>Buffer.from(JSON.stringify(v)+"\n");
(async()=>{
  let reads=0;
  select(bytes,"","",async()=>{reads++;return Uint8Array.from(bytes).buffer;});
  assert.equal(reads,0);assert(out.hidden);
  await submit();assert.equal(reads,1);assert(out.hidden && status.textContent.includes("нужен отдельно проверенный"));
  select(bytes,"0".repeat(64));await submit();
  assert(out.hidden&&status.textContent.includes("не совпал"));
  select(bytes);await submit();
  assert(!out.hidden&&status.textContent.includes("байты совпадают"));
  assert.match(visible(),/Калибровочных тестов: 3. Всего запусков в отчёте: 15/);
  assert.match(visible(),/Базовая версия: 1 верно · 2 неверно/);
  const rows=out.children.find(n=>n.children.length===4).children.map(n=>n.textContent);
  assert.deepEqual(rows,[
   "left.b = -1, right.b = -1: 1 верно · 2 неверно · 0 сбоев выполнения. Улучшений: 0, регрессий: 0.",
   "left.b = -1, right.b = 1: 2 верно · 1 неверно · 0 сбоев выполнения. Улучшений: 1, регрессий: 0.",
   "left.b = 1, right.b = -1: 2 верно · 1 неверно · 0 сбоев выполнения. Улучшений: 1, регрессий: 0.",
   "left.b = 1, right.b = 1: 3 верно · 0 неверно · 0 сбоев выполнения. Улучшений: 2, регрессий: 0."
  ]);
  assert(!visible().includes(parsed.incumbent_plan));assert(parsed.trials.every(t=>!visible().includes(t.plan_hash)));
  assert.match(visible(),/не независимая проверка. Победитель не выбран/);
  const exact=Buffer.from(bytes.toString().replace(/"values":\[(-?1),(-?1)\]/g,
    (_,a,b)=>'"values":['+(a==="-1"?"-9223372036854775808":"9223372036854775807")+','+
      (b==="-1"?"-9223372036854775808":"9223372036854775807")+']'));
  select(exact);await submit();assert(!out.hidden);
  assert.match(visible(),/left.b = -9223372036854775808, right.b = 9223372036854775807/);
  const trial=(field,v)=>render({...parsed,trials:[{...parsed.trials[0],[field]:v},...parsed.trials.slice(1)]});
  const axis=(field,v)=>render({...parsed,axes:[{...parsed.axes[0],[field]:v},parsed.axes[1]]});
  for (const invalid of [
    render({...parsed,source:"private text"}),render({...parsed,baseline:{correct:3,failed:1}}),
    render({...parsed,runs:14}),render({...parsed,budget:{max_runs:14,max_steps_per_run:8}}),
    render({...parsed,axes:[parsed.axes[0],parsed.axes[0]]}),axis("values",[1,-1]),axis("values",[-1,-1]),
    trial("values",[-1,1]),trial("improvements",2),trial("regressions",2),trial("plan_hash","not-a-pin"),
    Buffer.from(bytes.toString().replace('"cases":3','"cases":3,"ca\\u0073es":3')),
    Buffer.from(bytes.toString().replace('"cases":3','"cases":3.0')),
    Buffer.from(exact.toString().replace("9223372036854775807","9223372036854775808")),
    Buffer.alloc(8193,32),
  ]) {
    select(invalid);await submit();assert(out.hidden&&out.children.length===0&&status.textContent.startsWith("Не удалось"));
    assert(!status.textContent.includes("private text"));
  }
  select(bytes,hash(bytes),"0".repeat(64));await submit();assert(out.hidden&&status.textContent.includes("списка"));
  let release;
  select(bytes,hash(bytes),"",()=>new Promise(done=>{release=done;}));
  const pending=submit();
  browser.hashchange({newURL:"http://127.0.0.1/#catalog"});
  browser.hashchange({newURL:"http://127.0.0.1/#compose"});
  release(Uint8Array.from(bytes).buffer);await pending;
  assert(out.hidden&&status.textContent==="Отчёт ещё не открыт.");
  select(bytes);await submit();assert(!out.hidden);
  viewer.open=false;viewer.events.toggle();assert(out.hidden&&out.children.length===0);
  console.log("PASS pinned stock Lab grid: exact rows/MinMax, unknown/duplicate/malformed/count/cap rejected, stale close/away, no requests or pins shown");
})().catch(error=>{console.error(error);process.exitCode=1;});
