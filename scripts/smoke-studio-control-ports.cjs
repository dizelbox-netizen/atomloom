const fs=require("node:fs"),vm=require("node:vm"),assert=require("node:assert/strict");
const source=fs.readFileSync(process.argv[2],"utf8"),part=(a,b)=>{
  const x=source.indexOf(a),y=source.indexOf(b,x);assert(x>=0&&y>x);return source.slice(x,y);
};
class Node {
  constructor(){this.children=[];this.events={};this.open=false;this.isConnected=true;}
  append(...args){this.children.push(...args);}
  addEventListener(k,f){this.events[k]=f;}
}
const a="local.first@1.0.0",b="local.second@1.0.0", section="local.caller@1.0.0";
const step={id:"choose",control:"if",effect:"pure",output:"object"};
const row={role:"step",name:"choose",sections:[a,b]};
const item=(role,operation,outputs)=>({role,operation,outputs,inputs:{n:"int64"},plan_sha256:"b".repeat(64)});
const data={section,sections:["",a,b,section],hash:"c".repeat(64),
  graph:{control_targets:{choose:[{role:"main",operation:a},{role:"else",operation:b}]}},
  control_port_contracts:{choose:[item("main",a,{count:"int64"}),item("else",b,{note:"string"})]}};
const nav={value:section},panel={open:true};
const ctx={document:{createElement:()=>new Node()},code:String,step,row,data,src:"synthetic source",
  el:k=>k==="compose-tools"?panel:nav,kirovMode:false,formula:{value:"synthetic source"},visualData:data,
  location:{hash:"#compose"},revision:1,visualTicket:2,visualTransformEpoch:3,fetch:()=>assert.fail("network"),
  isReceiptPin:x=>typeof x==="string"&&/^[0-9a-f]{64}$/.test(x)};
vm.createContext(ctx);
vm.runInContext(source.match(/^const STARTER_KINDS = .*;$/m)[0]+source.match(/^const STARTER_ID = .*;$/m)[0]+
  part("function galleryFields(","function galleryText(")+part("function isPortMap(","async function authoring(")+
  part("function definitionImportKey(","function reviewedDefinitionSections(")+part("function visualCallRole(","function renderVisualCallTrail(")+
  part("function visualControlPortContracts(","function renderVisualBlocks("),ctx);
assert(source.includes("const branchPorts = visualControlPortContracts(data,row,graphStep,describedSource);"));
const run=(s="visualControlPortContracts(data,row,step,src)")=>vm.runInContext(s,ctx);
const view=run();
assert.equal(view.children[0].textContent,"Контракты ветвей · IF");assert.equal(view.children.length,1);
view.open=true;view.events.toggle();
assert.match(view.children[1].textContent,/Возможные ветви/);
assert.deepEqual(view.children[2].children.map(li=>li.children.join("")),[
 "тогда: local.first@1.0.0 | Входы: n · int64 | Выходы: count · int64",
 "иначе: local.second@1.0.0 | Входы: n · int64 | Выходы: note · string"
]);
assert.equal(run('visualControlPortContracts(data,row,{...step,effect:"read"},src)'),null);
assert.equal(run('visualControlPortContracts(data,{...row,sections:[]},step,src)'),null);
let backup=data.control_port_contracts.choose[1];
data.control_port_contracts.choose[1]={...backup,role:"main"};
assert.equal(run(),null);
data.control_port_contracts.choose[1]={...backup,outputs:{note:"leaked value"}};
assert.equal(run(),null);
data.control_port_contracts.choose[1]={...backup,secret:"leaked"};
assert.equal(run(),null);
data.control_port_contracts.choose[1]=backup;
const stale=run();stale.open=true;nav.value="";stale.events.toggle();assert.equal(stale.children.length,1);
nav.value=section;ctx.visualTransformEpoch++;stale.events.toggle();assert.equal(stale.children.length,1);
const active=run();active.open=true;active.events.toggle();assert.equal(active.children.length,3);
data.control_port_contracts.choose[1]={...backup,role:"other"};
data.graph.control_targets.choose[1].role="other";
step.control="parallel";
const parallel=run();parallel.open=true;parallel.events.toggle();
assert.equal(parallel.children[0].textContent,"Контракты ветвей · PARALLEL");
assert.match(parallel.children[2].children[1].children.join(""),/^other: /);
console.log("PASS local branch roles, exact typed maps, malformed/mismatched/unsupported or stale withheld, no new request");
