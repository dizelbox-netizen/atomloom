import { field, type Version } from "../loom";
import { linkNumber, rulesLink, suggestLink, templateChoices, validateLink, type InboxLink, type LinkPorts } from "../browserInbox";

type Props={v:Version;ports:LinkPorts;link:InboxLink;change:(link:InboxLink)=>void};

// Keep the variable segment visible on narrow screens, including long API paths.
const urlField=field+" block resize-y font-mono leading-relaxed [field-sizing:content] [overflow-wrap:anywhere]";

export function BrowserLinkEditor({v,ports,link,change}:Props){
  const {page,templates}=link;
  const id=linkNumber(templates[page],v.sample[page]);
  const issue=validateLink(link,ports,v);
  const numbers=Object.keys(v.inputs).filter(k=>v.inputs[k]==="int64" && Number.isSafeInteger(v.sample[k]) && String(v.sample[k])===id);
  const choices=templateChoices(v.sample[page]);
  function setTemplate(key:string,pattern?:string){
    const next={...templates};
    if(pattern===undefined)delete next[key];else next[key]=pattern;
    change({...link,templates:next});
  }
  return <section className="flow-trial space-y-2 [overflow-wrap:anywhere]" aria-label="Настройка ссылки из входящих">
    <strong>Чатзон → одна ссылка в сообщении → браузер</strong>
    <p>Правило проверит автора и канал. Ассистент возьмёт номер из ссылки и подставит его вместо <code>{"{id}"}</code>. Ручной запуск при таком подключении отключён.</p>
    {ports.page && <>
      <p>Пример страницы · <code>{String(v.sample[page]??"")}</code></p>
      {choices.length>1 && <label className="block">Какой номер брать из ссылки
        <select className={field} value={templates[page]} onChange={e=>change(suggestLink(ports,v,e.target.value))}>
          {!choices.includes(templates[page]) && <option value={templates[page]}>Свой шаблон</option>}
          {choices.map(choice=><option key={choice} value={choice}>{choice}</option>)}
        </select>
      </label>}
      <label className="block">Шаблон страницы · {page}
        <textarea className={urlField} rows={3} aria-label="Шаблон страницы" value={templates[page]??""} spellCheck={false}
          onChange={e=>setTemplate(page,e.target.value)}/>
      </label>
      <p className="text-muted">Укажите HTTPS или http://127.0.0.1 с портом. В пути нужен один отдельный сегмент <code>{"{id}"}</code>. Параметры запроса и фрагменты ссылки не допускаются.</p>
      {ports.gets.map(key=>{
        const options=templateChoices(v.sample[key],id);
        const dynamic=Object.hasOwn(templates,key);
        return <div key={key}>
          <label className="flex items-center gap-2"><input type="checkbox" checked={dynamic}
            onChange={e=>setTemplate(key,e.target.checked?options.at(-1)??"":undefined)}/>
            Подставить номер в адрес GET · {key}</label>
          {dynamic && <><p>Пример GET · <code>{String(v.sample[key]??"")}</code></p>
            <textarea className={urlField} rows={3} aria-label={"Шаблон GET "+key} value={templates[key]} spellCheck={false}
              onChange={e=>setTemplate(key,e.target.value)}/></>}
        </div>;
      })}
      {(numbers.length>0 || link.number!==undefined) && <label className="block">Передать номер в целочисленный вход
        <select className={field} aria-label="Вход для номера" value={link.number??""} onChange={e=>{
          const number=e.target.value;change({page,templates,...(number?{number}:{})});
        }}>
          <option value="">Оставить постоянное значение</option>
          {link.number && !numbers.includes(link.number) && <option value={link.number}>Не подходит · {link.number}</option>}
          {numbers.map(key=><option key={key} value={key}>{key} · {id}</option>)}
        </select>
      </label>}
    </>}
    {issue?<p role="alert" className="text-warn">{issue}</p>:<p>Для ссылки из примера номер равен <b>{id}</b>. Остальные входы получат постоянные значения.</p>}
    <p>После подключения настройте и включите правило во «Входящих». Затем выдайте доступ для этой редакции правила и версии формулы.</p>
  </section>;
}

export function BrowserLinkSummary({skill,link}:{skill:string;link:InboxLink}){
  return <div className="flow-trial space-y-1 [overflow-wrap:anywhere]" aria-label="Запуск по ссылке из входящих">
    <strong>По ссылке из входящих · Чатзон</strong>
    <p>Правило проверяет автора и канал. В сообщении должна быть одна ссылка. Ручной запуск отключён.</p>
    {Object.entries(link.templates).map(([key,pattern])=><p key={key}>{key===link.page?"Страница":"GET"} · <code>{key} ← {pattern}</code></p>)}
    {link.number && <p>Номер из ссылки → <code>{link.number}</code></p>}
    <p>Настройте источник, включите правило и выдайте отдельное разрешение для этой редакции правила и версии формулы.</p>
    <a className="text-accent-2" href={rulesLink(skill)}>Открыть правила входящих ↗</a>
  </div>;
}
