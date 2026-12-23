const assert=require("node:assert/strict"),fs=require("node:fs"),vm=require("node:vm"),crypto=require("node:crypto");
const source=fs.readFileSync(process.argv[2],"utf8");
const section=(a,b)=>source.slice(source.indexOf(a),source.indexOf(b));
const nodes={},browser={},location={hash:"#compose"};
let reads=0,sends=0;
function node(){return {files:[],value:"",listeners:{},open:true,hidden:true,textContent:"",
 addEventListener(k,fn){this.listeners[k]=fn},setAttribute(){},removeAttribute(){},
 reset(){for(const name of ["package","receipt"])n(name).files=[];for(const name of ["package-pin","receipt-pin"])n(name).value=""}}}
const el=id=>nodes[id]??=node(),n=id=>el("service-status-"+id);
const hash=s=>crypto.createHash("sha256").update(s).digest("hex");
const serial=x=>JSON.stringify(x)+"\n";
const file=(s,read=async()=>{reads++;return Uint8Array.from(Buffer.from(s)).buffer})=>({size:Buffer.byteLength(s),arrayBuffer:read});
const ctx={el,location,window:{addEventListener(k,f){browser[k]=f}},TextEncoder,TextDecoder,Uint8Array,
 crypto:crypto.webcrypto,STARTER_KINDS:["int64","object","bool"],isReceiptPin:s=>typeof s==="string"&&s.length===64&&/^[a-f0-9]+$/.test(s),
 galleryFields:(v,k)=>v!==null&&typeof v==="object"&&!Array.isArray(v)&&Object.keys(v).sort().join(",")===k,
 fetch(){sends++;throw Error("unexpected network")},setInterval(){throw Error("unexpected polling")},setTimeout(){throw Error("unexpected timer")},
 localStorage:{setItem(){throw Error("unexpected store write")}}};
vm.runInNewContext(section("function uniqueCaptureJSON(","const historyChanges =")+
 section("async function exactReplayUTF8(","function hubReviewKey(")+
 section("async function servicePackSHA(","function servicePackBase64(")+
 section("// Saved service status is an inert","const servicePack ="),ctx);
const h=c=>c.repeat(64),role=c=>({formula:{literal:"PRIVATE_FORMULA"},plan_sha256:h(c),workspace_sha256:h("a")});
const packageRaw=serial({config:{private:"PRIVATE_CONFIG"},format:"atomloom.watch-worker-service",initial:{private:"PRIVATE_INITIAL",n:"MAX"},schedule:role("b"),settings:{every_seconds:2,max_slots:2,node:"local-a",worker_attempts:2},version:1,worker:role("c")}).replace('"MAX"',"9223372036854775807");
const job=(i,status="succeeded")=>({ordinal:i,tick:i,slot:100+2*i,job:"s"+String(i).repeat(63),plan_sha256:h("c"),task_sha256:h("d"),status,attempt:1,max_attempts:2,code:null,deadline_kind:"none",deadline:null,result_receipt:{bytes:25,sha256:h("e")}});
const completed={package_sha256:hash(packageRaw),schema:1,observation:"committed_store_snapshot",store_revision:"18446744073709551615",max_slots:2,ticks:2,schedule_succeeded:2,schedule_failed:0,last_slot:104,next_due:106,last_schedule_error:null,admitted:2,worker_succeeded:2,worker_rejected:0,worker_canceled:0,worker_pending:0,target_settled:true,worker_output_ports:{n:"int64"},jobs:[job(1),job(2)]};
const running=structuredClone(completed);Object.assign(running,{store_revision:"9223372036854775807",ticks:1,schedule_succeeded:1,last_slot:102,next_due:104,admitted:1,worker_succeeded:0,worker_pending:1,target_settled:false,jobs:[{...job(1,"running"),deadline_kind:"lease_until",deadline:"2020-02-29T12:30:59.123Z",result_receipt:null}]});
const empty={...completed,store_revision:"9223372036854775806",ticks:0,schedule_succeeded:0,last_slot:null,next_due:null,admitted:0,worker_succeeded:0,target_settled:false,jobs:[]};
const submit=()=>n("form").listeners.submit({preventDefault(){}});
function select(p,r,pp=hash(p),rp=hash(r)){
 n("package").files=[file(p)];n("receipt").files=[file(r)];n("package-pin").value=pp;n("receipt-pin").value=rp;n("receipt").listeners.change();
}
function hidden(){assert.equal(n("result").hidden,true);assert.equal(n("result").textContent,"");}
(async()=>{
 select(packageRaw,serial(completed));assert.equal(reads,0);hidden();
 await submit();assert.equal(reads,2);assert.equal(n("result").hidden,false);
 assert.match(n("result").textContent,/18446744073709551615/);assert.match(n("result").textContent,/не означает успех всех задач/);
 assert.match(n("result").textContent,new RegExp(h("e")));assert.match(n("result").textContent,/n: int64/);
 assert(!n("result").textContent.includes("PRIVATE_"));assert(!n("result").textContent.includes("9223372036854775807"));
 for(const r of [running,empty]){
   select(packageRaw,serial(r));await submit();assert(!n("result").hidden);assert(n("result").textContent.includes(r.store_revision));
 }
 select(packageRaw,serial(running));await submit();assert.match(n("result").textContent,/2020-02-29T12:30:59.123Z/);
 assert.match(n("status").textContent,/Возраст и происхождение снимка неизвестны/);
 for(const mutate of [
   r=>r.extra="PRIVATE_BAD",r=>r.schema=2,r=>r.package_sha256=h("0"),r=>r.store_revision="18446744073709551616",
   r=>r.store_revision="1\n",r=>r.worker_output_ports.n="bad",r=>r.worker_output_ports["x\n"]="int64",r=>r.max_slots=3,r=>r.worker_succeeded=1,
   r=>r.jobs[0].plan_sha256=h("b"),r=>r.jobs[0].job+="\n",r=>r.jobs[1].job=r.jobs[0].job,r=>r.jobs[1].ordinal=1,
   r=>r.jobs[1].tick=1,r=>r.jobs[0].task_sha256="wrong",r=>r.jobs[0].result_receipt.payload="PRIVATE_BAD",
   r=>r.jobs[0].result_receipt.bytes=0,r=>r.jobs[0].attempt=0,r=>r.jobs[1].max_attempts=3,r=>r.target_settled=false,
   r=>r.jobs[0].deadline_kind="lease_until",r=>r.jobs[1].slot=105,r=>r.jobs[0].slot=103,r=>r.next_due=100,r=>r.jobs[1].status="running"
 ]){
   const r=structuredClone(completed);mutate(r);select(packageRaw,serial(r));await submit();hidden();
 }
 for(const malformed of [serial(completed).replace('"schema":1','"schema":1,"schema":1'),serial(completed).replace('"ticks":2','"ticks":2.0'),
  serial(completed).replace('"ticks":2','"ticks":9223372036854775808'),serial(completed).replace('"admitted":2','"admitted":2,"admitte\\u0064":2'),"x"]){
   select(packageRaw,malformed);await submit();hidden();
 }
 for(const bad of [packageRaw.replace('"version":1','"version":1,"version":1'),packageRaw.replace('"max_slots":2','"max_slots":3'),
  packageRaw.replace('"worker_attempts":2','"worker_attempts":0'),packageRaw.replace('9223372036854775807','9223372036854775808'),packageRaw.replace('"private":"PRIVATE_INITIAL"','"\\ud800":"PRIVATE_INITIAL"')]){
   select(bad,serial({...completed,package_sha256:hash(bad)}));await submit();hidden();
 }
 select(packageRaw,serial(completed),h("0"));await submit();hidden();
 select(packageRaw,serial(completed),hash(packageRaw),h("0"));await submit();hidden();
 for(const invalidate of [
   ()=>n("receipt").listeners.change(),()=>n("package-pin").listeners.input(),
   ()=>n("clear").listeners.click(),()=>{n("viewer").open=false;n("viewer").listeners.toggle({newState:"closed"});},
   ()=>browser.hashchange()
 ]){
   n("viewer").open=true;select(packageRaw,serial(completed));let release;
   n("package").files=[file(packageRaw,()=>new Promise(r=>release=r))];
   const pending=submit();assert(release);invalidate();release(Uint8Array.from(Buffer.from(packageRaw)).buffer);await pending;hidden();
 }
 assert.equal(sends,0);
 console.log("PASS synthetic status receipts: exact uint64 text and package int64, no private payload, strict pins/schema/order/status/limits, stale selection, zero network/poll/run/store writes");
})().catch(e=>{console.error(e);process.exitCode=1;});
