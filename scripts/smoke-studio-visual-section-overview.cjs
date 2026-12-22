const fs=require("node:fs"),vm=require("node:vm"),assert=require("node:assert/strict");
const asset=fs.readFileSync(process.argv[2],"utf8");
function part(a,b){const x=asset.indexOf(a),y=asset.indexOf(b,x);assert(x>=0&&y>x);return asset.slice(x,y);}
class Tag {
  constructor(name,role,id){this.tag=name;this.dataset={role,name:id};this.children=[];this.events={};this.open=false;this.isConnected=true;}
  append(...xs){this.children.push(...xs);}
  setAttribute(){}
  addEventListener(k,f){this.events[k]=f;}
  querySelector(k){assert.equal(k,"summary");return this.anchor??=Object.assign(new Tag("summary"),{parentElement:this});}
  focus(){this.focused=true;}
  remove(){this.isConnected=false;this.removed=true;}
}
const key="local.trial@1.0.0", src="private literal not for panel", rows=new Tag("rows"), parent={open:true}, nav={value:key};
const data={section:key,sections:["",key],hash:"a".repeat(64),statements:[
 {role:"input",name:"request"},{role:"step",name:"check"},{role:"step",name:"guard"},
 {role:"output",name:"answer"},{role:"output",name:"flag"},{role:"output",name:"opaque"}
],graph:{inputs:{request:"int64"},outputs:{answer:"int64",flag:"bool",opaque:"object"},
 steps:[{id:"check",operation:"text.review@1.0.0",output:"int64",dependencies:[],direct_inputs:["request"]},{id:"guard",operation:"local.a@1.0.0",output:"object",control:"parallel",dependencies:["check"],direct_inputs:null}],
 control_targets:{guard:[{role:"main",operation:"local.a@1.0.0"},{role:"backup",operation:"local.b@1.0.0"}]},
 output_refs:{answer:"steps.check",flag:"",opaque:"steps.check.payload"},
 port_bindings:{check:[{port:"a",kind:"int64",ref:"inputs.request"},{port:"b",kind:"int64",literal:"do not display"}],
   guard:[{port:"ok",kind:"bool",literal:"never expose"}]}}};
for(const row of data.statements) rows.append(new Tag("details",row.role,row.name));
// Same name in another graph must not participate.
const fake=new Tag("details","step","guard");
const c={document:{createElement:x=>new Tag(x)},code:x=>String(x),kirovMode:false,data,src,rows,
  isReceiptPin:x=>typeof x==="string"&&/^[a-f0-9]{64}$/.test(x),el:x=>x==="compose-tools"?parent:nav,
  revision:1,visualTicket:2,visualTransformEpoch:3,location:{hash:"#compose"},visualData:data,formula:{value:src},
  fetch:()=>assert.fail("network call")};
vm.createContext(c);
vm.runInContext(asset.match(/^const STARTER_KINDS = .*;$/m)[0]+asset.match(/^const STARTER_ID = .*;$/m)[0]+
  part("function bindingReference(","function fillPorts(")+
  part("function focusInspectorAnchor(","// Only declared direct calls")+
  part("function isPortMap(","async function authoring(")+part("function definitionImportKey(","function reviewedDefinitionSections(")+
  part("let clearVisualSectionFlow =","function renderVisualBlocks("),c);
assert(asset.includes("const sectionOverview = sectionFlow.overview?.();"));
const panel=vm.runInContext("visualSectionFlow(data,src,rows).overview()",c);
assert.equal(panel.children.length,1);
assert.equal(panel.children[0].textContent,"Карта раздела: входы, шаги и выходы");
panel.open=true;panel.events.toggle();
const [,note,inputs,inputList,steps,stepList,outputs,outList]=panel.children;
assert.match(note.textContent,/не означает порядок выполнения/);
assert.equal(inputs.textContent,"Входы · 1");assert.equal(steps.textContent,"Шаги по схеме · 2");assert.equal(outputs.textContent,"Выходы · 3");
const [c1,c2]=stepList.children;
assert.deepEqual(c1.children.slice(1),[" · ","text.review@1.0.0"]);
assert.deepEqual(c2.children.slice(1,8),[" · ","PARALLEL"," · ","main: local.a@1.0.0"," · ","backup: local.b@1.0.0"," · зависит от: "]);
c2.children[8].events.click();assert(rows.children[1].open&&rows.children[1].anchor.focused);
outList.children[0].children[0].events.click();assert(rows.children[3].open&&rows.children[3].anchor.focused);
outList.children[0].children[2].events.click();assert(rows.children[1].anchor.focused);
assert.equal(outList.children[1].children[1]," · значение задано в формуле");
assert.equal(outList.children[2].children.length,1);
assert(!JSON.stringify(panel).includes("payload")&&!JSON.stringify(panel).includes("private literal"));
rows.children[1].anchor.focused=false;
nav.value="";c2.children[8].events.click();assert(!rows.children[1].anchor.focused);nav.value=key;
c.visualTransformEpoch++;c2.children[8].events.click();assert(!rows.children[1].anchor.focused);c.visualTransformEpoch--;
vm.runInContext("clearVisualSectionFlow()",c);assert(panel.removed);
c2.children[8].events.click();assert(!rows.children[1].anchor.focused);
console.log("PASS typed section overview, exact compiled control roles and dependency jumps, lazy, static, stale and no network");
