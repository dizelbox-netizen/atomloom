// Нормализация русского текста для озвучивания (T348).
//
// Синтезаторы речи плохо читают сокращения и символы: «~1-2 с» звучит как
// «тильда один два эс», «пауза/стоп» — как «пауза слэш стоп». Модуль
// разворачивает такие конструкции в естественные слова («примерно одну-две
// секунды», «пауза или стоп»), возвращает ё и — только для нейроголоса
// edge-tts — расставляет знаки ударения (U+0301): движок их учитывает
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
  if (!Number.isFinite(n) || n < 0 || n >= 1e9) return String(n);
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

// Число (возможно диапазон и ~) + единица: «~1-2 с» → «примерно одну-две секунды».
// Числа при единицах проговариваются словами: синтезатор читает цифры
// в именительном падеже («2 секунды» → «два секунды»), а для 1/2 нужен род.
const NUM_UNIT_RE = /(~\s*)?(\d+)(?:\s*[-–—]\s*(\d+))?\s*([а-яёa-z%]*)/gi;

function expandNumbersWithUnits(text: string): string {
  return text.replace(NUM_UNIT_RE, (match, tilde: string | undefined, num1: string, num2: string, unitRaw: string) => {
    const prefix = tilde ? "примерно " : "";
    const unitKey = (unitRaw || "").toLowerCase().replace(/\.$/, "");
    const unit = unitKey ? UNITS[unitKey] : undefined;
    const n1 = parseInt(num1, 10);
    if (unit) {
      if (num2) {
        const n2 = parseInt(num2, 10);
        // «одну-две секунды»: после «через/за» нужен винительный,
        // у неодушевлённых ж.р. от номинатива отличается только «одна».
        const first = unit.gender === "f" && n1 === 1
          ? "одну"
          : numberToWords(n1, unit.gender);
        return `${prefix}${first}-${numberToWords(n2, unit.gender)} ${unitForm(n2, unit)}`;
      }
      // «за 1 секунду»: после предлогов чаще винительный — для ж.р. 1
      if (unit.gender === "f" && n1 === 1) {
        const acc = unit.forms[0].replace(/а$/, "у").replace(/я$/, "ю");
        return `${prefix}одну ${acc}`;
      }
      return `${prefix}${numberToWords(n1, unit.gender)} ${unitForm(n1, unit)}`;
    }
    if (num2) {
      const n2 = parseInt(num2, 10);
      return `${prefix}от ${numberToWords(n1, "m", "gen")} до ${numberToWords(n2, "m", "gen")}`;
    }
    if (tilde) return `примерно ${num1}`;
    return match;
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

// Спаны, которые нельзя трогать числовыми правилами: иначе «2026-11-01»
// превратится в «от 2026 до 11 до 01».
const PROTECT_RE = [
  /\d{4}-\d{2}-\d{2}(?:[T\s]\d{2}:\d{2}(?::\d{2})?)?/g, // даты и метки времени
  /\b\d{1,2}:\d{2}(?::\d{2})?\b/g, // время 18:12:50
  /\d+(?:[.,]\d+)+/g, // версии и десятичные: 7.3.1, 0.93
  /\b[0-9a-f]{8,}\b/gi, // hex-хэши
  /\b[\w-]{8,}\.[a-z]{1,4}\b/g, // имена файлов: index-CxDV8LbU.js
];

function protectSpans(text: string): { text: string; spans: string[] } {
  const spans: string[] = [];
  let out = text;
  for (const re of PROTECT_RE) {
    out = out.replace(re, (span) => {
      spans.push(span);
      return `\uE000${spans.length - 1}\uE000`;
    });
  }
  return { text: out, spans };
}

function restoreSpans(text: string, spans: string[]): string {
  return text.replace(/\uE000(\d+)\uE000/g, (_m, i: string) => spans[parseInt(i, 10)] ?? "");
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
  [/звезд/giu, reword("звезд", "звёзд")],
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
  [wordRe("времени"), "вре" + STRESS + "мени"],
];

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
  stressDictLoad = fetch(url)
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
      /* словарь недоступен — остаются только ручные правила ударений */
    });
  return stressDictLoad;
}

/** Размер загруженного словаря (для тестов и диагностики). */
export function stressDictionarySize(): number {
  return stressDict.size;
}

/** Морфология -ирован-/-ировани-: ударение на «и» перед -ров- (регулярно для всего ряда). */
const STRESS_IRVAN_RE = /(\p{L}*и)рова(?=(нн|ни|н))/giu;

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
  /** Расставлять знаки ударения (U+0301) — только для нейроголоса edge-tts. */
  stress?: boolean;
};

/**
 * Готовит русский текст к синтезу речи:
 * - «~1-2 с» → «примерно одну-две секунды», «5 мин» → «пять минут»;
 * - «пауза/стоп» → «пауза или стоп», «33/33» → «тридцать три из тридцати трёх»;
 * - «100 Мбит/с» → «сто мегабит в секунду», «24/7» → «круглосуточно»;
 * - символы → слова (→, №, ±, ≈, ≤, ≥), эмодзи убираются;
 * - возвращает ё («отчеты» → «отчёты»), по opts.stress — ставит ударения.
 * Даты, время и версии не трогает («2026-11-01», «18:12:50», «7.3.1»).
 */
export function normalizeRussianSpeech(raw: string, opts: NormalizeOptions = {}): string {
  if (!raw) return raw;
  const { text, spans } = protectSpans(raw);
  let out = text;
  // тысячи с пробелом: «1 000 000» → «1000000», иначе прочитается по цифрам
  for (let i = 0; i < 4; i += 1) {
    const next = out.replace(/(\d) (\d{3})(?!\d)/g, "$1$2");
    if (next === out) break;
    out = next;
  }
  // скорости первыми: иначе «5 КБ/с» разберётся как «5 килобайт» + «/с»
  out = expandRates(out);
  out = expandNumbersWithUnits(out);
  out = expandSlashes(out);
  for (const [re, to] of SYMBOL_RULES) out = out.replace(re, to);
  out = out.replace(NOISE_RE, " ").replace(VARIATION_RE, "");
  out = applyRules(out, YO_RULES);
  if (opts.stress) {
    // T478 v4: сначала нормализуем метки, пришедшие прямо в тексте
    // (отчёты цитируют «о́бновлена»/«обновлена́́») — иначе неверные и
    // сдвоенные метки уходят в синтез как есть
    out = normalizeExistingStress(out);
    out = out.replace(STRESS_IRVAN_RE, (_m, pre: string) => `${pre}\u0301рова`);
    out = applyRules(out, STRESS_RULES);
    out = applyStressDictionary(out);
  }
  out = out.replace(/\s+/g, " ").replace(/\s+([.,;:!?])/g, "$1").trim();
  return restoreSpans(out, spans);
}
