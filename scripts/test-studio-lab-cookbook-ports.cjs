"use strict";
// Read-only asset validation and table projection; no DOM, network, or run.
const assert=require("node:assert/strict"),fs=require("node:fs");
const path=require("node:path");
const asset=process.argv[2]||path.join(__dirname,"../studio/assets/lab-cookbook-data.json");
const {validateDocument,bindingRows}=require("../studio/assets/lab-cookbook.js");
const doc=JSON.parse(fs.readFileSync(asset,"utf8"));assert.equal(validateDocument(doc),doc);
let count=0,refs=0,lits=0,transforms=0,asserts=0;
for(const lab of doc.labs)for(const sec of lab.sections)for(const t of sec.steps){
  const rows=bindingRows(t);
  assert.equal(rows.length,Object.keys(t.with).length);
  for(const [port,expected,mode,expression,source,target] of rows){
    count++;const b=t.with[port];
    assert.equal(expected,b.expected_type);
    if(mode==="ссылка"){refs++;assert.equal(expression,b.ref);assert.equal(source,b.source_type);}
    else{lits++;assert.equal(mode,"литерал");assert.equal(expression,b.literal);assert.equal(source,"JSON: "+b.literal_type);}
    if(t.control?.op==="transform"&&port==="items"){transforms++;assert.equal(expected,"records");assert.equal(target,"item · object");}
    else if(t.control?.op==="assert"&&port==="when"){asserts++;assert.equal(expected,"bool");assert.equal(target,"Условие управления");}
    else assert.equal(target,port+" · "+expected);
  }
}
assert.deepEqual([count,refs,lits,transforms,asserts],[1268,837,431,9,18]);
function reject(change){const candidate=JSON.parse(JSON.stringify(doc));change(candidate);assert.throws(()=>validateDocument(candidate));}
function pick(d,predicate){for(const l of d.labs)for(const s of l.sections)for(const t of s.steps)for(const [k,b] of Object.entries(t.with))if(predicate(t,k,b))return b;throw Error("missing test binding");}
reject(d=>delete pick(d,(t,k,b)=>b.ref).expected_type);
reject(d=>pick(d,(t,k,b)=>b.ref).source_type="null");
reject(d=>pick(d,(t,k,b)=>b.ref).ref="steps.nonexistent");
reject(d=>pick(d,(t,k,b)=>b.literal).literal_type="records");
reject(d=>pick(d,(t,k,b)=>t.control?.op==="transform"&&k==="items").target_port="items");
reject(d=>pick(d,(t,k,b)=>t.control?.op==="assert"&&k==="when").target_port="when");
reject(d=>{d.labs[0].sections[0].steps[0].control={op:"unknown"};});
console.log("PASS Cookbook typed row projection, 1268 bindings, 7 invalid metadata refusals");
