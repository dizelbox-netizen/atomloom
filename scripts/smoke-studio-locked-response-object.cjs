"use strict";
const assert = require("node:assert/strict");
const fs = require("node:fs");
const path = require("node:path");
const vm = require("node:vm");

const js = fs.readFileSync(process.argv[2] ?? path.join(__dirname,"../studio/assets/studio.js"),"utf8");
const begin = js.indexOf("function lockedObjectFields(raw)");
const end = js.indexOf("function renderLockedObjectFields",begin);
assert(begin >= 0 && end > begin);
const galleryFields = (value,keys) => Object.keys(value).sort().join(",") === keys;
const evaluate = context => vm.runInNewContext(js.slice(begin,end)+"; lockedObjectFields",{galleryFields,...context});
const project = evaluate({});
const min = "-9223372036854775808", max = "9223372036854775807";
const integer = type => '{"minimum":'+min+',"maximum":'+max+',"type":'+type+'}';
const root = (props,required) => '{"additionalProperties":false,"properties":{'+props+'},"required":'+JSON.stringify(required)+',"type":"object"}';
const evidence = '{"type":"array","maxItems":64,"items":' +
  root('"rank":'+integer('"integer"')+',"ref":{"type":"string"}',["rank","ref"])+'}';
const raw = root('"decision":{"type":"string"},"effective":'+integer('["integer","null"]')+',"evidence":'+evidence,
  ["decision","effective","evidence"]);
const noTokens = evaluate({JSON:{parse:(s,reviver)=>JSON.parse(s,(key,value)=>reviver(key,value))}});
assert.equal(noTokens(raw),null);
assert.equal(project('{"type":"object"}'),null);
assert.equal(project(evidence),null);
let exact;
JSON.parse("1",(_key,value,context)=>{exact=context?.source;return value;});
if (exact !== "1") {
  assert.equal(project(raw),null);
  console.log("Studio locked response object: browser without token support keeps the exact raw fallback.");
  process.exit(0);
}
const fields = project(raw);
assert.deepEqual(JSON.parse(JSON.stringify(fields)),[
  {name:"decision",kind:"string",nullable:false},
  {name:"effective",kind:"int64",nullable:true,minimum:min,maximum:max},
  {name:"evidence",kind:"records",cap:"64",columns:[
    {name:"rank",kind:"int64",nullable:false,minimum:min,maximum:max},
    {name:"ref",kind:"string",nullable:false},
  ]},
]);
for (const bad of [
  raw.replace(max,"9223372036854775808"), raw.replace(min,"-9223372036854775807"),
  raw.replace(max,'"'+max+'"'), raw.replace(max,"9.223372036854775807e18"),
  raw.replace('"maxItems":64','"maxItems":257'),raw.replace('"maxItems":64','"maxItems":0'),
  raw.replace('"maxItems":64','"maxItems":"64"'),raw.replace('"maxItems":64','"maxItems":64.0'),
  raw.replace('["integer","null"]','["null","integer"]'),raw.replace('["integer","null"]','["integer","null","string"]'),
  raw.replace(/"type":"integer"/,'"type":["integer","null"]'),
  raw.replace('["decision","effective","evidence"]','["decision","effective"]'),
  raw.replace('["decision","effective","evidence"]','["decision","effective","effective"]'),
  raw.replace('"additionalProperties":false','"additionalProperties":true'),
  raw.replace('"additionalProperties":false,"properties":{"rank"','"additionalProperties":true,"properties":{"rank"'),
  raw.replace('"type":"string"','"type":"string","default":"not a field"'),
  root(Array.from({length:5},(_,i)=>'"row'+i+'":'+evidence).join(","),["row0","row1","row2","row3","row4"]),
  root('"unsupported":{"type":"object"}',["unsupported"]),
  root('"wrong-name":{"type":"string"}',["wrong-name"]),
]) assert.equal(project(bad),null,bad);
console.log("Studio locked object view: strict only-known shape, exact int64 and array caps, older-token fallback.");
