import type { Data } from "./loom";
import { parseFormulaJSON } from "./formulaJSON";

export type Atom = {name:string; version:string; effect:string; inputs:Record<string,string>; output:string; capabilities?:string[]};
export type Operator = {name:string; summary:string; required:string[]; optional?:string[]; with?:Record<string,string>};
export type Catalog = {origins?:Record<string,"library"|"assistant">; atoms:Atom[]; operators:Operator[]; kinds?:string[]; control_effects?:string[]};
export type Link = {ref?:string; value?:unknown};
export type Step = {id:string; use:string; with?:Record<string,Link>; depends_on?:string[];
  control?:{op:string; cases?:Record<string,string>; [key:string]:unknown}};
export type Presentation = {inputs?:Record<string,string>;outputs?:Record<string,string>;
  steps?:Record<string,{title?:string;description?:string;group?:string}>};
export type ConnectorRef = {name:string;version:number;steps:Record<string,string>;connection?:string};
export const MAX_CONNECTORS=32;
export type Draft = {connectors?:ConnectorRef[];presentation?:Presentation;document:{schema:number; name:string; inputs:Record<string,string>; steps:Step[];
  outputs:Record<string,Link>}; sample:Data; expected:Data};

export const atomKey=(a:Pick<Atom,"name"|"version">)=>a.name+"@"+a.version;
// A catalog response is an immutable snapshot. Duplicate descriptors are
// ambiguous even when both claim to be pure. Never silently pick one.
const indexes=new WeakMap<Atom[],ReadonlyMap<string,Atom|undefined>>();
export function atomIndex(catalog:Catalog){
  if(!Array.isArray(catalog.atoms))return new Map<string,Atom|undefined>();
  const cached=indexes.get(catalog.atoms);
  if(cached)return cached;
  const entries=new Map<string,Atom|undefined>();
  for(const atom of catalog.atoms){
    const key=atomKey(atom);
    entries.set(key,entries.has(key)?undefined:atom);
  }
  indexes.set(catalog.atoms,entries);
  return entries;
}
export function atomRegistry(key:string,catalog?:Catalog) {
  const origin=catalog?.origins?.[key];
  if(origin==="library" || origin==="assistant")return origin;
  return "unknown";
}
export const kinds:Record<string,string>={string:"текст",records:"таблица",int64:"целое число",bool:"да или нет",
  money:"сумма и валюта",object:"объект",array:"список",null:"пустое значение"};
export const defaults:Data={object:{},array:[],records:[],string:"",bool:false,null:null,int64:0,money:{minor:0,currency:"RUB"}};
export const families:Record<string,string>={assistant:"Ассистент",browser:"Браузер",gitlab:"GitLab",messaging:"Чаты",inbox:"Входящие",archive:"Архивы",array:"Списки",civil:"Календарь",
  csv:"CSV",dsv:"Текстовые таблицы",encoding:"Кодировки",fixedwidth:"Таблицы фиксированной ширины",feed:"Ленты",
  geo:"Геоданные",graph:"Графы и зависимости",history:"История",html:"Веб-страницы",http:"Запросы HTTP",image:"Изображения",integer:"Целые числа",
  json:"JSON",jsonl:"JSON по строкам",logic:"Логика",mail:"Почта",markdown:"Markdown",metrics:"Метрики",money:"Деньги",
  monitor:"Мониторинг",number:"Числа",object:"Поля объекта",openapi:"OpenAPI",parcel:"Посылки и тарифы",property:"Недвижимость",quality:"Качество данных",
  records:"Таблицы",review:"Проверка MR",sql:"Планы SQL",srt:"Субтитры",state:"Состояния",text:"Текст",time:"Время",
  units:"Единицы измерения",url:"Ссылки",xml:"XML",digest:"Контрольные суммы",source:"Источники",render:"Отображение"};
export const fields:Record<string,string>={example:"Пример",post:"Сообщение",url:"Адрес",selector:"Селектор",
  body:"Содержимое",enabled:"Включено",
  target:"Цель",emoji:"Эмодзи",browser:"Браузер",labels:"Метки",a:"Первое значение",b:"Второе значение",
  yes:"Если да",no:"Если нет",condition:"Условие",set:"Список",text:"Текст",rows:"Строки",event:"Событие",policy:"Правила",sender:"Отправитель",
  channel:"Канал",repository:"Репозиторий",actions:"Действия",when:"Условие",before:"Предыдущие данные",now:"Текущие данные",
  answer:"Ответ",instruction:"Инструкция",request:"Запрос",field:"Поле",key:"Ключ",exclude:"Исключить",equals:"Значение",
  part:"Фрагмент",left:"Слева",right:"Справа",object:"Объект",columns:"Столбцы",value:"Значение",items:"Элементы",
  workers:"Параллельных исполнителей",batch:"Размер пакета",attempts:"Попытки",delay_ms:"Задержка, мс",timeout_ms:"Лимит, мс",
  rate:"Ограничение частоты",collect:"Собирать ошибки",iterations:"Предел повторов",start:"Начало",end:"Конец",result:"Результат",
  pattern:"Шаблон",replacement:"Замена",separator:"Разделитель",count:"Количество",limit:"Лимит",timestamp:"Время",parts:"Части",
  length_mm:"Длина, мм",width_mm:"Ширина, мм",height_mm:"Высота, мм",divisor_cm3_per_kg:"Делитель объёмного веса, см³/кг",
  max_length_mm:"Предел длины, мм",max_width_mm:"Предел ширины, мм",max_height_mm:"Предел высоты, мм",
  max_length_plus_girth_mm:"Предел суммы длины и обхвата, мм",actual_g:"Фактический вес, г",volumetric_g:"Объёмный вес, г",
  increment_g:"Шаг тарифа, г",minimum_g:"Минимальный вес, г",rounding:"Правило округления",billable_g:"Расчётный вес, г",
  included_g:"Включённый вес, г",bands:"Весовые диапазоны и цены",base_price:"Базовая цена",increment_price:"Доплата за шаг"};
export const operatorNames:Record<string,string>={
  fold:"Собрать строки в один итог",scan:"Сохранить промежуточные итоги",find:"Найти первую подходящую строку",
  call:"Выполнить один раз",assert:"Остановиться, если условие ложно",if:"Выбрать действие по условию",
  switch:"Выбрать ветку по значению",parallel:"Выполнить ветки параллельно",retry:"Повторить при временной ошибке",
  fallback:"При временной ошибке вызвать запасной атом",timeout:"Ограничить время выполнения",cache:"Повторно использовать результат в этом запуске",
  attempt:"Вернуть результат или описание ошибки",map:"Обработать каждую строку",foreach:"Обработать строки пакетами",
  iterate:"Повторять до готовности или лимита",filter:"Оставить строки по условию"};
const titles:Record<string,string>={
  "browser.open_page":"Открыть страницу","browser.button_ready":"Проверить доступность кнопки",
  "browser.click_if":"Нажать кнопку по условию","browser.text_matches":"Сверить текст на странице",
  "http.get":"Получить данные методом GET",
  "http.post_json_if":"Отправить JSON по условию",
  "logic.choose_object":"Выбрать один из двух объектов","url.encode_path_segment":"Закодировать часть адреса",
  "records.contains_fields":"Найти строку со всеми указанными полями",
  "array.choose":"Выбрать один из двух списков","assistant.owner":"Дождаться ответа владельца",
  "assistant.reason":"Запросить решение владельца или модели","assistant.review_check":"Сверить ответ с исходными записями",
  "assistant.review_prompt":"Сформировать вопрос по записям","assistant.statuses":"Прочитать статусы задач",
  "text.trim":"Убрать пробелы по краям","text.rune_count":"Посчитать символы Unicode","text.concat":"Соединить две строки",
  "text.contains":"Найти фрагмент в тексте","text.join":"Соединить строки через разделитель","text.lines":"Разбить текст на строки",
  "text.lower":"Перевести в нижний регистр","text.match":"Сопоставить с шаблоном","text.collapse_space":"Объединить соседние пробелы",
  "text.regex_capture":"Извлечь часть текста по шаблону","text.regex_match":"Проверить регулярное выражение",
  "text.regex_replace_literal":"Заменить совпадения в тексте","text.replace":"Заменить фрагмент текста","text.word_frequency":"Подсчитать частоту слов",
  "integer.add":"Сложить целые числа","integer.multiply":"Перемножить целые числа","integer.parse_decimal":"Преобразовать текст в число",
  "logic.and":"Проверить оба условия","logic.or":"Проверить хотя бы одно условие","logic.not":"Обратить условие","logic.has":"Проверить наличие поля",
  "logic.greater":"Проверить, что первое число больше","logic.less":"Проверить, что первое число меньше","logic.in":"Проверить вхождение в список",
  "records.count":"Посчитать строки","records.group_count":"Посчитать строки по группам","records.sort_by":"Отсортировать строки по ключу",
  "records.where_equal":"Оставить строки с заданным значением","records.difference_by":"Исключить строки с совпадающим ключом",
  "records.where_fields_differ":"Найти расхождения полей","records.snapshot_diff":"Сравнить два снимка таблицы",
  "records.concat":"Объединить списки строк","records.sum":"Сложить значения столбца","records.join":"Соединить таблицы по ключу",
  "records.unique_by":"Убрать повторы по ключу","records.project":"Выбрать столбцы","records.align_left_by":"Подобрать пары по ключу",
  "review.mr_reference":"Разобрать ссылку на MR","review.mr_policy_decide":"Проверить MR по правилам",
  "csv.decode":"Прочитать таблицу CSV","csv.export":"Выгрузить таблицу CSV","html.extract":"Извлечь данные из HTML",
  "money.allocate":"Распределить сумму по весам","money.add":"Сложить суммы","money.multiply":"Умножить сумму",
  "money.compare":"Сравнить две суммы","money.subtract":"Вычесть одну сумму из другой","money.sum":"Сложить суммы в одной валюте",
  "money.scale":"Рассчитать долю суммы с округлением","money.totals_by_currency":"Посчитать итог по каждой валюте",
  "parcel.volumetric_weight_g":"Рассчитать объёмный вес посылки","parcel.dimension_check_mm":"Проверить габариты посылки",
  "parcel.billable_weight_g":"Определить вес для расчёта тарифа","parcel.weight_band_price":"Найти цену по весу посылки",
  "parcel.incremental_price":"Рассчитать цену с доплатой за вес",
  "url.parse_http":"Разобрать адрес на части","url.resolve_http":"Получить полный адрес по относительной ссылке",
  "url.query_pairs":"Прочитать параметры ссылки","url.encode_query_pairs":"Собрать строку параметров ссылки",
  "url.filter_https_paths":"Отобрать HTTPS-ссылки по сайту и пути",
  "json.decode":"Прочитать объект JSON","jsonl.decode":"Прочитать записи JSON по строкам","time.delta":"Посчитать разницу во времени",
  "time.window":"Отобрать записи за период","time.normalize":"Привести время к единому формату","object.keys":"Перечислить поля объекта",
  "monitor.alerts":"Найти предупреждения","monitor.changes":"Найти изменения","monitor.crossed":"Проверить пересечение порога",
  "image.resize_png_contain":"Изменить размер PNG с сохранением пропорций","image.raster_header":"Прочитать параметры изображения",
  "geo.filter_polygon_e6":"Отобрать точки внутри контура","quality.column_text_profile":"Проверить текстовые значения в столбце",
};
export function title(key:string,catalog?:Catalog,planned?:Pick<Atom,"name"|"version"|"effect">){
  if(key.includes("@") && !(catalog && atomIndex(catalog).get(key)) &&
    !(planned?.effect && atomKey(planned)===key))return key;
  const name=key.split("@")[0];
  if(Object.hasOwn(titles,name))return titles[name];
  const [family,action=""]=name.split(".");
  const suffix=action.slice(action.indexOf("_")+1);
  if(family==="object" && /^(get|set)_/.test(action))return (action.startsWith("get")?"Прочитать поле":"Записать поле")+" · "+(kinds[suffix]??suffix);
  if(family==="logic" && action.startsWith("equal_"))return "Проверить равенство · "+(kinds[suffix]??suffix);
  if(family==="json" && action.startsWith("encode_"))return "Преобразовать в JSON · "+(kinds[suffix]??suffix);
  return (families[family]??family)+(action?" · "+action.replaceAll("_"," "):"");
}
function validConnectors(refs:unknown):boolean {
  if(refs===undefined)return true;
  const id=(key:unknown)=>typeof key==="string" && /^[a-zA-Z][a-zA-Z0-9_-]{0,63}$/.test(key);
  const used=new Set<string>();
  return Array.isArray(refs) && refs.length<=MAX_CONNECTORS && refs.every(ref=>
    ref && id(ref.name) && Number.isSafeInteger(ref.version) && ref.version>0 &&
    Object.keys(ref).every(k=>["name","version","steps","connection"].includes(k)) &&
    (ref.connection===undefined || typeof ref.connection==="string" && /^[0-9a-f]{64}$/.test(ref.connection)) &&
    ref.steps && typeof ref.steps==="object" && !Array.isArray(ref.steps) && Object.keys(ref.steps).length>0 &&
    Object.entries(ref.steps).every(([key,local])=>{
      if(!id(key) || typeof local!=="string" || !id(local) || used.has(local))return false;
      used.add(local);return true;
    }));
}
export function parseDraft(text:string):Draft|undefined {
  try {
    const d=parseFormulaJSON(text) as Draft, doc=d?.document;
    const record=(o:unknown)=>o && typeof o==="object" && !Array.isArray(o);
    const links=(o:unknown)=>record(o) && Object.values(o as Record<string,Link>).every(v=>record(v) && Object.keys(v).length===1 &&
      (typeof v.ref==="string" || Object.hasOwn(v,"value")));
    if(!validConnectors(d?.connectors)||!record(doc?.inputs)||!Object.values(doc.inputs).every(v=>typeof v==="string")||!links(doc.outputs)
      ||typeof doc.name!=="string"||!record(d.sample)||!record(d.expected)||!Array.isArray(doc.steps)
      ||!doc.steps.every((s:Step)=>typeof s?.id==="string" && typeof s.use==="string" &&
        (s.with===undefined || links(s.with)) &&
        (s.depends_on===undefined || (Array.isArray(s.depends_on)&&s.depends_on.every(k=>typeof k==="string"))) &&
        (s.control===undefined || (record(s.control) && typeof s.control.op==="string" &&
          (!s.control.cases || (record(s.control.cases)&&Object.values(s.control.cases).every(k=>typeof k==="string")))))))return;
    if(d.presentation!==undefined){
      const p=d.presentation;
      if(!record(p)||Object.keys(p).some(k=>!["steps","inputs","outputs"].includes(k)))return;
      for(const group of ["inputs","outputs","steps"] as const){
        if(p[group]===undefined)continue;
        if(!record(p[group]))return;
        for(const [key,value] of Object.entries(p[group])){
          if(group==="steps"){
            if(!doc.steps.some((step:Step)=>step.id===key)||!record(value)||
              !Object.entries(value as object).every(([k,v])=>["title","description","group"].includes(k)&&typeof v==="string"))return;
          }else if(!Object.hasOwn(doc[group],key)||typeof value!=="string")return;
        }
      }
    }
    return d;
  }catch{return;}
}
export function blank():Draft {return {document:{schema:1,name:"my-formula",inputs:{},steps:[],outputs:{}},sample:{},expected:{}};}
// A data reference and a wait both contribute to scheduling. Only a data
// reference forwards a result. Index both kinds once per document.
export function linksOf(steps:Step[]){
  const consumers=new Map<string,Set<string>>();
  for(const step of steps){
    const refs=Object.values(step.with??{}).flatMap(b=>typeof b.ref==="string" && b.ref.startsWith("steps.")?[b.ref.slice(6)]:[]);
    for(const source of [...refs,...step.depends_on??[]]){
      const ids=consumers.get(source)??new Set<string>();
      ids.add(step.id);consumers.set(source,ids);
    }
  }
  const cache=new Map<string,Set<string>>();
  return (id:string)=>{
    const known=cache.get(id);
    if(known)return known;
    const blocked=new Set([id]);
    for(const key of blocked)for(const next of consumers.get(key)??[])blocked.add(next);
    cache.set(id,blocked);
    return blocked;
  };
}

export function stepOutput(step:Step, catalog?:Catalog){
  const op=step.control?.op??"call";
  if(["map","foreach","filter"].includes(op))return "records";
  if(["parallel","attempt","iterate","find"].includes(op))return "object";
  if(op==="scan")return "array";
  return catalog && atomIndex(catalog).get(step.use)?.output;
}
export function setPorts(doc:Draft["document"],step:Step,atom:Atom,op?:Operator){
  const ports={...atom.inputs,...op?.with};
  if(["map","foreach","filter","find","fold","scan"].includes(op?.name??"")){delete ports.item;ports.items="records";}
  step.with=Object.fromEntries(Object.entries(ports).map(([key,kind])=>[key,step.with?.[key]??
    (doc.inputs[key]===kind?{ref:"inputs."+key}:{value:defaults[kind]})]));
}

// The examples use the versions exposed by the running service.
export function countLetters(catalog:Catalog):Draft|undefined {
  const find=(name:string)=>catalog.atoms.find(a=>a.name===name && a.inputs.text==="string" && a.effect==="pure");
  const trim=find("text.trim"), count=find("text.rune_count");
  if(trim?.output!=="string" || count?.output!=="int64")return;
  return {document:{schema:1,name:"count-letters",inputs:{text:"string"},steps:[
    {id:"clean",use:atomKey(trim),with:{text:{ref:"inputs.text"}}},
    {id:"count",use:atomKey(count),with:{text:{ref:"steps.clean"}}}
  ],outputs:{result:{ref:"steps.count"}}},sample:{text:"  Привет, мир!  "},expected:{result:12}};
}
export function draftError(text:string){
  if(!text.trim())return "Вставьте формулу или начните с примера.";
  try{
    const draft=parseFormulaJSON(text) as Draft;
    if(!validConnectors(draft?.connectors))
      return "Проверьте connectors. Укажите имя, версию и уникальные шаги каждой вставки. Максимум "+MAX_CONNECTORS+" вставки.";
  }catch(e){
    return "Ошибка в JSON. "+(e instanceof SyntaxError?e.message:"Проверьте структуру документа.");
  }
  return "Проверьте структуру формулы. Нужны имя, входы, список шагов и выходы.";
}
