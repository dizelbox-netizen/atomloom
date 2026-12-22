"use strict";
const assert = require("node:assert/strict");
const fs = require("node:fs");
const vm = require("node:vm");
const [js, fixture] = process.argv.slice(2).map(path => fs.readFileSync(path,"utf8"));
const a = js.indexOf("function inspectedDirectCalls("), b = js.indexOf("function showFormulaInspector(",a);
let clicks=[], current=true, requested=[];
const env = vm.createContext({FORMULA_LIMIT:1<<20,isReceiptPin: x=>/^[a-f0-9]{64}$/.test(x),
  galleryFields:(x,keys)=>!!x&&typeof x==="object"&&!Array.isArray(x)&&Object.keys(x).sort().join(",")===keys,
  visualButton:(title,f)=>({title, f, isConnected:true}), el:()=>({hidden:false}), currentInspectedPin:()=>current,
  visualTransformEpoch:0, visualData:null, location:{hash:"#editor"}, revision:3,
  visualRequest:(...args)=>requested.push(args)});
vm.runInContext(js.slice(a,b)+";this.project=inspectedDirectCalls;this.appendJump=appendInspectedDirectCall",env);
const model=JSON.parse(fixture), id="saturate", target="local.document_readiness_round@1.0.0";
const graph={steps:model.entry.steps.map(s=>({id:s.id,operation:s.use,implementation:s.control?"control":"formula",control:s.control?.op})),
  control_targets:{[id]:[{role:"main",operation:target,iteration_limit:4}]}};
const source="loom bundle 1;", hash="a".repeat(64);
function projection(model,graph) {
  const rounds=new Map();
  const calls=env.project({bundle:true,hash,portable:JSON.stringify(model),graph},source,rounds);
  return {calls,rounds};
}
const {calls,rounds}=projection(model,graph);
assert.equal(rounds.size,1); assert.equal(rounds.get(id),target); assert(!calls.has(id));
for(const mutate of [
  (p,g)=>delete g.control_targets,
  (p,g)=>g.control_targets[id].push({...g.control_targets[id][0]}),
  (p,g)=>g.control_targets[id][0].role="then",
  (p,g)=>g.control_targets[id][0].iteration_limit=5,
  (p,g)=>delete p.definitions[target],
  (p,g)=>p.entry.steps.find(x=>x.id===id).control.iterations=65,
  (p,g)=>p.entry.steps.find(x=>x.id===id).control.op="parallel",
  (p,g)=>g.steps[0].id=id,
]) {
  const p=structuredClone(model), g=structuredClone(graph);
  mutate(p,g); assert.equal(projection(p,g).rounds.size,0);
}
env.appendJump({append: b=>clicks.push(b)},{id},{rounds,calls,source,hash,stamp:3});
assert.equal(requested.length,0); assert.equal(clicks.length,1); assert.match(clicks[0].title,/одного раунда/);
current=false; clicks[0].f(); assert.equal(requested.length,0);
current=true; clicks[0].f(); assert.equal(requested.length,1);
const [action, params, , options]=requested[0];
assert.equal(action,"visual_describe"); assert.equal(params.section,target);
assert.equal(options.trail[0].role,"main"); assert.equal(options.trail[0].label,"один раунд");
assert.equal(env.location.hash,"#compose");
console.log("Inspector ITERATE: exact authored round, explicit navigation only, stale and ambiguous cases refused.");
