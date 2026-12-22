"use strict";

const assert = require("node:assert/strict");
const fs = require("node:fs");
const path = require("node:path");
const vm = require("node:vm");

const asset = fs.readFileSync(path.join(__dirname,"../studio/assets/studio.js"),"utf8");
function slice(before, after) {
  const first=asset.indexOf(before), last=asset.indexOf(after,first+before.length);
  assert.ok(first>=0 && last>first);
  return asset.slice(first,last);
}
const bootstrap=slice("const SAMPLE_FORMULA =", "const el =");
const choose=slice("async function chooseExample(", "function refreshExampleHelp()");
const inventory=slice("  const available = [", "  const exampleTheme");
const routes=slice("  const exampleHashes = new Map(", "\n  function library()");
const id="normalized-source-reconcile";
const alternateId="snapshot-field-summary";
const old="kirov-two-card-replay";
const bundle="prometheus-snapshot-diff";
const input='{"records":[{"id":9223372036854775807}]}';
const descriptor={lazy:true,meta:{format:"loom",label:"Typed row review",kind:"Контроль · текст .loom",
  description:"For searching the exact local fixture",help:"Opening does not execute a formula."}};
const managedSource='loom 1;\nformula synthetic;';
const doc={
  [id]:descriptor,[alternateId]:descriptor,[old]:{lazy:true},
  [bundle]:{...descriptor,meta:{...descriptor.meta,format:"loom_bundle"}},
  "bad-format":{...descriptor,meta:{...descriptor.meta,format:"json"}},
  "bad-extra":{...descriptor,unexpected:true},
  "too-long":{lazy:true,meta:{...descriptor.meta,label:"ж".repeat(65)}},
  "int64":descriptor,
};
const picker={
  options:[{value:old},{value:"int64"}],value:"",
  append(node){this.options.push(node);},
};
const status={textContent:""};
const calls=[];
const liveModes=[];
let pending;
const editor={value:""};
const inputs={value:"",removeAttribute(){}};
const common={};
const shell={dataset:{}};
const ctx=vm.createContext({
  AbortController,Blob,status,shell,links:[],formula:editor,inputs,
  revision:0,exampleChoiceTicket:0,location:{hash:""},
  document:{
    getElementById(key) {
      if (key==="embedded-example-data") return {textContent:JSON.stringify(doc)};
      assert.equal(key,"builtin-example");
      return picker;
    },
    createElement(tag){assert.equal(tag,"option");return{};},
  },
  el(key){return key==="builtin-example"?picker:key==="inputs"?inputs:common;},
  fetch(url,options){
    calls.push([url,JSON.parse(options.body),options.credentials,options.redirect]);
    return new Promise(resolve=>{pending=body=>resolve({ok:true,json:async()=>body});});
  },
  form:{querySelector(){return {};}},
  cancelAuthoring(){},cancelCurrent(){},resetSampleBuilder(){},discardVisualUndo(){},
  clearReceiptInspection(){},setKirovMode(on){liveModes.push(on);},
  refreshKirovFormat(){},refreshExampleHelp(){},
  window:{confirm(){return true;},setTimeout(){return 1;},clearTimeout(){}},
});

async function main(){
  vm.runInContext(bootstrap+choose+inventory+routes,ctx);
  assert.deepEqual(picker.options.map(option=>option.value),[old,"int64",id,alternateId,bundle]);
  assert.equal(picker.options[2].textContent,descriptor.meta.label);
  assert.equal(vm.runInContext(`available.find(([key])=>key==="${id}")[3]`,ctx),descriptor.meta.description);
  assert.equal(vm.runInContext(`exampleHashes.get("#${id}")`,ctx),id);
  assert.equal(vm.runInContext(`exampleHashes.get("#${old}")`,ctx),old);
  // This mock roster omits both house workspaces. The full-roster route
  // and the matching aliases are also checked by smoke-studio-legacy-gallery-links.cjs.
  assert.equal(vm.runInContext('exampleHashes.get("#houses")',ctx),undefined);
  assert.equal(vm.runInContext('exampleHashes.get("#houses-prepared")',ctx),undefined);
  assert.equal(calls.length,0,"metadata caused eager fixture load or execution");
  ctx.location.hash="#"+id;
  vm.runInContext("route()",ctx);
  assert.equal(shell.dataset.view,"editor");
  const open=vm.runInContext(`chooseExample("${id}",false)`,ctx);
  assert.deepEqual(calls,[["/api/authoring",{action:"builtin_example",id},"same-origin","error"]]);
  assert.equal(editor.value,"");
  pending({id,formula:managedSource,inputs:input});
  assert.equal(await open,true);
  assert.equal(picker.value,id);
  assert.equal(editor.value,managedSource);
  assert.equal(inputs.value,input);
  assert.deepEqual(liveModes,[false]);
  assert.equal(calls.length,1,"opening ran a formula");
  const oldSource=editor.value;
  const wrong=vm.runInContext(`chooseExample("${alternateId}",false)`,ctx);
  pending({id:alternateId,formula:"loom bundle 1;",inputs:input});
  assert.equal(await wrong,false);
  assert.equal(editor.value,oldSource);
  const stale=vm.runInContext(`chooseExample("${alternateId}",false)`,ctx);
  editor.value="later user edit";
  ctx.revision++;
  pending({id:alternateId,formula:managedSource,inputs:"{}"});
  assert.equal(await stale,false);
  assert.equal(editor.value,"later user edit");
  assert.equal(inputs.value,input);
  const wrongFlat=vm.runInContext('chooseExample("'+bundle+'",false)',ctx);
  pending({id:bundle,formula:managedSource,inputs:input});
  assert.equal(await wrongFlat,false);
  assert.equal(editor.value,"later user edit");
  const rightBundle=vm.runInContext('chooseExample("'+bundle+'",false)',ctx);
  const bundleSource="loom bundle 1;";
  pending({id:bundle,formula:bundleSource,inputs:input});
  assert.equal(await rightBundle,true);
  assert.equal(editor.value,bundleSource);
  assert.equal(inputs.value,input);
  assert.equal(picker.value,bundle);
  assert.ok(calls.every(([url])=>url==="/api/authoring"));
  console.log("Managed Gallery picker/cards/deep links: bounded metadata, no autoplay, invalid/stale replies refused.");
}
main().catch(error=>{console.error(error);process.exitCode=1;});
