"use strict";
const assert = require("node:assert/strict");
const fs = require("node:fs");
const path = require("node:path");
const vm = require("node:vm");
const zlib = require("node:zlib");
const src = fs.readFileSync(path.join(__dirname,"../studio/assets/studio.js"),"utf8");
function slice(a,b) {
  const start=src.indexOf(a),end=src.indexOf(b,start+a.length);
  assert(start>=0 && end>start);
  return src.slice(start,end);
}
function be(n) {const b=Buffer.alloc(4);b.writeUInt32BE(n);return b;}
const table=Array.from({length:256},(_,i)=>{
  for(let bit=0;bit<8;bit++)i=(i>>>1)^(i&1?0xedb88320:0);
  return i;
});
function chunk(tag,payload) {
  const p=Buffer.concat([Buffer.from(tag),payload]);
  const crc=p.reduce((acc,c)=>table[(acc^c)&255]^(acc>>>8),0xffffffff)^0xffffffff;
  return Buffer.concat([be(payload.length),p,be(crc>>>0)]);
}
const reports={
 box:{height:2,width:3,x:0,y:0},changed:2,height:2,total:6,width:3,
};
function mask({w=3,h=2,color=0,extra=false}={}) {
  const header=Buffer.concat([be(w),be(h),Buffer.from([8,color,0,0,0])]);
  const filtered=Buffer.from([0,255,0,0,0,0,0,255]);
  return Buffer.concat([Buffer.from([137,80,78,71,13,10,26,10]),chunk("IHDR",header),
    ...(extra?[chunk("tEXt",Buffer.from("not-stock"))]:[]),chunk("IDAT",zlib.deflateSync(filtered)),
    chunk("IEND",Buffer.alloc(0))]);
}
const stock=mask(), pin="a".repeat(64), review={pin,canonical:"reviewed exact canonical",source:"reviewed source"};
const out=(bytes=stock,diff=reports)=>JSON.stringify({diff,mask_base64:bytes.toString("base64")},null,2);
const response={canonical:review.canonical,hash:pin,outputs:out(),graph:{
 output_refs:{diff:"steps.diff",mask_base64:"steps.mask"},outputs:{diff:"object",mask_base64:"string"},
 steps:[
   {id:"diff",operation:"image.diff_png_rgba8@1.0.0",output:"object",implementation:"native",effect:"pure"},
   {id:"mask",operation:"image.diff_mask_png_rgba8@1.0.0",output:"string",implementation:"native",effect:"pure"},
 ],
}};
const button={hidden:true,disabled:true,addEventListener(_event,callback){this.fire=callback;}};
const hash={textContent:pin}, result={hidden:false,textContent:response.outputs};
const inputs={value:"unchanged editor draft"};
const downloads=[];
const context=vm.createContext({atob,btoa,Uint8Array,DataView,PNG_PAIR_PLAN:pin,revision:1,controller:null,result,inputs,
 el:id=>id==="hash"?hash:button,currentPNGPair:()=>context.review,review,
 downloadBinaryPreview:(bytes,mime,name)=>downloads.push([Buffer.from(bytes),mime,name]),response});
vm.runInContext(slice("function galleryFields(","function galleryText(")+
  slice("const pngPairMaskButton ","function currentPNGPair("),context);
const validate=data=>{context.data=data;return vm.runInContext("pngPairMaskBytes(data,review)",context);};
assert.deepEqual(Buffer.from(validate(response)),stock);
assert.deepEqual(downloads,[],"validator must not create a download");
const corrupt=Buffer.from(stock);corrupt[44]^=1;
const wrongProducer=structuredClone(response);
wrongProducer.graph.steps[1].operation="fixture.fake@1.0.0";
const wrongRef=structuredClone(response);
wrongRef.graph.output_refs.mask_base64="inputs.before";
const dataTooLarge=Buffer.alloc(512*1024+1);
for(const invalid of [
  {...response,hash:"0".repeat(64)}, {...response,canonical:"wrong canonical"},wrongProducer,wrongRef,
  {...response,outputs:out(mask({color:6}))}, {...response,outputs:out(mask({w:4}))},
  {...response,outputs:out(corrupt)}, {...response,outputs:out(mask({extra:true}))},
  {...response,outputs:out(Buffer.concat([stock,Buffer.from("trailing")]))},
  {...response,outputs:out(dataTooLarge)},
  {...response,outputs:out(stock,{...reports,box:null})},
  {...response,outputs:out(stock,{...reports,changed:7})},
  {...response,outputs:response.outputs.replace('"diff":','"diff":{},"diff":')},
  {...response,outputs:response.outputs.replace(stock.toString("base64"),stock.toString("base64")+" ")},
]) assert.equal(validate(invalid),null);
const arm=(stamp=1)=>vm.runInContext("armPNGPairMask(response,review,"+stamp+")",context);
arm(0);
assert.equal(button.hidden,true,"late revision must not create an artifact");
arm();
assert.equal(button.hidden,false);
assert.deepEqual(downloads,[],"arming must not create a download");
button.fire();
assert.deepEqual(downloads,[[stock,"image/png","atomloom-pixel-difference-mask.png"]]);
let pending=context.controller={};
button.fire();
context.controller=null;
result.textContent="out of date";
button.fire();
result.textContent=response.outputs;
inputs.value="changed draft";
button.fire();
inputs.value="unchanged editor draft";
hash.textContent="stale pin";
button.fire();
hash.textContent=pin;
context.review={...review};
button.fire();
context.review=review;
context.revision++;
button.fire();
vm.runInContext("clearPNGPairMask()",context);
assert.equal(button.hidden,true);
assert.equal(button.disabled,true);
assert.equal(downloads.length,1);
console.log("PNG pair mask guard: exact output/CRC/provenance, malformed and stale refused, one deliberate local download.");
