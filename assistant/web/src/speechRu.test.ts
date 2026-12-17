import { beforeEach, describe, expect, it, vi } from "vitest";
import { loadStressDictionary, normalizeRussianSpeech, numberToWords, stressDictionarySize } from "./speechRu";

const S = "\u0301"; // комбинируемый знак ударения

describe("numberToWords — числа русскими словами (T348)", () => {
  it("род и падеж", () => {
    expect(numberToWords(1, "f")).toBe("одна");
    expect(numberToWords(2, "f")).toBe("две");
    expect(numberToWords(21, "f")).toBe("двадцать одна");
    expect(numberToWords(2, "m", "gen")).toBe("двух");
    expect(numberToWords(33, "m", "gen")).toBe("тридцати трёх");
    expect(numberToWords(101, "f")).toBe("сто одна");
  });

  it("тысячи и миллионы", () => {
    expect(numberToWords(2000, "f", "gen")).toBe("двух тысяч");
    expect(numberToWords(21000, "m", "gen")).toBe("двадцати одной тысячи");
    expect(numberToWords(1000000)).toBe("один миллион");
    expect(numberToWords(2000000)).toBe("два миллиона");
  });

  it("вне диапазона — цифрами", () => {
    expect(numberToWords(1234567890)).toBe("1234567890");
  });
});

describe("normalizeRussianSpeech — единицы, диапазоны, слэши (T348)", () => {
  it("«~1-2 с» разворачивается в секунды словами", () => {
    expect(normalizeRussianSpeech("звук через ~1-2 с после нажатия"))
      .toBe("звук через примерно одну-две секунды после нажатия");
  });

  it("единицы согласуются с числом", () => {
    expect(normalizeRussianSpeech("кэш живёт 5 мин"))
      .toBe("кэш живёт пять минут");
    expect(normalizeRussianSpeech("задержка 100 мс"))
      .toBe("задержка сто миллисекунд");
    expect(normalizeRussianSpeech("файл весит 2 ГБ"))
      .toBe("файл весит два гигабайта");
    expect(normalizeRussianSpeech("рост 5%"))
      .toBe("рост пять процентов");
    expect(normalizeRussianSpeech("частота 24 кГц"))
      .toBe("частота двадцать четыре килогерца");
  });

  it("женский род: «1 с» → «одну секунду» (после предлогов)", () => {
    expect(normalizeRussianSpeech("выполнено за 1 с"))
      .toBe("выполнено за одну секунду");
  });

  it("диапазоны без единиц — «от … до …» в родительном", () => {
    expect(normalizeRussianSpeech("страницы 33-37"))
      .toBe("страницы от тридцати трёх до тридцати семи");
  });

  it("слэш между словами — «или», между числами — «из», 24/7 — круглосуточно", () => {
    expect(normalizeRussianSpeech("пауза/стоп доступна"))
      .toBe("пауза или стоп доступна");
    expect(normalizeRussianSpeech("тесты 33/33 зелёные"))
      .toBe("тесты тридцать три из тридцати трёх зелёные");
    expect(normalizeRussianSpeech("работает 24/7"))
      .toBe("работает круглосуточно");
  });

  it("скорость: Мбит/с и км/ч", () => {
    expect(normalizeRussianSpeech("канал 100 Мбит/с"))
      .toBe("канал сто мегабит в секунду");
    expect(normalizeRussianSpeech("скорость 60 км/ч"))
      .toBe("скорость шестьдесят километров в час");
  });

  it("тысячи с пробелом склеиваются", () => {
    expect(normalizeRussianSpeech("1 000 задач"))
      .toBe("одна тысяча задач");
  });

  it("даты, время и версии разворачиваются без ложных диапазонов", () => {
    const out = normalizeRussianSpeech("страница от 2026-11-01, время 18:12:50, версия 7.3.1");
    expect(out).toContain("первого ноября две тысячи двадцать шестого года");
    expect(out).toContain("восемнадцать часов двенадцать минут пятьдесят секунд");
    expect(out).toContain("семь точка три точка один");
    expect(out).not.toContain("от двух тысяч");
  });
});

describe("normalizeRussianSpeech — ё, ударения, символы (T348)", () => {
  it("возвращает ё в однозначных словах", () => {
    expect(normalizeRussianSpeech("отчеты еще не готовы, все ее видел"))
      .toBe("отчёты ещё не готовы, все её видел");
    expect(normalizeRussianSpeech("четко и жестко"))
      .toBe("чётко и жёстко");
  });

  it("ударения — только по флагу stress (для нейроголоса)", () => {
    expect(normalizeRussianSpeech("задача занята", {})).toBe("задача занята");
    expect(normalizeRussianSpeech("задача занята", { stress: true }))
      .toBe(`задача занята${S}`);
    expect(normalizeRussianSpeech("панель изменена", { stress: true }))
      .toBe(`панель изменена${S}`);
    expect(normalizeRussianSpeech("схема унифицирована", { stress: true }))
      .toBe(`схема унифици${S}рована`);
  });

  it("регистр первой буквы сохраняется", () => {
    expect(normalizeRussianSpeech("Занята задача", { stress: true }))
      .toBe(`Занята${S} задача`);
  });

  it("символы читаются словами, эмодзи убираются", () => {
    expect(normalizeRussianSpeech("A → B")).toBe("A затем B");
    expect(normalizeRussianSpeech("№5")).toBe("номер пять");
    expect(normalizeRussianSpeech("около ±10")).toBe("около плюс-минус десять");
    expect(normalizeRussianSpeech("готово ✅ 🔊")).toBe("готово");
  });

  it("сокращения т.д., т.к., кол-во", () => {
    expect(normalizeRussianSpeech("проверки, тесты т.д. и кол-во правок"))
      .toBe("проверки, тесты так далее и количество правок");
  });
});

describe("normalizeRussianSpeech — приоритет скоростей (T348)", () => {
  it("«5 КБ/с» — скорость, а не «5 килобайт / с»", () => {
    expect(normalizeRussianSpeech("скорость 5 КБ/с"))
      .toBe("скорость пять килобайт в секунду");
  });
});

describe("словарь ударений из Зализняка (T478)", () => {
  beforeAll(async () => {
    // Мини-словарь в формате ассета: ударная гласная в верхнем регистре
    vi.stubGlobal("fetch", async () => new Response("инфраструктУра\nпрослУшана\nзакАзчик\nдиагнОстика\nсозданА\nзавершенА\nкаталОг\nобновленА\nзагруженА\nзАчем\nчтО\nнА\n", { status: 200 }));
    await loadStressDictionary();
  });
  beforeEach(() => vi.unstubAllGlobals());

  it("словарь загружен", () => {
    expect(stressDictionarySize()).toBeGreaterThanOrEqual(12);
  });

  it("ставит ударение по словарю на слова вне ручных правил", () => {
    expect(normalizeRussianSpeech("инфраструктура готова", { stress: true }))
      .toBe(`инфраструкту${S}ра готова`);
    expect(normalizeRussianSpeech("заказчик уведомлён", { stress: true }))
      .toBe(`зака${S}зчик уведомлён`);
    expect(normalizeRussianSpeech("диагностика завершена", { stress: true }))
      .toBe(`диагно${S}стика завершена${S}`);
  });

  it("слова с ё не трогает — ё всегда ударна", () => {
    expect(normalizeRussianSpeech("жёлтый каталог", { stress: true }))
      .toBe(`жёлтый катало${S}г`);
  });

  it("слова вне словаря остаются без метки (угадывает edge-tts)", () => {
    expect(normalizeRussianSpeech("деплой прошёл", { stress: true }))
      .toBe("деплой прошёл");
  });

  // T478 v2: конфликтные ручные правила удалены — слово берётся из словаря
  it("конфликтные краткие формы берёт из словаря (обновлена, загружена)", () => {
    expect(normalizeRussianSpeech("данные обновлена", { stress: true }))
      .toBe(`данные обновлена${S}`);
    expect(normalizeRussianSpeech("выгрузка загружена", { stress: true }))
      .toBe(`выгрузка загружена${S}`);
  });

  // T478 v2: служебные односложные слова не метятся — просодия фразы
  it("не ставит ударение на односложные служебные слова", () => {
    expect(normalizeRussianSpeech("что на складе", { stress: true }))
      .toBe("что на складе");
  });

  // T478 v2: многосложное слово из словаря метится, даже если оно частое
  it("многосложные служебные слова метит по словарю", () => {
    expect(normalizeRussianSpeech("зачем этот шаг", { stress: true }))
      .toBe(`за${S}чем этот шаг`);
  });

  // T478 v2: аббревиатуры из заглавных не метятся
  it("аббревиатуры из заглавных не метит", () => {
    expect(normalizeRussianSpeech("ИНФРАСТРУКТУРА готова", { stress: true }))
      .toBe("ИНФРАСТРУКТУРА готова");
  });

  // T478 v4: метки, пришедшие прямо в тексте отчёта, приводятся к словарю
  it("переставляет неверную метку в размеченном слове по словарю", () => {
    expect(normalizeRussianSpeech("правильно о" + S + "бновлена", { stress: true }))
      .toBe(`правильно обновлена${S}`);
    expect(normalizeRussianSpeech("файл загру" + S + "жена", { stress: true }))
      .toBe(`файл загружена${S}`);
  });

  it("не удваивает метку после последней гласной («обновлена́»)", () => {
    const out = normalizeRussianSpeech("обновлена" + S, { stress: true });
    expect(out).toBe(`обновлена${S}`);
    expect([...out].filter((c) => c === S).length).toBe(1);
  });

  it("схлопывает сдвоенные метки («обновлена́́»)", () => {
    expect(normalizeRussianSpeech("обновлена" + S + S, { stress: true }))
      .toBe(`обновлена${S}`);
  });

  it("снимает авторские метки с односложных слов («на́», «что́»)", () => {
    expect(normalizeRussianSpeech("на" + S + " флоу, что" + S + " делать", { stress: true }))
      .toBe("на флоу, что делать");
  });

  it("ручные правила не удваивают метку («занята́» из текста)", () => {
    expect(normalizeRussianSpeech("линия занята" + S, { stress: true }))
      .toBe(`линия занята${S}`);
  });
});

describe("Русская речь в результатах", () => {
  it.each([
    ["1 задача, 2 проверки, 21 письмо", "одна задача, две проверки, двадцать одно письмо"],
    ["за 21 мин", "за двадцать одну минуту"],
    ["1 с, до 2 с", "одна секунда, до двух секунд"],
    ["0,5 с и 1.25%", "ноль целых пять десятых секунды и одна целая двадцать пять сотых процента"],
    ["−3,2% и +2%", "минус три целых две десятых процента и плюс два процента"],
    ["2 257 задач", "две тысячи двести пятьдесят семь задач"],
    ["15.12.2026 в 09:05", "пятнадцатого декабря две тысячи двадцать шестого года в девять часов пять минут"],
    ["2026-12-15-T3758", "тэ три тысячи семьсот пятьдесят восемь"],
    ["OMS, API, 24/7", "о эм эс, эй пи ай, круглосуточно"],
    ["№007", "номер ноль ноль семь"],
    ["С 10:30 до 11:45", "С десяти часов тридцати минут до одиннадцати часов сорока пяти минут"],
    ["2026-12-15T09:05", "пятнадцатого декабря две тысячи двадцать шестого года, девять часов пять минут"],
    ["1–2 минуты, 3–5 секунд", "одна-две минуты, три-пять секунд"],
    ["с 12% до 24%", "с двенадцати процентов до двадцати четырёх процентов"],
    ["проверка заняла 21 с", "проверка заняла двадцать одну секунду"],
    ["из 21 задачи выполнена 1", "из двадцати одной задачи выполнена одна"],
    ["ID 001, 2fa6759a8b, v1.2, HTTP 200", "ID ноль ноль один, 2fa6759a8b, версия один точка два, эйч ти ти пи двести"],
    ["2,5 руб. и 0,05 с", "два рубля пятьдесят копеек и ноль целых пять сотых секунды"],
    ["1 234,01 ₽, 0,22 ₽", "одна тысяча двести тридцать четыре рубля одна копейка, двадцать две копейки"],
    ["с 10 до 15", "с десяти до пятнадцати"],
  ])("читает %s", (input, output) => expect(normalizeRussianSpeech(input)).toBe(output));
  it("приоритет личной замены, знаки ударения и специальные символы", () => {
    const dictionary = "каталог = кАталог\nC++ = си плюс плюс";
    expect(normalizeRussianSpeech("каталог, C++", { stress: true, dictionary })).toBe("ка́талог, си плюс плюс");
    expect(normalizeRussianSpeech("каталог, C++", { dictionary })).toBe("каталог, си плюс плюс");
  });
  it("исправляет известные ошибки частотного словаря", () => {
    expect(normalizeRussianSpeech("со́здана, на́чата", { stress: true })).toBe("создана́, начата́");
    expect(normalizeRussianSpeech("создана, начата, принята, договор", { stress: true }))
      .toBe("создана́, начата́, принята́, догово́р");
  });
});
