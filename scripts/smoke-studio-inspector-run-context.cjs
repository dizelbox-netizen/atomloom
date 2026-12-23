"use strict";
const fs=require("node:fs"),assert=require("node:assert/strict"),vm=require("node:vm");
const source=fs.readFileSync(process.argv[2],"utf8");
function part(a,b){
 const lo=source.indexOf(a),hi=source.indexOf(b,lo+a.length);
 assert(lo>=0&&hi>lo);return source.slice(lo,hi);
}
function node(){
 return {children:[],dataset:{},isConnected:true,append(...xs){this.children.push(...xs);},
   replaceChildren(...xs){this.children=xs;},setAttribute(){},addEventListener(_,f){this.click=f;}};
}
const dom=new Map(), opens=[], oldLinks=[];
let removed=0,requests=0;
const graph={steps:[{id:"one",output:"int64"},{id:"two",output:"string",dependencies:["one"]}]};
const env=vm.createContext({
 revision:3,inspectedPinRouteEpoch:1,location:{hash:"#editor"},traceGraph:graph,traceOutputCompletion:null,
 el:id=>{if(!dom.has(id)){const n=node();n.querySelector=()=>({remove(){removed++;}});dom.set(id,n);}return dom.get(id);},
 document:{createElement:node},code:x=>x,
 showFormulaInspector:(...xs)=>opens.push(xs),focusGraphRow:(...xs)=>oldLinks.push(xs),
 fetch:()=>{requests++;throw Error("unexpected request");},
});
vm.runInContext(part("function currentInspectorRunTicket(","function houseRunMessage("),env);
vm.runInContext(part("function appendInspectedDirectCall(","function showFormulaInspector("),env);
const trace={scope:"top_level",steps:[{id:"one",output_kind:"int64",state:"completed"},
 {id:"two",output_kind:"string",state:"completed"}]};
function arm(){
 let run;
 const kinds=env.renderPreviewCompletion(trace,graph.steps,(id,kind)=>env.openCompletedInspector(graph,run,id,kind));
 assert.equal(kinds.size,2);
 run={graph,revision:env.revision,ticket:{route:env.location.hash,routeEpoch:env.inspectedPinRouteEpoch},kinds};env.traceOutputCompletion=run;
 return {run,button:dom.get("preview-completion-steps").children[1].children[0]};
}
const current=arm();
current.button.click();
assert.equal(opens.length,1);
assert.equal(opens[0][2],"two");
const noDirect = node();
env.appendInspectedDirectCall(noDirect,graph.steps[1],opens[0][3]);
assert.equal(noDirect.children.length,0); // a completed-only context has no static call map

const row=node();
env.appendInspectorRunContext(row,graph,graph.steps[1],opens[0][3]);
assert.equal(row.children.length,1);
assert.match(row.children[0].children.join(" "),/кэша/);
assert.match(row.children[0].children.join(" "),/взяты из схемы/);
for(const step of [graph.steps[0],{...graph.steps[1],output:"bool"}]){
 const hidden=node();
 env.appendInspectorRunContext(hidden,graph,step,opens[0][3]);
 assert.equal(hidden.children.length,0);
}
env.clearInspectorRunContext();assert.equal(removed,1);
env.traceOutputCompletion=null;env.location.hash="#other";env.location.hash="#editor";
current.button.click();assert.equal(opens.length,1);
const beforeEdit=arm();env.revision++;beforeEdit.button.click();assert.equal(opens.length,1);
const beforeNew=arm();arm();beforeNew.button.click();assert.equal(opens.length,1);
const bad={...trace,steps:[trace.steps[0],{...trace.steps[1],output_kind:"bool"}]};
assert.equal(env.renderPreviewCompletion(bad,graph.steps),undefined);
env.renderPreviewCompletion(trace,graph.steps);
dom.get("preview-completion-steps").children[0].children[0].click();
assert.equal(oldLinks.length,1);
assert.equal(requests,0);
assert.match(source,/function clearPreviewCompletion\(\) \{\s*clearInspectorRunContext\(\)/);
assert.match(source,/window.addEventListener\("hashchange", \(\) => \{\s*clearInspectorRunContext\(\)/);
// Execute the exact submission capture and completion rendering branch around
// a held response. No stub admission logic and no live request.
const capture=part("  const runContextTicket = {","  const previewModeTicket");
const armResponse=part("      let completion = null;","    }\n    result.hidden = false;");
vm.runInContext("globalThis.delayed = async (held) => {" + capture +
    "const owned = await held; const execute=true, allowPlainText=true, kirovMode=false;" +
    "const data={graph:traceGraph,trace:fixtureTrace};const admission=owned?runContextTicket:null;if(admission)return (()=>{" + armResponse.replaceAll("runContextTicket","admission") +
    "})();}", env);
env.fixtureTrace=trace;
(async()=>{
  for(const away of [false,true]){
    let settle;
    const held=new Promise(r=>settle=r);
    env.traceOutputCompletion=null;
    const response=env.delayed(held);
    if(away){
      env.location.hash="#away";env.inspectedPinRouteEpoch++;
      env.location.hash="#editor";env.inspectedPinRouteEpoch++;
    }
    settle(true);
    await response;
    assert.equal(!!env.traceOutputCompletion,!away);
    assert.equal(dom.get("preview-completion-steps").children.length,2);
  }
  console.log("Inspector run context: exact receipt, delayed away/return does not arm, static fallback, no requests");
})().catch(err=>{console.error(err);process.exitCode=1;});
