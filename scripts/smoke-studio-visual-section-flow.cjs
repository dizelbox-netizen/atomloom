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
 steps:[{id:"check",dependencies:[],direct_inputs:["request"]},{id:"guard",dependencies:["check"],direct_inputs:null}],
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
const panels=vm.runInContext("data.statements.map(visualSectionFlow(data,src,rows))",c);
assert(asset.includes("const flow = sectionFlow(row);"));
const [input,check,,answer,flag,opaque]=panels;
assert.equal(input.children[0].textContent,"Где используется");
input.open=true;input.events.toggle();
const uses=input.children[2].children;
assert.equal(uses.length,1);assert.equal(uses[0].children[0].children[0],"$steps.check");
assert.equal(uses[0].children[1]," → a: int64");
uses[0].children[0].events.click();
assert(rows.children[1].anchor.focused && rows.children[1].open);
check.open=true;check.events.toggle();
const linked=check.children[2].children;
assert.equal(linked.length,2);
assert.equal(linked[0].children[1]," · зависимость, порт не указан");
assert.equal(linked[1].children[1],"answer: int64");
linked[0].children[0].events.click();assert(rows.children[2].anchor.focused && !fake.anchor);
assert.equal(answer.children[1].children[0],"$steps.check");
assert.match(flag.textContent,/значение задано/);
assert.match(opaque.textContent,/не показан/);
assert(!JSON.stringify([flag,opaque]).includes("payload"));
rows.children[1].anchor.focused=false;
nav.value="";answer.children[1].events.click();assert(!rows.children[1].anchor.focused);nav.value=key;
c.visualTicket++;answer.children[1].events.click();assert(!rows.children[1].anchor.focused);c.visualTicket--;
c.visualTransformEpoch++;answer.children[1].events.click();assert(!rows.children[1].anchor.focused);c.visualTransformEpoch--;
vm.runInContext("clearVisualSectionFlow()",c);
assert(panels.every(p=>p.removed));answer.children[1].events.click();assert(!rows.children[1].anchor.focused);
assert(!JSON.stringify(panels).includes("do not display"));
console.log("PASS selected section dataflow: exact direct consumer/source, unlabelled ordering edge, literal/nested withheld, stale/navigation denied, no network");
