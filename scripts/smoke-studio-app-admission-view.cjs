const assert=require("node:assert/strict"), crypto=require("node:crypto"), fs=require("node:fs"), vm=require("node:vm");
const js=fs.readFileSync(process.argv[2],"utf8"),html=fs.readFileSync(process.argv[3],"utf8");
const part=(a,b)=>{const x=js.indexOf(a),y=js.indexOf(b,x);assert(x>=0&&y>x);return js.slice(x,y);};
class Node {
  constructor(){this.open=true;this.children=[];this.handlers={};this.value="";this.files=[];this.hidden=true;}
  addEventListener(key,fn){this.handlers[key]=fn;}
  append(...items){this.children.push(...items);}
  replaceChildren(){this.children=[];}
  setAttribute(){}
  removeAttribute(){}
  reset(){}
}
const elements=new Map(), win={}, look=id=>{if(!elements.has(id))elements.set(id,new Node());return elements.get(id);};
const node=id=>look("app-admission-"+id);
for(const id of ["viewer","form","file","pin","result","status","totals","outcomes"])assert(html.includes('id="app-admission-'+id+'"'));
const c=vm.createContext({el:look,document:{createElement:()=>new Node()},crypto:crypto.webcrypto,URL,TextEncoder,TextDecoder,
 location:{hash:"#compose"},window:{addEventListener:(k,h)=>win[k]=h},fetch:()=>assert.fail("unexpected request")});
vm.runInContext(part("function galleryFields(","function galleryText(")+part("function isReceiptPin(","\nfunction ")+
  part("async function exactReplayUTF8(","function hubReviewKey(")+
  part("async function hubReviewDigest(","hubReviewForm.addEventListener")+
  part("function appAdmissionReceiptMetadata(","function workerJobReceiptMetadata("),c);
const statuses=["both_admitted","baseline_only","candidate_only","neither_admitted"];
const pin=x=>x.repeat(64);
const row={schema:1,status:"compared_admission",method:"POST",path:"/SYNTHETIC_NOT_DISPLAYED",
 baseline_lock_sha256:pin("a"),candidate_lock_sha256:pin("b"),baseline_plan_sha256:pin("c"),
 candidate_plan_sha256:pin("d"),suite_sha256:pin("e"),cases:5,both_admitted:1,baseline_only:1,candidate_only:1,neither_admitted:2,
 outcomes:[...statuses,statuses[3]].map((status,i)=>({index:i+1,status}))};
const raw=JSON.stringify(row)+"\n", digest=s=>crypto.createHash("sha256").update(s).digest("hex");
const decode=c.appAdmissionReceiptMetadata;
for(const invalid of [
 raw.replace('"schema":1','"schema":1,"schema":1'), raw.replace('"cases":5','"cases":5.0'),
 raw.replace('"index":3','"index":2'),raw.replace('"neither_admitted":2','"neither_admitted":1'),
 raw.replace('"path":"','"suite":{"secret":123},"path":"'),raw.replace('/SYNTHETIC_NOT_DISPLAYED','/bad/'),
 raw.replace('"method":"POST"','"method":"GET"'),raw.slice(0,-1),raw.replace(/\n$/,"\r\n"),
 raw.replace('"schema":1','"schema":2'),raw.replace('both_admitted','other'),
 raw.replace(pin("b"),pin("B"))
])assert.throws(()=>decode(invalid));
let reads=0, release;
const file=(value,hold=false)=>({size:Buffer.byteLength(value),arrayBuffer:()=>{
  reads++;
  const bytes=new Uint8Array(Buffer.from(value));
  return hold?new Promise(resolve=>release=()=>resolve(bytes.buffer)):Promise.resolve(bytes.buffer);
}});
const selected=node("file"), key=node("pin"), form=node("form"), result=node("result");
function choose(f,p){selected.files=[f];selected.handlers.change();key.value=p;key.handlers.input();}
const submit=()=>form.handlers.submit({preventDefault(){}});
(async()=>{
  choose(file(raw),digest(raw));assert.equal(reads,0);
  await submit();assert.equal(reads,1);assert.equal(result.hidden,false);
  assert.deepEqual(node("totals").children.map(n=>n.textContent),[
    "Приняли обе версии","1","Приняла только базовая версия","1",
    "Приняла только сравниваемая версия","1","Обе версии отклонили","2"]);
  assert.equal(node("outcomes").children.length,5);
  assert(!JSON.stringify([node("totals"),node("outcomes")]).includes(row.path));
  assert(!JSON.stringify([node("totals"),node("outcomes")]).includes(pin("e")));
  choose(file(raw),pin("f"));await submit();assert.equal(result.hidden,true);assert.match(node("status").textContent,/не совпал/);
  const wrong=raw.replace('"index":3','"index":2');
  choose(file(wrong),digest(wrong));await submit();assert.equal(result.hidden,true);assert.match(node("status").textContent,/не открыт/);
  choose(file(raw,true),digest(raw));let pending=submit();
  const t=look("compose-tools");t.open=false;t.handlers.toggle({newState:"closed"});t.open=true;
  release();await pending;assert.equal(result.hidden,true);
  choose(file(raw,true),digest(raw));pending=submit();win.hashchange({newURL:"http://127.0.0.1/#editor"});
  win.hashchange({newURL:"http://127.0.0.1/#compose"});release();await pending;assert.equal(result.hidden,true);
  choose(file(raw,true),digest(raw));pending=submit();choose(file(raw),digest(raw));release();await pending;assert.equal(result.hidden,true);
  choose(file(raw),"");const before=reads;await submit();assert.equal(reads,before);
  console.log("PASS exact Go receipt shape, four reconciled totals and ordered statuses, independent raw pin, stale close/route/file refusal, no route/digest disclosure/network");
})().catch(e=>{console.error(e);process.exitCode=1;});
