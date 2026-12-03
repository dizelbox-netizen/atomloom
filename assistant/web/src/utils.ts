/** Текст с первой заглавной буквы (диктовка часто присылает с маленькой).
 *  Только отображение — исходные данные не меняются. */
export function capFirst(s: string): string {
  if (!s) return s;
  return s.charAt(0).toUpperCase() + s.slice(1);
}

/** Описание задачи без служебных секций (уточнение владельца 14.11 17:55,
 *  T967: во вкладке «Описание» — только описание задачи). Сервер (store.py
 *  _user_text) вырезает «## Вложения» и «## Журнал», но оставляет в text
 *  секцию «## Уточнения» — здесь отрезаем её и другие служебные заголовки.
 *  Заголовки распознаём только в начале строки: inline-упоминание маркера
 *  в тексте описания (как в T502) секцию не открывает. */
export function taskDescription(text: string): string {
  const head = (text || "").split(
    /^## (?:Уточнения|Журнал|Вложения|Шаги-подсказки)[ \t]*$/m,
  )[0];
  return head.trim();
}

/** «ключ: значение» в начале фразы (для итогов агентов); время вида «13:02»
 *  ключом не считается. */
function asKeyed(s: string): RegExpMatchArray | null {
  const m = s.match(/^([A-Za-zА-ЯЁа-я0-9 _/.-]{1,40}):\s*(.+)$/);
  if (!m) return null;
  if (/[0-9]$/.test(m[1]) && /^[0-9]/.test(m[2])) return null; // «Уточнение 13:02»
  return m;
}

/** Приводит итог агента к читаемому markdown.
 *
 *  Агенты часто пишут результат одним сплошным абзацем («ГОТОВО. Сделано:
 *  … · store: …; api: …»), и он выглядит нечитаемой кашей. Здесь:
 *  - текст с явной разметкой (заголовки/списки/таблицы/код) не трогаем;
 *  - текст разбивается на фразы (конец предложения, «;», «·»-перечисления);
 *  - «ключ: значение» становится пунктом с жирным ключом, а при 3+ однотипных
 *    ключах — строками таблицы «Параметр | Детали»;
 *  - короткое резюме («ГОТОВО.») — вводной строкой перед списком.
 *  Эвристика: при любых сомнениях возвращаем исходный текст как есть. */
export function prettyResult(src: string): string {
  const t = (src || "").trim();
  if (!t) return "";
  if (/(^|\n)\s*(#{1,3}\s+|[-*•]\s+|\d+[.)]\s+|\|)/.test(t)) return t;

  const flat = t.replace(/\r\n/g, "\n").replace(/[ \t]*\n[ \t]*/g, " ")
    .replace(/[ \t]+/g, " ").trim();
  const rawParts = flatSplit(flat);
  if (rawParts.length <= 1) return t; // одна фраза — и так читабельно

  // сборка пунктов; склеиваем только «оборванные» хвосты (после сокращений
  // вроде «т.д.»), но никогда — пункты вида «ключ: …»
  const items: string[] = [];
  for (const p of rawParts) {
    const s = p.trim().replace(/^[•·‣\-–—*]+\s*/, "").replace(/;+$/, "").trim();
    if (!s) continue;
    const prev = items[items.length - 1];
    if (items.length && !asKeyed(s) && /^[а-яёa-z(«]/.test(s) &&
        !/[:;!?.—]$/.test(prev || "")) {
      items[items.length - 1] = `${prev} ${s}`;
    } else {
      items.push(s);
    }
  }
  // короткое резюме («ГОТОВО.») — вводной строкой перед списком;
  // не склеиваем, если следующий пункт сам «ключ: …»
  if (items.length >= 2 && items[0].length <= 25 &&
      !asKeyed(items[0]) && !asKeyed(items[1])) {
    const head = items.shift() as string;
    items[0] = `${head} ${items[0]}`;
  }
  if (items.length <= 1) return t;

  const keyed = items.map(asKeyed);
  const keyedCount = keyed.filter(Boolean).length;
  if (keyedCount >= 3 && keyedCount >= items.length - 1) {
    const intro: string[] = [];
    const rows: string[] = ["| Параметр | Детали |", "|---|---|"];
    items.forEach((s, i) => {
      const m = keyed[i];
      if (m) rows.push(`| ${m[1].trim()} | ${m[2].trim()} |`);
      else intro.push(s);
    });
    return [...intro, ...rows].join("\n");
  }

  const out: string[] = [];
  const first = items[0];
  const rest = items.slice(1);
  const firstAsIntro = rest.length > 0 && first.length < 160 &&
    !asKeyed(first) && !/[:;]$/.test(first);
  if (firstAsIntro) out.push(first.replace(/[;:]$/, ""));
  else rest.unshift(first);
  for (const item of rest) {
    const m = asKeyed(item);
    if (m) out.push(`- **${m[1].trim()}:** ${m[2].trim()}`);
    else out.push(`- ${item}`);
  }
  return out.join("\n");
}

/** Часовой пояс владельца — Москва. Сервер хранит времена в наивном UTC
 *  («2026-10-17T14:54:59», без зоны), а браузер агента часто живёт в UTC,
 *  поэтому время показывалось не по-московски. Все времена в UI — МСК. */
const mskFormatter = new Intl.DateTimeFormat("ru-RU", {
  timeZone: "Europe/Moscow",
  day: "2-digit",
  month: "2-digit",
  year: "numeric",
  hour: "2-digit",
  minute: "2-digit",
  second: "2-digit",
  hourCycle: "h23",
});

/** Разбор времени с сервера: наивную строку считаем UTC (иначе JS примет её за
 *  локальную). Если зона уже указана (Z / ±hh:mm) — уважаем её. */
export function parseTs(iso?: string | null): Date | null {
  if (!iso) return null;
  const s = String(iso).trim();
  if (!s) return null;
  const hasTz = /(z|[+-]\d{2}:?\d{2})$/i.test(s);
  const d = new Date(hasTz ? s : `${s}Z`);
  return Number.isNaN(d.getTime()) ? null : d;
}

function mskParts(d: Date): Record<string, string> {
  const out: Record<string, string> = {};
  for (const p of mskFormatter.formatToParts(d)) out[p.type] = p.value;
  return out;
}

/** «ДД.ММ ЧЧ:ММ» (МСК) из серверного времени. */
export function fmtMskShort(iso?: string | null): string {
  if (!iso) return "";
  const d = parseTs(iso);
  if (!d) return String(iso).slice(5, 16);
  const p = mskParts(d);
  return `${p.day}.${p.month} ${p.hour}:${p.minute}`;
}

/** «ЧЧ:ММ» (МСК). */
export function fmtMskHM(iso?: string | null): string {
  if (!iso) return "";
  const d = parseTs(iso);
  if (!d) return String(iso);
  const p = mskParts(d);
  return `${p.hour}:${p.minute}`;
}

/** «ЧЧ:ММ:СС» (МСК). */
export function fmtMskHMS(iso?: string | null): string {
  const d = parseTs(iso);
  if (!d) return "";
  const p = mskParts(d);
  return `${p.hour}:${p.minute}:${p.second}`;
}

/** Текущее время в МСК: «ЧЧ:ММ:СС». */
export function nowMskHMS(): string {
  return fmtMskHMS(new Date().toISOString());
}

/** «ДД.ММ.ГГГГ ЧЧ:ММ:СС» (МСК) из Date-инстанса. */
export function fmtMskDate(d: Date): string {
  const p = mskParts(d);
  return `${p.day}.${p.month}.${p.year} ${p.hour}:${p.minute}:${p.second}`;
}

/** Ключ времени «ЧЧ:ММ[:СС]» по московским настенным часам (для сортировки
 *  ленты в пределах дня). */
export function mskWallKey(hms: string): number {
  if (!hms) return 0;
  const s = hms.length === 5 ? `${hms}:00` : hms;
  const d = new Date(`1970-01-01T${s}+03:00`);
  return Number.isNaN(d.getTime()) ? 0 : d.getTime();
}

/** Грубое разбиение на фразы: конец предложения, «;» и «·»-перечисления. */
function flatSplit(s: string): string[] {
  return s
    .split(/(?<=[.!?…])\s+(?=[«"([]?[А-ЯЁA-Z0-9•·*→])/)
    .flatMap((p) => p.split(/\s+[·•‣]\s+|\s*;\s+/))
    .map((p) => p.trim())
    .filter((p) => p.length > 0);
}


/** Сегодняшняя дата ГГГГ-ММ-ДД по московским настенным часам (правило T674). */
export function todayMskIso(): string {
  const p = mskParts(new Date());
  return p.year + "-" + p.month + "-" + p.day;
}
