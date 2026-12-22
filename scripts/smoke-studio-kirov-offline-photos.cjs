"use strict";
const assert = require("node:assert/strict");
const fs = require("node:fs");
const path = require("node:path");
const vm = require("node:vm");
const {webcrypto} = require("node:crypto");

const js = fs.readFileSync(process.argv[2] ?? path.join(__dirname,"../studio/assets/studio.js"),"utf8");
function extract(start,end) {
  const i=js.indexOf(start), j=js.indexOf(end,i);
  assert(i>=0 && j>i);
  return js.slice(i,j);
}
let exact;
JSON.parse("1",(_key,value,context)=>{exact=context?.source;return value;});
if (exact !== "1" || typeof "".isWellFormed !== "function") {
  console.log("SKIP: photo archive projection needs exact JSON token support.");
  process.exit(0);
}
// The outline below exercises JS content and policy only. Independent offline
// browser QA exercises actual PNG decoding, file/download UX, and thumbnails.
const {readKirovPNG,parseKirovPrior,kirovPhotoExports}=vm.runInNewContext(
  extract("const KIROV_PHOTO_CAP","const kirovPrivateFields") +
  extract("function decodeKirovSnapshot","const kirovSnapshotViewer") +
  ";({readKirovPNG,parseKirovPrior,kirovPhotoExports})",{
    Blob,TextEncoder,atob,btoa,crypto:webcrypto,kirovPrivate:()=>null,KIROV_PRIVATE_PRIOR_CAP:256*1024,
    galleryFields:(value,keys)=>value && Object.keys(value).sort().join(",")===keys,
    isReceiptPin:x=>typeof x==="string" && /^[0-9a-f]{64}$/.test(x),
    createImageBitmap:async blob=>{
      const view=new DataView(await blob.arrayBuffer());
      return {width:view.getUint32(16),height:view.getUint32(20),close(){}};
    }
  });
const sampleA="iVBORw0KGgoAAAANSUhEUgAAAAMAAAACCAYAAACddGYaAAAAEUlEQVR4nGM4za36H4YZkDkAmCQL3cJfjXQAAAAASUVORK5CYII=";
const sampleB="iVBORw0KGgoAAAANSUhEUgAAAAIAAAADCAYAAAC56t6BAAAAEUlEQVR4nGMQNH36H4QZMBgApPcM/Rll2gkAAAAASUVORK5CYII=";
const toFile=base64=>new Blob([Buffer.from(base64,"base64")]);
const text=bytes=>Buffer.from(bytes).toString();
const IDs=["m2bomber:999980061","mirkvartir:999980062"];
const rowA='{"id":"'+IDs[0]+'","lat_e6":0,"lon_e6":0,"price_rub":9223372036854775807,"source":"m2bomber","title":"\\u003cscript\\u003e\\u0026\\""}';
const rowB='{"id":"'+IDs[1]+'","lat_e6":0,"lon_e6":0,"price_rub":17,"source":"mirkvartir"}';
const registry="["+rowA+","+rowB+"]";
const snapshots=(priorPhotos,pngs)=>({ids:IDs,priorPhotos,pngs});

(async ()=>{
  const pngs=await Promise.all([sampleA,sampleB].map(s=>readKirovPNG(toFile(s))));
  const first=kirovPhotoExports(registry,IDs,snapshots(await parseKirovPrior("[]"),pngs),0);
  const archive=text(first[0]), report=text(first[1]);
  assert(report.includes('id="new-pngs">2<')&&report.includes('id="new-png-bytes">148<'));
  assert(report.includes('9223372036854775807 ₽')&&report.includes('&lt;script&gt;&amp;&quot;'));
  assert(report.includes("default-src 'none'; img-src data:; base-uri 'none'; form-action 'none'"));
  assert(!report.includes("<script")&&!report.includes("https://"));
  assert.equal(JSON.parse(archive).snapshot,registry);
  const prior=await parseKirovPrior(archive);
  const [state,page]=kirovPhotoExports(registry,IDs,snapshots(prior,[pngs[0],null]),1);
  const next=JSON.parse(text(state));
  assert.equal(next.photos[1][2],"missing_this_capture");
  assert.equal(next.photos[1][1],pngs[1].digest);
  assert.match(text(page),/id="price-changes">1<.*id="new-pngs">0<.*id="new-png-bytes">0</);
  const outside=JSON.parse(text(kirovPhotoExports(registry,[IDs[1]],snapshots(prior,[pngs[1],null]),0)[0]));
  assert.equal(outside.photos[0][2],"not_observed");
  assert.equal(outside.photos[0][1],pngs[0].digest);
  const dedup=JSON.parse(text(kirovPhotoExports(registry,IDs,snapshots(await parseKirovPrior("[]"),[pngs[0],pngs[0]]),0)[0]));
  assert.equal(dedup.photos.length,2);
  assert.equal(dedup.images.length,1);
  await assert.rejects(parseKirovPrior(archive.replace(sampleA,sampleB)));
  await assert.rejects(parseKirovPrior(archive+"\n"));
  await assert.rejects(readKirovPNG(new Blob([Buffer.from(sampleA,"base64"),"extra"])));
  await assert.rejects(readKirovPNG(new Blob([new Uint8Array(128*1024+1)])));
  console.log("Studio offline photos: exact registry, raw PNG digest dedup, retained status, escaping and tampered archive refusal.");
})().catch(err => { console.error(err);process.exitCode=1; });
