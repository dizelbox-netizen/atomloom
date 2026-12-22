import { useEffect, useId, useMemo, useRef, useState } from "react";
import { listSkills, loomApi, type SkillSummary } from "../api";
import { checkConnector, connectorAtoms, connectorDraft, isActiveOperation, type Connector } from "../formulaBlocks";
import { atomKey, blank, draftError, parseDraft, type Catalog, type Draft } from "../formulaEditor";
import { btn, field, message, pretty, type Plan } from "../loom";
import { sameResult } from "../loomDraft";
import { openHTTPDocument, type HTTPDocument, type HTTPProfiles } from "../httpWorkspace";
import { PortableEditor, portableDraft, type PortableDraft } from "./ConnectorExecution";
import ConnectorUsage from "./ConnectorUsage";
import SequenceWorkspace from "./SequenceWorkspace";
import BrowserWorkspace from "./BrowserWorkspace";
import {stepFacts} from "./StepFacts";
import ConnectorSettings from "./ConnectorSettings";
import FormulaEffects from "./FormulaEffects";
import FormulaMap from "./FormulaMap";
import CompiledPlan from "./CompiledPlan";
import { simulate, TrialOutput, TrialSummary, type Trial } from "./FormulaTrial";
import LoomCatalog from "./LoomCatalog";
import StepEditor from "./StepEditor";
import Page from "./ui/Page";

const primary = btn + " flow-primary";
type Selection = { connector: string; block?: Connector; browser?: boolean; sequence?: boolean; imported?: HTTPDocument };
type Checked = { example: Draft; plan: Plan; trial?: Trial };

function UseInSkill({ block }: { block: Connector }) {
  const [skills, setSkills] = useState<SkillSummary[]>();
  const [skill, select] = useState("");
  const [busy, work] = useState(false);
  const [error, warn] = useState("");
  async function open() {
    work(true);
    warn("");
    try {
      const active = (await listSkills(true)).filter(s => s.enabled !== false);
      setSkills(active);
      select(active[0]?.name ?? "");
    } catch (err) { warn(message(err)); }
    finally { work(false); }
  }
  const params = new URLSearchParams({ page: "skills", skill, tab: "formula", block: block.name, blockVersion: String(block.version) });
  return <>
    {!skills ? <button className={btn} disabled={busy} onClick={() => void open()}>
      {busy ? "Загружаю скилы…" : "Использовать в скиле"}
    </button> : <div className="flow-trial w-full">
      {skills.length ? <>
        <label>Выберите скил<select className={field} value={skill} onChange={e => select(e.target.value)}>
          {skills.map(s => <option key={s.name} value={s.name}>{s.title || s.name}</option>)}
        </select></label>
        <p>В скиле можно открыть копию v{block.version} как черновик. Рабочая формула останется прежней.</p>
        <a className="text-accent-2" href={"?" + params}>Перейти к формуле скила →</a>
      </> : <a className="text-accent-2" href="?page=skills">Сначала создайте скил →</a>}
      <button className="justify-self-start text-muted" onClick={() => setSkills(undefined)}>Отмена</button>
    </div>}
    {error && <p role="alert">{error}</p>}
  </>;
}

type EditorProps = Selection & {
  alternative?: React.ReactNode;
  systems: string[]; catalog?: Catalog; loadCatalog: () => void; catalogError: string;
  busy: boolean; work: (busy: boolean) => void; dirty: boolean; edit: (dirty: boolean) => void;
  portableDirty: boolean; editPortable: (dirty: boolean) => void;
  saved: (block: Connector) => void; reset: () => void;
};

function ConnectorEditor({ alternative, block, connector, imported, systems, catalog, loadCatalog, catalogError, busy, work, dirty, edit, saved, reset,
  portableDirty, editPortable }: EditorProps) {
  const [name] = useState(() => block && !block.builtin ? block.name : "block-" + crypto.randomUUID());
  const [original] = useState<Draft>(() => {
    if (block) return connectorDraft(block);
    const empty = blank();
    empty.document.name = name;
    return empty;
  });
  const [text, setText] = useState(() => pretty(original));
  const [system, setSystem] = useState(connector);
  const [title, setTitle] = useState(block?.title ?? "");
  const [kind, setKind] = useState<Connector["connection_kind"]>(block?.connection_kind);
  const [raw, switchMode] = useState(false);
  const [checked, setChecked] = useState<Checked>();
  const [error, warn] = useState("");
  const root = useRef<HTMLFieldSetElement>(null);
  const [fileDraft, setFileDraft] = useState(() => imported && portableDraft(imported));
  const list = useId();
  const draft = parseDraft(text);
  if (alternative) return alternative;
  if (imported && fileDraft) return <fieldset className="min-w-0" disabled={busy}>
    <PortableEditor formula={imported} value={fileDraft} catalog={catalog} load={loadCatalog}
      catalogError={catalogError} busy={busy} work={work} change={patch => {
        setFileDraft(old => old && { ...old, ...patch });
        if (!("raw" in patch)) editPortable(true);
      }}/>
  </fieldset>;
  function changed(next: string, label = title, group = system, profile: string = kind ?? "") {
    warn("");
    setChecked(undefined);
    setText(next);
    setTitle(label);
    setSystem(group);
    const d = parseDraft(next);
    edit(!d || profile !== (block?.connection_kind ?? "") || label !== (block?.title ?? "") || group !== connector ||
      !sameResult(d.document, original.document) || !sameResult(d.presentation, original.presentation) ||
      !sameResult(d.sample, original.sample) || !sameResult(d.expected, original.expected));
  }
  async function submit(mode: "save"|"inspect"|"trial") {
    const save = mode === "save";
    warn("");
    setChecked(undefined);
    if (!catalog) return;
    if (!draft) return warn(draftError(text));
    if (root.current?.querySelector('[aria-invalid="true"]:not([data-connection-settings] *)')) return warn("Исправьте отмеченные поля.");
    if (!draft.document.steps.length) return warn("Добавьте хотя бы один шаг.");
    if (!Object.keys(draft.document.outputs).length) return warn("Укажите, что должна вернуть формула.");
    try { checkConnector(draft, catalog); }
    catch (e) { return warn((e as Error).message); }
    if (save && portableDirty && !window.confirm("Сохранить формулу и закрыть отредактированные примеры HTTP? Их правки будут потеряны.")) return;
    work(true);
    try {
      if (save) {
        // The selected record owns the revision and ID, even after a JSON import.
        const body = { ...(kind ? {connection_kind: kind} : {}), connector: system.trim(), title: title.trim(), rev: block?.builtin ? 0 : block?.rev ?? 0,
          document: { ...draft.document, name }, presentation: draft.presentation ?? {} };
        const result = await loomApi<Connector>("/save-block", body);
        if (result.name !== name || result.builtin || !result.version || !sameResult(result.document, body.document) ||
            !sameResult(result.presentation, body.presentation) || result.connector !== body.connector || result.title !== body.title || result.connection_kind !== kind)
          return warn("Сервер не подтвердил эту версию. Проверьте список версий.");
        saved(result);
      } else {
        const { plan, origins } = await loomApi<{ plan: Plan; origins?: Record<string,string> }>("/validate", { document: draft.document, sample: draft.sample });
        const unchanged = sameResult(original.document, draft.document);
        if (!plan?.hash || plan.nodes?.length !== draft.document.steps.length ||
          (unchanged && block?.hash && plan.hash !== block.hash)) return warn("План не совпал с версией формулы. Обновите каталог.");
        const atoms = new Map(draft.document.steps.map(step => [step.id, step.use]));
        if (new Set(plan.nodes.map(n=>n.id)).size!==atoms.size ||
            plan.nodes.some(n=>!n.atom || atoms.get(n.id)!==atomKey(n.atom) || n.atom.effect!=="pure") ||
            !sameResult(Object.keys(plan.outputs).sort(),Object.keys(draft.document.outputs).sort()) ||
            !origins || draft.document.steps.some(s=>[s.use,...Object.values(s.control?.cases??{})].some(key=>origins[key]!=="library")))
          return warn("План не совпал с версией формулы. Обновите каталог.");
        if (mode==="inspect") return setChecked({plan,example:draft});
        const trial = await simulate(draft, plan);
        const useOriginal = unchanged && sameResult(original.sample, draft.sample);
        const expected = block?.builtin && !useOriginal && sameResult(draft.expected, original.expected) ? {} : draft.expected;
        setChecked({ trial, plan, example: { ...draft, expected } });
      }
    } catch (err) {
      warn(String(err).includes("stale") ? "Формула уже изменилась. Скопируйте свои правки из исходного кода и откройте последнюю версию." : message(err));
    } finally { work(false); }
  }
  return <fieldset ref={root} className="min-w-0 space-y-3" disabled={busy} onChange={e => {
    // An incomplete JSON field stays local in FormulaValue and does not reach changed().
    if (checked && e.target instanceof HTMLElement && e.target.hasAttribute("aria-invalid")) setChecked(undefined);
  }}>
    {!dirty && block?.used_by?.length===0 && !block.archived && <p role="status" className="text-muted">Эта версия не используется в опубликованных формулах скилов.</p>}
    {block && <ConnectorUsage block={block} dirty={dirty}/>}
    <FormulaEffects draft={draft} catalog={catalog}/>
    <div className="flow-tools">
      {(!block || block.builtin) && <label className="min-w-0 grow basis-40">Система
        <input className={field} maxLength={80} list={list} value={system} placeholder="Выберите или введите новую" onChange={e => changed(text, title, e.target.value)}/>
        <datalist id={list}>{systems.map(s => <option key={s} value={s}/>)}</datalist>
      </label>}
      <label className="min-w-0 grow basis-64">Название формулы
        <input className={field} maxLength={160} value={title} placeholder="Например, извлечь ссылку из письма" onChange={e => changed(text, e.target.value)}/>
      </label>
    </div>
    <details data-connection-settings className="loom-fold">
      <summary>Настройки подключения · {kind?.toUpperCase() ?? "Без профиля"}</summary>
      <label className="block">Тип подключения
        <select className={field} value={kind ?? ""} onChange={e=>{
          const value=e.target.value==="smtp"?"smtp":undefined;
          setKind(value);
          changed(text,title,system,value ?? "");
        }}>
          <option value="">Без профиля</option>
          <option value="smtp">SMTP</option>
        </select>
      </label>
      <p className="text-muted">Профиль выбирают в скиле. Сам по себе он не даёт формуле права отправлять данные.</p>
      <ConnectorSettings key={connector} connector={connector} kind={kind}/>
    </details>
    <div className="flow-tools">
      <button type="button" className={btn} disabled={!catalog} onClick={() => void submit("inspect")}>Показать план AtomLoom</button>
      <button className={primary} disabled={!catalog} onClick={() => void submit("trial")}>Проверить на примере</button>
      <button className={btn} disabled={!catalog || !title.trim() || !system.trim()} onClick={() => void submit("save")}>
        {block?.builtin ? "Сохранить свою копию" : block ? "Сохранить новую версию" : "Сохранить формулу"}
      </button>
      {dirty ? <button className="text-accent-2" onClick={reset}>Отменить правки</button> : block && <UseInSkill block={block}/>}
    </div>
    <p className="text-muted">Пример можно изменить во «Входных данных». Проверка ничего не отправит во внешние системы.
      {" "}Сохраняются шаги, подписи и постоянные значения. Пример и эталон остаются здесь.</p>
    {busy && <p role="status">Жду ответ AtomLoom…</p>}
    {error && <p role="alert" className="text-warn">{error}</p>}
    {catalogError && <p role="alert">{catalogError} <button className={btn} onClick={loadCatalog}>Повторить загрузку каталога</button></p>}
    {checked && !checked.trial && <CompiledPlan draft={checked.example} plan={checked.plan} catalog={catalog}/>}
    {checked?.trial && <>
      <TrialSummary result={checked.trial} example={checked.example}/>
      <TrialOutput output={checked.trial.outputs} presentation={checked.example.presentation}/>
      <details className="loom-fold"><summary>Как получился результат</summary>
        <FormulaMap catalog={catalog} doc={checked.example.document} presentation={checked.example.presentation} plan={checked.plan} trial={checked.trial}/>
      </details>
    </>}
    <StepEditor connectorEditor text={text} update={changed} catalog={catalog} raw={raw} setRaw={switchMode}>
      <LoomCatalog libraryOnly draft={text} update={changed} catalog={catalog} load={loadCatalog} error={catalogError} expanded={!draft?.document.steps.length}/>
    </StepEditor>
  </fieldset>;
}

export default function ConnectorsPage({ onClose }: { onClose: () => void }) {
  const [items, setItems] = useState<Connector[]>();
  const [error, warn] = useState("");
  const [notice, report] = useState("");
  const [catalog, setCatalog] = useState<Catalog>();
  const facts = useMemo(() => stepFacts(catalog), [catalog]);
  const [catalogError, fail] = useState("");
  const [reload, request] = useState(0);
  const [refresh, refreshCatalog] = useState(0);
  const [target, select] = useState<Selection>();
  const [revision, reset] = useState(0);
  const [dirty, edit] = useState(false);
  const [portableDirty, editPortable] = useState(false);
  const editor = useRef<HTMLElement>(null);
  const file = useRef<HTMLInputElement>(null);
  const [fileError, warnFile] = useState("");
  const [busy, work] = useState(false);
  const [showSaved, includeSaved] = useState(false);
  const [savedError, warnSaved] = useState("");
  const [query, search] = useState("");
  const [examples, setExamples] = useState<HTTPDocument[]>();
  const [examplesError, warnExamples] = useState("");
  const [example, setExample] = useState("");
  const [copies, setCopies] = useState(new Map<string, PortableDraft>());
  const current = examples?.find(item => item.document.name === example);
  const block = target?.block;
  const needle = query.trim().toLowerCase();
  const latest = new Map<string, Connector>();
  for (const x of items ?? []) {
    if (x.archived || !showSaved && x.used_by?.length===0) continue;
    if ((latest.get(x.name)?.version ?? 0) < x.version) latest.set(x.name, x);
  }
  const groups = new Map<string, Connector[]>();
  for (const x of latest.values()) {
    const rows = groups.get(x.connector) ?? [];
    rows.push(x);
    groups.set(x.connector, rows);
  }
  const versions = block ? items?.filter(x => x.name === block.name).sort((a, b) => b.version - a.version) ?? [] : [];
  useEffect(() => {
    if (!dirty && !portableDirty) return;
    function protect(event: BeforeUnloadEvent) { event.preventDefault(); event.returnValue = true; }
    window.addEventListener("beforeunload", protect);
    return () => window.removeEventListener("beforeunload", protect);
  }, [dirty, portableDirty]);
  useEffect(() => {
    let active = true;
    const query = new URLSearchParams(location.search);
    const requested = query.get("page")==="connectors" && query.get("block");
    const exact = (x: Connector) => x.name === requested && String(x.version) === query.get("blockVersion");
    loomApi<Connector[]>("/blocks?in_use=true").then(async rows => {
      if (!active) return;
      if (!Array.isArray(rows)) return warn("Обновите сервер ассистента для работы с коннекторами.");
      rows = rows.filter(isActiveOperation);
      if (requested && !rows.some(exact)) {
        const archived = await loomApi<Connector[]>("/blocks?include_archived=true");
        if (!active) return;
        if (Array.isArray(archived)) {
          const found = archived.find(exact);
          if (found) {
            rows = [...rows, { ...found, used_by: found.used_by ?? [] }];
          }
        }
      }
      setItems(rows);
      const firstName = rows.find(x => !x.archived)?.name;
      const first = requested ? rows.find(exact) :
        rows.filter(x => !x.archived && x.name === firstName).sort((a, b) => b.version - a.version)[0];
      if(requested && !first)report("Указанная версия недоступна. Выберите формулу из списка.");
      select(query.get("page")==="connectors" && query.get("workspace")==="sequence"
        ? {connector:"",sequence:true} : query.get("page")==="connectors" && query.get("workspace")==="browser"
        ? {connector:"",browser:true} : { connector: first?.connector ?? "", block: first });
    }).catch(e => { if (active) warn(message(e)); });
    return () => { active = false; };
  }, [reload]);
  useEffect(() => {
    let active = true;
    loomApi<Catalog>("/catalog").then(c => {
      if (!active) return;
      const allowed = connectorAtoms(c);
      setCatalog({ ...c, atoms: c.atoms.filter(a => allowed.has(atomKey(a))) });
      fail(c.origins ? "" : "Сервис не подтвердил происхождение атомов. Обновите AtomLoom.");
    }).catch(e => { if (active) { setCatalog(undefined); fail(message(e)); } });
    return () => { active = false; };
  }, [refresh]);
  // Examples have their own namespace. They are never joined to an operation
  // by ID, title, system, document contents or version.
  async function loadExamples(requested?: string) {
    work(true);
    warnExamples("");
    try {
      const [files, profiles] = await Promise.all([
        loomApi<unknown[]>("/http-examples"), loomApi<HTTPProfiles>("/http-profiles"),
      ]);
      if (!Array.isArray(files)) throw Error("Обновите сервер для загрузки примеров HTTP.");
      const documents = files.map(data => openHTTPDocument(JSON.stringify(data), profiles));
      const names = new Set(documents.map(item => item.document.name));
      if (names.size !== documents.length) throw Error("У примеров совпадают имена. Проверьте каталог.");
      setExamples(documents);
      if (requested && !names.has(requested)) warnExamples("Такого примера нет. Выберите документ из списка.");
      else if (requested) setExample(requested);
      if (!documents.length) warnExamples("Для текущего каталога нет совместимых примеров HTTP.");
    } catch (err) { warnExamples(err instanceof Error ? err.message : message(err)); }
    finally { work(false); }
  }
  const [initialSearch] = useState(() => new URLSearchParams(location.search));
  useEffect(() => {
    if (initialSearch.get("page") !== "connectors") return;
    const requested = initialSearch.get("example");
    if (requested) void loadExamples(requested);
    else if (initialSearch.has("view"))
      warnExamples("Запрошенный пример недоступен по старой ссылке. Откройте «Примеры HTTP» отдельно от формулы коннектора.");
  }, [initialSearch]);
  useEffect(() => {
    const url = new URL(location.href);
    if (!target || url.searchParams.get("page") !== "connectors") return;
    for (const key of ["block", "blockVersion", "example", "view", "workspace"]) url.searchParams.delete(key);
    if (!target.browser || current) url.searchParams.delete("browserExample");
    if (!target.sequence || current) url.searchParams.delete("stage");
    if (current) url.searchParams.set("example", current.document.name);
    else if(target.sequence) url.searchParams.set("workspace","sequence");
    else if(target.browser) url.searchParams.set("workspace","browser");
    else if (block) {
      url.searchParams.set("block", block.name);
      url.searchParams.set("blockVersion", String(block.version));
    }
    history.replaceState(history.state, "", url);
  }, [block, current, target]);
  function selectExample(name: string) {
    if (busy || name === example) return;
    if ((target?.browser || target?.sequence) && name) {
      if (portableDirty && !window.confirm(target.sequence?"Закрыть цепочку без сохранения?":"Закрыть формулу браузера без сохранения?")) return;
      editPortable(false);
      select({connector:""});
    }
    const invalid = editor.current?.querySelector<HTMLElement>('[data-pending-input="true"]');
    if (invalid) {
      for (let el = invalid.parentElement; el && el !== editor.current; el = el.parentElement)
        if (el instanceof HTMLDetailsElement) el.open = true;
      invalid.focus();
      return warnExamples("Сначала исправьте значение в отмеченном поле.");
    }
    warnExamples("");
    setExample(name);
  }
  function clearExamples() {
    setExample("");
    setCopies(new Map());
    warnExamples("");
  }
  function change(next?: Selection) {
    if (busy) return;
    if (current && next?.block && block && next.block.name === block.name && next.block.version === block.version) return selectExample("");
    if ((dirty || portableDirty || editor.current?.querySelector('[data-pending-input="true"]')) &&
      !window.confirm(portableDirty ? "Закрыть редактор и потерять несохранённые правки в формуле и примерах?" :
        "Отменить несохранённые изменения формулы?")) return;
    if (!next) return onClose();
    clearExamples();
    edit(false);
    editPortable(false);
    warnFile("");
    report("");
    select(next);
    reset(n => n + 1);
  }
  async function toggleSaved() {
    warnSaved("");
    if(showSaved){includeSaved(false);return;}
    work(true);
    try {
      const [used,all] = await Promise.all([
        loomApi<Connector[]>("/blocks?in_use=true"),loomApi<Connector[]>("/blocks"),
      ]);
      if(!Array.isArray(used)||!Array.isArray(all))throw Error('{"detail":"invalid_response"}');
      const active=used.filter(isActiveOperation);
      const saved=all.filter(x=>!x.builtin && isActiveOperation(x));
      const same=(a:Connector,b:Connector)=>a.name===b.name && a.version===b.version;
      const unbound=saved.filter(x=>!active.some(a=>same(a,x))).map(x=>({...x,used_by:[]}));
      const next=[...active,...unbound];
      if(block && !next.some(x=>same(x,block)))next.push(block);
      setItems(next);
      includeSaved(true);
      if(!saved.length)warnSaved("Своих сохранённых формул пока нет.");
    } catch(e){warnSaved(message(e));}
    finally{work(false);}
  }
  async function openFile(source: File) {
    warnFile("");
    if (source.size > 4 << 20) return warnFile("Размер файла превышает 4 МБ.");
    work(true);
    try {
      const [text, profiles] = await Promise.all([source.text(), loomApi<HTTPProfiles>("/http-profiles")]);
      // Parse the file locally. Only the explicit replay button submits a document.
      change({ connector: "", imported: openHTTPDocument(text, profiles) });
    } catch (err) {
      warnFile(err instanceof Error ? err.message : message(err));
    } finally { work(false); }
  }
  function saved(result: Connector) {
    // An idempotent save returns the existing version without its usage projection.
    const previousCopy=items?.find(x=>x.name===result.name && x.version===result.version &&
      x.hash===result.hash && sameResult(x.document,result.document));
    const copy={...previousCopy,...result,used_by:result.used_by??previousCopy?.used_by??[]};
    setItems(previous => [copy, ...(previous ?? []).filter(x => x.name !== result.name || x.version !== result.version)
      .map(x => x.name === result.name ? { ...x, rev: result.rev } : x)]);
    clearExamples();
    select({ connector: result.connector, block: copy });
    warnSaved("");
    report("Сохранено · " + result.title + " v" + result.version + ". Подключения скилов не изменились.");
    edit(false);
    editPortable(false);
    search("");
    reset(n => n + 1);
  }
  const keys = (x: Connector) => x.document.steps.flatMap(s => [s.use, ...Object.values(s.control?.cases ?? {})]);
  const visible = [...groups].map(([system, rows]) => ({
    system, rows: rows.filter(x => [x.connector, x.title, x.name, ...keys(x)]
      .join(" ").toLowerCase().includes(needle))
  })).filter(group => group.rows.length);
  return <Page id="connectors" onClose={() => change()} headerExtra={
    <button className={btn} disabled={busy || !items} onClick={() => change({ connector: target?.connector ?? "" })}>+ Новая формула</button>}>
    {error ? <div className="p-4" role="alert">{error} <button className={btn} onClick={() => { warn(""); request(n => n + 1); }}>Повторить</button></div> :
      !items || !target ? <p role="status" className="p-4">Загружаю коннекторы…</p> :
      <div className="connector-layout formula-workspace text-xs">
        <nav aria-label="Системы и формулы" className="connector-nav min-w-0 space-y-2">
          <p className="text-muted">Выберите систему и операцию</p>
          <input type="search" className={field} aria-label="Найти систему или формулу" value={query} placeholder="Система, операция или атом" onChange={e => search(e.target.value)}/>
          <button type="button" className={btn+" w-full"} aria-pressed={showSaved} disabled={busy} onClick={()=>void toggleSaved()}>
            {showSaved?"Только подключённые":"Показать и мои сохранённые"}
          </button>
          {savedError && <p role="status" className="text-muted">{savedError}</p>}
          <details className="loom-fold" open={!!examples || !!examplesError}
            onToggle={e => { if (e.currentTarget.open && !examples && !busy && !examplesError) void loadExamples(); }}>
            <summary className="cursor-pointer">Примеры HTTP</summary>
            <p className="text-muted">Отдельные документы для проверки без сети. Они не входят в скилы.</p>
            {examplesError && <p className="text-warn" role="alert">{examplesError}</p>}
            {!examples && !busy && <button type="button" className={btn} onClick={()=>void loadExamples()}>Загрузить примеры</button>}
            {examples?.map(item => <button type="button" key={item.document.name} className="connector-action break-words"
              disabled={busy} aria-pressed={example === item.document.name} onClick={() => selectExample(item.document.name)}>
              <span>{item.document.name}</span>{" "}
              <small>GET · {"reads" in item ? item.reads.length : 1}{"post" in item && " · POST по условию"}</small>
            </button>)}
          </details>
          <button type="button" disabled={busy} className={btn+" w-full"} aria-pressed={!!target.browser}
            onClick={()=>{if(!target.browser)change({connector:"",browser:true});}}>
            Формулы браузера
          </button>
          <button type="button" disabled={busy} className={btn+" w-full"} aria-pressed={!!target.sequence}
            onClick={()=>{if(!target.sequence)change({connector:"",sequence:true});}}>
            Цепочка формул
          </button>
          <button type="button" disabled={busy} className={btn + " w-full"} onClick={() => file.current?.click()}>
            Открыть HTTP-формулу из файла
          </button>
          <input type="file" accept=".json,application/json" hidden ref={file} aria-label="Файл HTTP-формулы"
            onChange={event => {
              const source = event.target.files?.[0];
              event.target.value = "";
              if (source) void openFile(source);
            }}/>
          {fileError && <p role="alert" className="text-warn">{fileError}</p>}
          {!visible.length && <p className="text-muted">{needle ? "Совпадений нет." : "В подключённых скилах пока нет операций."}</p>}
          {visible.map(({ system, rows }) => <div key={system}>
            <button className="connector-system" aria-expanded={!!needle || target.connector === system} disabled={busy}
              onClick={() => change({ connector: system, block: rows[0] })}>
              <strong>{system}</strong>{" "}<span>{rows.length}</span>
            </button>
            {(needle || target.connector === system) && rows.map(x => <button key={x.name} className="connector-action"
              aria-current={!current && block?.name === x.name && block.version === x.version ? "true" : undefined} disabled={busy} onClick={() => change({ connector: system, block: x })}>
              {x.title}{" "}<small>{rows.some(other=>other.name!==x.name && other.title===x.title) && <>{x.name} · </>}{!x.builtin && "Моя формула · "}
                {x.document.steps.length>0 && facts(x.document.steps).label+" · "}
                шагов {x.document.steps.length}</small>
            </button>)}
          </div>)}
        </nav>
        <section ref={editor} className="min-w-0 space-y-3">
          {target.sequence ? <SequenceWorkspace catalog={catalog} busy={busy} work={work} edit={editPortable}/> :
          target.browser ? <BrowserWorkspace catalog={catalog} load={()=>refreshCatalog(n=>n+1)}
            catalogError={catalogError} busy={busy} work={work} dirty={portableDirty} edit={editPortable}/> : <>
          <div className="space-y-3" hidden={!!current}>
          <div className="flow-tools">
            <h3 className="mr-auto text-base font-semibold [overflow-wrap:anywhere]">{target.imported
              ? "Из файла · " + target.imported.document.name : block ? target.connector : "Новая формула"}</h3>
            {block && <label className="flex gap-2 items-center whitespace-nowrap">Версия коннектора
              <select className={field+" w-auto"} aria-label="Версия" disabled={busy} value={block.version} onChange={e => {
                const next = versions.find(x => x.version === Number(e.target.value));
                if (next) change({ connector: next.connector, block: next });
              }}>{versions.map(x => <option key={x.version} value={x.version}>v{x.version}{x.used_by?.length ? " · подключена" : x.builtin ? " · встроенная" : " · сохранена"}</option>)}</select>
            </label>}
          </div>
          {block?.archived ? <p role="status" className="text-muted">Открыта архивная формула из истории. В списке операций она скрыта.</p> : null}
          {!!block && !block.builtin && versions[0]?.version !== block.version &&
            <p className="text-warn">В списке есть более новая версия · v{versions[0]?.version}. Сохранение не изменит привязку скила.</p>}
          {notice && !dirty && !portableDirty && <p role="status" className="text-ok">{notice}</p>}
          </div>
          <ConnectorEditor key={revision} {...target} systems={[...groups.keys()]} catalog={catalog}
            loadCatalog={() => refreshCatalog(n => n + 1)} catalogError={catalogError}
            busy={busy} work={work} dirty={dirty} edit={edit} portableDirty={portableDirty} editPortable={editPortable}
          alternative={current && <fieldset className="min-w-0 space-y-3" disabled={busy}>
            <div className="flow-tools">
              <h3 className="mr-auto text-base font-semibold [overflow-wrap:anywhere]">Пример HTTP · {current.document.name}</h3>
              <button type="button" className={btn} onClick={() => selectExample("")}>Вернуться в редактор</button>
            </div>
            <PortableEditor key={example} formula={current} value={copies.get(example) ?? portableDraft(current)}
              catalog={catalog} load={() => refreshCatalog(n => n + 1)} catalogError={catalogError} busy={busy} work={work}
              change={patch => {
                const next = new Map(copies);
                next.set(example, { ...(next.get(example) ?? portableDraft(current)), ...patch });
                setCopies(next);
                if (!("raw" in patch)) editPortable(true);
              }}/>
          </fieldset>}
            saved={saved} reset={() => change(target)}/>
          </>}
        </section>
      </div>}
  </Page>;
}
