# Saved OPML, XSPF and KML interchange

Pure supplied XML/text or typed values only. No external entities, file or
network access, feed subscription, media navigation/playback, map rendering,
or coordinate lookup. Strict XML token parsing rejects directives and
non-declaration processing instructions, malformed structure, unexpected
namespaces and attributes, duplicate expanded attributes, non-UTF8 and
replacement characters. Literal text/attributes only; no embedded markup.
≤256 KiB source/output, ≤8192 XML elements, parser depth32, ≤32 attrs per node,
≤8192 bytes per field and JSON ≤1 MiB, whole refusal/cancellation.

* `file.decode_opml_outline_tree(text)` /
  `file.encode_opml_outline_tree(document)`: OPML1.0/2.0 with head/title
  (optional) and body, ordered nested outline elements, required literal text
  attribute, ordered arbitrary unqualified ASCII attribute names/values.
  `{version,head_title,outlines:[{attributes:[{name,value}],children:[...]}]}`.
  Null absent title; ≤4096 outline nodes/depth16, no other head/body content.
  No feed fetching, subscription or flattening; canonical escaped XML.
* `file.decode_xspf_playlist(text)` /
  `file.encode_xspf_playlist(document)`: XSPF playlist version1 default
  namespace, optional title and required trackList. Ordered tracks with
  nonempty literal location array, identifier array (≤32 each), optional
  title/creator/album/annotation/image strings, duration_ms nonnegative
  exact int64 and track_num positive exact int64. `{title,tracks:[...]}`,
  null absent playlist title, ≤2048 tracks. No XML extensions or URI
  dereferencing; canonical escaped XML.
* `file.decode_kml_point_document(text)` /
  `file.encode_kml_point_document(document)`: KML2.2 default namespace
  root containing Document, optional name, ordered Placemark records with
  optional name/description and exactly one Point/coordinates tuple.
  `{name,points:[{longitude,latitude,altitude?,name?,description?}]}`;
  null absent document name. Literal finite decimal strings, exact
  rational longitude range −180..180, latitude −90..90, optional altitude,
  no whitespace/multiple tuples in coordinates; ≤4096 points. No
  projection, map or location inference.

Editable OPML and KML bundles plus independent Python XML/source oracle under
`examples/saved-xml-interchange`.
