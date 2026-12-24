const assert=require("node:assert/strict"), vm=require("node:vm"), fs=require("node:fs");
const js=fs.readFileSync(process.argv[2],"utf8");
const part=(a,b)=>{const x=js.indexOf(a),y=js.indexOf(b,x);assert(x>=0&&y>x);return js.slice(x,y);};
class Tag {
  constructor(){this.open=false;this.isConnected=true;this.children=[];this.events={};this.dataset={};}
  append(...xs){for(const x of xs)if(x instanceof Tag)x.parentElement=this;this.children.push(...xs);}
  addEventListener(k,f){this.events[k]=f;}
  focus(){this.focused=true;}
  scrollIntoView(){this.scrolled=true;}
  querySelector(k){assert.equal(k,"summary");return this.summary??=Object.assign(new Tag(),{parentElement:this});}
}
const pin="a".repeat(64), raw="b".repeat(64), leafpin="c".repeat(64), target="local.leaf@1.0.0";
const source="SYNTHETIC_SOURCE_AND_VALUES_ARE_NOT_DISPLAYED";
const leaf={key:target,hash:leafpin,inputs:{x:"string"},outputs:{value:"string"},steps:[
  {id:"step",operation:"text.trim@1.0.0",output:"string",control:"",dependencies:[],
   targets:[{role:"call",operation:"text.trim@1.0.0",plan_sha256:""}]}]};
const targets=[{role:"main",operation:target,plan_sha256:leafpin},{role:"alt",operation:target,plan_sha256:leafpin}];
const step={id:"step",operation:target,output:"object",control:"parallel",dependencies:[],targets};
const root={key:"",hash:pin,inputs:{x:"string"},outputs:{result:"object"},steps:[step]};
const data={section:"",sections:["",target,"local.dormant@1.0.0"],hash:pin,
  statements:[{role:"step",name:"step"}],graph:{inputs:root.inputs,outputs:root.outputs,steps:[{...step,implementation:"control",effect:"pure"}],control_targets:{step:targets}},
  call_dag:{schema:1,source_sha256:raw,entry_plan_sha256:pin,root:"",sections:[root,leaf]}};
let active=true, release, finish;
const api="http://127.0.0.1:4567/api/authoring", posted=[], rendered=[], tools=new Tag();
const picker={value:"",options:[{value:""},{value:target}]}, status={}, formula={value:source}, inputs={value:"unchanged sample"};
const rootRow=Object.assign(new Tag(),{dataset:{role:"step",name:"step"}}), leafRow=Object.assign(new Tag(),{dataset:{role:"step",name:"step"}}), rows={children:[rootRow]};
tools.open=true;
const c=vm.createContext({data,source,document:{createElement:()=>new Tag()},TextEncoder,
  FORMULA_LIMIT:65536,code:x=>x,isReceiptPin:x=>typeof x==="string"&&/^[a-f0-9]{64}$/.test(x),
  hubReviewDigest:()=>new Promise(r=>release=r),visualButton:(label,click)=>Object.assign(new Tag(),{label,click}),
  current:()=>active,URL,AbortController,formula,inputs,visualData:data,kirovMode:false,revision:2,visualTicket:1,visualTransformEpoch:3,
  location:{hash:"#compose",href:api},el:id=>({"visual-loom-section":picker,"compose-tools":tools,"visual-loom-status":status,"visual-loom-rows":rows})[id],
  clearNestedDetail(){}, clearNamedDefinitionContract(){}, clearDefinitionDraft(){},clearVisualSectionFlow(){}, describeError(){return "";},
  renderVisualBlocks:r=>{rendered.push(r);if(r.graph){c.visualData=r;picker.value=r.section;rows.children=[leafRow];}}, focusVisualCall(){},visualCallTrail:[],
  fetch:async (path,options)=>{posted.push({path,options});return {url:api,ok:true,json:()=>new Promise(r=>finish=r)};}});
const action=part("async function visualRequest(","\nfunction visualArgumentRewire");
vm.runInContext(action+js.match(/^const STARTER_KINDS = .*;$/m)[0]+js.match(/^const STARTER_ID = .*;$/m)[0]+
  part("function galleryFields(","function galleryText(")+part("function isPortMap(","async function authoring(")+
  part("function definitionImportKey(","function reviewedDefinitionSections(")+
  part("function focusInspectorAnchor(","// Invert only compiler-reported")+
  part("function visualCompiledCallDAG(","function visualControlPortContracts("),c);
const clone=()=>structuredClone(data), make=(x=data)=>c.visualCompiledCallDAG(x,source,()=>active);
(async()=>{
  let bad=clone();bad.call_dag.sections[0].steps[0].targets[1].plan_sha256=pin;assert.equal(make(bad),null);
  bad=clone();bad.call_dag.sections.push({...leaf,key:"local.dormant@1.0.0"});assert.equal(make(bad),null);
  bad=clone();bad.call_dag.sections[1].steps[0].targets=[{role:"call",operation:target,plan_sha256:leafpin}];
  bad.call_dag.sections[1].steps[0].operation=target;assert.equal(make(bad),null);
  bad=clone();bad.call_dag.sections[0].steps[0].targets = targets.map(x=>({...x}));bad.call_dag.sections[0].steps[0].targets[1].role="unknown";assert.equal(make(bad),null);
  bad=clone();bad.call_dag.sections[1].steps[0].source=source;assert.equal(make(bad),null);
  const panel=make();assert.equal(panel.children.length,1);
  panel.open=true;let p=panel.events.toggle();release(pin);await p;assert.equal(panel.children.length,1);
  p=panel.events.toggle();active=false;release(raw);await p;assert.equal(panel.children.length,1);
  active=true;p=panel.events.toggle();release(raw);await p;
  const [,note,rootCard,leafCard]=panel.children;
  assert.match(note.textContent,/не трасса запуска/);assert.equal(rootCard.children[0].textContent,"Главная формула");
  assert.equal(leafCard.children[0].textContent,target);
  const openEditor=leafCard.children[1];
  assert.equal(openEditor.label,"Открыть эту подформулу в редакторе");
  assert.equal(leafCard.children[2].textContent,"Входы: x: string");
  assert.equal(leafCard.children[3].textContent,"Выходы: value: string");
  assert.equal(leafCard.children[4].children[0].children[2],"text.trim@1.0.0");
  const buttons=rootCard.children[3].children[0].children.filter(x=>x instanceof Tag);
  assert.deepEqual(buttons.map(b=>b.label),["Открыть шаг в редакторе: step","main: "+target,"alt: "+target]);
  const rootStep=buttons[0],leafStep=leafCard.children[4].children[0].children.find(x=>x instanceof Tag && x.label==="Открыть шаг в редакторе: step");
  assert(leafStep);await rootStep.click();
  assert(rootRow.open&&rootRow.summary.focused&&rootRow.summary.scrolled&&!leafRow.open);
  assert.equal(posted.length,0); // Current section focuses without Describe.
  buttons[2].click();assert(leafCard.open&&leafCard.children[0].focused);
  leafCard.children[0].focused=false;active=false;buttons[1].click();assert(!leafCard.children[0].focused);
  assert(!panel.children.some(x=>x.textContent===source));
  assert.equal(posted.length,0);
  await openEditor.click();assert.equal(posted.length,0);active=true;
  const originalPicker=picker.options;
  picker.options=[{value:""}];await openEditor.click();assert.equal(posted.length,0);picker.options=originalPicker;
  const receipt={section:target,hash:leafpin,sections:["",target],
    definition_draft:{entry_plan_sha256:pin,source_sha256:raw}};
  const send=async(response,drift=()=>{},button=openEditor)=>{
    const work=button.click();await new Promise(r=>setImmediate(r));drift();assert.equal(typeof finish,"function");finish(response);finish=null;await work;
  };
  await send({...receipt,hash:pin});
  await send({...receipt,definition_draft:{...receipt.definition_draft,source_sha256:pin}});
  await send({...receipt,definition_draft:{...receipt.definition_draft,entry_plan_sha256:raw}});
  await send(receipt,()=>{c.visualTransformEpoch++;});
  await send(receipt,()=>{tools.events.toggle({newState:"closed"});});
  assert.equal(rendered.length,0);
  await send(receipt);
  assert.deepEqual(rendered,[receipt]);assert.equal(formula.value,source);
  assert.equal(posted.length,6);
  // Same step ID exists in root and leaf; only exact leaf compiled row can be focused.
  const leafReceipt={...receipt,statements:[{role:"step",name:"step"}],graph:{
    inputs:leaf.inputs,outputs:leaf.outputs,steps:[{...leaf.steps[0],implementation:"native",effect:"pure"}]}};
  const badRows=[
    {...leafReceipt,hash:pin},
    {...leafReceipt,section:""},
    {...leafReceipt,graph:{...leafReceipt.graph,steps:[]}},
    {...leafReceipt,graph:{...leafReceipt.graph,steps:[{...leafReceipt.graph.steps[0],operation:"text.rune_count@1.0.0"}]}},
    {...leafReceipt,graph:{...leafReceipt.graph,steps:[{...leafReceipt.graph.steps[0],effect:"write"}]}},
    {...leafReceipt,graph:{...leafReceipt.graph,steps:[{...leafReceipt.graph.steps[0],dependencies:["wrong"]}]}},
    {...leafReceipt,statements:[{role:"step",name:"other"}]},
    {...leafReceipt,statements:[{role:"step",name:"step"},{role:"step",name:"step"}]}
  ];
  rootRow.summary.focused=false;
  for(const invalid of badRows)await send(invalid,()=>{},leafStep);
  assert.equal(rendered.length,1);assert(!leafRow.open&&!rootRow.summary.focused);
  await send(leafReceipt,()=>{c.revision++;},leafStep);
  await send(leafReceipt,()=>{picker.value=target;},leafStep);picker.value="";
  await send(leafReceipt,()=>{c.location.hash="#editor";},leafStep);c.location.hash="#compose";
  await send(leafReceipt,()=>{tools.events.toggle({newState:"closed"});},leafStep);
  assert.equal(rendered.length,1);assert(!leafRow.open&&!rootRow.summary.focused);
  await send(leafReceipt,()=>{},leafStep);
  assert.equal(rendered.length,2);assert.deepEqual(rendered[1],leafReceipt);
  assert(leafRow.open&&leafRow.summary.focused&&leafRow.summary.scrolled&&!rootRow.summary.focused);
  assert.equal(picker.value,target);assert.equal(formula.value,source);assert.equal(inputs.value,"unchanged sample");
  for(const {path,options} of posted){
    assert.equal(path,"/api/authoring");assert.equal(options.redirect,"error");assert.equal(options.credentials,"same-origin");
    assert.deepEqual(JSON.parse(options.body),{action:"visual_describe",formula:source,section:target});
  }
  console.log("PASS bounded native call DAG; exact current/child editable step focus with repeated IDs, pinned section/source/entry, forged step/late close/route/selection refused, source Describe only");
})().catch(e=>{console.error(e);process.exitCode=1;});
