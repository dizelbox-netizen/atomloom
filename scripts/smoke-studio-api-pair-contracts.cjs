const fs=require("node:fs"), vm=require("node:vm"), assert=require("node:assert/strict");
const source=fs.readFileSync(process.argv[2],"utf8");
function element(){return {children:[],listeners:{},files:[],addEventListener(k,fn){this.listeners[k]=fn},removeAttribute(){},setAttribute(){},replaceChildren(...c){this.children=c},append(item){this.children.push(item)},reset(){}};}
const els={}, window=element(), location={hash:"#compose"};
let requests=0, makeResponse, body, download=null;
const context={window,location,Blob,AbortController,setTimeout,clearTimeout,
 el:id=>els[id]??=element(), document:{createElement:element,createDocumentFragment:element},
 STARTER_ID:/^[A-Za-z][A-Za-z0-9_-]{0,63}$/,STARTER_KINDS:["int64","string"],isReceiptPin:s=>/^[a-f0-9]{64}$/.test(s),
 STUDIO_WORKSPACE_LIMIT:2e6,REQUEST_LIMIT:1e6,PREVIEW_WAIT_MS:200,
 galleryFields:(x,k)=>x!==null&&typeof x==="object"&&!Array.isArray(x)&&Object.keys(x).sort().join(",")===k,
 URL, downloadBinaryPreview:(...args)=>download=args,
 fetch:async(path,opts)=>{assert.equal(path,"/api/authoring");requests++;body=JSON.parse(opts.body);return makeResponse(opts);}};
vm.createContext(context);
vm.runInContext(source.slice(source.indexOf("const exportPair ="),source.indexOf("// Render only the exact AppHost response_object shape")),context);
vm.runInContext("exportPairFormula = async () => 'private-source';",context);
const field=(s)=>els["studio-api-pair"+(s?"-"+s:"")];
field().open=true;field("name").value="test";
const pins=["a".repeat(64),"b".repeat(64)];
for(const [i,side] of ["a","b"].entries()) {
 field(side+"-file").files=[{size:128}];field(side+"-sha").value=pins[i];
 field(side+"-plan").value=pins[i];field(side+"-method").value=["zz","aa"][i];field(side+"-output").value="same";
}
const manifest=JSON.stringify({schema:1,name:"test",operations:Object.fromEntries(["aa","zz"].map((name,i)=>["local.workspace_"+name+"@1.0.0",
 {schema:1,inputs:i?{count:"int64"}:{},outputs:{same:"private-literal"}}])),
 routes:["aa","zz"].map(name=>({method:"POST",format:"json",path:"/api/v1/"+name,output:"same",use:"local.workspace_"+name+"@1.0.0"}))});
const good={manifest,contracts:["aa","zz"].map((name,i)=>({method:"POST",path:"/api/v1/"+name,plan_sha256:pins[1-i],inputs:i?{count:"int64"}:{},output:"same",output_kind:i?"int64":"string"}))};
const submit=()=>field("form").listeners.submit({preventDefault(){}});
const shown=()=>JSON.stringify(field("contracts").children);
const reply=x=>({ok:true,json:async()=>x});
(async()=>{
 makeResponse=()=>reply(good);
 await submit();assert.equal(requests,1);assert.equal(body.include_contract,true);assert.deepEqual(Object.keys(body.methods[0]).sort(),["expected_plan","formula","name","output"]);
 assert.equal(field("contracts").hidden,false);
 assert.match(shown(),/POST \/api\/v1\/aa.*пустой объект.*string.*POST \/api\/v1\/zz.*count: int64.*Выход[^"]*int64/);
 assert.doesNotMatch(shown(),/private|manifest|sample/);
 field("download").listeners.click();assert.equal(download[0],manifest);
 field("a-plan").listeners.input();assert.equal(field("contracts").hidden,true);assert.equal(field("contracts").children.length,0);
 for(const change of [x=>x.contracts.reverse(),x=>x.contracts[0].extra="bad",x=>x.contracts[0].output_kind=7,
  x=>x.contracts[0].plan_sha256=pins[0],x=>x.contracts[1].inputs.count="bool",x=>x.contracts.pop()]){
  const x=structuredClone(good);change(x);makeResponse=()=>reply(x);await submit();
  assert.equal(field("contracts").hidden,true);assert.equal(field("download").hidden,true);
 }
 for(const invalidate of [()=>field("cancel").listeners.click(),()=>{field().open=false;field().listeners.toggle();},
     ()=>{location.hash="#inspect";window.listeners.hashchange({newURL:"http://localhost/#inspect"});}]){
  field().open=true;location.hash="#compose";let done;
  makeResponse=()=>new Promise(r=>done=r);
  const p=submit();await new Promise(setImmediate);assert.ok(done);invalidate();done(reply(good));await p;
  assert.equal(field("contracts").hidden,true);assert.equal(field("contracts").children.length,0);
 }
 console.log("PASS two exact contracts, unchanged manual manifest, no render of literal/sample, rejects six corrupt forms, clears edits and late cancel/close/navigation");
})().catch(e=>{console.error(e);process.exitCode=1;});
