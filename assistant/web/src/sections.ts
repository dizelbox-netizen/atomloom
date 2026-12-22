export const groups = [
  { title: "Главная", tone: "blue" }, { title: "Входящие", tone: "green" },
  { title: "Задачи", tone: "blue" }, { title: "Дежурство", tone: "amber" },
  { title: "Поиск", tone: "violet" }, { title: "Автоматизация", tone: "green" },
  { title: "Настройки", tone: "amber" },
] as const;

function section(label: string, description: string, group: 0 | 1 | 2 | 3 | 4 | 5 | 6, tags = "") {
  return { label, description, group, tags };
}

// Единый список для меню, каталога, заголовков страниц и палитры команд.
export const sections = {
  duty: section("Дежурство", "Разберите вопросы к OMS, проверьте факты и доработайте ответы в тредах.", 3, "дьюти чатзон треды duty"),
  home: section("Главная", "Следите за работой агентов и читайте новые результаты.", 0, "сегодня обзор home"),
  tasks: section("Задачи", "Найдите задачу, уточните поручение или проверьте ход работы.", 2, "список очередь board архив"),
  inbox: section("Входящие", "Разберите письма, сообщения и события. Важное можно превратить в задачу.", 1, "почта чатзон jit правила"),
  attention: section("Ждут решения", "Ответьте на вопросы агентов и проверьте запросы на разрешение.", 2, "нужен ты согласование"),
  search: section("Поиск", "Найдите задачу, ответ агента или документ по слову и номеру.", 4, "найти search"),
  digests: section("Дайджесты", "Узнайте, что изменилось за сутки, и настройте сводку.", 0, "отчёт обзор"),
  clone: section("Мои дела", "Вопросы от исполнителей, сроки и текущие задачи собираются автоматически.", 2, "действия управляющий"),
  dayplan: section("План дня", "Распределите активные задачи по времени и проверьте, что успеете.", 0, "сегодня расписание"),
  goals: section("Цели", "Задайте измеримый результат и отслеживайте прогресс по связанным задачам.", 2, "метрика"),
  commitments: section("Обязательства", "Проверьте, кто что обещал и когда стоит напомнить.", 1, "сроки жду"),
  meetings: section("Встречи", "Вставьте стенограмму, проверьте протокол и создайте задачи из поручений.", 0, "итоги созвона"),
  contacts: section("Контакты", "Найдите человека и посмотрите связанные с ним дела.", 1, "люди адрес почта"),
  knowledge: section("Знания", "Проверьте, какие сведения и решения ассистент использует в работе.", 4, "память факты"),
  skills: section("Скилы", "Сохраните повторяющееся поручение как шаблон и настройте запуск по расписанию.", 5, "навыки workflow"),
  connectors: section("Коннекторы", "Выберите систему, настройте подключение и соберите формулу для скила.", 5, "atomloom атомы формулы gitlab chatzone почта"),
  learning: section("Правила ассистента", "Проверьте предложения из ваших исправлений. Правила действуют после подтверждения.", 6, "чему я научился обучение"),
  radar: section("Радар событий", "Проверьте, какие изменения в подключённых источниках касаются ваших дел.", 1, "наблюдение"),
  docs: section("Документация", "Посмотрите инструкции по работе с задачами, агентами и скилами.", 4, "справка помощь api"),
  agents: section("Агенты", "Посмотрите, кто сейчас работает, и настройте доступных исполнителей.", 5, "claude codex opencode слоты"),
  settings: section("Подключения", "Настройте почту, модели и доступ ассистента к внешним сервисам.", 6, "настройки mcp"),
  diagnostics: section("Диагностика", "Проверьте, почему задача остановилась или сервис недоступен.", 6, "ошибки здоровье очередь"),
  optimization: section("Оптимизация", "Ассистент сверяет предложения с текущей очередью. Решения об изменениях остаются за вами.", 2, "очистка"),
  compute: section("Компьютеры", "Проверьте подключённые компьютеры и очередь вычислений.", 5, "узлы кластер"),
  external: section("Внешние исполнители", "Попробуйте передачу задачи в тестовом режиме. Данные остаются в ассистенте.", 5, "делегирование"),
};
export type SectionId = keyof typeof sections;
export type PageId = Exclude<SectionId, "tasks"> | "sections";
export const ids = Object.keys(sections) as SectionId[];
export const pageFor = (id: SectionId) => id === "tasks" ? null : id;
export const titles = Object.fromEntries([
  ...ids.map(id => [id, sections[id].label]), ["sections", "Все разделы"],
]) as Record<PageId, string>;
export const defaultPins: SectionId[] = ["home", "inbox", "tasks", "duty", "search", "agents", "skills", "connectors", "settings"];
export const pinsKey = "assistant.pinnedSections.v1";
export function loadPins(): SectionId[] {
  try {
    const saved: unknown = JSON.parse(localStorage.getItem(pinsKey) ?? "null");
    if (Array.isArray(saved)) return Array.from(new Set(saved.filter(id => ids.includes(id))));
  } catch { /* Браузер может ограничивать локальное хранилище. */ }
  return defaultPins;
}

export function menuTitle(key: SectionId) {
  return key === "agents" ? "Автоматизация" : key === "settings" ? "Настройки" : sections[key].label;
}
