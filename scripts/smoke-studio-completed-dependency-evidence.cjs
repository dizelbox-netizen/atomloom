"use strict";
const assert=require("node:assert/strict"),fs=require("node:fs"),vm=require("node:vm"),path=require("node:path");
const source=fs.readFileSync(process.argv[2]??path.join(__dirname,"../studio/assets/studio.js"),"utf8");
const a=source.indexOf("function completedDependencyEvidence"), b=source.indexOf("function houseRunMessage",a);
assert(a>=0&&b>a);
class Node {
 constructor(tag){this.tag=tag;this.nodes=[];this.textContent="";}
 append(...nodes){this.nodes.push(...nodes);}
 replaceChildren(...nodes){this.nodes=nodes;}
 addEventListener(event,cb){this.cb=cb;}
 setAttribute(){}
 text(){return this.textContent+this.nodes.map(n=>n instanceof Node?n.text():String(n)).join("");}
}
const context=vm.createContext({document:{createElement:t=>new Node(t)},code:s=>{const t=new Node("code");t.textContent=s;return t;},focusGraphRow:()=>{}});
vm.runInContext(source.slice(a,b)+";globalThis.project=completedDependencyEvidence;globalThis.render=renderCompletedGraphLinks;",context);
const plain=x=>JSON.parse(JSON.stringify(x));
const step=(id,dependencies=[])=>({id,dependencies,output:"string",operation:"sample.echo@1.0.0",with:{private:"canary"}});
const steps=[step("a"),step("b"),step("join",["a","b"]),step("after",["join"])];
const done=(...ids)=>ids.map(id=>[id,"string"]);
const linked=context.project(done("b","a","join","after"),steps);
assert.deepEqual(plain([...linked]),[["join",[{id:"a",observed:true},{id:"b",observed:true}]],["after",[{id:"join",observed:true}]]]);
for(const events of [done("a","join"),done("a","join","b")])
 assert.deepEqual(plain(context.project(events,steps).get("join")),[{id:"a",observed:true},{id:"b",observed:false}]);
const hyphens=[step("load-data"),step("merge_data",["load-data"])];
assert.deepEqual(plain(context.project(done("load-data","merge_data"),hyphens).get("merge_data")),[{id:"load-data",observed:true}]);
for(const id of ["_load", "load-data\n", "load-data\r", "load-data\u2028", "a".repeat(65)])
 assert.equal(context.project(done(id,"join"),[step(id),step("join",[id])]),null,id);
for(const malformed of [null,["a"],done("z"),done("a","a"),[["a","int64"]]])assert.equal(context.project(malformed,steps),null);
for(const missing of [null,[],undefined,[step("a"),step("a")],Array.from({length:129},(_,i)=>step("s"+i))])
 assert.equal(context.project(done("a","join"),missing),null);
for(const deps of [undefined,null,["missing"],["join"],["a","a"],Array(129).fill("a")]){
 const m=steps.map(s=>s.id==="join"?{...s,dependencies:deps}:s);
 assert.equal(context.project(done("a","join"),m).has("join"),false);
}
const saturated=Array.from({length:128},(_,i)=>step("s"+i,
 i<64?[]:Array.from({length:65},(_,j)=>"s"+(j===64?(i===64?65:64):j))));
assert.equal(context.project(done(...saturated.map(s=>s.id)),saturated),null);
const target=new Node("ol");
context.render(target,done("a","join","b"),steps);
const rendered=target.text();
assert(rendered.includes("Связи в плане и отметки запуска"));
assert(rendered.includes("a · отметка о завершении получена раньше"));
assert(rendered.includes("b · более ранняя отметка не получена"));
assert(!/canary|параллел|ожида|воркер|длитель/i.test(rendered));
context.render(target,done("a"),null);
assert(target.text().includes("Завершён"));assert(!target.text().includes("Связи в плане"));
const sameRun=source.slice(source.indexOf("const live = await readLivePreview"),source.indexOf("const data = await response.json();",source.indexOf("const live = await readLivePreview")));
assert(sameRun.includes("if (requestRevision !== revision || live === null) return;"));
assert(sameRun.includes('renderCompletedGraphLinks(el("live-preview-steps"), live.completed, live.result.graph.steps)'));
assert(!source.slice(a,b).includes("fetch("));
console.log("Studio completed dependency evidence: exact same-run earlier events, unknown/future/partial fallback, no preview requests.");
