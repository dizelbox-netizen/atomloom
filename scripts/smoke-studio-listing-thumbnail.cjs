const assert=require('node:assert/strict'), fs=require('node:fs'), vm=require('node:vm');
const crypto=require('node:crypto'), {execFileSync}=require('node:child_process');
const path=require('node:path');
const [asset,cli,example]=process.argv.slice(2);
const source=fs.readFileSync(path.join(example,'flow.loom'),'utf8');
const sample=fs.readFileSync(path.join(example,'input.json'),'utf8');
const body=fs.readFileSync(asset,'utf8');
const plan='a687d8895b750b5b6cb1c3adba1c1abd615a2bc895b61d5d97d2b4773b646aa6';
assert.equal(JSON.parse(execFileSync(cli,['contract-text',path.join(example,'flow.loom')])).plan_hash,plan);
const native=(samplePath)=>JSON.stringify(JSON.parse(execFileSync(cli,['run-text',path.join(example,'flow.loom'),'--input',samplePath])),null,2);
const output = native(path.join(example,'input.json'));
const digest = async raw => crypto.createHash('sha256').update(raw).digest('hex');
const elements = new Map(), nav={};
let closes=0, paints=0, fetches=0, decodeHook=null, checkedPNG=null;
function el(id) {
  if (!elements.has(id)) elements.set(id,{hidden:true, width:1,height:1,textContent:'',addEventListener(){},
    getContext:()=>({drawImage:()=>{paints++;}})});
  return elements.get(id);
}
el('hash').textContent=plan;
const importer={addEventListener(){}};
const ctx={el,importer,window:{addEventListener:(n,h)=>{nav[n]=h;}},
  result:{hidden:false},formula:{value:source},inputs:{value:sample},
  location:{hash:'#compose'},kirovMode:false,revision:1,
  atob,btoa,Uint8Array,Blob,DataView,crypto:crypto.webcrypto,hubReviewDigest:digest,
  isReceiptPin:v=>typeof v==='string' && /^[a-f0-9]{64}$/.test(v),
  fetch(){fetches++; throw Error('unexpected fetch');},
  createImageBitmap:async blob=>{
    const bytes=Buffer.from(await blob.arrayBuffer());
    if (decodeHook) await decodeHook();
    checkedPNG=bytes;
    return {width:bytes.readUInt32BE(16),height:bytes.readUInt32BE(20),close(){closes++;}};
  },
  KIROV_PHOTO_CAP:128*1024};
const part=(a,b)=>body.slice(body.indexOf(a),body.indexOf(b));
vm.runInNewContext(part('async function verifyKirovPNG(','async function readKirovPNG(')+
  part('const LISTING_THUMBNAIL_PLAN','const listingJPEGPanel')+
  part('function listingThumbnailGraph(','function currentListingJPEG(')+
  part('async function armListingThumbnail(','const DUAL_CAPTURE_PLAN'),ctx);
const view=el('studio-listing-thumbnail'), label=el('studio-listing-thumbnail-caption');
const graph={outputs:{attachment:'object',verified_listing:'records'},
  output_refs:{attachment:'steps.attachment',verified_listing:'steps.verified_listing'}};
const ticket=()=>({revision:ctx.revision,source:ctx.formula.value,sample:ctx.inputs.value,route:ctx.location.hash});
const arm=(data={hash:plan,outputs:output,graph},t=ticket())=>ctx.armListingThumbnail(data,t);
const valid={hash:plan,outputs:output,graph};
const change=fn=>{const o=JSON.parse(output); fn(o); return {...valid,outputs:JSON.stringify(o,null,2)};};
(async()=>{
  await arm();
  assert(!view.hidden && label.textContent.includes('m2bomber:00000000000000000061') && label.textContent.includes('10 × 18'));
  assert.equal(paints,1); assert.equal(closes,2);
  assert.equal(checkedPNG.toString('base64'),JSON.parse(output).attachment.thumbnail.png);
  const synthetic=JSON.parse(sample); synthetic.listing_id='mirkvartir:00000000000000000061';
  const tmp=fs.mkdtempSync(path.join(require('node:os').tmpdir(),'kirov-canvas-test-'));
  try {
    const input=path.join(tmp,'b.json');
    ctx.inputs.value=JSON.stringify(synthetic); fs.writeFileSync(input,ctx.inputs.value);
    await arm({...valid,outputs:native(input)});
    assert(!view.hidden && label.textContent.includes('mirkvartir:00000000000000000061'));
  } finally {fs.rmSync(tmp,{recursive:true});}
  ctx.inputs.value=sample;
  for (const altered of [
    {...valid,hash:'0'.repeat(64)}, {...valid,graph:{...graph,outputs:{...graph.outputs,extra:'records'}}},
    change(x=>x.attachment.id='mirkvartir:00000000000000000061'), change(x=>x.verified_listing[0].source='mirkvartir'),
    change(x=>x.attachment.thumbnail.width=64),change(x=>x.attachment.thumbnail.png_sha256='0'.repeat(64)),
    change(x=>x.attachment.thumbnail.source_sha256='0'.repeat(64)),change(x=>x.attachment.thumbnail.png+='='),
    change(x=>x.attachment.thumbnail.arbitraryURL='https://not-accessed.test'),
    {...valid,outputs:output.replace('"width": 10','"width": 10, "width": 10')},
  ]) {
    ctx.clearListingThumbnail();
    const before=paints;
    await arm(altered);
    assert(view.hidden && !label.textContent && paints===before);
  }
  let release, reached, phase=0;
  const entered=new Promise(resolve=>{reached=resolve;});
  decodeHook=async()=>{if (++phase===2) {reached(); await new Promise(resolve=>{release=resolve;});}};
  const waiting=arm();
  await entered;
  ctx.revision++;
  ctx.clearListingThumbnail();
  release(); await waiting;
  assert(view.hidden && label.textContent==='' && el('studio-listing-thumbnail-canvas').width===1);
  decodeHook=null;
  await arm();
  assert(!view.hidden);
  ctx.location.hash='#catalog'; nav.hashchange();
  assert(view.hidden && !label.textContent);
  assert.equal(fetches,0);
  console.log('Listing thumbnail: real stock PNG/IDs, exact byte parity, tamper refusals, late bitmap and route teardown, no fetch.');
})().catch(error=>{console.error(error);process.exitCode=1;});
