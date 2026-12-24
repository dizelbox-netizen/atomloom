# Civil calendar atoms

These pure atoms work on calendar dates rather than timestamps. Dates must
be exactly `YYYY-MM-DD` in the proleptic Gregorian calendar, with years
0001 through 9999. Inputs such as an impossible leap day, a timestamp, or
an unpadded month are invalid. There is no current time or time-zone
lookup. All operation versions below are `1.0.0`.

| Atom | Inputs | Result |
| --- | --- | --- |
| `civil.add_days` | date, signed integer days | Shifted date |
| `civil.days_between` | start, end | Signed day count, positive when end follows start |
| `civil.iso_week` | date | Object with integer year, week and weekday (Monday = 1) |
| `civil.month_bounds` | date | Object with the first and last dates of the month |
| `civil.add_months_clamped` | date, signed integer months | Shifted date, clamped to the last day of the target month |
| `civil.is_business_day` | date, holidays | Whether the date is Monday–Friday and not excluded |
| `civil.add_business_days` | date, signed integer days, holidays | Shifted date; the origin is not counted, and zero returns the origin |
| `civil.business_days_between` | start, end, holidays | Signed count over the half-open interval starting at the earlier date |

Pass holidays explicitly as a JSON array of up to 4,096 dates. Duplicate
entries count only once, and weekend holidays have no additional effect.
These Monday–Friday operations have no default
national calendar or exceptional working weekends, and no regional
time-zone conversion. For reversed inputs, the half-open interval is evaluated
in increasing order and the count is negated. In particular, counting
and advancing need not be inverses when one endpoint is not a business
day. A shift that cannot return an in-range date fails. To keep a
month-end billing anchor, calculate every shift from the original date
instead of repeatedly shifting a previously clamped date.

## Preview repeated dates

`civil.recurrence_dates@1.0.0` expands a finite daily or weekly rule with
explicit exclusions into `{date, ordinal}` rows in a half-open date
window. The ordinal belongs to the original series: skipping a holiday
does not extend the series or renumber later occurrences. Weekly rules
use ISO weekdays and require the anchor date to match the rule.
The [local recurrence checker source](../examples/local-maintenance-recurrence/check.py)
describes the year-boundary oracle; its companion formula and input are not
in this source snapshot. The [recurrence tests](../std/civil_recurrence_test.go)
cover the atom directly. This is a typed date
projection, not an iCalendar parser, calendar connection, or job schedule.

To get a portable file, the
[offline maintenance iCalendar formula](../examples/recurring-maintenance-ics/flow.loom)
produces UTC-stamped all-day events with a caller-selected series
namespace and exact CRLF text. It does not import, open, or create events
in a calendar application. Its 643-byte sample and its native JSON
output were byte-identical on macOS arm64 and Linux arm64 userspace in
an offline container on the same Mac.

## Run the SLA example

```sh
go run ./cmd/atomloom run examples/civil-sla/flow.loom.json --input examples/civil-sla/input.json
go run ./examples civil-sla
```

The fixture adds two working days to Friday, 2024-03-29. With Monday,
2024-04-01 excluded, the due date is Wednesday, 2024-04-03. The same
formula calculates a reminder, a reporting month, a leap-year billing
date and the ISO week of an archived record. The dates are synthetic
inputs; the example does not assert that April 1 is a legal holiday.

## ISO weeks, ordinals and bounded date ranges

- `civil.from_iso_week@1.0.0` converts an ISO `year`, `week` and
  `weekday` (Monday = 1) to a date; it rejects a week that does not
  exist in the requested ISO year.
- `civil.ordinal_day@1.0.0` returns a date's Gregorian `{year,day}`,
  with January 1 as day 1. `civil.from_ordinal_day@1.0.0` reverses
  the conversion and rejects day 366 in non-leap years.
- `civil.date_range@1.0.0` returns dates from `start` toward but
  excluding `end`, in a signed integer `step` of days. The step
  cannot be zero or point in the wrong direction. At most 4,096 dates
  are returned; exceeding the cap is an error, not partial success.

These are pure Gregorian date-only functions for years 0001–9999.
No local time zone, current time or holidays are inferred.

```sh
go run ./examples civil-date-interop
```


## Explicit working-week exceptions

`civil.work_calendar_profile@1.0.0` and `civil.work_calendar_count@1.0.0`
accept `start`, `end`, `workweek` and `overrides`. The weekly template
lists distinct ISO weekdays (1 Monday through 7 Sunday, or an empty
list). Overrides are exact `{date, working}` records, at most one per
date. They can add a working Saturday or make a normally working
Monday a day off. A duplicate date is a conflict, never last-write-wins.
No holidays are inferred.

The profile lists up to 4096 dates in the half-open ascending range
with weekday, working flag and source (`workweek` or `override`).
The count uses weekly arithmetic and overrides without enumerating
the full range. Reversed dates negate the same half-open count.
The [offline example](../examples/work-calendar-overrides) is a made-up
calendar; it does not describe any jurisdiction's rules.


`civil.work_calendar_add@1.0.0` takes `date`, signed `days` and the
same `workweek` and `overrides`. It skips the origin in either
direction, returns the origin for zero, and rejects shifts that cannot
be reached within supported years. In the fixture, adding two working
days to Friday reaches Tuesday: the working Saturday counts, the
overridden Monday does not. This performs no legal deadline or official
calendar lookup.

## Monthly weekday lists

`civil.month_weekdates@1.0.0` lists all occurrences of the requested
weekday in one month, first to last. Inputs are a Gregorian year
(1–9999), a month (1–12), and an ISO weekday (Monday 1, Sunday 7).
The result has four or five ISO dates; it neither applies a holiday
calendar nor schedules a job. Invalid values are rejected rather than
normalized to the next month. Run the leap-month example locally:

```sh
go run ./cmd/atomloom run-text examples/monthly-weekdates/flow.loom \
  --input examples/monthly-weekdates/input.json
```
