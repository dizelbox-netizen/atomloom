# Saved TOML scalar sections, Markdown tables, and DOT graphs

Pure supplied text/typed data; no configuration/application changes, shell
or C execution, browser use, graph rendering or file access. Valid UTF-8,
LF/CRLF, no replacement character, bounded ≤256 KiB text and ≤1 MiB JSON,
whole refusal and cancellation.

* `file.decode_toml_scalar_sections(text)` /
  `file.encode_toml_scalar_sections(sections)`: restricted TOML bare keys
  and single bare-name tables, unique sections and keys, root section
  first (empty name). Ordered rows `{name,entries:[{key,value}]}` with
  exact signed int64, bool, basic strings (JSON-compatible TOML escapes,
  no surrogate or slash escape), flat arrays of supported scalars
  (≤256 members), no null, floats, dates, inline objects, nested/dotted
  keys or multiline strings. Whole-line/trailing comments outside strings.
  ≤1024 sections and ≤16384 entries/array elements. Writer emits
  canonical LF and JSON-compatible basic strings/arrays.
* `file.decode_markdown_pipe_table(text)` /
  `file.encode_markdown_pipe_table(table)`: one rectangular explicit
  outer-pipe table; header, alignment separator with ≥3 hyphens and
  optional edge colons, rows. Escaped `\|` delimiter and `\\` backslash only;
  trim ASCII edge cell whitespace, no inline code/rendering interpretation.
  Object `{headers,alignments,rows}`, alignments none/left/right/center,
  cells literal strings, duplicate header literals retained, ≤256 columns,
  ≤4096 data rows, ≤16384 header/data cells. Writer rejects cell edge
  whitespace, canonical pipe layout and escaping.
* `file.decode_dot_directed_graph(text)` /
  `file.encode_dot_directed_graph(graph)`: restricted Graphviz
  `digraph name { id; id -> id; }`, bare ASCII nonkeyword identifiers,
  explicit unique nodes, edges require declared endpoints, optional single
  `[label="literal"]` per node/edge with only quote/backslash escaping.
  No subgraphs, arbitrary attributes, HTML labels, comments or implicit
  node creation. Object `{name,nodes:[{id,label?}],edges:[{from,to,label?}]}`,
  preserves node/edge order separately, duplicate edges retained.
  ≤4096 nodes/8192 edges, labels ≤4096 bytes, no layout/rendering.

Editable TOML and DOT formulas and independent both-DSL source/oracle
checker under `examples/saved-text-profiles`.
