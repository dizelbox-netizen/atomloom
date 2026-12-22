import { useState } from "react";
import { btn, field, pretty } from "../loom";
import { formulaValueError, parseFormulaJSON } from "../formulaJSON";

type Props={value:unknown;kind?:string;label:string;change:(v:unknown)=>void};
type Edit={text:string;error:string;source?:string;kind?:string};

export default function FormulaValue({value,kind,label,change}:Props){
  const [edit,setEdit]=useState<Edit>();
  const source=pretty(value);
  const draft=edit?.kind===kind && edit?.source===source?edit:undefined;
  // An absent example output is allowed while the author is collecting an oracle.
  const error=draft?.error || (value===undefined?"":formulaValueError(kind,value));
  const props={"aria-label":label,"aria-invalid":!!error,"data-pending-input":draft?.error?"true":undefined,className:field};
  function parse(text:string){
    let next:unknown;
    try{
      next=parseFormulaJSON(text);
      const why=formulaValueError(kind,next);
      if(why)throw new SyntaxError(why);
    }catch(e){
      const why=e instanceof SyntaxError?e.message:"Проверьте формат JSON.";
      setEdit({kind,source,text,error:kind==="int64" && !/^-?\d+$/.test(text.trim())?"Введите целое число.":why});
      return;
    }
    setEdit({kind,source:pretty(next),text,error:""});
    change(next);
  }
  return <div>
    {kind==="bool"?<select {...props} value={typeof value==="boolean"?String(value):""} onChange={e=>change(e.target.value==="true")}>
      {typeof value!=="boolean" && <option value="" disabled>Выберите значение</option>}
      <option value="true">Да</option><option value="false">Нет</option>
    </select>:kind==="string"?<textarea {...props} rows={1} value={typeof value==="string"?value:""} onChange={e=>change(e.target.value)}/>
      :kind==="null"?value===null?<span>Пустое значение · null</span>:
        <button type="button" className={btn} aria-label={label} aria-invalid={!!error} onClick={()=>change(null)}>Указать пустое значение</button>
      :<textarea {...props} className={field+" font-mono"} rows={kind==="int64"?1:3}
        value={draft?.text??source??""} onChange={e=>parse(e.target.value)}/>}
    {error && <p role="alert" className="text-warn">{error}</p>}
  </div>;
}
