const assert=require("node:assert/strict");
const vm=require("node:vm"), fs=require("node:fs");
const source=fs.readFileSync(process.argv[2] ?? "studio/assets/studio.js","utf8");
function node(tag) {
 return {tag,children:[],listeners:{},append(...x){this.children.push(...x);},addEventListener(k,f){this.listeners[k]=f;}};
}
const c={document:{createElement:node},code:x=>({tag:"code",textContent:x}),
 STARTER_ID:/^[A-Za-z][A-Za-z0-9_-]{0,63}$/,STARTER_KINDS:["records","int64","string"]};
vm.createContext(c);
vm.runInContext(source.slice(source.indexOf("function bindingReference("),source.indexOf("function bindingJump(")) +
 source.slice(source.indexOf("function inspectorUsageIndex("),source.indexOf("function showFormulaInspector(")),c);
const bindings=(port,ref)=>({port,kind:"records",ref});
const graph={
 inputs:{rows:"records",quiet:"records"},steps:[
 {id:"seed",dependencies:[],direct_inputs:["rows"]},
 {id:"fan",dependencies:["seed"],direct_inputs:null},
 {id:"guard",dependencies:["seed"],direct_inputs:null,control:"map",plans:[{id:"seed"}]},
 ],port_bindings:{seed:[bindings("rows","inputs.rows")],fan:[bindings("rows","steps.seed"),bindings("more","steps.seed")],
 guard:[{port:"rows",kind:"records"}]},
 outputs:{a:"records",b:"records",original:"records",literal:"string"},
 output_refs:{a:"steps.fan",b:"steps.fan",original:"inputs.rows",literal:""}};
const result=c.inspectorUsageIndex(graph);
const array=(x,key)=>JSON.parse(JSON.stringify(x.index.get(key)));
assert.equal(result.partial,false);
for(const invalid of [undefined, "invalid", [42]]) {
 const broken=structuredClone(graph);
 if(invalid===undefined) delete broken.steps[1].direct_inputs;
 else broken.steps[1].direct_inputs=invalid;
 assert.equal(c.inspectorUsageIndex(broken).partial,true);
}
assert.deepEqual(array(result,"steps.seed"),[
 {type:"port",step:"fan",port:"rows",kind:"records"},{type:"port",step:"fan",port:"more",kind:"records"},
 {type:"dependency",step:"guard"}
]);
assert.deepEqual(array(result,"steps.fan"),[{type:"output",name:"a",kind:"records"},{type:"output",name:"b",kind:"records"}]);
assert.deepEqual(array(result,"inputs.rows"),[{type:"port",step:"seed",port:"rows",kind:"records"},{type:"output",name:"original",kind:"records"}]);
assert.equal(c.inspectorUsageIndex({...graph,steps:[...graph.steps,{id:"seed"}]}),null);
const nested=c.inspectorUsageIndex({inputs:{},steps:[{id:"seed",dependencies:[],direct_inputs:[]}],outputs:{},output_refs:{},port_bindings:{}});
assert.deepEqual(array(nested,"steps.seed"),[]);assert.equal(nested.partial,true);
const sparse=c.inspectorUsageIndex({...graph,port_bindings:{seed:graph.port_bindings.seed}});
assert.equal(sparse.partial,true);
assert.deepEqual(array(sparse,"steps.seed"),[{type:"dependency",step:"fan"},{type:"dependency",step:"guard"}]);
const absent=c.inspectorUsageIndex({...graph,port_bindings:undefined});
assert.equal(absent.partial,true);
const unresolved=c.inspectorUsageIndex({...graph,output_refs:{...graph.output_refs,b:"steps.unresolved"}});
assert.equal(unresolved.partial,true);
assert.equal(c.inspectorUsageIndex({...graph,steps:[...Array(129)].map((_,i)=>({id:"x"+i}))}),null);
const wide=c.inspectorUsageIndex({...graph,port_bindings:{...graph.port_bindings,fan:Array(4097).fill(bindings("rows","steps.seed"))}});
assert.equal(wide,null);
const jumps=[];
const detail=c.inspectorUsage(result,"steps.seed",(ref,label)=>{jumps.push({ref,label});return node("button");});
assert.equal(detail.children.length,1);detail.open=true;detail.listeners.toggle();
assert.equal(detail.children.length,3);
assert.equal(detail.children[2].children.length,3);assert.equal(jumps.length,3);
assert.match(JSON.stringify(detail),/порт не указан/);
assert.doesNotMatch(JSON.stringify(detail),/after|guard.*plans|literal/);
detail.listeners.toggle();assert.equal(detail.children.length,3);
const unknown=c.inspectorUsage(absent,"inputs.quiet",()=>{throw Error("unexpected navigation");});unknown.open=true;unknown.listeners.toggle();
assert.match(unknown.children[1].textContent,/связи не показаны.*Часть связей может быть недоступна/);
assert.ok(source.includes('anchor.nextElementSibling.append(inspectorUsage(usage,"inputs." + name,inspectorJump))'));
assert.ok(source.includes('details.append(kindOut,inspectorUsage(usage,"steps." + step.id,inspectorJump))'));
assert.ok(source.includes('el("studio-inspector-inputs").replaceChildren();\n  el("studio-inspector-steps").replaceChildren();'));
console.log("PASS reverse wiring, two typed fan-out ports, aliases, sparse/absent metadata, nested ID isolation, bounded and lazy render, edit teardown hook");
