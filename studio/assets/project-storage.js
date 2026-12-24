"use strict";
(()=>{
 const el=id=>document.getElementById(id), id=s=>"storage-"+s;
 const fields={ "project_data.read@1.0.0":{name:"string"},"project_data.stat@1.0.0":{name:"string"},"project_data.list@1.0.0":{},"project_data.create@1.0.0":{name:"string",format:"string",content:"string"},"project_data.replace_cas@1.0.0":{name:"string",format:"string",content:"string",prior_sha256:"string",prior_revision:"int64"} };
 let session=null,review=null,busy=false,epoch=0;
 const token=()=>el(id("token")).value, text=(k,v)=>el(id(k)).textContent=v;
 const form=()=>el(id("formula")).value, inputs=()=>el(id("inputs")).value, op=()=>el(id("operation")).value;
 const hex=/^[a-f0-9]{64}$/;
 function change(){epoch++;review=null;el(id("execute")).disabled=true;text("review-result","");}
 function state(){for(const k of ["list","meta","history","template","review","new-op"])el(id(k)).disabled=busy||!session;el(id("connect")).disabled=busy;for(const k of ["token","formula","inputs","operation","atom","inspect-id"])el(id(k)).disabled=busy;el(id("execute")).disabled=busy||!review||!hex.test(op());}
 function fresh(){const a=new Uint8Array(32);crypto.getRandomValues(a);el(id("operation")).value=Array.from(a,x=>x.toString(16).padStart(2,"0")).join("");state();}
 async function request(path,data,key){const r=await fetch(path,{method:"POST",credentials:"omit",redirect:"error",headers:{"Content-Type":"application/json","Authorization":"Bearer "+key},body:JSON.stringify(data)});
  const raw=await r.text();if(raw.length>1048576)throw Error("Слишком большой ответ");if(!r.ok)throw Error(raw);return raw;}
 async function run(fn){if(busy)return;busy=true;state();try{await fn()}catch(e){text("status",String(e.message||e));}finally{busy=false;state()}}
 el(id("token")).addEventListener("input",()=>{session=null;change();text("project","—");text("grants","");text("meta-result","");text("result","");state()});
 for(const k of ["formula","inputs"])el(id(k)).addEventListener("input",()=>{change();text("result","");state()});
 el(id("operation")).addEventListener("input",state);
 el(id("connect")).onclick=()=>run(async()=>{
   const key=token(),ticket=epoch;if(!hex.test(key))throw Error("Введите ключ запуска из локальной консоли.");
   const raw=await request("/api/project-storage",{action:"session"},key);
   if(epoch!==ticket||token()!==key)return;
   const data=JSON.parse(raw);if(!hex.test(data.project_id)||data.mode!=="single_effect"||!Array.isArray(data.permissions))throw Error("Некорректное подтверждение доступа");
   session=data;text("project",data.project_id);text("grants",raw);el(id("inspect-id")).value=data.project_id;
   const select=el(id("atom"));select.replaceChildren();
   for(const atom of [...new Set(data.permissions.map(x=>x.atom))])if(Object.hasOwn(fields,atom)){const item=document.createElement("option");item.value=atom;item.textContent=atom;select.append(item)}
   fresh();text("status","Подключено. Выберите действие.");
 });
 for(const [button,action] of [["list","list"],["meta","inspect"],["history","history"]])el(id(button)).onclick=()=>run(async()=>{
   const key=token(),ticket=epoch,body={action};if(action!=="list"){body.project_id=el(id("inspect-id")).value;if(!hex.test(body.project_id))throw Error("Нужен точный ID проекта");}if(action==="history")body.limit=20;
   const raw=await request("/api/project-data/storages",body,key);if(epoch===ticket&&token()===key)text("meta-result",raw);
 });
 el(id("template")).onclick=()=>{
  if(!session||busy)return;const key=el(id("atom")).value,ports=fields[key];if(!ports)return;
  if((form()||inputs())&&!confirm("Заменить текущий черновик?"))return;
  const args={},data={};for(const k of Object.keys(ports)){args[k]={ref:"inputs."+k};data[k]=ports[k]==="int64"?1:k==="name"?(session.permissions.find(x=>x.atom===key)?.name||""):k==="format"?"text":"";}
  el(id("formula")).value=JSON.stringify({schema:1,name:"project_storage",inputs:ports,steps:[{id:"storage",use:key,with:args}],outputs:{result:{ref:"steps.storage"}}},null,2);el(id("inputs")).value=JSON.stringify(data,null,2);change();text("result","");state();
 };
 el(id("new-op")).onclick=()=>{if(!busy)fresh()};
 el(id("review")).onclick=()=>run(async()=>{
   if(!session)return;const key=token(),ticket=epoch,source=form(),sample=inputs(),project=session.project_id;
   const raw=await request("/api/project-storage",{action:"inspect",project_id:project,formula:source,inputs:sample},key);
   if(epoch!==ticket||token()!==key||form()!==source||inputs()!==sample||session?.project_id!==project)return;
   const x=JSON.parse(raw);if(x.executed!==false||x.project_id!==project||![x.source_sha256,x.inputs_sha256,x.plan_sha256].every(v=>hex.test(v)))throw Error("Неверная квитанция проверки");
   review={source,sample,project,source_sha256:x.source_sha256,inputs_sha256:x.inputs_sha256,plan_sha256:x.plan_sha256};text("review-result",raw);text("status","Формула проверена. Запуск не выполнялся.");
 });
 el(id("execute")).onclick=()=>{
   if(busy||!review||!session||!hex.test(op()))return;const r=review,operation=op(),key=token(),ticket=epoch;
   if(form()!==r.source||inputs()!==r.sample||session.project_id!==r.project){change();state();return;}
   if(!confirm("Явно выполнить один проверенный атом для выбранного проекта?"))return;
   run(async()=>{let raw;try{raw=await request("/api/project-storage",{action:"execute",project_id:r.project,formula:r.source,inputs:r.sample,source_sha256:r.source_sha256,inputs_sha256:r.inputs_sha256,plan_sha256:r.plan_sha256,operation_id:operation,confirm:true},key)}catch(e){throw Error("Итог не подтверждён. Сохраните ID операции и проверьте историю или повторите точный запрос. "+String(e.message||e))}
    if(epoch===ticket&&token()===key&&review===r&&op()===operation){text("result",raw);text("status","Запуск завершён; смотрите статус и квитанцию.")} });
 };
 state();
})();
