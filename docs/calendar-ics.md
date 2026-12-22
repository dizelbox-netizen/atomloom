# Read a narrow local iCalendar profile

`calendar.decode_ics@1.0.0` accepts `{text:string}` and returns source-ordered
`{uid,kind,start,end,summary}` records. It is a strict local subset, not a
general RFC 5545 reader or a calendar connector. Each event has an explicit
inclusive start and exclusive end. A UTC event has kind `utc` and outputs
canonical RFC3339 UTC seconds. An all-day event has kind `all_day` and outputs
civil `yyyy-mm-dd` dates without a time zone, so no day is shifted.

The document is exactly one `VCALENDAR` with `VERSION:2.0`, a nonempty
`PRODID`, optional `CALSCALE:GREGORIAN`, and zero or more `VEVENT` blocks.
Header properties precede events and must not be repeated. Each event needs
one nonempty UID, a valid UTC DTSTAMP, and both DTSTART and DTEND. Use bare
`DTSTART/DTEND:YYYYMMDDTHHMMSSZ` for UTC or
`DTSTART/DTEND;VALUE=DATE:YYYYMMDD` on both boundaries for an all-day event.
An optional SUMMARY defaults to an empty string. A duplicate exact decoded
UID fails. Event windows must have end strictly after start. No leap seconds,
year zero, timezone parameters or offset/floating timestamps are accepted.

The decoder accepts UTF-8, LF and CRLF (bare CR and blank physical lines are
invalid); it unfolds lines by removing the first SPACE or TAB from a
continuation, without trimming any other text. Physical UTF-8 must already be
valid and must not split code points. A lone terminal newline is optional.
Text values support escaped backslash, comma, semicolon, and `\n` or `\N`.
The result is literal text, not markup or an invitation. No recurrence,
attached media, URL, METHOD, timezone objects, attendee/organizer, comments,
alarms, unknown properties or other parameters are accepted. No file,
calendar, network or other effect is performed, and diagnostics do not echo
supplied content.

Limits: 256 KiB input, 8 KiB per unfolded line, 512 events, 256 bytes per UID
and 1 MiB encoded results. An all-day leap-date range
`20280229` to `20280301` means only February 29; a UTC range
`20280229T235900Z` to `20280301T000100Z` spans exactly two minutes. These are
independent explicit windows, not inferred recurrences or service hours.

## Write the same local subset

`calendar.encode_ics@1.0.0` takes `{events:records,dtstamp:string}`
and produces one iCalendar string. Supply the exact five fields returned by the
reader and one explicit canonical RFC3339 UTC-second `dtstamp`, used for every
event. The encoder never reads a clock and does not reconstruct original
DTSTAMP, PRODID, folding, line endings or source metadata. It preserves the
ordered event records, not the original document, on decode after encode.

The writer emits one fixed product identifier and CRLF, with physical lines
no longer than 75 octets. Continuations begin with a space without splitting
a UTF-8 code point. Escaped backslash, comma, semicolon and LF round-trip as
literal text; tab is preserved. CR, unsupported controls, invalid UTF-8,
duplicate UIDs, extra fields and noncanonical date/time inputs are rejected
rather than normalized. Each event has an explicit exclusive end. It budgets
the 8 KiB unfolded and 256 KiB document limits as well as the reader's 1 MiB
encoded result cap, even for source text with large JSON escaping expansion.
A valid empty event array emits an empty calendar. The output is a local
data value, not an invitation and not a write to a calendar.
