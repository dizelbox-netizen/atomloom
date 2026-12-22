import { atomKey, defaults, parseDraft, type Atom, type Draft } from "./formulaEditor";
import { formulaValueError, parseFormulaJSON } from "./formulaJSON";
import type { HTTPAction, HTTPPost, HTTPRead, HTTPSequence, PortableFormula } from "./formulaBlocks";

export type HTTPDocument = PortableFormula | HTTPSequence | HTTPAction;
export type HTTPProfiles = { get?: Atom; post?: Atom };

function object(value: unknown): value is Record<string, unknown> {
  return !!value && typeof value === "object" && !Array.isArray(value);
}

function endpoint(value: unknown): value is HTTPRead | HTTPPost {
  return object(value) && typeof value.step === "string" && typeof value.url === "string" &&
    Object.keys(value).length === 3 && Object.hasOwn(value, "body");
}

// Files are data only. Atom effects and signatures always come from the local host.
// A bare CLI formula opens with blank permissions, even for a literal URL.
export function openHTTPDocument(text: string, profiles: HTTPProfiles): HTTPDocument {
  const data = parseFormulaJSON(text);
  if (!object(data) || formulaValueError("object", data)) throw Error("Нужен объект JSON с формулой.");
  const pack = Object.hasOwn(data, "document");
  const document = pack ? data.document : data;
  if (!object(document) || document.schema !== 1 || !object(document.inputs) ||
      Object.keys(document).some(k => !["schema","name","inputs","steps","outputs"].includes(k)))
    throw Error("Выберите формулу AtomLoom с полем schema, равным 1.");
  if (pack && Object.keys(data).some(k => !["document","sample","presentation","expected","reads","post"].includes(k)))
    throw Error("В файле есть лишние поля. Уберите настройки доступа и данные исполнителя.");
  const empty = Object.fromEntries(Object.entries(document.inputs).map(([k, kind]) =>
    [k, typeof kind === "string" && Object.hasOwn(defaults, kind) ? defaults[kind] : null]));
  const draft = parseDraft(JSON.stringify({ document, sample: data.sample ?? empty, expected: data.expected ?? {},
    presentation: data.presentation }));
  if (!draft) throw Error("Не удалось разобрать шаги, подписи или данные примера.");
  const { get, post } = profiles;
  if (!get || get.effect !== "read") throw Error("Сервис не предоставил атом чтения HTTP. Обновите AtomLoom.");
  const steps = draft.document.steps;
  const reads = steps.filter(s => s.use === atomKey(get));
  const writes = post ? steps.filter(s => s.use === atomKey(post)) : [];
  if (steps.some(s => s.use.startsWith("http.") && s.use !== atomKey(get) && (!post || s.use !== atomKey(post))))
    throw Error("Для одного из шагов HTTP на сервере нет подходящей версии атома.");
  if (!reads.length || reads.length > 8 || writes.length > 1 || (writes.length && reads.length < 2))
    throw Error("Нужны от 1 до 8 шагов GET. Для одного POST добавьте GET до и после записи.");
  const ids = new Set(reads.map(s => s.id));
  const fixtures = data.reads === undefined ? reads.map(s => ({ step: s.id, url: "", body: "" })) : data.reads;
  if (!Array.isArray(fixtures) || fixtures.length !== reads.length || !fixtures.every(
    r => endpoint(r) && typeof r.body === "string" && ids.delete(r.step)))
    throw Error("Для каждого GET нужен один ответ с тем же ID шага.");
  if (!writes.length && data.post !== undefined) throw Error("В формуле нет шага для указанного POST.");
  const common = { ...draft, atom: get };
  if (writes.length && post && post.effect === "external") {
    const write = data.post === undefined ? {step: writes[0].id, url: "", body: {}} : data.post;
    if (!endpoint(write) || write.step !== writes[0].id || !object(write.body))
      throw Error("Проверьте ID шага, адрес и тело POST.");
    return { ...common, reads: fixtures, post_atom: post, post: {step: write.step, url: write.url, body: write.body} };
  }
  if (writes.length) throw Error("Нет атома для записи HTTP.");
  if (fixtures.length === 1 && !reads[0].control) return { ...common, url: fixtures[0].url, body: fixtures[0].body };
  return { ...common, reads: fixtures };
}

export function httpWorkspace(draft: Draft, reads: HTTPRead[], post?: HTTPPost) {
  const { document, presentation, sample, expected } = draft;
  return { document, presentation, sample, expected, reads, post };
}
