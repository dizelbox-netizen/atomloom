const assert=require("node:assert/strict"), fs=require("node:fs"), vm=require("node:vm"), {webcrypto}=require("node:crypto");
const js=fs.readFileSync(process.argv[2],"utf8"), html=fs.readFileSync(process.argv[3],"utf8");
const source=fs.readFileSync(process.argv[4],"utf8");
const stock=fs.readFileSync(process.argv[5],"utf8");
const el=id=> {
  if (!nodes.has(id)) {
    let stored="";
    nodes.set(id,{handlers:{},files:[],open:true,addEventListener(name,fn){this.handlers[name]=fn;},
      get value(){return stored;},set value(v){stored=v;if(!v)this.files=[];}});
  }
  return nodes.get(id);
};
const nodes=new Map(), formula=el("formula"),inputs=el("inputs"),win=el("win"),location={hash:"#editor"};
formula.value=source; inputs.value=stock.replace(/"lat_e6":\s*\d+/,'"lat_e6":9223372036854775807');
const context=vm.createContext({el,formula,inputs,importer:el("importer"),window:win,location,crypto:webcrypto,
  Blob,TextEncoder,TextDecoder,Uint8Array,INPUT_LIMIT:524288,REQUEST_LIMIT:1048576,JPEG_GEOMETRY_CAP:262144,
  kirovMode:false,localDocumentStaged:null,revision:0,controller:null,btoa});
for (const [start,end] of [["function exactObjectMemberSpan","function stageExactNextState"],
  ["const samePhotoPanel","async function armListingThumbnail"],["function sampleFileBase64","// Bounded stock six-field"]]) {
  assert(js.indexOf(start)>=0 && js.indexOf(start)<js.indexOf(end,js.indexOf(start)));
  vm.runInContext(js.slice(js.indexOf(start),js.indexOf(end,js.indexOf(start))),context);
}
assert.equal(/<input id="studio-same-photo-[^"]+" type="file"/g[Symbol.match](html).length,4);
assert(js.includes("?? stagedSamePhoto?.sample ?? customOverlay?.sample ?? inputs.value"));
assert(js.includes("!stagedJPEG && !stagedSamePhoto && !customOverlay ?"));
assert(js.includes("!stagedJPEG && !stagedSamePhoto && !privateOverlay"));
assert(js.includes("if (!samePhotoReplyCurrent(photoUse)) return;"));
assert(js.includes("resetHistoryCapture();\n  clearSamePhoto();"));
const read=code=>vm.runInContext(code,context);
const arm=()=>read('armSamePhoto({hash:SAME_PHOTO_PLAN,contract_json:"{}",graph:{steps:[],outputs:{},output_refs:{},inputs:{before_cards:"records",after_cards:"records",before_jpeg:"string",after_jpeg:"string",listing_id:"string",polygon:"array"}}})');
let reads=0;
function files(first=null) {
  for (const [i,name] of ["before-html","before-jpeg","after-html","after-jpeg"].entries()) {
    const target=el("studio-same-photo-"+name);
    const bytes=i%2 ? new Uint8Array([255,216,255,217]) : new TextEncoder().encode("<p>fixture "+i+"</p>");
    target.files=[{size:bytes.length,arrayBuffer(){ reads++; return i===0 && first ? first : Promise.resolve(bytes.buffer); }}];
    target.handlers.change();
  }
}
(async()=>{
  arm(); files(); assert.equal(reads,0);
  await el("studio-same-photo-apply").handlers.click();
  assert.equal(reads,4);
  const sample=read("samePhotoOverlay.sample");
  assert(sample.includes("9223372036854775807"));
  const result=JSON.parse(sample);
  assert.equal(result.before_cards[0].html,"<p>fixture 0</p>");
  assert.equal(result.after_cards[0].html,"<p>fixture 2</p>");
  assert.equal(result.before_jpeg,"/9j/2Q==");
  assert.equal(result.after_jpeg,"/9j/2Q==");
  assert(inputs.value!==sample);
  inputs.handlers.input(); assert.equal(read("samePhotoOverlay"),null);
  let release;
  const pending=new Promise(r=>{release=r;});
  files(pending);
  const task=el("studio-same-photo-apply").handlers.click();
  while(reads<5) await new Promise(r=>setImmediate(r));
  location.hash="#browse"; win.handlers.hashchange();
  location.hash="#editor"; win.handlers.hashchange();
  release(new ArrayBuffer(16)); await task;
  assert.equal(reads,5); assert.equal(read("samePhotoOverlay"),null);
  arm();
  for (const invalidate of [
    () => el("studio-same-photo-before-html").handlers.change(),
    () => el("studio-same-photo-discard").handlers.click(),
    () => { el("studio-same-photo-stage").open=false; el("studio-same-photo-stage").handlers.toggle(); },
    () => inputs.handlers.input(),
    () => { win.handlers.hashchange(); arm(); }
  ]) {
    el("studio-same-photo-stage").open=true;
    read("clearSamePhoto(); var heldUse={review:currentSamePhoto()}; samePhotoUse=heldUse; syncSamePhoto()");
    assert.equal(el("studio-same-photo-discard").disabled,false);
    assert.equal(read("samePhotoReplyCurrent(heldUse)"),true);
    invalidate();
    assert.equal(read("samePhotoReplyCurrent(heldUse)"),false);
  }
  console.log("Reviewed same-listing staging: explicit read, exact four spans, stale held file suppressed.");
})().catch(e=>{console.error(e);process.exitCode=1;});
