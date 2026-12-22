# Parse a narrow local Syslog profile

`logs.decode_syslog@1.0.0` accepts `{text:string}` of local UTF-8 lines
and emits source-ordered records. The profile is inspired by RFC 5424, not
general conformance or a log receiver. Every line is exactly:

```text
<PRI>1 YYYY-MM-DDTHH:MM:SSZ HOST APP PROCID MSGID -[ literal message]
```

The square brackets above denote optional message presence, not source
characters. The header uses exactly one ASCII space between fields. PRI is
canonical decimal 0–191; the fixed version is 1, and timestamp must be
canonical UTC seconds with a valid date and positive year. No fractional
seconds, offsets, leap seconds, skipped timestamps, older dialects,
framing or structured-data blocks are supported. The structured-data field
is strictly the single dash. Host, app, procid and msgid are nonempty printable
ASCII tokens (255, 48, 128 and 32 bytes respectively); a single dash translates
to null, and identifiers are not interpreted or resolved.

Output fields are `timestamp` (exact UTC string), signed `at` (Unix seconds),
int64 `facility` and `severity` (PRI quotient and remainder by 8),
`host`, `app`, `procid`, `msgid` and `message`. The last is null when absent
and an empty string when a single separator follows the structured-data
dash but no characters follow it. Otherwise it is exact literal UTF-8 after
that one separator, including leading/trailing space and tabs; controls
other than tabs are rejected. Nothing is rendered or evaluated. To avoid
displaying message contents, a local formula can use
`records.group_count_compound` over `["app","severity"]` and return only
counts. Real logs may contain sensitive material; keep raw data local.

LF or CRLF are supported with one optional final terminator; blank lines and
bare CR reject the whole input. Empty input returns an empty array. Limits:
256 KiB source, 4 KiB of line content, 2,048 records and 1 MiB encoded result.
Errors contain no supplied values. No capture, connection, network request,
file access or control action occurs.
