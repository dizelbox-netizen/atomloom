"use strict";
const assert=require("node:assert/strict"),fs=require("node:fs"),vm=require("node:vm"),path=require("node:path");
const source=fs.readFileSync(process.argv[2]??path.join(__dirname,"../studio/assets/studio.js"),"utf8");
const a=source.indexOf("function newParallelBranchEvidence"),b=source.indexOf("function renderPreviewCompletion",a);
assert(a>=0&&b>a);
class Node {
 constructor(tag){this.tag=tag;this.nodes=[];this.textContent="";this.hidden=false;}
 append(...nodes){this.nodes.push(...nodes);}
 replaceChildren(...nodes){this.nodes=nodes;}
 text(){return this.textContent+this.nodes.map(n=>n instanceof Node?n.text():String(n)).join("");}
}
const elements=new Map();
const context=vm.createContext({document:{createElement:t=>new Node(t)},code:s=>{const x=new Node("code");x.textContent=s;return x;},
 el:s=>{if(!elements.has(s))elements.set(s,new Node(s));return elements.get(s);},
 setLivePreviewStatus:()=>{},TextDecoder,REQUEST_LIMIT:1<<20,revision:1});
vm.runInContext(source.slice(a,b)+";Object.assign(globalThis,{newParallelBranchEvidence,acceptParallelBranchEvent,finishParallelBranchEvidence,renderParallelBranchEvidence,parallelIntervalsOverlap,readLivePreview});",context);
const run="a".repeat(32),steps=[{id:"pair",control:"parallel",implementation:"control",output:"object"}];
const begin={type:"parallel_trace_begin",run_id:run};
const group={type:"parallel_group",run_id:run,seq:1,group:1,path:["pair"],branches:["alt","main"]};
const start=(seq,branch,ns,group=1)=>({type:"parallel_start",run_id:run,seq,group,branch,ns});
const end=(seq,branch,ns,group=1)=>({type:"parallel_end",run_id:run,seq,group,branch,ns,ok:true});
const overlapping=[begin,group,start(2,"alt",0),start(3,"main",2),end(4,"alt",4),end(5,"main",8)];
const touching=[begin,group,start(2,"alt",0),end(3,"alt",4),start(4,"main",4),end(5,"main",8)];
const receipt={run_id:run,events:5,complete:true,truncated:false};
function model(events,terminal=receipt,success=true,root=steps){
 const s=context.newParallelBranchEvidence();
 for(const e of events)context.acceptParallelBranchEvent(s,e);
 context.finishParallelBranchEvidence(s,terminal,success,root);
 context.renderParallelBranchEvidence(s);
 return s;
}
const text=()=>elements.get("live-parallel-groups").text()+" "+elements.get("live-parallel-status").text();
assert(model(overlapping).terminal.complete);
assert(text().includes("Фактически пересекались: 1 из 1 пар"));
assert(model(touching).terminal.complete);
assert(text().includes("Фактического пересечения времени ветвей не было"));
assert.equal(context.parallelIntervalsOverlap({start:0,end:4},{start:4,end:8}),false);
assert.equal(context.parallelIntervalsOverlap({start:0,end:4},{start:5,end:8}),false);
assert.equal(context.parallelIntervalsOverlap({start:0,end:4},{start:2,end:8}),true);
for(const [events,r,success] of [
 [overlapping.slice(0,-1),{...receipt,events:4},true],
 [touching,{...receipt,complete:false,truncated:true},true],
 [overlapping,receipt,false],
 [overlapping,{...receipt,run_id:"b".repeat(32)},true],
 [overlapping,{...receipt,events:6},true],
 [[...overlapping,start(6,"alt",9)],{...receipt,events:6},true],
 [[...overlapping.slice(0,3),start(3,"main",0-1),...overlapping.slice(4)],receipt,true],
 [[begin,group,{...start(2,"alt",0),run_id:"b".repeat(32)},...overlapping.slice(3)],receipt,true],
 [[begin,{...group,path:["secret-input-digest","x"],branches:["alt","main"]},...overlapping.slice(2)],receipt,true],
 [[begin,{...group,branches:["main","alt"]},...overlapping.slice(2)],receipt,true],
 [[begin,{...group,["branches,group"]:1},...overlapping.slice(2)],receipt,true],
]){
 const s=model(events,r,success);
 assert.equal(s.terminal.complete,false);
 assert(!text().includes("Фактического пересечения времени ветвей не было")&&!text().includes("Фактически пересекались:"));
}
const nested=[
 begin,group,start(2,"alt",0),
 {type:"parallel_group",run_id:run,seq:3,group:2,parent_group:1,parent_branch:"alt",path:["pair","inner"],branches:["alt","main"]},
 start(4,"alt",1,2),end(5,"alt",2,2),start(6,"main",2,2),end(7,"main",3,2),end(8,"alt",4),
 start(9,"main",4),end(10,"main",8)
];
assert(model(nested,{...receipt,events:10}).terminal.complete);
assert(text().includes("внутри ветви alt (#1)"));
const wrongNested=nested.map((x,i)=>i===3?{...x,parent_branch:"main"}:x);
assert(!model(wrongNested,{...receipt,events:10}).terminal.complete);
const result={hash:"p",outputs:'{"x":7}',graph:{steps}};
const completed={type:"completed",id:"pair",state:"completed",output_kind:"object"};
const terminal={type:"result",result,truncated:false,parallel_trace:receipt};
function response(events){
 const encoder=new TextEncoder();
 let i=0;
 return {ok:true,headers:{get:()=> "application/x-ndjson; charset=utf-8"},body:{getReader:()=>({
   read:async()=>i<events.length?{value:encoder.encode(JSON.stringify(events[i++])+"\n"),done:false}:{done:true},
   cancel:async()=>{},releaseLock:()=>{}
 })}};
}
(async()=>{
 let live=await context.readLivePreview(response([...overlapping,completed,terminal]),1,false,true);
 assert.deepEqual(JSON.parse(JSON.stringify(live.result)),result);
 assert(live.branchEvidence.terminal.complete);
 // Invalid optional branch metadata must not displace a usable ordinary result.
 live=await context.readLivePreview(response([...overlapping.slice(0,3),{...start(3,"main",2),run_id:"b".repeat(32)},...overlapping.slice(4),completed,terminal]),1,false,true);
 assert.deepEqual(JSON.parse(JSON.stringify(live.result)),result);
 assert(!live.branchEvidence.terminal.complete);
 // Missing terminal is not a successful result and residual view is unknown.
 await assert.rejects(()=>context.readLivePreview(response(overlapping),1,false,true),/Incomplete live preview/);
 assert(text().includes("Пересечение неизвестно"));
 // A late stream with a different editor revision is ignored.
 context.revision=2;
 const before=text();
 assert.equal(await context.readLivePreview(response([...overlapping,completed,terminal]),1,false,true),null);
 assert.equal(text(),before);
 assert(source.includes('...(streaming && {parallel_trace:"branches_v1"})'));
 assert(source.includes("readLivePreview(response, requestRevision, false, true)"));
 console.log("parallel trace UI: same-run exact overlap/touching/no overlap, nested IDs, partial/failed/invalid/truncated/stale unknown, ordinary result preserved; no extra requests.");
})().catch(e=>{console.error(e);process.exitCode=1;});
