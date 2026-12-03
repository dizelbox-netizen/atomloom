# Схема урока (week-XX.json)

Каждая неделя — один файл `data/lessons/week-NN.json` (NN = 01..24).

```json
{
  "week": 1,
  "level": "A0",
  "title": "должно совпадать с curriculum.json",
  "goal": "чему научится студент за неделю (1 предложение)",
  "lessons": [ /* ровно 5 уроков */ ]
}
```

Каждый урок:

```json
{
  "id": "w01-l1",            // w{NN с ведущим нулём}-l{1..5}
  "title": "Урок 1. ...",
  "duration_min": 20,
  "sections": [ /* до упражнений: теория */ ],
  "exercises": [ /* 8–12 упражнений */ ]
}
```

## Типы sections

1. `intro` — `{"type":"intro","text":"вводный текст урока, 2–4 предложения, дружелюбно"}`
2. `vocab` — `{"type":"vocab","items":[{"en":"Hello","ru":"Привет","ipa":"həˈloʊ","example":"Hello, my name is Anna.","example_ru":"Привет, меня зовут Анна."}]}` — 6–10 слов на урок. IPA обязателен.
3. `grammar` — `{"type":"grammar","title":"to be: am/is/are","explanation":"2–5 предложений простым языком с примерами","table":[["Шаблон","Пример"],["I am","I am tired."]]}` — первая строка таблицы = заголовки.
4. `dialog` — `{"type":"dialog","title":"В кафе","lines":[{"speaker":"Anna","en":"Hi! I'd like a coffee, please.","ru":"Привет! Я бы хотила кофе, пожалуйста."}]}` — 6–10 реплик, живой естественный английский.
5. `reading` — `{"type":"reading","title":"A letter from London","text":"связный текст 60–150 слов уровнем недели","ru":"краткий пересказ по-русски (опционально)"}`
6. `tip` — `{"type":"tip","text":"практический совет или типичная ошибка русскоговорящих"}`

## Типы exercises (все поля обязательны)

- `choice`: `{"type":"choice","prompt":"Переведи: ... / Выбери верное ...","options":["a","b","c","d"],"answer":0}` — индекс верного (0-based). 3–4 варианта.
- `gap`: `{"type":"gap","prompt":"I ___ a student.","options":null,"answer":"am"}` — один пропуск `___`; answer — строка ИЛИ массив допустимых строк. answer в нижнем регистре.
- `type`: `{"type":"type","prompt":"Переведи: Привет, меня зовут Анна","answer":["hello, my name is anna"]}` — проверка без учёта регистра/пунктуации, answer нижним регистром.
- `order`: `{"type":"order","words":["am","I","Anna"],"answer":"I am Anna"}` — составить предложение из слов.
- `match`: `{"type":"match","prompt":"Соедини слово и перевод","pairs":[{"en":"Hello","ru":"Привет"},{"en":"Bye","ru":"Пока"}]}` — 4–6 пар.
- `listen`: `{"type":"listen","prompt":"Прослушай и выбери, что услышал","audio_text":"Hello, my friend","options":["Hello, my friend","Hello, my name"],"answer":0}` — audio_text произносится TTS; варианты должны быть фонетически близки.

## Правила качества

- Язык объяснений — русский, примеры — английский (с переводом в dialog/vocab).
- Уровень строго по неделе (см. curriculum.json: level, grammar, vocab).
- Никакого спама: каждая грамматика объяснена на примерах этой же недели.
- Урок 5 каждой недели — повторительный: reading + смешанные упражнения, минимум новой теории.
- Варианты в choice/listen — правдоподобные, но однозначно неверные.
- Валидный JSON без комментариев, кодировка UTF-8.
