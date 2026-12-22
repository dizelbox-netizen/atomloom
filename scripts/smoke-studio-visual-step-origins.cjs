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
 {role:"input",name:"request"},{role:"step",name:"check"},{role:"step",name:"guard"},{role:"step",name:"finish"},
 {role:"output",name:"answer"},{role:"output",name:"flag"},{role:"output",name:"opaque"}
],graph:{inputs:{request:"int64"},outputs:{answer:"int64",flag:"bool",opaque:"object"},
 steps:[{id:"check",dependencies:[],direct_inputs:["request"]},{id:"guard",dependencies:["check"],direct_inputs:null},
 {id:"finish",dependencies:["check","check","guard"],direct_inputs:null}],
 output_refs:{answer:"steps.check",flag:"",opaque:"steps.check.payload"},
 port_bindings:{check:[{port:"a",kind:"int64",ref:"inputs.request"},{port:"b",kind:"int64",literal:"do not display"}],
   guard:[{port:"ok",kind:"bool",literal:"never expose"}],finish:[{port:"value",kind:"object",ref:"steps.check"},
 {port:"unknown",kind:"object",ref:"steps.check.payload"}]}}};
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
const get=(name)=>vm.runInContext("visualSectionFlow(data,src,rows).origins(data.statements.find(r=>r.name==="+JSON.stringify(name)+"))",c);
assert(asset.includes("const origins = sectionFlow.origins?.(row);"));
const first=get("check");
assert.equal(first.children[0].textContent,"Откуда шаг получает данные");assert.equal(first.children.length,1);
first.open=true;first.events.toggle();
assert.match(first.children[1].textContent,/не результат запуска/);
const [request,fixed]=first.children[2].children;
assert.equal(request.children[0],"a: int64");
request.children[2].events.click();assert(rows.children[0].anchor.focused);
assert.equal(fixed.children[2],"Значение задано в формуле");
assert(!JSON.stringify(first).includes("do not display"));
assert(get("answer")===null);
const finish=get("finish");finish.open=true;finish.events.toggle();
const [check,unknown,guard]=finish.children[2].children;
assert.equal(finish.children[2].children.length,3);
assert.match(finish.children[1].textContent,/Часть связей/);
assert.equal(unknown.children[2],"Источник в этом разделе не показан");
assert.equal(guard.children[0],"Зависимость без указанного порта: ");
check.children[2].events.click();guard.children[1].events.click();
assert(rows.children[1].anchor.focused && rows.children[2].anchor.focused && !fake.anchor);
rows.children[1].anchor.focused=false;
for(const state of ["section","source","closed","route"]){
  const section=nav.value, value=c.formula.value, open=parent.open, route=c.location.hash;
  if(state==="section") nav.value="";
  if(state==="source") c.formula.value="changed";
  if(state==="closed") parent.open=false;
  if(state==="route") c.location.hash="#editor";
  check.children[2].events.click();assert(!rows.children[1].anchor.focused);
  nav.value=section;c.formula.value=value;parent.open=open;c.location.hash=route;
}
vm.runInContext("clearVisualSectionFlow()",c);
assert(finish.removed);check.children[2].events.click();assert(!rows.children[1].anchor.focused);
data.graph.port_bindings.finish=Array.from({length:25},(_,i)=>({port:"value"+i,kind:"int64"}));
const bounded=get("finish");bounded.open=true;bounded.events.toggle();
assert.match(bounded.children[1].textContent,/первые 24 из 27/);assert.equal(bounded.children[2].children.length,24);
assert(!JSON.stringify([first,finish,bounded]).includes("payload"));
console.log("PASS current-section incoming typed bindings, no inferred nested ref/literal/explicit AFTER, bounded output, stale links, zero requests");
