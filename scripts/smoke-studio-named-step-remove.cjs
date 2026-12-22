"use strict";
const assert=require("node:assert/strict"),fs=require("node:fs"),vm=require("node:vm"),path=require("node:path");
const js=fs.readFileSync(process.argv[2]??path.join(__dirname,"../studio/assets/studio.js"),"utf8");
const extract=(a,b)=>{const i=js.indexOf(a),j=js.indexOf(b,i);assert(i>=0&&j>i);return js.slice(i,j);};
const edit=extract("async function visualRequest(","\nfunction visualArgumentRewire");
const action=edit.slice(0,edit.indexOf("\n}\n")+3);
const picker=extract("function exactVisualPin(","function visualDuplicateStep");
const undo=extract("function discardVisualUndo()","\nlet kirovMode");
const section="local.selected@1.0.0",plan="1".repeat(64),bundle="2".repeat(64),hash="3".repeat(64);
const declaration='let unused = text.trim@1.0.0(text=$inputs.text);';
const before='loom bundle 1;\r\ndef '+section+' {\r\n'+declaration+'\r\n}\r\ndef local.sibling@1.0.0 {\r\n'+declaration+'\r\n}\r\n';
const after=before.replace(declaration,"");
const sample='{"n":9223372036854775807}\r\n';
const envs=()=>{
 const calls=[],nodes=new Map();
 const note=()=>({textContent:"",focus(){},children:[]});
 const el=k=>{if(!nodes.has(k))nodes.set(k,note());return nodes.get(k);};
 el("visual-loom-section").value=section;
 const undoVisual={disabled:true, addEventListener(_k,f){this.click=f;}};
 const doc={section,sections:["",section,"local.sibling@1.0.0"],hash:plan,remove_steps:["unused"],remove_bundle_sha256:bundle,
   graph:{steps:[{id:"unused"},{id:"live"}]}};
 const response=(body,ok=true)=>({ok,redirected:false,url:"http://127.0.0.1:7071/api/authoring",json:async()=>body});
 let hold=null, env;
 const queue=(answer)=>hold=answer;
 env=vm.createContext({URL,Blob,location:{href:"http://127.0.0.1:7071/#compose",hash:"#compose"},
   formula:{value:before},inputs:{value:sample},visualData:doc,kirovMode:false,visualTicket:0,visualTransformEpoch:0,revision:0,
   el,status:note(), undoVisual,lastVisualEdit:null,FORMULA_LIMIT:262144,clearNestedDetail(){},clearDefinitionDraft(){},clearNamedDefinitionContract(){},clearVisualSectionFlow(){},clearVisualCallTrail(){},resetSampleBuilder(){},
   clearReceiptInspection(){}, cancelAuthoring(){}, focusVisualCall(){}, describeError:()=>"validated refusal",
   cancelCurrent(){env.revision++;env.visualTicket++;env.visualData=null;},
   document:{createElement:tag=>({...note(),tag})},
   visualButton:(label,click)=>({tag:"button",label,click,isConnected:true,setAttribute(){}}),
   renderVisualBlocks(data){env.visualData=data;},
   fetch:async(url,request)=>{
    const body=JSON.parse(request.body);calls.push([url,body]);
    if(hold){const value=hold;hold=null;return await value;}
    if(body.action==="visual_remove_step")return response({formula:after,hash});
    assert.equal(body.action,"visual_describe");
    return response({section,sections:["",section],hash});
   },
 });
 vm.runInContext(action+picker+undo,env);
 return {env,doc,calls,undoVisual,response,queue,el};
};
const tick=()=>new Promise(r=>setImmediate(r));
(async()=>{
 const ok=envs();
 function make(q,id="unused",doc=q.doc,named=true){return q.env.visualStepRemoval(doc,{name:id},before,named);}
 assert.equal(make(ok,"live").tag,"p");
 assert.equal(make(ok,"unused",{...ok.doc,remove_bundle_sha256:undefined}).tag,"p");
 assert.equal(make(ok,"unused",{...ok.doc,remove_bundle_sha256:bundle+"\n"}).tag,"p");
 const button=make(ok);assert.equal(button.tag,"button");assert.deepEqual(ok.calls,[]);
 button.click();await tick();
 assert.deepEqual(ok.calls,[["/api/authoring",{action:"visual_remove_step",formula:before,expected_plan:plan,id:"unused",section,expected_bundle:bundle}],
  ["/api/authoring",{action:"visual_describe",formula:after,section}]]);
 assert.equal(ok.env.formula.value,after);assert.equal(ok.env.inputs.value,sample);assert(after.includes(declaration));
 assert.match(ok.el("visual-loom-status").textContent,/Запуска не было/);
 assert(!ok.undoVisual.disabled);ok.undoVisual.click();
 assert.equal(ok.env.formula.value,before);assert.equal(ok.env.inputs.value,sample);assert(ok.undoVisual.disabled);assert.equal(ok.calls.length,2);
 for(const flavor of ["refusal","route-return","section","source","wrong-refresh"]){
   const q=envs();let resolve;
   const pending=new Promise(r=>resolve=r);
   if(flavor==="wrong-refresh"){
    q.queue(pending);make(q).click();await tick();
    q.queue(q.response({section:"local.sibling@1.0.0",sections:["",section],hash}));
    resolve(q.response({formula:after,hash}));await tick();
    assert.equal(q.env.formula.value,after);assert.equal(q.env.visualData,null);
    assert.equal(q.calls.length,2);assert(!q.undoVisual.disabled);continue;
   }
   q.queue(pending);make(q).click();await tick();assert.equal(q.calls.length,1);
   if(flavor==="section")q.el("visual-loom-section").value="local.sibling@1.0.0";
   if(flavor==="source")q.env.formula.value=before+" ";
   if(flavor==="route-return"){q.env.location.hash="#editor";q.env.visualTransformEpoch++;q.env.location.hash="#compose";}
   resolve(flavor==="refusal"?q.response({error:{code:"conflict"}},false):q.response({formula:after,hash}));await tick();
   assert.equal(q.env.formula.value,flavor==="source"?before+" ":before);
   assert.equal(q.env.inputs.value,sample);assert(q.undoVisual.disabled);assert.equal(q.calls.length,1);
 }
 const old=envs();
 const oldDoc={...old.doc,section:"",sections:[],remove_bundle_sha256:undefined};
 old.env.visualData=oldDoc;
 old.queue(old.response({error:{code:"conflict"}},false));
 make(old,"unused",oldDoc,false).click();await tick();
 assert.deepEqual(old.calls,[["/api/authoring",{action:"visual_remove_step",formula:before,expected_plan:plan,id:"unused"}]]);
 assert(js.includes('row.role === "step" && (guardedRemoval || namedRemoval)'));
 console.log("Named visual deletion: eligibility, both pins, exact source+Undo, untouched sample, stale response/fallback refusal and flat wire.");
})().catch(e=>{console.error(e);process.exitCode=1;});
