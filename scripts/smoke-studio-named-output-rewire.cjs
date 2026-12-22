"use strict";
const assert=require("node:assert/strict"),fs=require("node:fs"),vm=require("node:vm"),path=require("node:path");
const js=fs.readFileSync(process.argv[2]??path.join(__dirname,"../studio/assets/studio.js"),"utf8");
const extract=(a,b)=>{const i=js.indexOf(a),j=js.indexOf(b,i);assert(i>=0&&j>i);return js.slice(i,j);};
const edit=extract("async function visualRequest(","\nfunction visualArgumentRewire");
const action=edit.slice(0,edit.indexOf("\n}\n")+3);
const picker=extract("function exactVisualPin(","function visualDuplicateStep");
const outputPicker=extract("function visualOutputRewire(","function focusVisualCall");
const undo=extract("function discardVisualUndo()","\nlet kirovMode");
const section="local.selected@1.0.0",plan="1".repeat(64),bundle="2".repeat(64),hash="3".repeat(64);
const declaration='output value = $steps.live;';
const before='loom bundle 1;\r\ndef '+section+' {\r\n'+declaration+'\r\n}\r\ndef local.sibling@1.0.0 {\r\n'+declaration+'\r\n}\r\n';
const after=before.replace(declaration,"output value = $steps.added;");
const sample='{"n":9223372036854775807}\r\n';
const envs=()=>{
 const calls=[],nodes=new Map();
 const note=()=>({textContent:"",focus(){},children:[],append(...items){this.children.push(...items)},addEventListener(k,f){this[k]=f}});
 const el=k=>{if(!nodes.has(k))nodes.set(k,note());return nodes.get(k);};
 el("visual-loom-section").value=section;
 const undoVisual={disabled:true, addEventListener(_k,f){this.click=f;}};
 const doc={section,sections:["",section,"local.sibling@1.0.0"],hash:plan,rewire_output_bundle_sha256:bundle,
   graph:{inputs:{untouched:"int64"},outputs:{value:"string"},steps:[{id:"added",output:"string"},{id:"live",output:"string"},{id:"count",output:"int64"}]}};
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
   addOption:(select,value)=>select.append(value),
   renderVisualBlocks(data){env.visualData=data;},
   fetch:async(url,request)=>{
    const body=JSON.parse(request.body);calls.push([url,body]);
    if(hold){const value=hold;hold=null;return await value;}
    if(body.action==="visual_rewire_output")return response({formula:after,hash});
    assert.equal(body.action,"visual_describe");
    return response({section,sections:["",section],hash});
   },
 });
 vm.runInContext(action+picker+outputPicker+undo,env);
 return {env,doc,calls,undoVisual,response,queue,el};
};
const tick=()=>new Promise(r=>setImmediate(r));
(async()=>{
 const ok=envs();
 function make(q,doc=q.doc){
   const group=q.env.visualOutputRewire(doc,{name:"value",output_ref:"$steps.live"},before);
   if(!group)return null;
   const [label,button]=group.children;
   const select=label.children[1];
   assert.deepEqual(select.children,["$steps.added","$steps.live"]);
   assert.equal(select.value,"$steps.live"); assert(button.disabled);
   select.value="$steps.added"; select.change(); assert(!button.disabled);
   return button;
 }
 assert.equal(make(ok,{...ok.doc,rewire_output_bundle_sha256:undefined}),null);
 assert.equal(make(ok,{...ok.doc,rewire_output_bundle_sha256:bundle+"\n"}),null);
 const button=make(ok);assert.deepEqual(ok.calls,[]);
 let makeProposal, makeConfirm;
 ok.queue(new Promise(r=>makeProposal=r)); button.click(); await tick();
 assert.equal(ok.calls.length,1);
 assert.equal(ok.env.formula.value,before); assert(ok.undoVisual.disabled);
 ok.queue(new Promise(r=>makeConfirm=r)); makeProposal(ok.response({formula:after,hash})); await tick();
 assert.equal(ok.calls.length,2);
 assert.equal(ok.env.formula.value,before); assert(ok.undoVisual.disabled);
 makeConfirm(ok.response({section,sections:["",section],hash})); await tick();
 assert.deepEqual(ok.calls,[["/api/authoring",{action:"visual_rewire_output",formula:before,expected_plan:plan,output:"value",ref:"$steps.added",section,expected_bundle:bundle}],
  ["/api/authoring",{action:"visual_describe",formula:after,section}]]);
 assert.equal(ok.env.formula.value,after);assert.equal(ok.env.inputs.value,sample);assert(after.endsWith(declaration+"\r\n}\r\n"));
 assert.match(ok.el("visual-loom-status").textContent,/запуска не было/i);
 assert(!ok.undoVisual.disabled);ok.undoVisual.click();
 assert.equal(ok.env.formula.value,before);assert.equal(ok.env.inputs.value,sample);assert(ok.undoVisual.disabled);assert.equal(ok.calls.length,2);
 for(const flavor of ["refusal","route-return","section","source","wrong-refresh","hash-refresh","foreign-refresh","error-refresh","route-refresh","section-refresh","source-refresh","foreign"]){
   const q=envs();let resolve;
   const pending=new Promise(r=>resolve=r);
   if(flavor.endsWith("-refresh")){
    q.queue(pending);make(q).click();await tick();
    let finish; q.queue(new Promise(r=>finish=r));
    resolve(q.response({formula:after,hash}));await tick();
    assert.equal(q.env.formula.value,before);assert(q.undoVisual.disabled);
    const ordinary=q.response({section,sections:["",section],hash});
    if(flavor==="route-refresh"){q.env.location.hash="#editor";q.env.visualTransformEpoch++;q.env.location.hash="#compose";}
    if(flavor==="section-refresh")q.el("visual-loom-section").value="local.sibling@1.0.0";
    if(flavor==="source-refresh")q.env.formula.value=before+" ";
    finish(flavor==="wrong-refresh"?q.response({section:"local.sibling@1.0.0",sections:["",section],hash}):
      flavor==="hash-refresh"?q.response({section,sections:["",section],hash:plan}):
      flavor==="foreign-refresh"?{...ordinary,url:"https://example.invalid"}:
      flavor==="error-refresh"?q.response({error:{code:"conflict"}},false):ordinary);
    await tick();
    assert.equal(q.env.formula.value,flavor==="source-refresh"?before+" ":before);
    assert.equal(q.env.inputs.value,sample);assert(q.undoVisual.disabled);assert.equal(q.calls.length,2);continue;
   }
   q.queue(pending);make(q).click();await tick();assert.equal(q.calls.length,1);
   if(flavor==="section")q.el("visual-loom-section").value="local.sibling@1.0.0";
   if(flavor==="source")q.env.formula.value=before+" ";
   if(flavor==="route-return"){q.env.location.hash="#editor";q.env.visualTransformEpoch++;q.env.location.hash="#compose";}
   resolve(flavor==="foreign"?{...q.response({formula:after,hash}),url:"https://example.invalid"}:flavor==="refusal"?q.response({error:{code:"conflict"}},false):q.response({formula:after,hash}));await tick();
   assert.equal(q.env.formula.value,flavor==="source"?before+" ":before);
   assert.equal(q.env.inputs.value,sample);assert(q.undoVisual.disabled);assert.equal(q.calls.length,1);
 }
 const old=envs();
 const oldDoc={...old.doc,section:"",sections:[],rewire_output_bundle_sha256:undefined};
 old.env.visualData=oldDoc;
 old.queue(old.response({error:{code:"conflict"}},false));
 make(old,oldDoc).click();await tick();
 assert.deepEqual(old.calls,[["/api/authoring",{action:"visual_rewire_output",formula:before,expected_plan:plan,output:"value",ref:"$steps.added"}]]);

 console.log("Named output rewire: typed alternatives, exact pins, explicit selection, async guards, retained source/sample and Undo.");
})().catch(e=>{console.error(e);process.exitCode=1;});
