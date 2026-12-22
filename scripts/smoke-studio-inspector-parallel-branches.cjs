"use strict";
const assert = require("node:assert/strict");
const fs = require("node:fs");
const vm = require("node:vm");
const [js, fixture] = process.argv.slice(2).map(path => fs.readFileSync(path,"utf8"));
const a = js.indexOf("function inspectedDirectCalls("), b = js.indexOf("function showFormulaInspector(",a);
const da = js.indexOf("function eligibleParallelDetail("), db = js.indexOf("function nestedDetailPayload(",da);
assert(da >= 0 && db > da);
let clicks=[], current=true, requested=[];
const env = vm.createContext({FORMULA_LIMIT:1<<20,isReceiptPin: x=>/^[a-f0-9]{64}$/.test(x),
  galleryFields:(x,keys)=>!!x&&typeof x==="object"&&!Array.isArray(x)&&Object.keys(x).sort().join(",")===keys,
  visualButton:(title,f)=>({title, f, isConnected:true}), el:()=>({hidden:false}), currentInspectedPin:()=>current,
  visualTransformEpoch:0, visualData:null, location:{hash:"#editor"}, revision:3,
  visualRequest:(...args)=>requested.push(args)});
vm.runInContext(js.slice(da,db)+js.slice(a,b)+";this.project=inspectedDirectCalls;this.appendJump=appendInspectedDirectCall",env);

const model=JSON.parse(fixture), id="sources";
const A="local.walk_source_a@1.0.0", B="local.walk_source_b@1.0.0";
const graph={steps:model.entry.steps.map(s=>({id:s.id,operation:s.use,implementation:s.control?"control":"formula",control:s.control?.op})),
  control_targets:{[id]:[{role:"main",operation:A},{role:"source_b",operation:B}]}};
const source="loom bundle 1;", hash="a".repeat(64);
function projection(model,graph) {
  const branches=new Map();
  const calls=env.project({bundle:true,hash,portable:JSON.stringify(model),graph},source,new Map(),branches);
  return {calls,branches};
}
const readable=(m,g)=>JSON.parse(JSON.stringify(projection(m,g).branches.get(id)??[]));
assert.deepEqual(readable(model,graph),[{role:"main",operation:A},{role:"source_b",operation:B}]);
for(const mutate of [
  (p,g)=>delete g.control_targets,
  (p,g)=>g.control_targets[id].pop(),
  (p,g)=>g.control_targets[id].push({role:"extra",operation:A}),
  (p,g)=>g.control_targets[id][1].role="main",
  (p,g)=>g.control_targets[id][0].operation=B,
  (p,g)=>g.control_targets[id][0].iteration_limit=2,
  (p,g)=>p.entry.steps.find(x=>x.id===id).control.workers=129,
  (p,g)=>p.entry.steps.find(x=>x.id===id).control.workers=1.5,
  (p,g)=>p.entry.steps.find(x=>x.id===id).control.cases.main=A,
  (p,g)=>p.definitions[B]=null,
]) {
  const p=structuredClone(model), g=structuredClone(graph);
  mutate(p,g); assert.deepEqual(readable(p,g),[]);
}
const edited=(target)=>{
  const p=structuredClone(model), g=structuredClone(graph);
  p.entry.steps.find(x=>x.id===id).control.cases.source_b=target;
  g.control_targets[id][1].operation=target;
  return [p,g];
};
assert.deepEqual(readable(...edited("object.get_object@1.0.0")),[{role:"main",operation:A}]);
const pair=edited(A);
const {calls,branches}=projection(...pair);
assert.deepEqual(readable(...pair),[{role:"main",operation:A},{role:"source_b",operation:A}]);
const append = (parallelTargets, holder=clicks) => env.appendJump({append:b=>holder.push(b)},
  {id,control:"parallel",implementation:"control"},{branches,calls,source,hash,stamp:3,parallelTargets});
append(pair[1].control_targets);
assert.equal(requested.length,0); assert.equal(clicks.length,2);
assert.match(clicks[0].title,/объявленную ветвь main/); assert.match(clicks[1].title,/объявленную ветвь source_b/);
current=false; clicks[0].f(); assert.equal(requested.length,0);
current=true; clicks[1].f(); assert.equal(requested.length,1);
const [action, params, , options]=requested[0];
assert.equal(action,"visual_describe"); assert.equal(params.section,A);
assert.equal(options.trail[0].role,"source_b"); assert.equal(options.trail[0].label,"ветвь source_b");
assert.equal(env.location.hash,"#compose");
assert.equal(options.trail[0].control,"parallel");
assert.equal(options.trail[0].parallelDetail,true);
const withoutOffer=[];
append(undefined,withoutOffer);
assert.equal(withoutOffer.length,2);
withoutOffer[1].f();
assert.equal(requested.length,2);
assert.equal(requested[1][0],"visual_describe");
assert.equal(requested[1][3].trail[0].parallelDetail,false);
console.log("Inspector PARALLEL: exact all-branch agreement, local-only links, distinct roles, passive explicit describe, compiled detail eligibility and missing-offer refusal.");
