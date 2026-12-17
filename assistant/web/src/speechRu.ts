// Нормализация русского текста для озвучивания (T348).
//
// Синтезаторы речи плохо читают сокращения и символы: «~1-2 с» звучит как
// «тильда один два эс», «пауза/стоп» — как «пауза слэш стоп». Модуль
// разворачивает такие конструкции в естественные слова («примерно одну-две
// секунды», «пауза или стоп»), возвращает ё и — для Piper и Microsoft
// — расставляет знаки ударения (U+0301): движок их учитывает
// и меняет произношение (проверено на живом синтезе: за́мок/замо́к дают
// разный звук).

export type SpeechGender = "m" | "f";
export type NumberCase = "nom" | "gen";

// --- Числа словами --------------------------------------------------------

const ONES: Record<NumberCase, Record<SpeechGender, readonly string[]>> = {
  nom: {
    m: ["ноль", "один", "два", "три", "четыре", "пять", "шесть", "семь", "восемь", "девять", "десять",
      "одиннадцать", "двенадцать", "тринадцать", "четырнадцать", "пятнадцать", "шестнадцать",
      "семнадцать", "восемнадцать", "девятнадцать"],
    f: ["ноль", "одна", "две", "три", "четыре", "пять", "шесть", "семь", "восемь", "девять", "десять",
      "одиннадцать", "двенадцать", "тринадцать", "четырнадцать", "пятнадцать", "шестнадцать",
      "семнадцать", "восемнадцать", "девятнадцать"],
  },
  gen: {
    m: ["нуля", "одного", "двух", "трёх", "четырёх", "пяти", "шести", "семи", "восьми", "девяти", "десяти",
      "одиннадцати", "двенадцати", "тринадцати", "четырнадцати", "пятнадцати", "шестнадцати",
      "семнадцати", "восемнадцати", "девятнадцати"],
    f: ["нуля", "одной", "двух", "трёх", "четырёх", "пяти", "шести", "семи", "восьми", "девяти", "десяти",
      "одиннадцати", "двенадцати", "тринадцати", "четырнадцати", "пятнадцати", "шестнадцати",
      "семнадцати", "восемнадцати", "девятнадцати"],
  },
};

const TENS_NOM = ["", "десять", "двадцать", "тридцать", "сорок", "пятьдесят",
  "шестьдесят", "семьдесят", "восемьдесят", "девяносто"];
const TENS_GEN = ["", "десяти", "двадцати", "тридцати", "сорока", "пятидесяти",
  "шестидесяти", "семидесяти", "восьмидесяти", "девяноста"];
const HUNDREDS_NOM = ["", "сто", "двести", "триста", "четыреста", "пятьсот",
  "шестьсот", "семьсот", "восемьсот", "девятьсот"];
const HUNDREDS_GEN = ["", "ста", "двухсот", "трёхсот", "четырёхсот", "пятисот",
  "шестисот", "семисот", "восьмисот", "девятисот"];

const THOUSAND: Record<NumberCase, [string, string, string]> = {
  nom: ["тысяча", "тысячи", "тысяч"],
  gen: ["тысячи", "тысяч", "тысяч"],
};
const MILLION: Record<NumberCase, [string, string, string]> = {
  nom: ["миллион", "миллиона", "миллионов"],
  gen: ["миллиона", "миллионов", "миллионов"],
};

/** Класс формы существительного после числительного: 1 / 2-4 / 5+. */
function pluralClass(n: number): 0 | 1 | 2 {
  const d = n % 10;
  const dd = n % 100;
  if (d === 1 && dd !== 11) return 0;
  if (d >= 2 && d <= 4 && (dd < 12 || dd > 14)) return 1;
  return 2;
}

/** Число до 999 словами (без тысяч/миллионов). */
function smallToWords(n: number, gender: SpeechGender, cs: NumberCase): string {
  const parts: string[] = [];
  const h = Math.floor(n / 100);
  const rest = n % 100;
  if (h) parts.push((cs === "gen" ? HUNDREDS_GEN : HUNDREDS_NOM)[h]);
  if (rest) {
    if (rest < 20) {
      parts.push(ONES[cs][gender][rest]);
    } else {
      parts.push((cs === "gen" ? TENS_GEN : TENS_NOM)[Math.floor(rest / 10)]);
      const u = rest % 10;
      if (u) parts.push(ONES[cs][gender][u]);
    }
  }
  return parts.join(" ");
}

/** Число русскими словами, 0..999 999 999; иначе — цифрами как есть. */
export function numberToWords(
  n: number,
  gender: SpeechGender = "m",
  cs: NumberCase = "nom",
): string {
  if (!Number.isSafeInteger(n) || n < 0 || n >= 1e9) return String(n);
  const millions = Math.floor(n / 1e6);
  const thousands = Math.floor((n % 1e6) / 1000);
  const rest = n % 1000;
  const parts: string[] = [];
  if (millions) {
    parts.push(smallToWords(millions, "m", cs));
    parts.push(MILLION[cs][pluralClass(millions)]);
  }
  if (thousands) {
    parts.push(smallToWords(thousands, "f", cs));
    parts.push(THOUSAND[cs][pluralClass(thousands)]);
  }
  if (rest) parts.push(smallToWords(rest, gender, cs));
  if (!parts.length) return ONES[cs][gender][0];
  return parts.join(" ");
}

// --- Единицы измерения ----------------------------------------------------

type UnitDef = {
  forms: [string, string, string]; // 1 / 2-4 / 5+
  gender: SpeechGender;
};

const UNITS: Record<string, UnitDef> = {
  "руб": { forms: ["рубль", "рубля", "рублей"], gender: "m" },
  "₽": { forms: ["рубль", "рубля", "рублей"], gender: "m" },
  "млрд": { forms: ["миллиард", "миллиарда", "миллиардов"], gender: "m" },
  "кг": { forms: ["килограмм", "килограмма", "килограммов"], gender: "m" },
  "км": { forms: ["километр", "километра", "километров"], gender: "m" },
  "минут": { forms: ["минута", "минуты", "минут"], gender: "f" },
  "мкс": { forms: ["микросекунда", "микросекунды", "микросекунд"], gender: "f" },
  "мс": { forms: ["миллисекунда", "миллисекунды", "миллисекунд"], gender: "f" },
  "сек": { forms: ["секунда", "секунды", "секунд"], gender: "f" },
  "с": { forms: ["секунда", "секунды", "секунд"], gender: "f" },
  "мин": { forms: ["минута", "минуты", "минут"], gender: "f" },
  "ч": { forms: ["час", "часа", "часов"], gender: "m" },
  "час": { forms: ["час", "часа", "часов"], gender: "m" },
  "дн": { forms: ["день", "дня", "дней"], gender: "m" },
  "нед": { forms: ["неделя", "недели", "недель"], gender: "f" },
  "гб": { forms: ["гигабайт", "гигабайта", "гигабайт"], gender: "m" },
  "мб": { forms: ["мегабайт", "мегабайта", "мегабайт"], gender: "m" },
  "кб": { forms: ["килобайт", "килобайта", "килобайт"], gender: "m" },
  "тб": { forms: ["терабайт", "терабайта", "терабайт"], gender: "m" },
  "ггц": { forms: ["гигагерц", "гигагерца", "гигагерц"], gender: "m" },
  "мгц": { forms: ["мегагерц", "мегагерца", "мегагерц"], gender: "m" },
  "кгц": { forms: ["килогерц", "килогерца", "килогерц"], gender: "m" },
  "гц": { forms: ["герц", "герца", "герц"], gender: "m" },
  "%": { forms: ["процент", "процента", "процентов"], gender: "m" },
  "шт": { forms: ["штука", "штуки", "штук"], gender: "f" },
  "симв": { forms: ["символ", "символа", "символов"], gender: "m" },
  "тыс": { forms: ["тысяча", "тысячи", "тысяч"], gender: "f" },
  "млн": { forms: ["миллион", "миллиона", "миллионов"], gender: "m" },
  "ms": { forms: ["миллисекунда", "миллисекунды", "миллисекунд"], gender: "f" },
  "gb": { forms: ["гигабайт", "гигабайта", "гигабайт"], gender: "m" },
  "mb": { forms: ["мегабайт", "мегабайта", "мегабайт"], gender: "m" },
  "kb": { forms: ["килобайт", "килобайта", "килобайт"], gender: "m" },
};

/** Форма единицы, согласованная с числом: 1 секунда / 2 секунды / 5 секунд. */
function unitForm(n: number, unit: UnitDef): string {
  return unit.forms[pluralClass(n)];
}

// JS `\b` не работает с кириллицей (не входит в `\w`), поэтому границы слов —
// юникодные lookaround-проверки.
const WB_L = "(?<![\\p{L}\\p{N}_])";
const WB_R = "(?![\\p{L}\\p{N}_])";

/** Слово с юникодными границами: \b…\b, работающий и для кириллицы. */
export function wordRe(word: string, flags = "giu"): RegExp {
  return new RegExp(`${WB_L}${word}${WB_R}`, flags);
}

const MONTHS = ["", "января", "февраля", "марта", "апреля", "мая", "июня", "июля", "августа",
  "сентября", "октября", "ноября", "декабря"];
const ORDINAL = ["", "первого", "второго", "третьего", "четвёртого", "пятого", "шестого", "седьмого",
  "восьмого", "девятого", "десятого", "одиннадцатого", "двенадцатого", "тринадцатого",
  "четырнадцатого", "пятнадцатого", "шестнадцатого", "семнадцатого", "восемнадцатого",
  "девятнадцатого", "двадцатого"];
const ORDINAL_TENS = ["", "", "двадцатого", "тридцатого", "сорокового", "пятидесятого", "шестидесятого",
  "семидесятого", "восьмидесятого", "девяностого"];

function ordinal(n: number) {
  if (n <= 20) return ORDINAL[n];
  if (n % 10 === 0) return ORDINAL_TENS[n / 10];
  return numberToWords(n - n % 10) + " " + ORDINAL[n % 10];
}

function spokenDate(raw: string, year: number, month: number, day: number) {
  if (!MONTHS[month] || !day || day > new Date(Date.UTC(year, month, 0)).getUTCDate()) return raw;
  let y: string;
  if (year === 2000) y = "двухтысячного";
  else if (year % 100) y = numberToWords(year - year % 100) + " " + ordinal(year % 100);
  else {
    const centuries = ["", "сотого", "двухсотого", "трёхсотого", "четырёхсотого", "пятисотого",
      "шестисотого", "семисотого", "восьмисотого", "девятисотого"];
    y = numberToWords(year - year % 1000) + " " + centuries[(year % 1000) / 100];
  }
  return ordinal(day) + " " + MONTHS[month] + " " + y + " года";
}

function spokenTime(h: number, m: number, s: number | undefined, genitive: boolean) {
  const part = (value: number, unit: UnitDef) => {
    const form = genitive ? unit.forms[pluralClass(value) === 0 ? 1 : 2] : unitForm(value, unit);
    return numberToWords(value, unit.gender, genitive ? "gen" : "nom") + " " + form;
  };
  const parts = [part(h, UNITS.ч)];
  if (m || s) parts.push(part(m, UNITS.мин));
  if (s) parts.push(part(s, UNITS.с));
  return parts.join(" ");
}

const digits = (value: string) => [...value].map(n => numberToWords(Number(n))).join(" ");
function integer(raw: string, gender: SpeechGender = "m", cs: NumberCase = "nom") {
  if (/^0\d/.test(raw) || raw.length > 12) return digits(raw);
  if (raw.length < 10) return numberToWords(Number(raw), gender, cs);
  const billions = Number(raw.slice(0, -9));
  const rest = Number(raw.slice(-9));
  const unit = cs === "gen" ? ["миллиарда", "миллиардов", "миллиардов"] : UNITS.млрд.forms;
  return numberToWords(billions, "m", cs) + " " + unit[pluralClass(billions)]
    + (rest ? " " + numberToWords(rest, gender, cs) : "");
}

function decimal(raw: string) {
  const [a, b] = raw.split(/[.,]/);
  if (!b) return integer(a);
  if (b.length > 4) return integer(a) + " запятая " + digits(b);
  const one = pluralClass(Number(b)) === 0;
  const fractions = one ? ["", "десятая", "сотая", "тысячная", "десятитысячная"]
    : ["", "десятых", "сотых", "тысячных", "десятитысячных"];
  return integer(a, "f") + (pluralClass(Number(a)) === 0 ? " целая " : " целых ")
    + numberToWords(Number(b), "f") + " " + fractions[b.length];
}

const FEMININE = /^(?:задач|заявок|заявк|попыт|запис|ошиб|проверок|проверк|минут|секунд|страниц|проблем|команд|строк|ссыл|недел|нагрузк|посыл|отгруз|причин|верси|машин|публик|операци|папк|очеред|штук|тысяч|копи|смен|таблиц|цифр)/iu;
const NEUTER = /^(?:писем|письм|сообщени|уведомлени|подтверждени|изменени|окн|событи|решени|вложени|совпадени|правил|задани|место|обновлени)/iu;
const ACC = /(?:^|\s)(?:за|через|на|про|спустя|нашли|проверили|выполнили|обработали|открыли|обновили|обновил|отправили|отправил|занял[аои]?|закрыли|закрыл|нашёл|проверил|выполнил|обработал|открыл)\s*$/iu;
const GEN = /(?:^|\s)(?:до|после|около|из|от|более|менее|свыше|без|порядка|против)\s*$/iu;
function expandNumbersWithUnits(text: string): string {
  text = text.replace(/(\d\s*(?:руб|сек|мин|тыс|млн|шт))\.(?=\s+[а-яё])/gu, "$1");
  const re = /(?<![\p{L}\p{N}_])(~\s*)?([−+-]?)(\d+(?:[.,]\d+)?)(?:\s*[-–—]\s*(\d+(?:[.,]\d+)?))?(?:\s*(%|₽|[а-яёa-z]+)(?![\p{L}\p{N}_]))?/giu;
  return text.replace(re, (match, approx, sign, first, last, word, at: number) => {
    const before = text.slice(Math.max(0, at - 40), at);
    const acc = ACC.test(before);
    const fromRange = /(?:^|\s)с\s*$/iu.test(before)
      && (word?.toLowerCase() === "до" || /^\s+до\s+\d/iu.test(text.slice(at + match.length)));
    const cs = GEN.test(before) || fromRange ? "gen" : "nom";
    const prefix = (approx ? "примерно " : "") + (sign === "+" ? "плюс " : sign ? "минус " : "");
    const key = word?.toLowerCase();
    // «5 с ошибками» — предлог, «5 с.» — единица.
    const preposition = key === "с" && /^\s+[а-яё]/iu.test(text.slice(at + match.length))
      && !/^(?:\s+)(?:после|до|на|за|при|и|в|для|вместо|сейчас)(?!\p{L})/iu.test(text.slice(at + match.length));
    const unit = !preposition && Object.hasOwn(UNITS, key) ? UNITS[key] : undefined;
    if (!last && cs === "nom" && (key === "руб" || key === "₽") && /^\d+[.,]\d{1,2}$/.test(first)) {
      const [rubles, fraction] = first.split(/[.,]/);
      const coins = Number(fraction.padEnd(2, "0"));
      const amount = Number(rubles) || !coins ? integer(rubles) + " " + unitForm(Number(rubles), UNITS.руб) : "";
      const change = coins ? numberToWords(coins, "f") + " " + ["копейка", "копейки", "копеек"][pluralClass(coins)] : "";
      return prefix + [amount, change].filter(Boolean).join(" ");
    }
    const gender = unit?.gender ?? (word && FEMININE.test(word)
      || /(?:^|\s)(?:выполнена|готова|осталась|найдена|создана|закрыта)\s*$/iu.test(before) ? "f" : "m");
    const quantity = (value: string) => {
      if (/[.,]/.test(value)) return decimal(value);
      let result = integer(value, gender, cs);
      if (cs === "nom" && acc && gender === "f") result = result.replace(/одна$/, "одну");
      if (!unit && word && NEUTER.test(word)) result = result.replace(/один$/, "одно");
      return result;
    };
    let quantityText = quantity(first);
    if (last) {
      if (unit || word || /[.,]/.test(first + last)) quantityText += "-" + quantity(last);
      else quantityText = "от " + integer(first, gender, "gen") + " до " + integer(last, gender, "gen");
    }
    if (!unit) return prefix + quantityText + (word ? " " + word : "");
    const n = Number(last || first);
    let suffix = unitForm(n, unit);
    if (/[.,]/.test(last || first)) suffix = unit.forms[1];
    else if (cs === "gen") suffix = unit.forms[pluralClass(n) === 0 ? 1 : 2];
    else if (acc && gender === "f" && pluralClass(n) === 0) suffix = suffix.replace(/а$/, "у").replace(/я$/, "ю");
    return prefix + quantityText + " " + suffix;
  });
}

// Скорость: «100 Мбит/с» → «сто мегабит в секунду», «60 км/ч» → «шестьдесят километров в час».
const RATE_RE = /(~\s*)?(\d+)\s*(кбит|мбит|гбит|кб|мб|гб|км|м)\s*\/\s*(с|сек|мин|ч|час)(?![\p{L}\p{N}_])/giu;
const RATE_UNITS: Record<string, UnitDef> = {
  "кбит": { forms: ["килобит", "килобита", "килобит"], gender: "m" },
  "мбит": { forms: ["мегабит", "мегабита", "мегабит"], gender: "m" },
  "гбит": { forms: ["гигабит", "гигабита", "гигабит"], gender: "m" },
  "км": { forms: ["километр", "километра", "километров"], gender: "m" },
  "м": { forms: ["метр", "метра", "метров"], gender: "m" },
};
const RATE_TIME: Record<string, string> = {
  "с": "секунду", "сек": "секунду", "мин": "минуту", "ч": "час", "час": "час",
};

function expandRates(text: string): string {
  return text.replace(RATE_RE, (_m, tilde: string, num: string, unitRaw: string, timeRaw: string) => {
    const unit = RATE_UNITS[unitRaw.toLowerCase()] ?? UNITS[unitRaw.toLowerCase()];
    const time = RATE_TIME[timeRaw.toLowerCase()];
    if (!unit || !time) return _m;
    const n = parseInt(num, 10);
    const prefix = tilde ? "примерно " : "";
    return `${prefix}${numberToWords(n, unit.gender)} ${unitForm(n, unit)} в ${time}`;
  });
}

// --- Слэши и прочие символы ----------------------------------------------

function expandSlashes(text: string): string {
  return text
    // «24/7» — режим работы, а не «24 из 7»
    .replace(wordRe("24\\s*/\\s*7"), "круглосуточно")
    // «33/33» — счёт: «тридцать три из тридцати трёх»
    .replace(/(\d+)\s*\/\s*(\d+)/g, (_m, a: string, b: string) =>
      `${numberToWords(parseInt(a, 10))} из ${numberToWords(parseInt(b, 10), "m", "gen")}`)
    // «пауза/стоп» → «пауза или стоп» (кириллица: перечисление вариантов)
    .replace(/([а-яё])\s*\/\s*(?=[а-яё])/gi, "$1 или ")
    // латиница: пути и код (/api/bridge/exec) — просто пробел
    .replace(/([a-z])\s*\/\s*(?=[a-z])/gi, "$1 ")
    // прочие слэши не читаются вовсе
    .replace(/\//g, " ");
}

const SYMBOL_RULES: Array<[RegExp, string]> = [
  [/→/g, " затем "],
  [/≤/g, " не больше "],
  [/≥/g, " не меньше "],
  [/>=/g, " не меньше "],
  [/≈/g, " примерно "],
  [/≠/g, " не равно "],
  [/±/g, " плюс-минус "],
  [/№\s*/g, " номер "],
  [/×/g, " на "],
  [/[·•]/g, ", "],
  [/т\.\s*д\./g, "так далее"],
  [/т\.\s*п\./g, "тому подобное"],
  [/т\.\s*е\./g, "то есть"],
  [/т\.\s*к\./g, "так как"],
  [/напр\./g, "например"],
  [/кол-во/g, "количество"],
];

// Служебные символы и эмодзи, которые не произносятся осмысленно.
const NOISE_RE = /[\u{1F000}-\u{1FAFF}\u{2300}-\u{23FF}\u{25A0}-\u{25FF}\u{2600}-\u{27BF}\u{2B00}-\u{2BFF}\u{2190}-\u{21FF}]/gu;
const VARIATION_RE = /\uFE0F/g;

// --- Защита дат, времени и версий -----------------------------------------

function expandSpecial(text: string): string {
  return text
    .replace(/(?<!\d)(\d{1,3}(?:[ \u00a0\u202f]\d{3})+)(?!\d)/g, n => n.replace(/\s/g, ""))
    .replace(/(?<![\p{L}\p{N}])(?:\d{4}-\d\d-\d\d-)?[ТT](\d+)(?![\p{L}\p{N}])/gu,
      (_, id) => "тэ " + integer(id))
    .replace(/(?<!\d)(\d{4})-(\d\d)-(\d\d)T?(?=\d{2}:|\D|$)/g,
      (m, y, mo, d) => spokenDate(m, +y, +mo, +d) + (m.endsWith("T") ? ", " : ""))
    .replace(/(?<![\d.])(\d{1,2})\.(\d{1,2})\.((?:19|20)\d{2})(?![\d.]\d)/g,
      (m, d, mo, y) => spokenDate(m, +y, +mo, +d))
    .replace(/(?<!\d)([01]?\d|2[0-3]):([0-5]\d)(?::([0-5]\d))?(?!\d)/g,
      (_, h, m, s, at: number, line: string) => spokenTime(+h, +m, s === undefined ? undefined : +s,
        /(?:^|\s)(?:с|до|от|после|около)\s*$/iu.test(line.slice(Math.max(0, at - 20), at))))
    .replace(/(?<![\p{L}\p{N}])(?:v(?=\d+\.\d+)|(?=\d+\.\d+\.\d+))(\d+(?:\.\d+)+)(?!\d)/giu,
      (m, v: string) => (/^v/i.test(m) ? "версия " : "") + v.split(".").map(n => integer(n)).join(" точка "))
    .replace(/(?<!\p{L})(p)(50|90|95|99)(?!\d)/giu, (_, _p, n) => "пэ " + integer(n))
    .replace(/(ПОЧТА)(\d{6})(?!\d)/gu, (_, name, code) => name + " " + digits(code));
}

// --- Ё и ударения ----------------------------------------------------------

type Rule = [RegExp, string | ((match: string, ...groups: string[]) => string)];

/** Применяет словарные правила, сохраняя регистр первой буквы совпадения. */
function applyRules(text: string, rules: Rule[]): string {
  let out = text;
  for (const [re, to] of rules) {
    out = out.replace(re, (match: string, ...groups: string[]) => {
      let fixed = typeof to === "function" ? to(match, ...groups) : to;
      if (/^[А-ЯЁA-Z]/.test(match) && /^[а-яёa-z]/.test(fixed)) {
        fixed = fixed[0].toUpperCase() + fixed.slice(1);
      }
      return fixed;
    });
  }
  return out;
}

/** Вставляет замену вместо начала совпадения, сохраняя остаток слова и регистр. */
function reword(from: string, to: string): (match: string) => string {
  return (match) => {
    const replacement = from[0] === match[0]
      ? to
      : to[0].toUpperCase() + to.slice(1);
    return match.replace(new RegExp(from, "iu"), replacement);
  };
}

// Слова, в которых часто теряется ё (только однозначные случаи:
// «приемлемый» под правило не попадает, «введение» — тоже).
const YO_RULES: Rule[] = [
  [wordRe("еще"), "ещё"],
  [wordRe("ее"), "её"],
  [wordRe("нее"), "неё"],
  [wordRe("мое"), "моё"],
  [wordRe("твое"), "твоё"],
  [wordRe("свое"), "своё"],
  [/отчет/giu, reword("отчет", "отчёт")],
  [wordRe("прием(а|е|ы|ов|у|ам|ник[\\p{L}\\p{N}]*)?"), (m, g) => "приём" + (g ?? "")],
  [wordRe("зачет[\\p{L}\\p{N}]*"), reword("зачет", "зачёт")],
  [/трех/giu, reword("трех", "трёх")],
  [/четырех/giu, reword("четырех", "четырёх")],
  [/четк/giu, reword("четк", "чётк")],
  [/жестк/giu, reword("жестк", "жёстк")],
  [/желт/giu, reword("желт", "жёлт")],
  [wordRe("звезд(ы|ный|ная|ное|ные)?"), reword("звезд", "звёзд")],
  [/щелк/giu, reword("щелк", "щёлк")],
  [/объем/giu, reword("объем", "объём")],
  [/самолет/giu, reword("самолет", "самолёт")],
  [/вертолет/giu, reword("вертолет", "вертолёт")],
  [wordRe("((?:за|вы|при|у|на|про|пере|во|о|по|до|со|взо)?)шел"), (_m, g) => (g ?? "") + "шёл"],
  [wordRe("введен(ный)?"), reword("введен", "введён")],
  [wordRe("учтен(ный)?"), reword("учтен", "учтён")],
  [wordRe("дешев(ый|ая|ое|ые|ым|ыми|ого)"), (_m, g) => "дешёв" + g],
  [wordRe("черн(ый|ая|ое|ые)"), (_m, g) => "чёрн" + g],
];

// Знак ударения — комбинируемый U+0301 после гласной: edge-tts учитывает
// его и меняет произношение (за́мок и замо́к звучат по-разному — проверено).
// Применяется только для нейроголоса: браузерный запасной голос может
// прочесть мету буквально.
const STRESS = "\u0301";

// Словарь ударений: частые слова отчётов с фиксированным ударением.
// Краткие причастия ж.р. — самый частый источник ошибок синтеза
// («со́здана» вместо «создана́», «обновлена́» вместо «обно́влена»).
// Словарь ударений (Зализняк, ассет ниже) — основной источник: он покрывает
// знаменательные слова («создана», «каталог», «договор», «красивее», …) и все
// их частотные формы. Ручные правила — ТОЛЬКО слова, отсутствующие в ассете,
// и омонимы, исключённые из него. Дублирующие правила удалены (T478 v2):
// два из них ставили ударение заведомо неверно («обновлена» → «обно́влена»,
// «загружена» → «загру́жена») и перекрывали правильные записи словаря.
const STRESS_RULES: Rule[] = [
  // краткие формы ж.р. вне частотного списка — ударение на конец.
  // "\u0301?" в шаблоне съедает метку, пришедшую прямо в тексте отчёта, —
  // иначе после замены оставалась и своя, и авторская метка («занята́́»)
  [wordRe("занята\\u0301?"), "занята" + STRESS],
  [wordRe("принята\\u0301?"), "принята" + STRESS],
  [wordRe("отменена\\u0301?"), "отменена" + STRESS],
  [wordRe("изменена\\u0301?"), "изменена" + STRESS],
  // омонимы, исключённые из ассета
  [wordRe("готов"), "гото́в"],
  [wordRe("часа"), "часа́"],
  [wordRe("минута"), "мину́та"],
  [wordRe("минуты"), "мину́ты"],
  [wordRe("заняты"), "за́няты"],
  [wordRe("созвон"), "созво́н"],
  [wordRe("оценена"), "оценена́"],
  [wordRe("создана"), "создана́"],
  [wordRe("начата"), "начата́"],
  [wordRe("запущена"), "запу́щена"],
  [wordRe("обновлена"), "обновлена́"],
  [wordRe("принято"), "при́нято"],
  [wordRe("сервисы"), "се́рвисы"],
  [wordRe("договоры"), "догово́ры"],
  [wordRe("договор"), "догово́р"],
  [wordRe("каталог"), "катало́г"],
  [wordRe("квартал"), "кварта́л"],
  [wordRe("унифицирована"), "унифици́рована"],
  [wordRe("проверена"), "прове́рена"],
  [wordRe("времени"), "вре" + STRESS + "мени"],
];

const manualStress = new Set(STRESS_RULES.flatMap(([, to]) =>
  typeof to === "string" ? [to.replace(/\u0301/g, "")] : []));

// --- Словарь ударений (T478) ----------------------------------------------

// Ручных правил выше мало: на словах вне словаря edge-tts сам угадывает
// ударение и часто ошибается («сОздана», «зАгружена»). Дополняем их полным
// словарём ударенных форм: ударная гласная хранится в верхнем регистре
// («сОздана», «каталОг»). Словарь собран из акцентного словаря Зализняка
// (пакет udar, генерация ударенных словоформ) по частотному списку OpenSubtitles
// (топ-300k форм), двусмысленные формы (замок, времени) исключены — их берут
// на себя ручные правила. Загружается лениво с /stress-ru.txt (~3,8 МБ, локально),
// живёт в памяти; пока не загружен — работают только ручные правила.
const STRESS_DICT_VOWELS = "аеёиоуыэюя";
const stressDict = new Map<string, number>();
let stressDictLoad: Promise<void> | null = null;

/** Лениво загружает словарь ударений (идемпотентно; ошибки глушатся). */
export function loadStressDictionary(url = "/stress-ru.txt"): Promise<void> {
  if (stressDictLoad) return stressDictLoad;
  const controller = new AbortController();
  const timer = setTimeout(() => controller.abort(), 5000);
  stressDictLoad = fetch(url, { signal: controller.signal })
    .then((res) => (res.ok ? res.text() : ""))
    .then((text) => {
      for (const line of text.split("\n")) {
        const word = line.trim();
        if (!word) continue;
        // ключ — в нижнем регистре, но сканируем оригинал: ударная гласная
        // в нём помечена верхним регистром
        const key = word.toLowerCase();
        let v = 0;
        for (const ch of word) {
          if (!STRESS_DICT_VOWELS.includes(ch.toLowerCase())) continue;
          if (ch !== ch.toLowerCase()) {
            stressDict.set(key, v);
            break;
          }
          v += 1;
        }
      }
    })
    .catch(() => {
      /* При следующем запуске повторим загрузку. */
    }).finally(() => {
      clearTimeout(timer);
      if (!stressDict.size) stressDictLoad = null;
    });
  return stressDictLoad;
}

/** Размер загруженного словаря (для тестов и диагностики). */
export function stressDictionarySize(): number {
  return stressDict.size;
}

/**
 * Ставит ударение из словаря на слова без него (U+0301).
 * T478 v2: не метим односложные слова (предлоги, союзы, частицы, «дом», «два»):
 * их ударение тривиально, а принудительный акцент на служебном слове ломает
 * естественную просодию фразы — именно это сделало озвучку хуже в v1.
 * Аббревиатуры (СУБД, ОМС) читаются по буквам — меты им не нужны.
 */
/**
 * Приводит УЖЕ размеченные слова (метка U+0301 пришла прямо в тексте —
 * отчёты цитируют варианты ударений: «о́бновлена», «обновлена́») к норме
 * (T478 v4). Без этого: метка после последней гласной остаётся вне
 * match/[а-яё]+/ и словарь ставит ВТОРУЮ («обновлена́́»), а слово с меткой
 * внутри режется на куски и метится по кускам («загру́жена» → «загру́
 * жена́»). Здесь: сдвоенные метки схлопываются, позиция сверяется со
 * словарём («о́бновлена» → «обновлена́»), метки односложных слов снимаются
 * (политика v2 — акцент на служебном слове ломает просодию).
 */
function normalizeExistingStress(text: string): string {
  return text.replace(/[а-яё]+(?:\u0301+[а-яё]+)*\u0301*/giu, (word) => {
    if (!word.includes("\u0301")) return word;
    const stripped = word.replace(/\u0301+/g, "");
    const lower = stripped.toLowerCase();
    let total = 0;
    for (const ch of lower) {
      if (STRESS_DICT_VOWELS.includes(ch)) total += 1;
    }
    // односложные («на́», «что́», «при́») — без метки, как и в v2
    if (total < 2) return stripped;
    // «ё» всегда ударна — метка не нужна
    if (lower.includes("ё")) return stripped;
    // Для спорных форм явные правила ниже приоритетнее частотного словаря.
    if (manualStress.has(lower)) return stripped;
    const pos = stressDict.get(lower);
    // слова нет в словаре: позицию автора не трогаем, но порядок наводим
    if (pos === undefined) return word.replace(/\u0301+/g, "\u0301");
    let v = 0;
    let out = "";
    for (const ch of stripped) {
      out += ch;
      if (STRESS_DICT_VOWELS.includes(ch.toLowerCase())) {
        if (v === pos) out += "\u0301";
        v += 1;
      }
    }
    return out;
  });
}

function applyStressDictionary(text: string): string {
  if (!stressDict.size) return text;
  // токен включает метки: слово «обновлена́» — ОДИН токен с меткой после
  // последней гласной, иначе метка остаётся вне match и словарь удваивает её
  return text.replace(/[а-яё]+(?:\u0301+[а-яё]+)*\u0301?/giu, (word) => {
    // уже размечено — позицию привёл normalizeExistingStress
    if (word.includes("\u0301")) return word;
    // «ё» всегда ударна — edge-tts читает её правильно и без метки
    if (word.toLowerCase().includes("ё")) return word;
    // аббревиатуры из заглавных не метим
    if (/^[А-ЯЁ]+$/.test(word)) return word;
    let total = 0;
    for (const ch of word) {
      if (STRESS_DICT_VOWELS.includes(ch.toLowerCase())) total += 1;
    }
    if (total < 2) return word;
    const pos = stressDict.get(word.toLowerCase());
    if (pos === undefined) return word;
    let v = 0;
    let out = "";
    for (const ch of word) {
      out += ch;
      if (STRESS_DICT_VOWELS.includes(ch.toLowerCase())) {
        if (v === pos) out += "\u0301";
        v += 1;
      }
    }
    return out;
  });
}

// --- Главная функция ------------------------------------------------------

export type NormalizeOptions = {
  /** Расставлять знаки ударения (U+0301) — для Piper и Microsoft. */
  stress?: boolean;
  dictionary?: string;
};

/**
 * Готовит русский текст к синтезу речи:
 * - «~1-2 с» → «примерно одну-две секунды», «5 мин» → «пять минут»;
 * - «пауза/стоп» → «пауза или стоп», «33/33» → «тридцать три из тридцати трёх»;
 * - «100 Мбит/с» → «сто мегабит в секунду», «24/7» → «круглосуточно»;
 * - символы → слова (→, №, ±, ≈, ≤, ≥), эмодзи убираются;
 * - возвращает ё («отчеты» → «отчёты»), по opts.stress — ставит ударения.
 * Даты, время, номера задач и версии читаются до обработки диапазонов.
 */
export function normalizeRussianSpeech(raw: string, opts: NormalizeOptions = {}): string {
  if (!raw) return raw;
  // Сначала защищаем словарные замены от автоматического пересмотра ударения.
  const custom = new Map<string, string>();
  for (const line of (opts.dictionary ?? "").split("\n").slice(0, 100)) {
    const pos = line.indexOf("=");
    if (pos <= 0) continue;
    const key = line.slice(0, pos).trim().toLowerCase();
    const value = line.slice(pos + 1).trim();
    if (!key || key.length > 64 || !value || value.length > 120) continue;
    const pronounced = value.replace(/[а-яё]+/giu, w => {
      if (!/[а-яё]/u.test(w) || w.includes("ё") || !/[а-яё].*[АЕИОУЫЭЮЯ]|^[АЕИОУЫЭЮЯ][а-яё]/u.test(w)) return w;
      return w.replace(/[АЕИОУЫЭЮЯ]/u, ch => ch.toLowerCase() + STRESS);
    });
    custom.set(key, pronounced);
  }
  const substitutions: string[] = [];
  if (custom.size) {
    const keys = [...custom.keys()].sort((a, b) => b.length - a.length)
      .map(key => key.replace(/[.*+?^$()|[\]{}\\]/g, "\\$&"));
    raw = raw.replace(wordRe("(?:" + keys.join("|") + ")"), match => {
      const replacement = custom.get(match.toLowerCase());
      if (!replacement || substitutions.length >= 4000) return match;
      substitutions.push(replacement);
      return String.fromCharCode(0xe000 + substitutions.length - 1);
    });
  }
  // Не разрываем хеши и другие буквенно-цифровые коды в начале числа.
  raw = expandSpecial(raw).replace(/(?<![\p{L}\p{N}_])\d+[a-z][a-z0-9_]*(?![\p{L}\p{N}_])/giu, code => {
    if (Object.hasOwn(UNITS, code.replace(/^\d+/, "").toLowerCase()) || substitutions.length >= 4000) return code;
    substitutions.push(code);
    return String.fromCharCode(0xe000 + substitutions.length - 1);
  });
  let out = raw
    .replace(wordRe("OMS", "gu"), "о эм эс")
    .replace(wordRe("API", "gu"), "эй пи ай")
    .replace(wordRe("SQL", "gu"), "эс кью эль")
    .replace(wordRe("HTTP", "gu"), "эйч ти ти пи")
    .replace(wordRe("ИИ", "gu"), "и и")
    .replace(wordRe("МСК", "gu"), "по московскому времени");
  // скорости первыми: иначе «5 КБ/с» разберётся как «5 килобайт» + «/с»
  out = expandRates(out);
  out = expandSlashes(out);
  out = expandNumbersWithUnits(out);
  for (const [re, to] of SYMBOL_RULES) out = out.replace(re, to);
  out = out.replace(NOISE_RE, " ").replace(VARIATION_RE, "");
  out = applyRules(out, YO_RULES);
  if (opts.stress) {
    // T478 v4: сначала нормализуем метки, пришедшие прямо в тексте
    // (отчёты цитируют «о́бновлена»/«обновлена́́») — иначе неверные и
    // сдвоенные метки уходят в синтез как есть
    out = normalizeExistingStress(out);
    out = applyRules(out, STRESS_RULES);
    out = out.replace(/(?<!\p{L})([Пп]о|[Вв]|[Зз]а|[Нн]а) среду(?!\p{L})/gu,
        (_, pre) => pre + " сре́ду")
      .replace(/(?<!\p{L})([Сс])тоит(?=\s+(?:проверить|сделать|обновить|уточнить|посмотреть|учесть|ли)(?!\p{L}))/gu,
        (_, first) => first + "то́ит")
      .replace(/(?<!\p{L})([Пп])исьма(?=\s+(?:пришли|отправлены|удалены|прочитаны|сохранены)(?!\p{L}))/gu,
        (_, first) => first + "и́сьма");
    out = applyStressDictionary(out);
    out = out.replace(/([а-яё])\u0301{2,}/giu, "$1" + STRESS);
  }
  out = out.replace(/\s+/g, " ").replace(/\s+([.,;:!?])/g, "$1").trim();
  if (substitutions.length) out = out.replace(/[\ue000-\uef9f]/g, ch => substitutions[ch.charCodeAt(0) - 0xe000] ?? ch);
  return opts.stress ? out : out.replace(/\u0301/g, "");
}
