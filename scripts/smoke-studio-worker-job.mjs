import assert from "node:assert/strict";
import {createHash,webcrypto} from "node:crypto";
import {readFileSync} from "node:fs";
import vm from "node:vm";

const js=readFileSync(process.argv[2]??new URL("../studio/assets/studio.js",import.meta.url),"utf8");
const html=readFileSync(process.argv[3]??new URL("../studio/assets/index.html",import.meta.url),"utf8");
const cut=(a,b)=>{const i=js.indexOf(a),j=js.indexOf(b,i); assert(i>=0&&j>i);return js.slice(i,j);};
const nodes=new Map();
function el(id) {
  if (!nodes.has(id)) nodes.set(id,{value:"",hidden:false,open:true,handlers:{},textContent:"",
    addEventListener(event,fn){this.handlers[event]=fn;}});
  return nodes.get(id);
}
for (const id of ["studio-worker-job","studio-worker-job-id","studio-worker-job-attempts","studio-worker-job-prepare",
  "studio-worker-job-download","studio-worker-job-status","studio-worker-job-identity"]) assert.equal(html.split(`id="${id}"`).length,2);
const pin="a".repeat(64), task="b".repeat(64), source="loom 1; formula job; input n:int64; output v=$inputs.n;";
const inputs='{"n":9223372036854775807}';
const review={pin,source,inputs};
const home="http://127.0.0.1:9001/";
const ready=el("studio-worker-job-download"), panel=el("studio-worker-job"), status=el("studio-worker-job-status");
const prepare=el("studio-worker-job-prepare"), id=el("studio-worker-job-id"), attempts=el("studio-worker-job-attempts");
id.value="owned-job"; attempts.value="2";
const posts=[], downloads=[];
let started, hold;
const job='{"schema":1,"id":"owned-job","formula":{},"inputs":{"n":9223372036854775807},"max_attempts":2}\n';
let reply={job,plan_sha256:pin,task_sha256:task};
const ctx=vm.createContext({el,Blob,URL,TextEncoder,AbortController,crypto:webcrypto,location:{href:home+"#editor"},
  inspectedPin:review,inspectedPinPanel:{hidden:false},currentInspectedPin:r=>r===review,
  genericCarrySpecialScope:()=>false,isReceiptPin:x=>typeof x==="string"&&/^[0-9a-f]{64}$/.test(x),
  galleryFields:(value,keys)=>value && !Array.isArray(value) && Object.keys(value).sort().join(",")===keys,
  PREVIEW_WAIT_MS:1500,REQUEST_LIMIT:1024*1024,window:{setTimeout,clearTimeout},
  readGalleryReply:async r=>r.data,
  downloadBinaryPreview:(...args)=>downloads.push(args),
  fetch:async (url,init)=>{
    posts.push(JSON.parse(init.body));
    assert.equal(url,"/api/authoring");
    assert.equal(init.credentials,"same-origin");
    assert.equal(init.referrerPolicy,"same-origin");
    started?.();
    if (hold) await hold;
    return {ok:true,url:home+"api/authoring",data:reply};
  },
});
vm.runInContext(cut("const workerJobPanel =", "let checkpointPreflightRequest =")+
                cut("function recordTableScanner(", "function selectedRecordGrid(")+
                cut("function encodeWorkspace(", "function decodeWorkspace("),ctx);
ctx.FORMULA_LIMIT=256*1024;ctx.INPUT_LIMIT=512*1024;ctx.STUDIO_WORKSPACE_LIMIT=4*1024*1024;
const click=()=>prepare.handlers.click();
const save=()=>ready.handlers.click();
ctx.clearPreparedWorkerJob();
await save();
assert.deepEqual(posts,[]);assert.deepEqual(downloads,[]);
await click();
assert.equal(posts.length,1);
const body=posts[0], expected=JSON.stringify({format:"atomloom.studio.workspace",version:1,formula:source,inputs});
assert.equal(Object.keys(body).sort().join(","),"action,expected_plan,expected_workspace,id,max_attempts,workspace");
assert.equal(body.workspace,expected);
assert.equal(body.expected_workspace,createHash("sha256").update(expected).digest("hex"));
assert.equal(body.expected_plan,pin);
assert.equal(body.action,"prepare_workspace_job");
assert.equal(body.max_attempts,2);
assert.equal(downloads.length,0);
assert.match(status.textContent,/не поставлено в очередь и не запущено/);
save();
assert.deepEqual(downloads,[[job,"application/octet-stream","atomloom-worker-job.json"]]);
id.value="changed"; id.handlers.input(); save();
assert.equal(downloads.length,1);assert.equal(ready.hidden,true);
id.value="owned-job"; id.handlers.input();
for (const data of [
  {job,plan_sha256:"c".repeat(64),task_sha256:task},
  {job:job.replace('"schema":1','"schema":1,"schema":1'),plan_sha256:pin,task_sha256:task},
  {job:job.replace('"owned-job"','"wrong-id"'),plan_sha256:pin,task_sha256:task},
  {job:job.replace('"max_attempts":2','"max_attempts":1'),plan_sha256:pin,task_sha256:task},
]) {
  reply=data; await click(); save();
  assert.equal(ready.hidden,true); assert.equal(downloads.length,1);
}
reply={job,plan_sha256:pin,task_sha256:task};
for (const invalidate of [
  ()=>{ctx.inspectedPin=null;ctx.clearPreparedWorkerJob();},
  ()=>{panel.open=false;panel.handlers.toggle();},
  ()=>{id.value="changed-again";id.handlers.input();},
]) {
  let release;
  hold=new Promise(resolve=>{release=resolve;});
  const waitStart=new Promise(resolve=>{started=resolve;});
  const work=click(); await waitStart; invalidate(); release(); await work;
  save();assert.equal(ready.hidden,true);assert.equal(downloads.length,1);
  hold=null; started=null;ctx.inspectedPin=review;panel.open=true;id.value="owned-job";
}
await click();
assert.equal(ready.hidden,false);assert.equal(downloads.length,1);
assert(cut("function clearInspectedPin()", "function currentInspectedPin(").includes("clearPreparedWorkerJob();"));
assert(cut("function showInspectedPin(", 'el("studio-inspected-pin-copy")').includes("syncPreparedWorkerJob();"));
console.log("Worker job: exact pinned request, separate explicit download, stale/invalid result refusal, no auto run");
