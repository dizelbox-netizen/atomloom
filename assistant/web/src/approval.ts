import type { Task } from "./types";
import type { Run } from "./loom";

export const approvalName = "oms-mr-approve";
const delivery:Record<string,string>={
  paused:"Правило приостановлено.",source_disabled:"Приём сообщений отключён.",
  before_activation:"Сообщение пришло до включения этой редакции правила.",
  expired:"Сообщение вне допустимого времени запуска. На обработку отводится один час.",
  already_seen:"Сообщение уже попадало в обработку. Повторного запуска не будет.",
};
export const deliveryReason=(key:string)=>Object.hasOwn(delivery,key)?delivery[key]:"Есть ограничение на запуск. Проверьте правило.";
export const previewTitle = "Проверка условий · MR не одобрен этим запуском";
export const previewText = "Рассчитан только план. Safari не открывался, реакция не отправлялась, входящее не закрывалось.";
export const isPlan = (r: Run) => r.plan_only || (r.name === approvalName && !r.managed);
export const legacyPlan = (task?: Task | null) => !!task?.loom_run && task.source === "atomloom" &&
  !task.inbox_event && /^AtomLoom · oms-mr-approve v\d+$/.test(task.title || task.text || "");
export const approvalRun = (task: Task) => !!task.loom_run && (
  legacyPlan(task) || task.formula_pin?.formula === approvalName || task.skill === approvalName);
// The overview omits the receipt and outputs. Never use its reduced
// confirmation as a substitute for the evidence in the full run.
export function confirmedRun(run:Run,detail=true){
  if(run.status!=="succeeded")return false;
  if(!run.browser_run && !run.http_run)return true;
  if(run.attached===false)return false;
  if(run.browser_run){
    if(!detail)return run.browser_confirmed===true && run.verified===true;
    const receipt=run.browser_result;
    return run.browser_confirmed!==false && run.outputs?.verified===true && !!receipt &&
      typeof receipt.write==="boolean" && Array.isArray(receipt.steps) && receipt.steps.length>0 &&
      /^[a-f0-9]{64}$/.test(receipt.scope_sha256);
  }
  if(!detail)return true;
  return !!run.outputs && (run.http_result?.write===false || run.http_result?.write===true && run.outputs.verified===true);
}

export const runLabel = (run: Run, fallback: string, detail=false) => isPlan(run) ? "Только проверка" :
  run.status==="succeeded" && !confirmedRun(run,detail) ? "Результат не подтверждён" : fallback;
