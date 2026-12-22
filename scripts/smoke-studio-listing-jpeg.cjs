const assert = require('node:assert/strict'), fs = require('node:fs'), vm = require('node:vm');
const child = require('node:child_process'), path = require('node:path');
const [asset,cli,example] = process.argv.slice(2);
const script = fs.readFileSync(asset,'utf8');
const piece = (a,b) => script.slice(script.indexOf(a),script.indexOf(b));
const editor = fs.readFileSync(path.join(example,'input.json'),'utf8').replace(/"jpeg_data"\s*:\s*"[^"]*"/,'"jpeg_data":"owner-unmodified"');
const source = fs.readFileSync(path.join(example,'flow.loom'),'utf8');
const jpeg = Buffer.from(JSON.parse(fs.readFileSync(path.join(example,'input.json'),'utf8')).jpeg_data,'base64');
const entries = new Map(), nav = {}, observers = {};
let opens = 0, reads = 0, fetches = 0, wipes = 0;
const el = key => {
  if (!entries.has(key)) entries.set(key,{files:[],value:'',open:true,events:{},hidden:true,
    addEventListener(name,fn){this.events[name]=fn;},click(){opens++;}});
  return entries.get(key);
};
const formula = {value:source,addEventListener:(name,fn)=>observers[name]=fn};
const env = {formula,inputs:{value:editor},importer:el('importer'),el,window:{addEventListener:(n,fn)=>nav[n]=fn},
  Blob,Uint8Array,location:{hash:'#compose'},kirovMode:false,localDocumentStaged:'',controller:null,
  revision:0, LISTING_THUMBNAIL_PLAN:'a687d8895b750b5b6cb1c3adba1c1abd615a2bc895b61d5d97d2b4773b646aa6',
  JPEG_GEOMETRY_CAP:256*1024,INPUT_LIMIT:512*1024,REQUEST_LIMIT:1024*1024,
  sampleFileBase64:bytes=>Buffer.from(bytes).toString('base64'),clearListingThumbnail:()=>{wipes++;},
  fetch:()=>{fetches++;throw Error('must not run');}};
const graph={inputs:{cards:'records',jpeg_data:'string',listing_id:'string',polygon:'array'},
  outputs:{attachment:'object',verified_listing:'records'},
  output_refs:{attachment:'steps.attachment',verified_listing:'steps.verified_listing'}};
vm.createContext(env);
vm.runInContext(piece('function exactObjectMemberSpan(','function stageExactNextState(')+
  piece('const listingJPEGPanel = ','const samePhotoPanel = '),env);
const state=()=>vm.runInContext('listingJPEGOverlay',env);
const from=name=>el('studio-listing-jpeg-'+name);
const set=bytes=>{from('file').files=[{size:bytes.length,arrayBuffer:async()=>{reads++;return Uint8Array.from(bytes).buffer;}}];};
const apply=()=>from('apply').events.click();
const prepared={hash:env.LISTING_THUMBNAIL_PLAN,graph};
(async()=>{
  env.armListingJPEG({...prepared,hash:'0'.repeat(64)});
  assert(from('stage').hidden);
  env.armListingJPEG(prepared);
  assert(!from('stage').hidden);
  from('pick').events.click();
  assert.equal(opens,1);
  assert.equal(reads,0);
  set(jpeg);
  await apply();
  assert.equal(reads,1);
  assert.equal(env.inputs.value,editor);
  const staged=state().sample;
  assert.equal(JSON.parse(staged).jpeg_data,jpeg.toString('base64'));
  assert.equal(staged.replace(JSON.stringify(jpeg.toString('base64')),'"owner-unmodified"'),editor);
  assert(!from('status').textContent.includes(jpeg.toString('base64')));
  const tmp=fs.mkdtempSync(path.join(require('node:os').tmpdir(),'kirov-one-shot-test-'));
  try {
    const input=path.join(tmp,'private-bound.json');
    fs.writeFileSync(input,staged);
    const output=JSON.parse(child.execFileSync(cli,['run-text',path.join(example,'flow.loom'),'--input',input]));
    assert.equal(output.attachment.id,'m2bomber:00000000000000000061');
    assert.equal(output.attachment.thumbnail.width,10);
  } finally {fs.rmSync(tmp,{recursive:true});}
  // A signed int64 outside the JS exact range survives byte-for-byte.
  const wide=editor.replace('"cards": [','"cards": [9223372036854775807,');
  assert.match(env.spliceListingJPEG(wide,'test'),/9223372036854775807/);
  env.inputs.value=editor.replace('"jpeg_data":','"jpeg_data":"duplicate","jpeg_data":');
  set(jpeg);
  await apply();
  assert.equal(state(),null); assert.equal(reads,1);
  env.inputs.value=editor;
  set(Buffer.alloc(256*1024+1));
  await apply();
  assert.equal(state(),null); assert.equal(reads,1);
  set(Buffer.from([0,1,2,3])); await apply();
  assert.equal(state(),null); assert.equal(reads,2);
  let release;
  from('file').files=[{size:jpeg.length,arrayBuffer:()=>new Promise(r=>{release=r;})}];
  const pending=apply();
  nav.hashchange();
  release(Uint8Array.from(jpeg).buffer);
  await pending;
  assert.equal(state(),null); assert(from('stage').hidden);
  // The existing ordinary request branch alone snapshots the overlay before
  // clearing, uses the unchanged endpoint and gives only canvas the raw input.
  assert(script.includes('const stagedJPEG = requested === "preview"'));
  assert(script.indexOf('const stagedJPEG =') < script.indexOf('cancelCurrent("Previous request discarded.");',script.indexOf('const stagedJPEG =')));
  assert(script.includes('stagedJPEG?.sample ?? stagedSamePhoto?.sample ?? customOverlay?.sample ?? inputs.value'));
  assert(script.includes('submittedSample:sample'));
  assert(script.includes('ticket.submittedSample ?? ticket.sample'));
  assert(script.includes('!localDocumentStaged && !stagedJPEG && !stagedSamePhoto && !customOverlay ?'));
  assert.equal(fetches,0);
  assert(wipes>=1);
  console.log('Local JPEG: explicit picker, exact shadow splice, stock success, duplicate/cap/non-JPEG/stale refusal, zero staging fetch.');
})().catch(err=>{console.error(err);process.exitCode=1;});
