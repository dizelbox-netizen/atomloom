# Offline XML and feed atoms

These version 1.0.0 atoms accept document text already supplied to a
formula. They never open a file, fetch a URL, load an external XML
resource, render markup, or confer permission to follow a link. Use a
separately authorized input provider for acquiring documents.

| Atom | Inputs | Result |
| --- | --- | --- |
| `rss.decode` | `text`, `source` | Ordered records from the local RSS 2.0 profile |
| `atomfeed.decode` | `text`, `source` | Ordered records from the Atom 1.0 namespace |
| `jsonfeed.decode` | `text`, `source` | Ordered records from the JSON Feed 1.1 item profile |
| `opml.subscriptions` | `text` | Records with `folder` (ancestry), `title`, and `url` for subscriptions |
| `xml.root_name` | `text` | `namespace` and `local` of the validated document root |
| `xml.select_text` | `text`, `path` | Ordered trimmed leaf strings at a direct root-to-leaf path |
| `xml.select_attribute` | `text`, `path`, `attribute` | Attribute strings in matching element order; null when absent |
| `feed.merge_identity` | `first`, `second` (records) | Stable union by the pair `(source,id)`, failing on a conflicting duplicate |
| `feed.changed_content` | `before`, `after` (records) | Changed common IDs, with before/after records and sorted changed fields |

The three feed decoders emit string fields `source`, `id`, `title`,
`url`, `published` and `text`. A caller supplies the nonempty source
label; it is not the display URL or a fetch instruction. Items must have
distinct nonempty IDs per source. Absent optional fields become empty
strings. Supported publication timestamps are normalized to UTC.
HTTP(S) links are returned as inert metadata. RSS descriptions and
HTML-only Atom/JSON bodies are not rendered or used as plain content.
These are ingestion profiles, not general specification validators.

XML names are compared by namespace URI and local name. Supply the path
as an array of `{"namespace":"…","local":"…"}` records, including the
root. An empty namespace denotes an unqualified name. It is not an XPath
expression: no wildcards, descendants, predicates, or evaluation.
Only leaf text is selected. DTDs and external resources are rejected;
document size, XML depth and token count, output size and collection
sizes are bounded.

Merge preserves first-seen order. Comparing versions never treats an
addition or deletion as a content edit; use an explicit difference
operation within a known source for that. Supported changed fields are
`published`, `text`, `title`, and `url`.

```sh
go run ./examples offline-feed-digest offline-feed-changes
go run ./cmd/atomloom run examples/offline-feed-digest/flow.loom.json --input examples/offline-feed-digest/input.json
```

The first fixture distinguishes two equal IDs from different sources,
normalizes an RSS date and exercises a nested XML path. The second reads
an OPML folder tree and separates a changed title from a newly added
JSON Feed item. Both fixtures are local and synthetic.

### Namespaced attributes

`xml.select_attribute@1.0.0` is pure and works with already supplied XML.
Both the element path and attribute use exact `{namespace, local}`
objects, not prefixes or XPath. Use an empty namespace for unqualified
attributes, even inside a default element namespace. Every matching
element produces one array item: a string (including an empty string)
for a present attribute, or JSON null for an absent attribute.
No element matches returns an empty array. It shares the existing
XML parsing and output limits; no DTDs or external resources are loaded.
See the [stock alignment example](../examples/xml-attribute-alignment).

`xml.attribute_rows@1.0.0` projects a set of namespaced attributes from
each element on one explicit path into a single record. The caller
supplies up to 32 output column names with namespace URIs and local
names. It preserves document order and preserves missing attributes as
null, separately from a present empty value. Unlike separate attribute
arrays it keeps fields from one element together. See the [portable XML status table](../examples/xml-attribute-table/flow.loom.json)
for an offline example. The authored text formula is not in this snapshot.
From the repository root, use an installed AtomLoom CLI with the saved input:

```sh
atomloom run examples/xml-attribute-table/flow.loom.json --input examples/xml-attribute-table/input.json
```

The example yields `A: "ready"`, `B: null`, and `C: ""` in source order.
No external document is read.
