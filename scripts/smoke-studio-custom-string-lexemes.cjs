const assert = require("node:assert/strict");
const fs = require("node:fs"), vm = require("node:vm");
const js = fs.readFileSync(process.argv[2],"utf8");
const scanner = js.slice(js.indexOf("function stageCustomStringSample("),js.indexOf("function stageDocumentSample("));
const f = vm.runInNewContext(scanner + ";stageCustomStringSample",{Blob,INPUT_LIMIT:512*1024});
const raw = ' { "text" : "old", "nested" : [{"under":-9223372036854775808},9223372036854775807], "unchanged":"\\r" } ';
const value = "\ufeffa,b\r\n1,2\n";
assert.equal(f(raw,"text",value),raw.replace('"old"',JSON.stringify(value)));
for (const invalid of [
  '{"text":"x","\\u0074ext":"y"}',
  '{"text":"x","other":[{"a":1,"\\u0061":2}]}',
  '{"text":null}', '{"not_text":"x"}', '{"text":"x","n":01}',
  '{"text":"x","n":1,}', '{"text":"x","n":1.0}',
  '{"text":"x","n":'+ '['.repeat(34)+'0'+']'.repeat(34)+'}',
  '{"text":"x","n":['+'0,'.repeat(10000)+'0]}',
]) assert.equal(f(invalid,"text",value),null);
assert.equal(f('{"text":"x"}',"text","x".repeat(256*1024+1)),null);
assert.equal(f('{"text":"x","pad":"'+"p".repeat(510*1024)+'"}',"text","x".repeat(3*1024)),null);
console.log("local text span signals and bounds: pass");
