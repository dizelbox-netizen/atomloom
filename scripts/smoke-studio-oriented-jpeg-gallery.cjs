"use strict";
const fs=require("node:fs"), assert=require("node:assert/strict"),vm=require("node:vm"),path=require("node:path");
const file=process.argv[2], s=fs.readFileSync(file,"utf8");
const a=s.indexOf("function sampleOrientedJPEG("), b=s.indexOf("let customStringOverlay",a);
const magic=vm.runInNewContext(s.slice(a,b)+";sampleOrientedJPEG");
const data=JSON.parse(fs.readFileSync(process.argv[3]??path.join(__dirname,"../examples/saved-jpeg-oriented-png/input.json"),"utf8")).data,jpeg=Buffer.from(data,"base64");
assert(magic(jpeg,{size:jpeg.length,type:"image/jpeg"}));
assert(magic(jpeg,{size:jpeg.length,type:""}));
assert(magic(jpeg,{size:jpeg.length,type:"application/octet-stream"}));
for (const [bytes,file] of [[jpeg,{size:jpeg.length,type:"image/png"}],[jpeg,{size:jpeg.length+1,type:"image/jpeg"}],
 [Buffer.from([255,216,0]),{size:3,type:"image/jpeg"}],[Buffer.from([137,80,78,71]),{size:4,type:"image/jpeg"}],
 [Buffer.concat([jpeg,Buffer.alloc(256*1024)]),{size:jpeg.length+256*1024,type:"image/jpeg"}]])
 assert(!magic(bytes,file));
const i=s.indexOf("function stageDocumentSample"), j=s.indexOf("\nfunction ",i+10);
const stage=vm.runInNewContext(s.slice(i,j)+";stageDocumentSample");
assert.equal(stage('  { "data" : "" }\n',data,"data",["data"]),'  { "data" : '+JSON.stringify(data)+' }\n');
assert.equal(stage('{"data":"","data":""}',data,"data",["data"]),null);
const handler=s.slice(s.indexOf('sampleTextApply.addEventListener("click"'),s.indexOf('sampleTextUndo.addEventListener("click"'));
assert(handler.includes('if (jpeg && !sampleOrientedJPEG(bytes,file))'));
assert(handler.includes('(!wav')===false); // ZIP remains an independent format guard.
assert(handler.includes('documentType && !wav && !jpeg'));
assert(handler.includes('orientedJPEGRouteEpoch !== jpegEpoch'));
assert.match(handler,/if \(documentType\) \{[\s\S]+?stageDocumentSample[\s\S]+?\} else \{[\s\S]+?sample_load_png/);
assert(s.includes('previewPNG.route !== location.hash')&&s.includes('previewPNG.sample !== inputs.value'));
assert(fs.readFileSync(path.join(path.dirname(file),"index.html"),"utf8").includes("Скачанный файл рабочей области будет содержать это фото"));
console.log("Oriented JPEG Gallery: exact local Base64 stage, bounded JPEG magic/MIME, explicit PNG download guards.");
