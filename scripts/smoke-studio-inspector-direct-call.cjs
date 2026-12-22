"use strict";
const assert=require("node:assert/strict"),fs=require("node:fs"),vm=require("node:vm"),path=require("node:path");
const js=fs.readFileSync(process.argv[2]??path.join(__dirname,"../studio/assets/studio.js"),"utf8");
const workspace=JSON.parse(fs.readFileSync(process.argv[3]??path.join(__dirname,"../examples/compare-saved-freebusy/AtomLoom-Saved-FreeBusy-Compare-Workspace.json"),"utf8"));
const portable=fs.readFileSync(process.argv[4],"utf8");
const plan="7e016550af722ba08ef1cf8746acff77dd27d3754b65cfd24bd03a226ae78b33";
const rows=JSON.parse(portable).entry.steps;
const steps=rows.map(s=>({id:s.id,implementation:s.id==="left"||s.id==="right"?"formula":"native",operation:s.use}));
const receipt={bundle:true,hash:plan,portable,graph:{steps}};
const context=vm.createContext({galleryFields:(o,k)=>Object.keys(o).sort().join(",")===k,FORMULA_LIMIT:256*1024,isReceiptPin:x=>typeof x==="string"&&/^[0-9a-f]{64}$/.test(x)});
const realCurrent=js.slice(js.indexOf("function currentInspectedPin("),js.indexOf("function showInspectedPin"));
vm.runInContext(realCurrent,context);
const a=js.indexOf("function inspectedDirectCalls("),b=js.indexOf("function showFormulaInspector(",a);
vm.runInContext(js.slice(a,b)+";globalThis.project=inspectedDirectCalls;",context);
const actual=[...context.project(receipt,workspace.formula)];
assert.equal(JSON.stringify(actual),JSON.stringify([["left","local.blocking_declarations@1.0.0"],["right","local.blocking_declarations@1.0.0"]]));
for (const bad of [null,{...receipt,bundle:false},{...receipt,hash:"bad"}, {...receipt,portable:"{}"}, {...receipt,portable:"{"}])
 assert.equal(context.project(bad,workspace.formula).size,0);
assert.equal(context.project(receipt,portable).size,0);
const operation=steps[0].operation;
const change=(data,f)=>{const wire=JSON.parse(data.portable);f(wire);return {...data,portable:JSON.stringify(wire)};};
for (const malformed of [
 change(receipt,p=>delete p.definitions[operation]),
 change(receipt,p=>p.definitions[operation]=[]),
 change(receipt,p=>p.entry.steps[0].use="local.fake@1.0.0"),
 {...receipt,graph:{steps:steps.map(s=>({...s,control:"iterate"}))}},
 {...receipt,graph:{steps:steps.map(s=>({...s,implementation:"native"}))}},
])assert(!context.project(malformed,workspace.formula).has("left"));
const buttonList=[],calls=[],state={hidden:false};
Object.assign(context,{el:()=>state,formula:{value:workspace.formula},location:{hash:"#editor"},inputs:{value:workspace.inputs},revision:7,inspectedPinRouteEpoch:3,kirovMode:false,visualTransformEpoch:10,visualData:null,
 visualButton:(label,click)=>({label,click,isConnected:true}),visualRequest:(...args)=>calls.push(args)});
const holder={append:x=>buttonList.push(x)};
const invoke=vm.runInContext("appendInspectedDirectCall",context);
const inspection={calls:context.project(receipt,workspace.formula),stamp:7,source:workspace.formula, inputs:workspace.inputs,route:"#editor",routeEpoch:3,hash:plan};
invoke(holder,steps[0],inspection);invoke(holder,steps[2],inspection);assert.equal(buttonList.length,1);
assert.equal(calls.length,0);assert.equal(context.location.hash,"#editor");
context.revision=8;buttonList[0].click();assert.equal(calls.length,0);
context.revision=7;state.hidden=true;buttonList[0].click();assert.equal(calls.length,0);state.hidden=false;
context.location.hash="#elsewhere";buttonList[0].click();assert.equal(calls.length,0);
context.location.hash="#editor";buttonList[0].click();assert.equal(calls.length,1);assert.equal(context.location.hash,"#compose");
const [action,fields,raw,navigation]=calls[0];
assert.equal(action,"visual_describe");assert.equal(JSON.stringify(fields),JSON.stringify({section:operation}));
assert.equal(raw,"");assert.equal(navigation.trail[0].step,"left");assert.equal(navigation.trail[0].hash,plan);
assert(navigation.current());context.visualTransformEpoch++;assert(!navigation.current());
assert(js.includes('navigation.current && !navigation.current()'));
assert(js.includes('!data.sections.includes(navigation.inspectorTarget)'));
console.log("Studio direct Inspector call: exact native portable membership, no native/control link, inert until click, source/revision/route guard.");
