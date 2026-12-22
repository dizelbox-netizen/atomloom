# Inspect saved Cache-Control directives

This pure formula reads an explicit array of saved field values in received
order (omit the header name and line endings). It does not make an HTTP
request, choose a cache policy, or decide freshness. Example:

```sh
go run ./cmd/loomtext run examples/saved-cache-control/flow.loom --input examples/saved-cache-control/input.json
```

The hand-written `expected.json` includes duplicate `max-age` directives in
order, value spelling `060`, a bare directive (null), a quoted comma, decoded
quote/backslash, and a quoted empty value. Order is line order followed by
directive order. Names are lowercase ASCII. Unknown and repeated directives
are not interpreted, discarded, or merged.

This profile follows the directive syntax in
[RFC 9111 §5.2](https://www.rfc-editor.org/rfc/rfc9111#section-5.2)
and token/quoted-pair handling in
[RFC 9110 §5.6](https://www.rfc-editor.org/rfc/rfc9110#section-5.6).
It is narrower: ASCII only; SP/HTAB OWS around comma-separated elements,
none around `=`; no HTAB inside quotes, obs-text, CR/LF, other controls,
or empty list members/lines. An empty array means no supplied field lines.
Limits: 16 field lines, 8192 total input bytes, and 64 directives. An invalid
or excessive input returns no rows. Directive names and opaque values can
be private; the example only uses synthetic text.
