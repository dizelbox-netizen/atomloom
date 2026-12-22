import {useRef,useState} from "react";
import {field,pretty} from "../loom";
import FormulaValue from "./FormulaValue";

type Props={label:string;value:unknown;kind:string;change?:(v:unknown)=>void};
type Options=Record<string,string|string[]>;

function simple(value:unknown):value is Options {
  if(!value || typeof value!=="object" || Array.isArray(value))return false;
  const entries=Object.values(value);
  return entries.length>0 && entries.every(v=>typeof v==="string" || Array.isArray(v) && v.every(s=>typeof s==="string"));
}

// Common connector options fit a small form. Unknown structures and arbitrary
// changes to the shape remain available in the JSON editor.
export default function ConnectorValue({label,value,kind,change}:Props){
  const [raw,showRaw]=useState(false);
  const root=useRef<HTMLDivElement>(null);
  const canEditFields=kind==="object" && simple(value);
  const fallback=change?<FormulaValue label={label} value={value} kind={kind} change={change}/>:
    <span className="whitespace-pre-wrap">{typeof value==="string"?value:pretty(value)}</span>;
  if(!canEditFields && !raw)return fallback;
  return <div className="min-w-0 space-y-2" ref={root} role="group" aria-label={label}>
    {raw || !canEditFields?fallback:Object.entries(value).map(([key,current])=>{
      const name=key;
      const update=(next:string|string[])=>change?.({...value,[key]:next});
      const list=Array.isArray(current);
      const items=list?current:[current];
      return <div key={key} className="space-y-1">
        <span className="block text-muted">{key}</span>
        {items.map((item,i)=>{
          const title=name+(list?" "+(i+1):"");
          return change?<div key={i} className="flex items-center gap-2">
            <textarea className={field} aria-label={title} rows={Math.min(5,Math.max(1,Math.ceil(item.length/45)))}
              value={item} onChange={e=>update(list?items.map((v,j)=>i===j?e.target.value:v):e.target.value)}/>
            {list && <button type="button" className="text-accent-2" aria-label={"Убрать · "+title}
              onClick={()=>update(items.filter((_,j)=>i!==j))}>Убрать</button>}
          </div>:<p className="whitespace-pre-wrap" key={i}>{item||"Пустая строка"}</p>;
        })}
        {list && (change?<button type="button" className="text-accent-2" aria-label={"Добавить значение · "+name}
          onClick={()=>update([...items,""])}>+ Добавить значение</button>:!items.length && <p>Пустой список</p>)}
      </div>;
    })}
    {canEditFields && <button type="button" className="text-accent-2" onClick={()=>{
      const invalid=root.current?.querySelector<HTMLElement>('[data-pending-input="true"]');
      if(invalid){invalid.focus();return;}
      showRaw(!raw);
    }}>{raw?"Показать по полям":"Показать JSON"}</button>}
  </div>;
}
