// JSON.parse alone drops duplicate keys and rounds large integers. Inspect
// the original tokens after syntax validation, before handing data to the UI.
export function parseFormulaJSON(source: string): unknown {
  let result: unknown;
  try {
    result = JSON.parse(source);
  } catch {
    throw new SyntaxError("Проверьте формат JSON, кавычки и запятые.");
  }
  const objects: Set<string>[] = [];
  const tokens = /"(?:[^"\\]|\\.)*"(?:\s*:)?|[{}]|-?\d+(?:\.\d+)?(?:[eE][+-]?\d+)?/g;
  for (const [token] of source.matchAll(tokens)) {
    if (token === "{") objects.push(new Set());
    else if (token === "}") objects.pop();
    else if (token.endsWith(":")) {
      const name = JSON.parse(token.slice(0, -1));
      const keys = objects[objects.length - 1];
      if (keys.has(name)) throw new SyntaxError("В одном объекте два поля с одинаковым именем. Переименуйте одно из них.");
      keys.add(name);
    } else if (!token.startsWith('"')) {
      if (/[.eE]/.test(token)) throw new SyntaxError("AtomLoom принимает только целые числа без дробной части и степени.");
      if (!Number.isSafeInteger(Number(token))) throw new SyntaxError(precisionError);
    }
  }
  return result;
}

const precisionError = "Браузер не может точно передать это число. Допустимы целые числа от −9007199254740991 до 9007199254740991.";

function object(value: unknown): value is Record<string, unknown> {
  return !!value && typeof value === "object" && !Array.isArray(value);
}

function dataError(value: unknown, depth = 0): string {
  if (depth > 48) return "Слишком много вложенных уровней данных.";
  if (typeof value === "number" && !Number.isSafeInteger(value)) return precisionError;
  if (value && typeof value === "object") {
    for (const item of Object.values(value)) {
      const error = dataError(item, depth + 1);
      if (error) return error;
    }
  }
  return "";
}

// Also validate examples and saved defaults that did not pass through the
// text editor. The shared HTTP client may already have decoded their numbers.
export function formulaValueError(kind: string | undefined, value: unknown): string {
  const error = dataError(value);
  if (error) return error;
  switch (kind) {
    case undefined: return "";
    case "string": return typeof value === "string" ? "" : "Введите текст.";
    case "bool": return typeof value === "boolean" ? "" : "Выберите «Да» или «Нет».";
    case "int64": return Number.isSafeInteger(value) ? "" : "Введите целое число.";
    case "null": return value === null ? "" : "Укажите пустое значение null.";
    case "object": return object(value) ? "" : "Нужен объект JSON в фигурных скобках.";
    case "array": return Array.isArray(value) ? "" : "Нужен список в квадратных скобках.";
    case "records": return Array.isArray(value) && value.every(object) ? "" : "Нужен список объектов, по одному на строку таблицы.";
    case "money": return object(value) && Object.keys(value).length === 2 && Number.isSafeInteger(value.minor)
      && typeof value.currency === "string" && /^[A-Z]{3}$/.test(value.currency)
      ? "" : "Нужны только minor (целое число в копейках или центах) и currency (три заглавные латинские буквы, например RUB).";
    default: return "Этот тип данных пока не поддерживается редактором.";
  }
}
