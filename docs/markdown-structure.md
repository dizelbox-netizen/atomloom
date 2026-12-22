# Extract structure from Markdown text

These pure operations inspect a deliberately small Markdown subset.
They do not render HTML or execute fenced text.

- `markdown.headings@1.0.0` takes `text: string` and returns
  `{line,level,title}` records for ATX headings outside backtick or
  tilde fences.
- `markdown.code_blocks@1.0.0` returns complete fenced blocks as
  `{start_line,end_line,info,text}` where the body excludes both fences.
- `markdown.sections@1.0.0` takes `text` and a heading `level`. It
  returns `{line,end_line,title,text}`: the body begins after that
  heading and ends before the next same-or-shallower heading. Nested
  headings and fences remain literal body text.

Line numbers are 1-based and end lines are inclusive. CRLF and CR are
normalized to LF; a terminal LF does not introduce another line,
and existing separators within the selected body are preserved.
Unclosed fences are invalid. Setext headings and nested containers
such as blockquotes are not interpreted; this is not a complete
CommonMark parser. The operations are bounded by input bytes, lines,
detected structures and output size.

```sh
go run ./examples markdown-structure
```
