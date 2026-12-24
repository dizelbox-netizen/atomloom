# Local selected records output filter / Фильтр таблицы

After an explicit ordinary Preview, open "Таблица выбранного выхода", choose
one typed records output and show the table. Choose an exact column and one
condition: text contains, exact text, exact int64, true/false, null, or missing.
Press "Применить фильтр". The filter runs locally over the entire already
validated selected result, before pagination. It keeps original row order,
duplicates, and full column union; shows matching count vs original count
and at most 20 matching rows on each page. Reset restores the unfiltered view.

Text comparisons are literal case-sensitive decoded strings, including empty
text and newlines. Empty contains matches all strings, not other kinds. Exact
signed int64 requires canonical decimal in range (-9223372036854775808 through
9223372036854775807); no numbers are converted to JS Number. Boolean uses
literal true or false. Null differs from the quoted string "null" and from
missing. Nested objects/arrays are not filtered by their display labels.
Query size <=256 UTF8 bytes, no malformed Unicode. Invalid Apply preserves
the prior valid view and displays an explicit status. Edited settings do not
change an already-applied filter until the next valid Apply.

The existing validated 512-row, 12-column, 64 KiB selected-output and 20-row
page limits are unchanged. Output selection, ordinary result invalidation,
route/picker change and closing the table discard filter state. Currentness
is checked on every Apply/Reset/page movement. The original raw JSON,
formula and input are not modified, and no request, execution, storage or
export occurs.

В Studio после обычного Preview откройте таблицу, выберите столбец и условие,
затем нажмите «Применить фильтр». Фильтр учитывает весь сохранённый результат,
не только открытую страницу. Можно отличить текст от числа, true/false,
null и отсутствующего поля. Это только локальный просмотр; формула и JSON
остаются без изменений.

## Source-level acceptance

From a checkout with the changed assets:

```sh
node scripts/smoke-studio-selected-table-filter.cjs studio/assets/studio.js studio/assets/index.html
node scripts/smoke-studio-selected-table.cjs studio/assets/studio.js studio/assets/index.html
node scripts/smoke-studio-visual-call-dag.cjs studio/assets/studio.js
```

The first harness exercises the actual JS block in a mocked DOM, exact
signed endpoints, 512 rows and page cap, sparse/duplicate records,
case-sensitive multiline text, invalid Apply and stale controls. The other
two check unchanged existing table pagination and call DAG behavior.
Real browser and native Go gates are separate; the Node witness is not a
browser/layout proof.
