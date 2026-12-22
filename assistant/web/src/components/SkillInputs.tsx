import { useState } from "react";
import type { SkillDoc } from "../api";
import { btn, field, pretty } from "../loom";
type Param = NonNullable<SkillDoc["inputs"]>[number];
export default function SkillInputs({value,change}:{value:string;change:(s:string)=>void}){
  const [name,setName]=useState("");
  const [label,setLabel]=useState("");
  const [type,select]=useState<Param["type"]>("string");
  let rows:Param[]|undefined;
  try{
    const data=JSON.parse(value);
    if(Array.isArray(data) && data.every(p=>p && typeof p.name==="string"))rows=data;
  }catch{ /* Keep the source available for repairs. */ }
  const names:Record<string,string>={string:"Текст",integer:"Целое число",boolean:"Да или нет",number:"Дробное число"};
  return <section aria-label="Входные параметры скила" className="space-y-2">
    <p>Задайте поля для запуска. При подключении формулы можно выбрать текст, целое число или флажок.</p>
    {rows?.map((p,i)=><div key={i} className="flex flex-wrap gap-2 items-center">
      <b>{p.label||p.name}</b> · {p.name} · {names[p.type??"string"]}
      <label><input type="checkbox" checked={!!p.required} onChange={e=>{p.required=e.target.checked;change(pretty(rows));}}/> Обязательно</label>
      <button className={btn} onClick={()=>change(pretty(rows!.filter((_,j)=>j!==i)))}>Убрать</button>
    </div>)}
    {rows && <div className="flex flex-wrap gap-2">
      <input className={field+" grow basis-32"} placeholder="Имя, например text" aria-label="Имя параметра" value={name} onChange={e=>setName(e.target.value)}/>
      <input className={field+" grow basis-32"} placeholder="Подпись для запуска" aria-label="Подпись параметра" value={label} onChange={e=>setLabel(e.target.value)}/>
      <select className={field+" grow basis-32"} aria-label="Тип параметра" value={type} onChange={e=>select(e.target.value as Param["type"])}>
        {Object.entries(names).map(([k,v])=><option value={k} key={k}>{v}</option>)}</select>
      <button className={btn} disabled={!/^[A-Za-z][A-Za-z0-9_-]{0,63}$/.test(name)||rows.some(p=>p.name===name)||rows.length>=20}
        onClick={()=>{change(pretty([...rows,{name,label:label||name,type,required:true,...(type==="boolean"?{default:false}:{})}]));setName("");setLabel("");}}>Добавить параметр</button>
    </div>}
    <details open={!rows||undefined}><summary>Схема входных параметров (JSON)</summary>
      <textarea aria-label="Схема входных параметров (JSON)" rows={5} className={field+" font-mono"} value={value} onChange={e=>change(e.target.value)}/>
    </details>
  </section>;
}
