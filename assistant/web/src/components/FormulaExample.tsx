import { useState } from "react";
import { btn, type Data } from "../loom";
import FormulaValue from "./FormulaValue";

type Props={label:string;value:unknown;kind:string;change:(value:unknown)=>void};

function formKind(value:unknown){
  if(Array.isArray(value))return "array";
  if(value===null)return "null";
  if(typeof value==="string")return "string";
  if(typeof value==="boolean")return "bool";
  if(typeof value==="number")return "int64";
  return "object";
}

// The shape comes solely from the example. New keys, long collections and
// values without a scalar editor remain accessible as JSON.
function Branch({label,value,kind,change,depth=0}:{depth?:number}&Props){
  const compound=["array","records","object","money"].includes(kind);
  if(!compound || depth>=5 || value===null || typeof value!=="object")
    return <FormulaValue label={label} value={value} kind={kind} change={change}/>;
  const entries=Object.entries(value);
  if(!entries.length||entries.length>30)return <FormulaValue label={label} value={value} kind={kind} change={change}/>;
  return <div className="example-branch">{entries.map(([k,v])=>{
    const name=Array.isArray(value)?"Элемент "+(Number(k)+1):k;
    const replace=(item:unknown)=>change(Array.isArray(value)?value.map((x,i)=>i===Number(k)?item:x):{...value as Data,[k]:item});
    const editor=<Branch label={label+"."+k} depth={depth+1} value={v} kind={formKind(v)} change={replace}/>;
    return v && typeof v==="object"?<details className="loom-fold" key={k}>
      <summary>{name} · {Object.keys(v).length}</summary>{editor}
    </details>:<div key={k} className="example-field"><span>{name}</span>{editor}</div>;
  })}</div>;
}
export default function FormulaExample(props:Props){
  const [raw,setRaw]=useState(false);
  if(!["array","records","object","money"].includes(props.kind) || !props.value || typeof props.value!=="object")
    return <FormulaValue {...props}/>;
  return <div className="space-y-2">
    <button className={btn} onClick={()=>setRaw(!raw)}>{raw?"Показать поля":"Изменить JSON"}</button>
    {raw?<FormulaValue {...props}/>:<Branch {...props}/>}
  </div>;
}
