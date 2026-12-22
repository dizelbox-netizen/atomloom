import { validBrowserReplay } from "./browserReplay";
import { atomKey, parseDraft, type Atom, type Draft } from "./formulaEditor";
import { formulaValueError, parseFormulaJSON } from "./formulaJSON";
import { openHTTPDocument, type HTTPProfiles } from "./httpWorkspace";
import { sameResult } from "./loomDraft";
import { pretty, type Data, type Plan } from "./loom";

export type Stage = {
  id: string; profile: "browser" | "http-action" | "http-read"; document: Draft["document"]; input: Data;
  gets?: {step:string; url:string}[]; post?: {step:string; url:string; body:Data};
  bind?: Record<string,{stage:string;output:string}>;
};
export type Observations = Record<string, string | boolean>;
export type Sequence = {schema:1; stages:Stage[]};
export type Replies = {schema:1; stages:Record<string,Observations>};
export type Preset = {key:string; stage:Omit<Stage,"id">; replies:Observations};
type Action = {step:string; atom:string; op:string; url:string; selector?:string; text?:string};
export type StageView = Pick<Stage,"id"|"profile"|"gets"|"post"|"bind"> & {
  plan:Plan; verification_step:string; actions?:Action[];
  requests?:{step:string;method:"GET"|"POST";conditional:boolean}[];
};
export type StageResult = {id:string; profile:string; plan_sha256:string; steps:string[]; outputs:Data; checks?:Record<string,boolean>; delivery?:"simulated"|"skipped"};
export type Inspection = {mode:"plan"|"replay";plan:{schema:1;scope_sha256:string;stages:StageView[]};
  result?:{mode:"replay";scope_sha256:string;verified:boolean;stopped_at?:string;stages:StageResult[]}};

export function httpPreset(data:unknown, profiles:HTTPProfiles):Preset {
  const d=openHTTPDocument(pretty(data),profiles);
  const reads="reads" in d?d.reads:[{step:d.document.steps.find(s=>s.use===atomKey(d.atom))!.id, url:d.url,body:d.body}];
  return {key:"http:"+d.document.name, stage:{profile:"post" in d?"http-action":"http-read",document:d.document,input:d.sample,
    gets:reads.map(({step,url})=>({step,url})),..."post" in d?{post:d.post}:{}},
    replies:Object.fromEntries(reads.map(({step,body})=>[step,body]))};
}
export function browserPreset(d:Draft & {replay:Observations}):Preset {
  return {key:"browser:"+d.document.name,stage:{profile:"browser",document:d.document,input:d.sample},replies:d.replay};
}
export function chain(items:Preset[]):{sequence:Sequence;replies:Replies}{
  return {sequence:{schema:1,stages:items.map(({stage},i)=>({...stage,id:"s"+(i+1)}))},
    replies:{schema:1,stages:Object.fromEntries(items.map((item,i)=>["s"+(i+1),item.replies]))}};
}

const object=(x:unknown):x is Data=>!!x && typeof x==="object" && !Array.isArray(x);
const id=(x:unknown):x is string=>typeof x==="string" && /^[a-zA-Z][a-zA-Z0-9_-]{0,63}$/.test(x);
export function readSequence(text:string):Sequence {
  const spec=parseFormulaJSON(text);
  if(!object(spec)||spec.schema!==1||Object.keys(spec).length!==2||!Array.isArray(spec.stages)||spec.stages.length>16||
      formulaValueError("object",spec))throw Error("Нужен документ с полями schema и stages. Допускается до 16 этапов.");
  const names=new Set<string>();
  for(const [i,s] of spec.stages.entries()){
    const prefix="Этап "+(i+1)+". ";
    if(!object(s)||!id(s.id)||names.has(s.id)||!["browser","http-read","http-action"].includes(String(s.profile))||
        !parseDraft(pretty({document:s.document,sample:s.input,expected:{}})))throw Error(prefix+"Проверьте ID, профиль, формулу и её входы.");
    const fields=["id","profile","document","input","bind"];
    if(s.profile!=="browser"){
      fields.push("gets");
      if(!Array.isArray(s.gets)||!s.gets.every(g=>object(g)&&id(g.step)&&typeof g.url==="string"&&Object.keys(g).length===2))
        throw Error(prefix+"Укажите шаги GET и их адреса.");
    }
    if(s.profile==="http-action"){
      fields.push("post");
      if(!object(s.post)||!id(s.post.step)||typeof s.post.url!=="string"||!object(s.post.body)||Object.keys(s.post).length!==3)
        throw Error(prefix+"Укажите шаг POST, адрес и тело запроса.");
    }
    if(Object.keys(s).some(k=>!fields.includes(k)))throw Error(prefix+"Есть лишние поля. Настройки доступа здесь не принимаются.");
    if("bind" in s && (!object(s.bind)||!Object.values(s.bind).every(b=>object(b)&&id(b.stage)&&names.has(b.stage)&&id(b.output)&&Object.keys(b).length===2)))
      throw Error(prefix+"Связи могут вести только к выходам предыдущих этапов.");
    names.add(s.id);
  }
  return spec as Sequence;
}
export function readReplies(text:string):Replies {
  const data=parseFormulaJSON(text);
  if(!object(data)||data.schema!==1||Object.keys(data).length!==2||!object(data.stages)||
    !Object.entries(data.stages).every(([key,row])=>id(key)&&object(row)&&Object.entries(row).every(([name,v])=>id(name)&&
      (typeof v==="boolean"||typeof v==="string"))))throw Error("Укажите ответы по ID этапа и шага. Для GET нужен текст, для проверки в браузере — true или false.");
  return data as Replies;
}

export function matchesSequence(spec:Sequence, replies:Replies|undefined, value:Inspection){
  const trial=!!replies;
  const {plan,result}=value;
  if(value.mode!==(trial?"replay":"plan") || plan.schema!==1 || !/^[a-f0-9]{64}$/.test(plan.scope_sha256) ||
     plan.stages.length!==spec.stages.length || !!result!==trial || formulaValueError("object",value))return false;
  if(result && (result.mode!=="replay"||result.scope_sha256!==plan.scope_sha256||typeof result.verified!=="boolean"||
    !result.stages.length||result.stages.length>spec.stages.length||
    (result.verified?result.stages.length!==spec.stages.length||result.stopped_at!==undefined:
      result.stopped_at!==result.stages.at(-1)?.id)))return false;
  return spec.stages.every((s,i)=>{
    const v=plan.stages[i], r=result?.stages[i], nodes=v.plan.nodes;
    const source=new Map(s.document.steps.map(step=>[step.id,step.use]));
    if(v.id!==s.id||v.profile!==s.profile||!sameResult(v.bind,s.bind)||!sameResult(v.gets,s.gets)||!sameResult(v.post,s.post)||
       v.plan.outputs.verified!=="bool"||s.document.outputs.verified?.ref!=="steps."+v.verification_step||
       nodes.length!==source.size||new Set(nodes.map(n=>n.id)).size!==nodes.length||
       nodes.some(n=>source.get(n.id)!==atomKey(n.atom)))return false;
    const effects=nodes.filter(n=>n.atom.effect!=="pure");
    if(s.profile==="browser"){
      if(!v.actions||v.requests||v.actions.length!==effects.length||v.actions.some((a,j)=>a.step!==effects[j].id||
        a.atom!==atomKey(effects[j].atom)||(a.op==="click")!==(effects[j].atom.effect==="external")))return false;
    }else if(!v.requests||v.actions||v.requests.length!==effects.length||v.requests.some((a,j)=>a.step!==effects[j].id||
      a.method!==(effects[j].atom.effect==="external"?"POST":"GET")))return false;
    if(r && s.profile==="browser" && (!replies || !validBrowserReplay({...r,mode:"replay"},v.plan,s.document,replies.stages[s.id])))return false;
    if(r && (!sameResult(Object.keys(r.outputs).sort(),Object.keys(v.plan.outputs).sort()) ||
      Object.entries(v.plan.outputs).some(([k,kind])=>!!formulaValueError(kind,r.outputs[k]))))return false;
    return !r || (r.id===s.id&&r.profile===s.profile&&r.plan_sha256===v.plan.hash&&
      sameResult(r.steps,nodes.map(n=>n.id))&&r.outputs.verified===(result!.verified||i<result!.stages.length-1)&&
      (effects.some(n=>n.atom.effect==="external")?["skipped","simulated"].includes(r.delivery??""):r.delivery===undefined));
  });
}

export function profilesFor(profile:Stage["profile"],browser:Atom[],http:HTTPProfiles){
  return profile==="browser"?browser:[http.get,...profile==="http-action"?[http.post]:[]].filter((a):a is Atom=>!!a);
}
