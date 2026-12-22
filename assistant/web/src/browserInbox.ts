import { atomKey, type Atom } from "./formulaEditor";
import type { Version } from "./loom";

export type InboxLink={page:string;templates:Record<string,string>;number?:string};
export type LinkPorts={page:string;gets:string[];reserved?:{key:string;step:string;port:string}[]};
export type BrowserProfile={atoms:Atom[];operations:Record<string,string>};

// Only a direct URL port of the registered open/GET operation can be varied.
export function browserPorts(v:Version,profile:BrowserProfile):LinkPorts{
  const keys=profile.atoms.map(atomKey);
  const pages:string[]=[], gets=new Set<string>();
  const reserved:NonNullable<LinkPorts["reserved"]>=[];
  for(const step of v.document.steps){
    if(keys.filter(key=>key===step.use).length!==1 || !Object.hasOwn(profile.operations,step.use))continue;
    const op=profile.operations[step.use];
    for(const [port,{ref}] of Object.entries(step.with??{})){
      if(!ref?.startsWith("inputs."))continue;
      const key=ref.slice(7);
      if(port!=="url" || !["open","get"].includes(op) || v.inputs[key]!=="string"){
        reserved.push({key,step:step.id,port});
      }else if(op==="open")pages.push(key);
      else gets.add(key);
    }
  }
  const page=pages.length===1?pages[0]:"";
  gets.delete(page);
  return {page,gets:[...gets],...(reserved.length?{reserved}:{})};
}

// Validate the original path first. URL() would silently resolve "." and "..".
function split(value:unknown){
  if(typeof value!=="string" || value.length>2048 || /[\s?#@%\\]/.test(value))return;
  const match=/^(https:\/\/(?:[A-Za-z0-9.-]+|\[[0-9a-fA-F:.]+\])(?::[0-9]+)?|http:\/\/127\.0\.0\.1:[0-9]+)\/(.*)$/.exec(value);
  if(!match)return;
  try{
    const url=new URL(match[1]);
    if(!url.hostname || url.port==="0")return;
  }catch{return;}
  const path=match[2].split("/");
  if(path.some(p=>p!=="{id}" && (!/^[A-Za-z0-9._~-]+$/.test(p) || p==="." || p==="..")))return;
  return {origin:match[1],path};
}

function validNumber(value:string,asNumber=false){
  return /^[1-9][0-9]{0,18}$/.test(value) && (asNumber?Number.isSafeInteger(Number(value)):
    value.length<19 || value<="9223372036854775807");
}

export function linkNumber(template:string,url:unknown,asNumber=false):string|undefined{
  const t=split(template),sample=split(url);
  if(!t || !sample || t.origin!==sample.origin || t.path.length!==sample.path.length ||
    t.path.filter(x=>x==="{id}").length!==1)return;
  const id=sample.path[t.path.indexOf("{id}")];
  return validNumber(id,asNumber) && template.replace("{id}",id)===url ? id : undefined;
}

export function templateChoices(url:unknown,id?:string){
  const parts=split(url);
  if(!parts || parts.path.includes("{id}"))return [];
  const {origin,path}=parts;
  return path.flatMap((part,i)=>validNumber(part) && (!id || id===part)?
    [origin+"/"+path.map((segment,n)=>i===n?"{id}":segment).join("/")]:[]);
}

export function suggestLink(ports:LinkPorts,v:Version,pageTemplate=templateChoices(v.sample[ports.page]).at(-1)??""):InboxLink{
  const {page,gets}=ports;
  const templates:Record<string,string>={[page]:pageTemplate};
  const id=linkNumber(pageTemplate,v.sample[page]);
  if(id)for(const key of gets){
    const choices=templateChoices(v.sample[key],id);
    if(choices.length===1)templates[key]=choices[0];
  }
  return {page,templates};
}

export function validateLink(link:InboxLink,ports:LinkPorts,v:Version){
  if(!ports.page || ports.page!==link.page)return "Шаг открытия страницы должен брать адрес из строкового входа формулы.";
  if(Object.keys(link.templates).length>9)return "Оставьте шаблон страницы и не больше восьми адресов GET. Для остальных адресов задайте постоянные значения.";
  const conflict=ports.reserved?.find(p=>Object.hasOwn(link.templates,p.key) || link.number===p.key);
  if(conflict)return "Вход «"+conflict.key+"» также используется в поле «"+conflict.port+"» шага «"+conflict.step+"». Укажите для этого поля отдельный вход или постоянное значение.";
  if(link.number!==undefined && Object.values(v.document.outputs??{}).some(port=>port.ref==="inputs."+link.number))
    return "Номер нельзя передать прямо на выход формулы. Выберите другой вход или оставьте постоянное значение.";
  const id=linkNumber(link.templates[link.page],v.sample[link.page],link.number!==undefined);
  if(!id)return "Шаблон страницы должен совпадать со ссылкой из примера. Замените одно положительное число в пути на {id}.";
  for(const [key,pattern] of Object.entries(link.templates)){
    if(key!==link.page && !ports.gets.includes(key))return "Вход «"+key+"» не задаёт адрес GET.";
    if(linkNumber(pattern,v.sample[key])!==id)return "Шаблон «"+key+"» должен давать адрес из примера с тем же номером "+id+".";
  }
  if(link.number!==undefined && (v.inputs[link.number]!=="int64" || !Number.isSafeInteger(v.sample[link.number]) ||
    String(v.sample[link.number])!==id))return "Выберите целочисленный вход со значением "+id+" в примере.";
  return "";
}

export function previewNumber(link:InboxLink,url:string){
  const id=linkNumber(link.templates[link.page],url,link.number!==undefined);
  return id && Object.values(link.templates).every(pattern=>pattern.replace("{id}",id).length<=2048)?id:undefined;
}

export function rulesLink(skill:string){
  return "?page=inbox&settings=rules&skill="+encodeURIComponent(skill);
}
