import { useState } from "react";
import { loomApi } from "../api";
import { btn, message, pretty, type Data, type HTTPFixtures } from "../loom";

function download(name:string, value:unknown) {
  const url=URL.createObjectURL(new Blob([pretty(value)],{type:"application/json"}));
  const link=document.createElement("a");
  link.href=url;link.download=name;link.click();
  setTimeout(()=>URL.revokeObjectURL(url),1000);
}

type Props={skill:string;rev:number;inputs:Data;http:HTTPFixtures};
type Decision={mode:string;message:string;http_expires?:number;binding_rev:number};
export default function HTTPAccess({skill,rev,inputs,http}:Props){
  const [pending,wait]=useState(false);
  const [decision,show]=useState<Decision>();
  const [failure,warn]=useState("");
  async function check(){
    wait(true);show(undefined);warn("");
    try {
      const result=await loomApi<Decision>("/select-execution",{skill,rev,inputs});
      if(result.binding_rev!==rev || !result.message ||
        result.mode==="formula" && (!result.http_expires || result.http_expires<=Date.now()/1000))
        return warn("Актуальное разрешение не подтверждено.");
      show(result);
    } catch(e){warn(message(e));}
    finally{wait(false);}
  }
  const manifest={schema:1,gets:http.reads.map(({step,url})=>({step,url})),post:http.post};
  return <div className="flow-trial space-y-2" aria-label="Доступ к HTTP">
    <b>Разрешение на реальные запросы</b>
    <p>Проверка сверит версию, настройки и введённые данные с разрешением на этом компьютере. Запросов на сайт не будет.</p>
    <button type="button" className={btn} disabled={pending} onClick={()=>void check()}>Проверить разрешение на HTTP</button>
    {failure && <p role="alert">{failure}</p>}
    {decision && <p role="status">{decision.message} {decision.mode==="formula" && decision.http_expires &&
      "Срок до "+new Date(decision.http_expires*1000).toLocaleString("ru-RU")+". Перед отправкой сервис проверит доступ ещё раз."}</p>}
    <details className="loom-fold">
      <summary>Как подготовить разрешение на этом компьютере</summary>
      <p>Сохраните два файла в личной папке. Права папки 0700, файлов 0600. Сверьте адреса{http.post?" и тело POST":""} с нужной системой. В файле адресов пока значения из примера.</p>
      <div className="flow-tools">
        <button type="button" className={btn} onClick={()=>download("inputs.json",inputs)}>Скачать входы скила</button>
        <button type="button" className={btn} onClick={()=>download("manifest.json",manifest)}>Скачать адреса примера</button>
      </div>
      <pre className="max-h-60 overflow-auto">{pretty(manifest)}</pre>
      <p>Из корня ассистента запустите <code>.venv/bin/python scripts/loom_http_grant.py --help</code>. Для первого подключения выполните <code>init</code>. Затем подготовьте разрешение для скила <code>{skill}</code> командой <code>prepare</code>, проверьте файлы и подтвердите командой <code>install</code>.</p>
      {http.post && <p>Для одной операции сохраняйте один и тот же идентификатор при каждом повторе. Новый идентификатор допускает ещё одну отправку.</p>}
      <p>Подробная инструкция лежит в <code>output/atomloom/http-skill-access.md</code>. Токен хранится отдельно от формулы.</p>
    </details>
  </div>;
}
