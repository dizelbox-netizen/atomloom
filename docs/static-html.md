# Static HTML structure, without a browser

These pure `1.0.0` atoms accept HTML already supplied by the caller.
They parse the document, not the live page: they do not fetch resources,
navigate links, apply styles, run scripts or decide what is visible in a
browser. Text and attribute values remain untrusted strings, not markup
to insert into a page.

| Atom | Result |
| --- | --- |
| `html.select_elements` | Records with `tag`, `attributes` and normalized plain `text` in document order. Requires `html: string` and `selector: string`. |
| `html.select_groups` | Match containers with `group_selector`, then match `descendant_selector` only inside each container. Returns `{index, items}` in document order, including empty groups. |
| `html.document_metadata` | Object with `title`, `language` and ordered `meta` records (`kind`, `key`, `content`). Does not resolve links. |
| `html.outline` | Ordered headings with integer `level`, plain `text` and string `id` (empty where missing). |
| `html.table_grid` | One top-level table by zero-based `index: int64`; object with `headers` and a rectangular array of text `rows`. The first all-header row becomes headers. Nested tables are not merged with their parent; cells spanning multiple rows or columns are rejected, not silently flattened. |

The selector supports ASCII tags, `#id`, `.class`, `[attribute]` and quoted
`[attribute="value"]`, including compounds and descendant/direct-child
combinators. It is a deliberately small subset: selector groups, pseudo
classes, escapes and XPath are unsupported. A missing match returns no
records. It does not treat `.featured-other` as `.featured`.
Script and style content is excluded from extraction. Field lengths,
document sizes and traversal are bounded; the runtime may impose smaller
limits.

```sh
go run ./cmd/atomloom run examples/html-structure/flow.loom.json --input examples/html-structure/input.json
go run ./examples html-structure
```

The synthetic document shows a direct-child selection excluding an otherwise
matching nested element, a retained heading outline and metadata, and a
two-row table. There is no network access in the formula.

## Render a bounded typed table

`html.render_static_table` takes a caption, an ordered list of columns
(`key`, `label`, `kind`), and records. Selected values must be strings,
booleans or int64 as declared; explicit null and missing keys display
separate accessible markers. Unselected keys do not become markup. Integer
cells preserve exact decimal text, and caller-provided labels, captions
and string values are escaped. The fragment has a caption and column
header scopes. It accepts no caller HTML, attributes, styles, scripts or
links and never opens a browser. Limits are 256 rows, 32 columns, 2,048
cells and 128 KiB of rendered HTML, with smaller per-label and cell bounds.

The `static-table-report` executable example checks literal markup, both
signed int64 boundaries, and the distinction between missing and null.

### Extract inline JSON-LD without executing a page

`html.jsonld_blocks@1.0.0(html)` returns records `{index,json}` in
document order. Each `json` is the exact JSON source, except surrounding
whitespace, for an inline `script[type="application/ld+json"]` object or
array. The text preserves decimal coordinates, exponents and large
integers. The atom skips ordinary or external scripts, never resolves
`@context`, rejects malformed selected blocks, and does not fetch URLs.
The limits are 24 blocks, 64 KiB per block and 256 KiB total.


### Grouped selectors

Use `html.select_groups@1.0.0` to keep links or fields associated with their
actual containers. Its three string inputs are `html`, `group_selector`, and
`descendant_selector`. The second selector is relative to descendants of each
matched container: it cannot match ancestors outside that container. Nested
matched containers form independent groups, so an inner match can appear
in both enclosing and enclosed groups. Scripts are not run. Node visits,
including repeated visits for nested groups, and total returned items and
bytes are bounded across the call: 2 MiB of source, 256 groups and 256
matched descendants in total, 512 KiB of output, and a 2-second deadline.
It neither reads files nor fetches URLs.
