// Tests execute the exact Safari script with a private VM, no browser or network.
const {test} = require("node:test");
const assert = require("node:assert/strict");
const {readFileSync} = require("node:fs");
const {join} = require("node:path");
const vm = require("node:vm");
const {webcrypto,createHash} = require("node:crypto");
const source = readFileSync(join(__dirname,"../server/skills/oms-mr-approve/browser.js"),"utf8");
const git = "https://gitlab.ozon.ru";
const url = git + "/example/app/-/merge_requests/7";

async function run(action, opts={}) {
  const chat = action==="react" || action==="inspect_post";
  const args = {action,slot:"result",owner:"owner",sender:"sender",channel:"channel",post:"post",
    digest:createHash("sha256").update("sample").digest("hex"),url,project:"example/app",iid:"7",sha:"first"};
  let reads=0,clicks=0,writes=0;
  const button = {textContent:"Approve",closest:()=>null,getClientRects:()=>[{}],
    matches:()=>opts.disabled,click:()=>clicks++};
  const win={gon:{current_username:"owner"}};
  const fetch=async (path,config)=>{
    assert.equal(config.credentials,"same-origin");
    assert.equal(config.redirect,"error");
    let value;
    if(path==="/api/v4/user") value={id:1,username:opts.other?"other":"owner"};
    else if(path.endsWith("/approvals")) value={approved_by:opts.already||clicks&&!opts.lost?[{user:{id:1}}]:[]};
    else if(path==="/api/v4/projects/example%2Fapp/merge_requests/7") {
      reads++;
      value={web_url:url,iid:7,sha:opts.change===reads?"second":"first",state:opts.closed?"merged":"opened"};
    } else if(path==="/api/v4/users/me") value={id:opts.other?"other":"owner"};
    else if(path==="/api/v4/posts/post") value={id:"post",user_id:"sender",channel_id:"channel",message:opts.edited?"new":"sample"};
    else if(path==="/api/v4/posts/post/reactions") value=opts.already||writes&&!opts.lost?[{post_id:"post",user_id:"owner",emoji_name:"approved"}]:[];
    else if(path==="/api/v4/reactions"){
      assert.equal(config.method,"POST");
      assert.deepEqual(JSON.parse(config.body),{post_id:"post",user_id:"owner",emoji_name:"approved"});
      writes++;
      if(opts.lost)throw Error("ambiguous");
      value={};
    } else throw Error("unexpected request");
    return {ok:true,json:async()=>value};
  };
  const context={args,window:win,location:{origin:opts.redirect?"https://other.invalid":chat?"https://chatzone.o3t.ru":git,href:url},
    document:{querySelectorAll:()=>opts.multiple?[button,button]:[button]},getComputedStyle:()=>({visibility:"visible"}),
    fetch,crypto:webcrypto,TextEncoder,AbortSignal,setTimeout:fn=>setImmediate(fn)};
  vm.runInNewContext("("+source+")(args)",context);
  for(let i=0;i<100 && win.result.status==="waiting";i++)await new Promise(r=>setTimeout(r,1));
  if(win.result.status==="approved"){
    assert.equal(win.result.sha,"first");
    assert.equal(win.result.existing,!!opts.already);
  }
  return [win.result.status,clicks,writes];
}
test("only an unambiguous button for this account and revision is clicked",async()=>{
  assert.deepEqual(await run("inspect_mr"),["ready",0,0]);
  assert.deepEqual(await run("approve"),["approved",1,0]);
  for(const [condition,status] of Object.entries({other:"wrong_account",closed:"not_open",disabled:"no_button",multiple:"no_button",redirect:"page_changed",already:"approved"}))
    assert.deepEqual(await run("approve",{[condition]:true}),[status,0,0]);
  assert.deepEqual(await run("inspect_mr",{already:true,change:2}),["review_changed",0,0]);
  assert.deepEqual(await run("approve",{change:2}),["review_changed",0,0]);
  assert.deepEqual(await run("approve",{change:3}),["review_changed",1,0]);
  assert.deepEqual(await run("approve",{lost:true}),["unknown_outcome",1,0]);
});
test("reaction is verified against the original post without replaying a write",async()=>{
  assert.deepEqual(await run("inspect_post"),["ready",0,0]);
  assert.deepEqual(await run("react"),["reacted",0,1]);
  assert.deepEqual(await run("react",{already:true}),["reacted",0,0]);
  assert.deepEqual(await run("react",{other:true}),["wrong_account",0,0]);
  assert.deepEqual(await run("react",{lost:true}),["reaction_failed",0,1]);
  assert.deepEqual(await run("react",{edited:true}),["message_changed",0,0]);
});
