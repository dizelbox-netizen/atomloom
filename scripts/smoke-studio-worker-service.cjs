const fs=require("node:fs"),vm=require("node:vm"),assert=require("node:assert/strict"),crypto=require("node:crypto");
const source=fs.readFileSync(process.argv[2],"utf8");
function element(){return {files:[],listeners:{},value:"",addEventListener(k,fn){this.listeners[k]=fn},removeAttribute(){},setAttribute(){}};}
const els={}, window=element(), location={hash:"#compose",href:"http://127.0.0.1:7071/#compose"};
let requestCount=0,body,download,respond;
const hash=s=>crypto.createHash("sha256").update(s).digest("hex");
const file=s=>({size:Buffer.byteLength(s),async arrayBuffer(){return Uint8Array.from(Buffer.from(s)).buffer;}});
const a='{"version":1,"format":"atomloom.studio.workspace","formula":"schedule","inputs":"{}"}\r\n';
const b='{"formula":"worker","format":"atomloom.studio.workspace","version":1,"inputs":"{\"x\":-9223372036854775808}"}';
const settings={every_seconds:2,max_slots:2,worker_attempts:2,node:"local-a"};
const raw='{"initial":{"x":9223372036854775807}}\n';
const pins=["a".repeat(64),"b".repeat(64)];
const good={package:raw,report:{package_sha256:hash(raw),schedule:{workspace_sha256:hash(a),plan_sha256:pins[0],inputs:{state:"object"},outputs:{result:"object"}},worker:{workspace_sha256:hash(b),plan_sha256:pins[1],inputs:{x:"int64"},outputs:{x:"int64"}},settings}};
const context={window,location,Blob,AbortController,setTimeout,clearTimeout,crypto:crypto.webcrypto,TextEncoder,TextDecoder,URL,btoa,
 el:id=>els[id]??=element(),STARTER_ID:/^[A-Za-z][A-Za-z0-9_-]{0,63}$/,STARTER_KINDS:["int64","object"],isReceiptPin:s=>typeof s==="string"&&/^[a-f0-9]{64}$/.test(s),
 REQUEST_LIMIT:1<<20,PREVIEW_WAIT_MS:400,
 galleryFields:(x,k)=>x!==null&&typeof x==="object"&&!Array.isArray(x)&&Object.keys(x).sort().join(",")===k,
 readGalleryReply:async r=>r.data,
 downloadBinaryPreview:(...args)=>download=args,
 fetch:async(path,opts)=>{assert.equal(path,"/api/authoring");requestCount++;body=JSON.parse(opts.body);return respond(opts);}};
vm.createContext(context);
const exact=source.slice(source.indexOf("async function exactReplayUTF8"),source.indexOf("function hubReviewKey"));
vm.runInContext(exact+source.slice(source.indexOf("const servicePack ="),source.indexOf("// Render only the exact AppHost response_object shape")),context);
const f=s=>els["studio-worker-service"+(s?"-"+s:"")];
f().open=true;els["compose-tools"].open=true;
for(const [role,raw,pin] of [["schedule",a,pins[0]],["worker",b,pins[1]]]){
 f(role+"-file").files=[file(raw)];f(role+"-sha").value=hash(raw);f(role+"-plan").value=pin;
}
for(const [k,v] of Object.entries({initial:'{"x":9223372036854775807}',config:"{}",every:"2",slots:"2",attempts:"2",node:"local-a"}))f(k).value=v;
const submit=()=>f("form").listeners.submit({preventDefault(){}});
const reply=data=>({ok:true,redirected:false,url:"http://127.0.0.1:7071/api/authoring",data});
(async()=>{
 respond=()=>reply(good);
 await submit();assert.equal(requestCount,1);assert.equal(body.action,"prepare_worker_service");
 assert.equal(Buffer.from(body.schedule.workspace_base64,"base64").toString(),a);assert.equal(Buffer.from(body.worker.workspace_base64,"base64").toString(),b);assert.equal(Buffer.from(body.initial_base64,"base64").toString(),'{"x":9223372036854775807}');
 assert.equal(f("ready").hidden,false);assert.match(f("contracts").textContent,/x: int64/);
 assert.match(f("commands").value,/watch-worker-service-package atomloom-worker-service\.json --expect-package [a-f0-9]{64} --state-dir \.\/private-service/);
 f("download").listeners.click();assert.deepEqual(download,[raw,"application/json;charset=utf-8","atomloom-worker-service.json"]);
 f("initial").listeners.input();assert.equal(f("ready").hidden,true);
 for(const mutate of [x=>x.report.package_sha256="0".repeat(64),x=>x.report.schedule.plan_sha256=pins[1],
   x=>x.report.settings.max_slots=3,x=>x.report.worker.extra=true,x=>x.package+=" "]){
   const x=structuredClone(good);mutate(x);respond=()=>reply(x);await submit();assert.equal(f("ready").hidden,true);
 }
 for(const invalidate of [()=>f("cancel").listeners.click(),()=>{f("slots").value="3";f("slots").listeners.input();},()=>{location.hash="#editor";window.listeners.hashchange();},
  ()=>{f().open=false;f().listeners.toggle();},()=>{els.formula.value="edited";els.formula.listeners.input();}]){
   f().open=true;location.hash="#compose";f("slots").value="2";let release;
   respond=()=>new Promise(r=>release=r);
   const p=submit();for(let i=0;i<80&&!release;i++)await new Promise(r=>setTimeout(r,1));
   assert.ok(release);invalidate();release(reply(good));await p;assert.equal(f("ready").hidden,true);assert.equal(f("download").disabled,true);
 }
 f().open=true;location.hash="#compose";f("schedule-sha").value="0".repeat(64);
 let count=requestCount;await submit();assert.equal(requestCount,count);assert.equal(f("ready").hidden,true);
 console.log("PASS exact original workspace bytes and int64 text transport, digest download/constant command, forged reply refusal and late edit/file/nav/cancel invalidation");
})().catch(e=>{console.error(e);process.exitCode=1;});
