# Дизайн-система (T407)

Единый источник — web/src/index.css (@theme Tailwind 4).

## Токены
- Поверхности: surface → panel → panel-2 (эшелоны глубины), edge — границы.
- Текст: text, muted.
- Акцент: accent, accent-2 (один синий); статусы — ok/warn/bad + фиксированная
  палитра статусов задач (open / in_progress / blocked / done / …).
- Радиусы: шкала xs…xl (0.25–0.75rem). Тени: shadow-raise (карточки),
  shadow-pop (оверлеи).
- Motion: 120 мс ease на цвета/тени; при prefers-reduced-motion всё гасится.

## Темы
Тёмная — базовая. Светлая: html.light переопределяет переменные — светлые
поверхности, затемнённые акценты (контраст ≥4.5:1), глобальное затемнение
светлых ступеней палитры (200/300). Утилиты Tailwind ссылаются на
var(--color-*), поэтому перекраска не требует правки компонентов.

Переключатель: сайдбар → «Тема» (dark → light → system), хранение —
localStorage assistant.theme, deep-link ?theme=.
