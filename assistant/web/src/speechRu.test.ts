import { describe, expect, it } from "vitest";
import { normalizeRussianSpeech, numberToWords } from "./speechRu";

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
      .toBe("1000 задач");
  });

  it("даты, время и версии не разворачиваются", () => {
    const out = normalizeRussianSpeech("страница от 2026-11-01, время 18:12:50, версия 7.3.1");
    expect(out).toContain("2026-11-01");
    expect(out).toContain("18:12:50");
    expect(out).toContain("7.3.1");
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
    expect(normalizeRussianSpeech("задача создана", {})).toBe("задача создана");
    expect(normalizeRussianSpeech("задача создана", { stress: true }))
      .toBe(`задача создана${S}`);
    expect(normalizeRussianSpeech("панель обновлена", { stress: true }))
      .toBe(`панель обно${S}влена`);
    expect(normalizeRussianSpeech("схема унифицирована", { stress: true }))
      .toBe(`схема унифици${S}рована`);
  });

  it("регистр первой буквы сохраняется", () => {
    expect(normalizeRussianSpeech("Создана задача", { stress: true }))
      .toBe(`Создана${S} задача`);
  });

  it("символы читаются словами, эмодзи убираются", () => {
    expect(normalizeRussianSpeech("A → B")).toBe("A затем B");
    expect(normalizeRussianSpeech("№5")).toBe("номер 5");
    expect(normalizeRussianSpeech("около ±10")).toBe("около плюс-минус 10");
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
