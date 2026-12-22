import type { Data, Definition, Example, Version } from "./loom";

// Private samples stay in the tab. An empty editor is still an unsaved edit.
export type TabDraft = {
  text:string; purpose:string; raw:boolean; base?:{name:string;rev:number};
  compositionText?:string;
  saving?:{id?:string;version?:number};
};
export type PendingRun = {name:string;version:number;inputs:Data;command:string};
const scope=(skill?:string)=>skill?".skill."+skill:".library";
const key=(skill?:string)=>"assistant.loom.draft.v2"+scope(skill);
const legacy=(skill?:string)=>"assistant.loom.draft.v1"+(skill?"."+skill:"");
const commandKey=(skill?:string)=>"assistant.loom.command.v1"+scope(skill);

export function readDraft(skill?:string):TabDraft|undefined{
  try{
    const entry=sessionStorage.getItem(key(skill));
    if(entry!==null){
      const d=JSON.parse(entry);
      if(typeof d?.text==="string" && typeof d.purpose==="string" && typeof d.raw==="boolean")return d;
      return;
    }
    if(skill==="purpose")return; // v1 shared this key with the library description.
    const text=sessionStorage.getItem(legacy(skill));
    if(text!==null)return {text,purpose:sessionStorage.getItem(legacy(skill)+".purpose")??"",raw:false};
  }catch{ /* Storage can be blocked. Keep the editor usable in memory. */ }
}

export function writeDraft(skill:string|undefined,value?:TabDraft){
  if(value)sessionStorage.setItem(key(skill),JSON.stringify(value));
  else sessionStorage.removeItem(key(skill));
  if(skill!=="purpose")sessionStorage.removeItem(legacy(skill));
  sessionStorage.removeItem(legacy(skill)+".purpose");
}

export function readRun(skill?:string):PendingRun|undefined{
  try{
    const entry=JSON.parse(sessionStorage.getItem(commandKey(skill))??"null");
    if(typeof entry?.name==="string" && typeof entry.command==="string" &&
      Number.isInteger(entry.version) && entry.inputs && typeof entry.inputs==="object")return entry;
  }catch{ /* No usable receipt. */ }
}
export function writeRun(skill:string|undefined,value?:PendingRun){
  if(value)sessionStorage.setItem(commandKey(skill),JSON.stringify(value));
  else sessionStorage.removeItem(commandKey(skill));
}

export function savedVersion(versions:Version[],d:TabDraft,ex:Example){
  const receipt=d.saving;
  if(!receipt)return;
  const v=versions.find(x=>receipt.id?x.save_id===receipt.id:x.version===receipt.version);
  if(v && (!receipt.version || v.version===receipt.version) && v.purpose===d.purpose &&
    sameResult(v.document,ex.document) && sameResult(v.expected,ex.expected) &&
    sameResult(v.sample,ex.sample) && sameResult(v.presentation??{},ex.presentation??{}) &&
    sameResult(v.connectors??[],ex.connectors??[]) && sameResult(v.http,ex.http) && sameResult(v.browser,ex.browser))return v;
}

// A status transition cannot change the document or the fixtures that the
// owner reviewed. Verify the response before issuing the next command.
export function verifiedRevision(before:Definition,after:Definition,version:number,action:string){
  const previous=before.versions[version-1], current=after?.versions?.[version-1];
  const status:Record<string,string>={test:"tested",approve:"approved",publish:"published",rollback:"published",archive:"archived"};
  const active=["publish","rollback"].includes(action)?version:
    action==="archive" && before.active===version?null:before.active;
  const paused=action==="pause" || (action!=="enable" && before.paused);
  if(!previous || !current || previous.version!==version || !previous.plan?.hash ||
    before.id!==after.id || after.rev!==before.rev+1 || after.active!==active || after.paused!==paused ||
    after.versions.length!==before.versions.length || !sameResult({...previous,status:status[action]??previous.status},current))
    throw new SyntaxError("Сервер не подтвердил состав или статус версии. Обновите формулу перед следующим действием.");
  return after;
}

// Object key order is immaterial. Array order and the type of each value are part of the fixture.
export function sameResult(a:unknown,b:unknown):boolean {
  if(a===b)return true;
  if(!a || !b || typeof a!=="object" || typeof b!=="object" || Array.isArray(a)!==Array.isArray(b))return false;
  return Object.keys(a).length===Object.keys(b).length &&
    Object.entries(a).every(([k,v])=>Object.hasOwn(b,k) && sameResult(v,(b as Data)[k]));
}
