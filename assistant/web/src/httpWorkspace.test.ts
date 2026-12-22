import { expect, it } from "vitest";
import { httpWorkspace, openHTTPDocument } from "./httpWorkspace";
import { portableDraft } from "./components/ConnectorExecution";
import { parseDraft } from "./formulaEditor";

const profiles = {
  get: {name: "http.get", version: "1.0.0", effect: "read", inputs: {url:"string"}, output:"string"},
  post: {name: "http.post_json_if", version: "1.0.0", effect: "external",
    inputs: {url:"string", enabled:"bool", body:"object"}, output:"string"},
};
const get = {id: "fetch", use:"http.get@1.0.0", with:{url:{ref:"inputs.url"}}};
const doc = {name:"local-test",schema:1,inputs:{url:"string"},steps:[get],outputs:{raw:{ref:"steps.fetch"}}};
const read = {step:"fetch",url:"https://example.invalid/status",body:"off"};
const open = (data: unknown) => openHTTPDocument(JSON.stringify(data), profiles);

it("opens CLI documents without deriving permissions or example responses from a URL", () => {
  expect(open(doc)).toMatchObject({atom:profiles.get, url:"",body:"",sample:{url:""}});
  const single = open({document:doc, sample:{url:read.url}, reads:[read]});
  expect(single).toMatchObject({atom:profiles.get, url:read.url, body:read.body});
});

it("round-trips a standalone HTTP workspace and always resolves atom descriptors on this host", () => {
  const post = {step:"change",url:read.url,body:{enabled:true}};
  const check = {...get,id:"verify",depends_on:["change"]};
  const update = {id:"change",use:"http.post_json_if@1.0.0",depends_on:["fetch"],
    with:{url:{ref:"inputs.url"},body:{value:post.body},enabled:{value:true}}};
  const compare = {id:"confirm",use:"logic.equal_string@1.0.0",with:{a:{ref:"steps.verify"},b:{value:"on"}}};
  const document = {...doc, steps:[get,update,check,compare],outputs:{verified:{ref:"steps.confirm"}}};
  const pack = {document,sample:{url:read.url},expected:{verified:true},presentation:{steps:{verify:{title:"Read final value"}}},
    reads:[read,{...read,step:"verify",body:"on"}],post};
  const item = open(pack);
  expect(item).toMatchObject({...pack, atom:profiles.get,post_atom:profiles.post});
  const {text,reads,post:write} = portableDraft(item);
  expect(httpWorkspace(parseDraft(text)!,reads,write)).toEqual(pack);
  expect(open({...pack,document:{...document,name:"another-system"}})).toMatchObject({post_atom:profiles.post});
  for(const patch of [{post_atom:{effect:"pure"}}, {bearer:"no"}, {live:true}, {reads:[read,read]},
    {post:{...post,body:null}}, {post:{...post,step:"other"}}, {post:{...post,headers:{}}}])
    expect(()=>open({...pack,...patch})).toThrow();
});

it("rejects invalid files, unsupported versions and forged effects", () => {
  for (const item of [{}, null, {...doc,steps:[]}, {...doc,steps:[{...get,use:"http.get@2.0.0"}]},
    {document:doc,reads:[{...read,body:1}]}, {document:doc,reads:[read],post:{}}, {document:doc,atom:{effect:"read"}}])
    expect(()=>open(item)).toThrow();
  expect(()=>openHTTPDocument(JSON.stringify(doc),{})).toThrow();
  expect(()=>openHTTPDocument('{"document":{},"document":{}}',profiles)).toThrow();
});
