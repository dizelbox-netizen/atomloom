const fs=require("node:fs"),vm=require("node:vm"),assert=require("node:assert/strict");
const asset=fs.readFileSync(process.argv[2],"utf8");
function part(a,b){const x=asset.indexOf(a),y=asset.indexOf(b,x);assert(x>=0&&y>x);return asset.slice(x,y);}
class Tag {
  constructor(name){this.name=name;this.children=[];this.events={};this.dataset={};this.value="";this.text="";this.classList={toggle(){}};}
  append(...xs){this.children.push(...xs);}
  replaceChildren(){this.children.length=0;}
  remove(){this.removed=true;}
  querySelector(s){return s==="[data-output-completion]"?this.children.find(t=>t.dataset?.outputCompletion===""):null;}
  setAttribute(){}
  addEventListener(k,f){this.events[k]=f;}
  set textContent(v){this.text=v;this.children.length=0;}
  get textContent(){return this.text;}
}
const nodes=new Map(),el=name=>nodes.get(name)??(nodes.set(name,new Tag(name)),nodes.get(name));
const events={}, focuses=[];
const graph={inputs:{outside:"int64"},outputs:{result:"object",other:"bool",literal:"string",passthrough:"int64",unknown:"bool"},
 output_refs:{result:"steps.caller",other:"steps.flag",literal:"",passthrough:"inputs.outside",unknown:"steps.caller.child"},
 steps:[
 {id:"flag",implementation:"native",output:"bool",direct_inputs:null,dependencies:[]},
 {id:"caller",implementation:"formula",output:"object",direct_inputs:["outside"],dependencies:["flag"]},
 ]};
const traced={scope:"top_level",steps:[{id:"flag",state:"completed",output_kind:"bool"},{id:"caller",state:"completed",output_kind:"object"}]};
const c={document:{createElement:n=>new Tag(n)},window:{addEventListener:(k,f)=>events[k]=f},el,graph,traced,revision:7,
  traceGraph:null,traceOutputCompletion:null,addOption:()=>{},code:String,
  renderCompletedGraphLinks:()=>{},clearInspectorRunContext:()=>{},
  focusGraphRow:(id,step)=>focuses.push([id,step]),fetch:()=>assert.fail("network request")};
vm.createContext(c);
vm.runInContext(asset.match(/^const STARTER_KINDS = .*;$/m)[0]+asset.match(/^const STARTER_ID = .*;$/m)[0]+
  part("function bindingReference(","function fillPorts(")+part("function setupTrace(","function clearRecordPreview(")+
  part("function renderPreviewCompletion(","function renderCompletedGraphLinks("),c);
const run=s=>vm.runInContext(s,c);
assert(asset.includes("execute && allowPlainText && !kirovMode && currentInspectorRunTicket(runContextTicket)"));
assert(asset.includes("if (open && kinds)"));
assert(asset.includes("completion = {graph:data.graph,revision,ticket:runContextTicket,kinds};"));
assert(asset.includes("traceOutputCompletion = completion;"));
assert(part("function clearResult()","function settlePreviewRequest()").includes("traceOutputCompletion = null;"));
const pick=(name)=>{const e=el("output-trace");e.value=name;e.events.change({currentTarget:e});return el("output-trace-status").children[0];};
run("setupTrace(graph)");
assert.equal(pick("result"),undefined);
run("traceOutputCompletion={graph,revision,kinds:renderPreviewCompletion(traced,graph.steps)};");
const witness=pick("result");
assert.match(witness.children[0],/В этом запуске/);
assert.match(witness.children[2],/Внутренние шаги и выбор ветви не подтверждены/);
assert.deepEqual(witness.children[1].children,["$steps.caller"]);
witness.children[1].events.click();assert.deepEqual(focuses,[["graph-steps","caller"]]);
const simple=pick("other");assert.equal(simple.children[2],".");
for(const name of ["literal","passthrough","unknown",""]) assert.equal(pick(name),undefined);
witness.children[1].events.click();assert.equal(focuses.length,1);
pick("result");events.hashchange();assert(witness!==el("output-trace-status").children[0]);
assert.equal(pick("result"),undefined);
for (const bad of [
  {...traced,scope:"nested"}, {...traced,steps:[traced.steps[0],traced.steps[0]]},
  {...traced,steps:[traced.steps[0],{...traced.steps[1],output_kind:"bool"}]},
  {...traced,steps:[traced.steps[0]]}
]){
  c.bad=bad;assert(!run("renderPreviewCompletion(bad,graph.steps)"));
}
run("traceOutputCompletion={graph,revision,kinds:renderPreviewCompletion(traced,graph.steps)};revision++;");
assert.equal(pick("result"),undefined);
run("setupTrace({...graph})");
assert.equal(pick("result"),undefined);
console.log("PASS selected output completed direct producer; static-only, exact kinds, no child/branch claim, invalid/stale withheld, zero network");
