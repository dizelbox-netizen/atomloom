const assert=require("node:assert/strict"),fs=require("node:fs"),vm=require("node:vm");
const [asset,fixture]=process.argv.slice(2);
const js=fs.readFileSync(asset,"utf8"), formula={value:fs.readFileSync(fixture,"utf8")};
assert.match(formula.value,/input samples: records;/);
assert.match(formula.value,/input enter_threshold: int64;/);
const part=(a,b)=>{const x=js.indexOf(a),y=js.indexOf(b,x);assert(x>=0&&y>x);return js.slice(x,y)};
const nodes={},window={listeners:{},addEventListener(k,fn){this.listeners[k]=fn}};
const input=()=>({value:"",events:{},hidden:true,disabled:false,content:[],
 addEventListener(k,fn){this.events[k]=fn;},replaceChildren(){this.content=[];this.value="";},focus(){this.focused=true;}});
const el=k=>nodes[k]??=input();
const at="-9223372036854775808", adjacent="9007199254740993", max="9223372036854775807";
const raw='{\n"enter_threshold" : '+adjacent+' , "samples":[{"at":'+at+',"value":'+adjacent+'}],' +
  '\n"exit_threshold":4,"enter_count":2,"exit_count":2,"max_interval":3\n}';
let edits=0, sends=0;
const overlay={kirovMode:false,localDocumentStaged:"",gpxFileOverlay:null,epubStaged:null,jpegStage:null,
 srtStage:null,stereoStage:null,wavMonoOverlay:null,pngPairStaged:null,listingJPEGOverlay:null,kirovPrivateOverlay:null};
const c=vm.createContext({el,window,formula,location:{hash:"#equipment-hysteresis"},controller:{signal:{aborted:false}},
 revision:1, INPUT_LIMIT:512*1024, Event, Blob, ...overlay,
 inputs:{value:raw,dispatchEvent(e){assert.equal(e.type,"input");edits++; c.revision++; vm.runInContext("clearMixedInt64()",c);}},
 inspectedPin:null,STARTER_ID:/^[A-Za-z][A-Za-z0-9_-]{0,63}$/,
 currentInspectedPin:p=>p && p.source===formula.value&&p.inputs===c.inputs.value&&p.stamp===c.revision&&p.route===c.location.hash,
 addOption:(node,value,label)=>node.content.push({value,label}),isPortMap:v=>v&&typeof v==="object"&&!Array.isArray(v),
 fetch(){sends++;throw Error("no request expected");}});
vm.runInContext(part("const mixedIntEl =", "const inspectedPinPanel =")+
 part("function exactObjectMemberSpan(","function stageExactNextState(")+
 part("function isSampleInt64(","function fillTypedSampleValues(")+
 part("function clearMixedInt64(","const receiptInspectForm"),c);
const field=s=>el("mixed-int64-"+s);
const port=field("port"), value=field("value"), form=field("form"), status=field("status");
const kinds={samples:"records",enter_threshold:"int64",exit_threshold:"int64",enter_count:"int64",exit_count:"int64",max_interval:"int64"};
function arm(sample=raw,ports=kinds){
 c.inputs.value=sample;
 c.inspectedPin={source:formula.value,inputs:sample,stamp:c.revision,route:c.location.hash};
 c.ticket={source:formula.value,inputs:sample};
 c.data={graph:{inputs:ports}};
 vm.runInContext("armMixedInt64(data,ticket,controller,revision)",c);
}
function choose(name="enter_threshold"){port.value=name;port.events.change();}
function submit(next){value.value=next;form.events.submit({preventDefault(){}});}
arm();assert.equal(form.hidden,false);assert(!port.content.some(o=>o.value==="samples"));
choose();assert.equal(value.value,adjacent);
submit(adjacent);assert.equal(c.inputs.value,raw);assert.equal(edits,0);
for(const malformed of ["9223372036854775808","-9223372036854775809","1.0","2e1","+2","01","-0"," 3",""]){
 submit(malformed);assert.equal(c.inputs.value,raw);
}
submit(max);assert.equal(c.inputs.value,raw.replace(adjacent,max));assert.equal(edits,1);
assert.match(c.inputs.value,/"samples":\[\{"at":-9223372036854775808,"value":9007199254740993/);
assert.match(status.textContent,/не запускалась/);
for(const bad of [raw.replace('"enter_threshold"','"different"'),
 raw.replace('"enter_threshold"','"enter_threshold":2,"enter_threshold"'),
 raw.replace(adjacent,'"'+adjacent+'"'),raw.replace(adjacent,"1.0"),raw+"oops"]){
 arm(bad);choose();assert.equal(value.disabled,true);submit("1");assert.equal(c.inputs.value,bad);
}
arm();choose();c.inputs.value=raw+" ";submit("1");assert.equal(c.inputs.value,raw+" ");
arm();choose();c.revision++;submit("1");assert.equal(c.inputs.value,raw);
arm();choose();c.location.hash="#editor";window.listeners.hashchange();submit("1");assert.equal(c.inputs.value,raw);
for(const name of Object.keys(overlay)){c[name]=true;arm();assert.equal(form.hidden,true);c[name]=overlay[name];}
arm(raw,{enter_threshold:"int64"});assert.equal(form.hidden,true);
assert.equal(edits,1);assert.equal(sends,0);
assert.equal((js.match(/armMixedInt64\(data,previewModeTicket,current,requestRevision\);/g)||[]).length,1);
console.log("PASS mixed stock equipment formula, exact single int64 byte splice, untouched nested boundaries, invalid/stale/private no write or fetch");
