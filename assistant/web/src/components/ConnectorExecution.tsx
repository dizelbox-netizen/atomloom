import { revealFormulaStep } from "../formulaNavigation";
import { useRef, useState } from "react";
import { loomApi } from "../api";
import type { HTTPAction, HTTPPost, HTTPRead, HTTPSequence, PortableFormula } from "../formulaBlocks";
import { atomKey, draftError, linksOf, parseDraft, type Catalog, type Draft } from "../formulaEditor";
import { btn, changed, field, message, pretty, type Plan, type Data, type Definition } from "../loom";
import { sameResult } from "../loomDraft";
import { saveFormulaVersion, saveVersionError } from "../saveFormulaVersion";
import { httpWorkspace } from "../httpWorkspace";
import { TrialOutput } from "./FormulaTrial";
import LoomCatalog from "./LoomCatalog";
import StepEditor from "./StepEditor";
import FormulaEffects from "./FormulaEffects";
import { AuthorLabel } from "./StepFacts";
import FormulaValue from "./FormulaValue";
import CompiledPlan from "./CompiledPlan";

type Standalone = PortableFormula | HTTPSequence | HTTPAction;
type Inspection = {mode:"plan"; inputs_checked:boolean; plan:Plan;
  requests:{step:string;method:"GET"|"POST";conditional:boolean}[]};
type Replay = { mode: "replay"; outputs: Data; hash: string; steps: string[]; url?: string; gets?: Omit<HTTPRead,"body">[];
  post?: HTTPPost; delivery?: "skipped" | "simulated" };
export type PortableDraft = { text: string; raw: boolean; reads: HTTPRead[]; post?: HTTPPost };

export function portableDraft(formula: Standalone): PortableDraft {
  const { document, presentation, sample, expected } = formula;
  const reads = "reads" in formula ? formula.reads : [{
    step: document.steps.find(s => s.use === atomKey(formula.atom))?.id ?? "", url: formula.url, body: formula.body,
  }];
  return { text: pretty({ document, presentation, sample, expected }), raw: false, reads,
    post: "post_atom" in formula ? formula.post : undefined };
}

const addresses = (reads: HTTPRead[]) => reads.map(({ step, url }) => ({ step, url }));
type Permission = {method:"GET"; request:HTTPRead; key:string; index:number} | {method:"POST"; request:HTTPPost; key:string};

function actionError(draft: Draft, permissions: Permission[]) {
  const { steps, outputs } = draft.document;
  const post = permissions.find(p => p.method === "POST");
  const writes = steps.filter(s => s.use === post?.key);
  if (!post || writes.length !== 1 || writes[0].control || writes[0].id !== post.request.step) {
    return "Для записи нужен один прямой шаг POST с тем же ID, что и в разрешении.";
  }
  const last = permissions.at(-1)?.request.step;
  if (permissions.length < 3 || permissions.length > 9 || steps.find(s => s.id === last)?.control) {
    return "Укажите от одного до семи GET перед записью и один GET без оператора для проверки после неё.";
  }
  const depends = linksOf(steps);
  // Independent preliminary reads may finish in the compiler's order.
  // The write must wait for every read and the last read must wait for it.
  for (const item of permissions.slice(0, -1)) {
    const before = item.request.step, after = item.method === "POST" ? last! : post.request.step;
    if (!depends(before).has(after) || depends(after).has(before))
      return "Шаг «" + after + "» должен дождаться шага «" + before + "». Проверьте источники данных и ожидания.";
  }
  const ref = outputs.verified?.ref;
  const dataFlow = linksOf(steps.map(s => ({...s, depends_on: undefined})));
  if (typeof ref !== "string" || !ref.startsWith("steps.") || !last || !dataFlow(last).has(ref.slice(6)))
    return "Свяжите выход verified с результатом последнего GET, чтобы проверить действие.";
}

function validURL(url: string) {
  try {
    const parsed = new URL(url);
    return /^https:\/\//i.test(url) && !/[\s#]/.test(url) && !parsed.username && !parsed.password;
  } catch { return false; }
}

function complete(result: Replay, draft: Draft, reads: HTTPRead[], sequence: boolean, post?: HTTPPost) {
  const ids = new Set(draft.document.steps.map(s => s.id));
  const valid = result?.mode === "replay" && typeof result.hash === "string" && !!result.hash &&
    result.outputs && typeof result.outputs === "object" && !Array.isArray(result.outputs) &&
    sameResult(Object.keys(result.outputs).sort(), Object.keys(draft.document.outputs).sort()) &&
    Array.isArray(result.steps) && result.steps.length === draft.document.steps.length &&
    new Set(result.steps).size === result.steps.length && result.steps.every(id => ids.has(id));
  if (!valid || !post && (result.post !== undefined || result.delivery !== undefined)) return false;
  if (!sequence) return result.gets === undefined && result.url === reads[0].url;
  const order = reads.map(r => r.step);
  if (post) {
    if (!sameResult(result.post, post) || !["simulated", "skipped"].includes(result.delivery ?? "") ||
      typeof result.outputs.verified !== "boolean") return false;
    order.splice(-1, 0, post.step);
  }
  return sameResult(result.gets, addresses(reads)) && sameResult(result.steps.filter(id => order.includes(id)), order);
}

function matchesPlan(result: Inspection, draft: Draft, permissions: Permission[]) {
  const plan = result?.plan;
  const steps = new Map(draft.document.steps.map(s => [s.id, s]));
  return result?.mode === "plan" && result.inputs_checked === true && /^[a-f0-9]{64}$/.test(plan?.hash) &&
    Array.isArray(plan.nodes) && plan.nodes.length === steps.size && new Set(plan.nodes.map(n=>n.id)).size === steps.size &&
    plan.nodes.every(n=>n.atom && steps.get(n.id)?.use === atomKey(n.atom)) &&
    sameResult(Object.keys(plan.outputs).sort(), Object.keys(draft.document.outputs).sort()) &&
    sameResult(plan.nodes.filter(n=>n.atom.effect!=="pure").map(n=>n.id), permissions.map(p=>p.request.step)) &&
    sameResult(result.requests, permissions.map(({method,request})=>({
      step:request.step, method, conditional:method==="POST" || !!steps.get(request.step)?.control,
    })));
}

export function download(name: string, data: string) {
  const type = name.endsWith(".json") ? "application/json" : "text/plain";
  const link = document.createElement("a");
  link.href = URL.createObjectURL(new Blob([data], { type }));
  link.download = name;
  link.click();
  setTimeout(() => URL.revokeObjectURL(link.href), 1000);
}

function ReplayResult({ result, draft }: { result: Replay; draft: Draft }) {
  const comparable = !!Object.keys(draft.expected).length;
  const matches = sameResult(result.outputs, draft.expected);
  const steps = new Map(draft.document.steps.map(step => [step.id, step]));
  return <section className="trial-verdict" aria-label="Результат проверки HTTP">
    {result.post && <>
      <strong className={result.outputs.verified ? "text-ok" : "text-warn"}>
        {result.outputs.verified ? "Результат действия подтверждён на примере" : "Результат действия не подтверждён на примере"}
      </strong>
      <p>{result.delivery === "simulated" ? "AtomLoom смоделировал POST." : "Формула пропустила POST."}
        {" "}<code className="break-all">{result.post.url}</code></p>
    </>}
    <strong className={comparable && !matches ? "text-warn" : result.post ? "text-muted" : "text-ok"}>
      {comparable ? matches ? "Ответ совпал с эталоном" : "Ответ отличается от эталона" : "Пример проверен без эталона"}
    </strong>
    <p>AtomLoom использовал данные примера. Запросы на сайт не отправлялись.</p>
    {result.gets ? <details><summary>Проверенные адреса · {result.gets.length}</summary>
      <ol className="ml-5 list-decimal">{result.gets.map(({ step, url }) =>
        <li key={step}><b>{step}</b> · <code className="break-all">GET {url}</code></li>)}</ol>
    </details> : <code className="break-all">GET {result.url}</code>}
    <TrialOutput output={result.outputs} presentation={draft.presentation}/>
    {comparable && !matches && <details><summary>Ожидалось</summary><pre>{pretty(draft.expected)}</pre></details>}
    <details><summary>Порядок выполнения · {result.steps.length}</summary>
      <ol className="ml-5 list-decimal">
        {result.steps.map(id => <li key={id}><code>{id} · {steps.get(id)?.use}</code>{draft.presentation?.steps?.[id]?.title && <> · <AuthorLabel/>{draft.presentation.steps[id].title}</>}</li>)}
      </ol>
      <p className="mt-1 text-muted break-all">Хеш плана · {result.hash}</p>
    </details>
  </section>;
}

type PortableProps = {
  formula: Standalone; value: PortableDraft; change: (patch: Partial<PortableDraft>) => void;
  catalog?: Catalog; load: () => void; catalogError: string; busy: boolean; work: (busy: boolean) => void;
  base?: {name:string; rev:number; purpose:string};
  saved?: (definition:Definition,version:number)=>void;
};

export function PortableEditor({ formula, value, change, catalog, load, catalogError, busy, work, base, saved }: PortableProps) {
  const root = useRef<HTMLDivElement>(null);
  const editor = useRef<HTMLDivElement>(null);
  const [result, show] = useState<Replay>();
  const [inspection, displayPlan] = useState<Inspection>();
  const [error, warn] = useState("");
  const saving = useRef<string>();
  const [receipt, confirm] = useState<string>();
  const { text, raw, reads, post } = value;
  const sequence = "reads" in formula || reads.length > 1;
  const { url, body } = reads[0] ?? { url: "", body: "" };
  const draft = parseDraft(text);
  const key = atomKey(formula.atom);
  const extra = "post_atom" in formula ? [formula.atom, formula.post_atom] : [formula.atom];
  const keys = new Set(extra.map(atomKey));
  const http = draft?.document.steps.filter(s => keys.has(s.use)) ?? [];
  const getIDs = http.filter(s => s.use === key).map(s => s.id);
  const writeIDs = http.filter(s => s.use !== key).map(s => s.id);
  const canSync = getIDs.length >= (post ? 2 : 1) && getIDs.length <= 8 &&
    writeIDs.length === (post ? 1 : 0) && new Set(http.map(s => s.id)).size === http.length;
  const missing = getIDs.length !== reads.length || getIDs.some(id => !reads.some(row => row.step === id)) ||
    writeIDs[0] !== post?.step;
  const permissions: Permission[] = reads.map((request, index) => ({ method: "GET", request, index, key }));
  if (post && "post_atom" in formula) permissions.splice(-1, 0, { method: "POST", request: post, key: atomKey(formula.post_atom) });
  const number = draft && http.length === 1 ? draft.document.steps.indexOf(http[0]) + 1 : 0;
  const allowed = reads.length > 0 && reads.every(read => validURL(read.url)) && (!post || validURL(post.url));
  const available = catalog && { ...catalog, origins: { ...catalog.origins,
    ...Object.fromEntries(extra.map(a => [atomKey(a), "library" as const])) }, atoms: [...catalog.atoms.filter(a => !keys.has(atomKey(a))), ...extra] };
  function revealHTTP(id:string){
    if(!revealFormulaStep(editor.current,raw,id))warn("Не удалось однозначно найти шаг в текущем документе.");
  }
  function update(patch: Partial<PortableDraft>) {
    if (!("raw" in patch)) { show(undefined); displayPlan(undefined); warn(""); confirm(undefined); saving.current=undefined; }
    change(patch);
  }
  function updateRead(index: number, patch: Partial<Pick<HTTPRead, "url"|"body">>) {
    update({ reads: reads.map((read, i) => i === index ? { ...read, ...patch } : read) });
  }
  function syncRows() {
    // The formula supplies step IDs, never permissions. Preserve only exact
    // ID matches and require fresh data for a new or renamed step.
    update({
      reads: getIDs.map(step => reads.find(row => row.step === step) ?? { step, url: "", body: "" }),
      post: post && post.step !== writeIDs[0] ? { step: writeIDs[0], url: "", body: {} } : post,
    });
  }
  function checked() {
    warn("");
    if (!draft) { warn(draftError(text)); return; }
    if (root.current?.querySelector('[aria-invalid="true"]:not([type="url"])')) {
      warn("Исправьте отмеченные поля формулы."); return;
    }
    const branch = draft.document.steps.some(s => Object.values(s.control?.cases ?? {}).some(k => keys.has(k)));
    if (sequence) {
      const ids = new Set(reads.map(r => r.step));
      const gets = http.filter(s => s.use === key);
      if (branch || !ids.size || ids.size !== reads.length || gets.length !== ids.size ||
        gets.some(s => s.control && s.control.op !== "assert") || !gets.every(s => ids.delete(s.id))) {
        warn("Сверьте ID шагов GET со списком запросов. На каждый адрес нужен отдельный шаг без оператора или с assert."); return;
      }
      if ("post_atom" in formula) {
        const error = actionError(draft, permissions);
        if (error) { warn(error); return; }
      }
    } else if (http.length !== 1 || http[0].control || branch || missing) {
      warn("Добавьте один прямой шаг " + key + " без операторов и ветвлений."); return;
    }
    return draft;
  }
  async function inspect() {
    displayPlan(undefined);
    show(undefined);
    const data = checked();
    if (!data || !allowed) return;
    work(true);
    try {
      const response = await loomApi<Inspection>("/http-plan", {
        document: data.document, input: data.sample, gets: addresses(reads), ...(post ? {post} : {}),
      });
      if (!matchesPlan(response,data,permissions)) return warn("Полученный план не совпадает с открытыми шагами.");
      displayPlan(response);
    } catch (e) { warn(message(e)); }
    finally { work(false); }
  }
  async function test() {
    show(undefined);
    const data = checked();
    if (!data || !allowed) return;
    work(true);
    try {
      const inputs = { document: data.document, input: data.sample };
      const response = post ? await loomApi<Replay>("/http-action-replay", { ...inputs, reads, post }) :
        sequence ? await loomApi<Replay>("/http-sequence-replay", { ...inputs, reads }) :
        await loomApi<Replay>("/http-replay", { ...inputs, url, body });
      if (!complete(response, data, reads, sequence, post)) return warn("AtomLoom не подтвердил режим примера, порядок шагов или параметры запроса.");
      if (inspection && (inspection.plan.hash !== response.hash ||
        !sameResult(inspection.plan.nodes.map(n=>n.id),response.steps))) {
        displayPlan(undefined);
        return warn("План изменился. Сверьте шаги перед повторной проверкой.");
      }
      show(response);
    } catch (e) { warn(message(e)); }
    finally { work(false); }
  }
  async function saveChecked() {
    const data = checked();
    if (!data || !result || !allowed || busy || receipt || !canSave) return;
    work(true);
    const name = data.document.name;
    const id = saving.current ??= crypto.randomUUID();
    const http = { reads, ...(post ? {post} : {}) };
    try {
      const { definition, version } = await saveFormulaVersion(data, {http}, result, id, base);
      confirm(name+" v"+version);
      changed();
      saved?.(definition,version);
    } catch (e) {
      warn(saveVersionError(e));
    } finally { work(false); }
  }
  const canSave = !!result && !!draft && (!post || result.outputs.verified===true) &&
    (!Object.keys(draft.expected).length || sameResult(result.outputs,draft.expected));
  return <div className="min-w-0 space-y-3" ref={root} onChange={e => {
    // FormulaValue keeps incomplete JSON locally. Invalidate its last result
    // after the field has consumed the new value, never during input capture.
    if ((result || inspection) && e.target instanceof HTMLElement && e.target.hasAttribute("aria-invalid")) {
      show(undefined);
      displayPlan(undefined);
    }
  }}>
    <FormulaEffects draft={draft} catalog={available} reveal={revealHTTP}/>
    <section className="flow-trial min-w-0" aria-label="Самостоятельная формула HTTP">
      <div className="flow-tools">
        <strong>Данные для проверки без сети</strong>
        {!sequence && !!number && <button type="button" className="text-accent-2" onClick={() => revealHTTP(http[0].id)}>Перейти к шагу HTTP ↓</button>}
      </div>
      <p>Открыта отдельная формула. Правки остаются в этом редакторе и не меняют скил.</p>
      <p className="text-muted">Здесь вы задаёте разрешения и ответы для примера. Адреса должны совпасть с теми, которые формула соберёт из входных данных.</p>
      {draft && missing && <div className="space-y-1">
        <p className="text-warn">Шаги HTTP изменились. У новых шагов адреса и ответы будут пустыми.</p>
        {canSync && <button type="button" className={btn} onClick={syncRows}>Обновить список по шагам</button>}
      </div>}
      {post && <p>AtomLoom сверит адрес и тело POST с разрешением. Запись будет смоделирована или пропущена по условию. Данные на сайт не отправятся.</p>}
      {sequence ? <ol className="min-w-0 space-y-2" aria-label={post ? "Разрешения и ответы для примера" : "Запросы чтения по порядку"}>
        {permissions.map(item => {
          const { step, url } = item.request;
          const position = draft?.document.steps.findIndex(s => s.id === step && s.use === item.key) ?? -1;
          const label = position >= 0 && draft?.presentation?.steps?.[step]?.title;
          return <li key={step} className="min-w-0 border-t border-edge pt-2">
            <div className="flow-tools">
              <b>Разрешение {item.method}{label && <> · <AuthorLabel/>{label}</>}</b>
              {position >= 0 ? <button type="button" className="ml-auto text-accent-2"
                aria-label={"Перейти к шагу HTTP " + step} onClick={() => revealHTTP(step)}>
                Шаг {position + 1} · {step} ↓
              </button> : <span className="text-warn">Нет шага {item.method} · {step}</span>}
            </div>
            <code className="block break-all text-xs">{url}</code>
            <details>
              <summary className="cursor-pointer text-accent-2 text-xs">{item.method === "GET" ? "Изменить адрес и ответ HTTP" : "Изменить адрес и тело POST"}</summary>
              <label>Разрешённый URL · {step}
                <input className={field + " font-mono"} type="url" value={url} aria-invalid={!validURL(url)}
                  spellCheck={false} onChange={e => item.method === "GET" ? updateRead(item.index, { url: e.target.value }) :
                    update({ post: { ...item.request, url: e.target.value } })}/>
              </label>
              {item.method === "GET" ? <label>Ответ HTTP для примера · {step}
                <textarea className={field + " font-mono"} rows={4} spellCheck={false}
                  value={item.request.body} onChange={e => updateRead(item.index, { body: e.target.value })}/>
              </label> : <>
                <p>Разрешённое тело POST · объект JSON</p>
                <FormulaValue value={item.request.body} kind="object" label="Тело POST для примера"
                  change={body => update({ post: { ...item.request, body: body as Data } })}/>
              </>}
            </details>
          </li>;
        })}
      </ol> : <>
      <label>Разрешённый URL для GET
        <input className={field + " mt-1 font-mono"} type="url" value={url} aria-invalid={!allowed} spellCheck={false}
          onChange={e => updateRead(0, { url: e.target.value })}/>
      </label>
      <label>Ответ HTTP для примера
        <textarea className={field + " mt-1 font-mono"} rows={4} spellCheck={false} value={body} onChange={e => updateRead(0, { body: e.target.value })}/>
      </label>
      </>}
      {!allowed && <p className="text-warn">Нужен точный адрес HTTPS без логина, пароля и фрагмента #.</p>}
      <div className="flow-tools">
        <button type="button" className={btn} disabled={!allowed || !draft} onClick={() => void inspect()}>
          Показать план AtomLoom
        </button>
        <button type="button" className={btn + " flow-primary"} disabled={!allowed || !draft} onClick={() => void test()}>
          {busy ? "Проверяю…" : "Проверить без сети"}
        </button>
        <button type="button" className={btn} disabled={!draft} onClick={() => {
          const data = checked();
          if (data) download("formula.json", pretty(data.document));
        }}>Скачать формулу JSON</button>
        <button type="button" className={btn} disabled={!draft} onClick={() => {
          const data = checked();
          if (data) download("workspace.json", pretty(httpWorkspace(data, reads, post)));
        }}>Скачать вместе с примером</button>
      </div>
      <p className="text-muted">Файл с примером можно открыть в «Коннекторах». В него войдут входные данные, адреса и ответы. Уберите секреты перед сохранением.</p>
      <details className="min-w-0">
        <summary className="cursor-pointer text-accent-2">Как запустить в CLI</summary>
        <div className="space-y-2 pt-2">
          <p>Сохраните {sequence ? "четыре" : "три"} файла в одной папке. Для проверки без сети выполните команду с <code>--replay</code>.</p>
          <div className="flow-tools">
            <button type="button" className={btn} disabled={!draft} onClick={() => {
              const data = checked();
              if (data) download("input.json", pretty(data.sample));
            }}>Скачать входные данные</button>
            {sequence ? <>
              <button type="button" className={btn} disabled={!allowed || !draft} onClick={() => {
                if (checked()) download("manifest.json", pretty({ schema: 1, gets: addresses(reads), post }));
              }}>{post ? "Скачать разрешения" : "Скачать адреса GET"}</button>
              <button type="button" className={btn} disabled={!draft} onClick={() => {
                if (checked()) download("replies.json", pretty({ schema: 1, replies: reads.map(({ step, body }) => ({ step, body })) }));
              }}>Скачать ответы HTTP</button>
            </> : <button type="button" className={btn} onClick={() => download("body.txt", body)}>Скачать ответ HTTP</button>}
          </div>
          {post ? <code className="block whitespace-pre-wrap break-all">atomloom run-http-action formula.json --input input.json --allow-action manifest.json --replay replies.json</code> :
            sequence ? <code className="block whitespace-pre-wrap break-all">atomloom run-http-sequence formula.json --input input.json --allow-gets manifest.json --replay replies.json</code> : <>
          <code className="block whitespace-pre-wrap break-all">atomloom run-http formula.json --input input.json --allow-get {allowed ? "'" + url.replaceAll("'", "'\\''") + "'" : "EXACT_HTTPS_URL"} --replay body.txt</code>
          <p>Для запроса к сайту уберите <code>--replay body.txt</code>. Если нужен токен, передайте его через стандартный ввод с <code>--bearer-stdin</code>.</p>
          <code className="block whitespace-pre-wrap">atomloom run-http FORMULA --input INPUT --allow-get EXACT_HTTPS_URL [--bearer-stdin | --replay BODY_FILE]</code>
          </>}
        </div>
      </details>
    </section>
    {error && <p role="alert" className="text-warn">{error}</p>}
    {inspection && draft && <CompiledPlan draft={draft} plan={inspection.plan} catalog={available}>
      <p>Порядок запросов проверен. Адреса и тело запроса сверяются при выполнении.</p>
      <ol className="space-y-1">{inspection.requests.map(item => {
        const index = draft.document.steps.findIndex(s => s.id === item.step);
        return <li key={item.step}>
          <button className="text-accent-2" type="button" onClick={() => revealHTTP(item.step)}>
            Шаг {index + 1} · {item.method} · {item.step}{item.conditional && " · по условию"} ↓
          </button>
        </li>;
      })}</ol>
    </CompiledPlan>}
    {result && draft && <ReplayResult result={result} draft={draft}/>}
    {result && draft && <section className="flow-trial space-y-2" aria-label="Сохранение HTTP-формулы">
      {receipt ? <p role="status">Сохранена и проверена {receipt}. Для публикации откройте в скиле «Формула» → «Выбрать готовую».</p> : <>
        <div className="flow-tools">
          <button type="button" className={btn+" flow-primary"} disabled={!canSave || busy}
            onClick={()=>void saveChecked()}>{base?.name===draft.document.name?"Сохранить новую версию":"Сохранить в библиотеку формул"}</button>
        </div>
        {!canSave && <p className="text-warn">{post && result.outputs.verified!==true?"Для записи контрольная проверка должна вернуть verified = true.":"Сначала сверьте ответ с эталоном."}</p>}
        {canSave && !Object.keys(draft.expected).length && <p>Ответ примера станет эталоном этой версии.</p>}
        <p>В библиотеку попадут шаги, адреса, входы и ответы примера. Уберите секреты. Публикация и разрешение на сеть оформляются отдельно.</p>
      </>}
    </section>}
    {catalogError && <p role="alert">{catalogError} <button className={btn} onClick={load}>Обновить каталог</button></p>}
    <div ref={editor}><StepEditor standalone connectorEditor text={text} update={text => update({ text })} catalog={available}
      raw={raw} setRaw={raw => update({ raw })}>
      <LoomCatalog draft={text} update={text => update({ text })} catalog={available} load={load} error={catalogError}/>
    </StepEditor></div>
  </div>;
}
