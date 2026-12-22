# Audit a composite reference without joining rows

This example checks saved child rows against saved reference rows.
`quality.audit_compound_reference@1.0.0` takes `children: records`,
`references: records`, `keys: records`, and `witness_limit: int64`.
Each key row is exactly `{child, reference, kind}`; names must be unique
within each side. Specify 2–8 pairs in the order you want issues checked.
The supported kinds are exact `string`, `int64`, and `bool`. An integer
string is not an integer, and a boolean is not an integer. Equality uses
the whole typed tuple, with literal strings and no Unicode normalization.

For each row, the **first** issue in the declared pair order wins:
absent field, explicit null, unsupported value (such as an array or
object), or a supported scalar of the wrong kind. Invalid reference rows
do not participate in matching. Every valid child reports zero, one,
or multiple matches among valid reference rows. Duplicate-reference group
counts include groups that no child requested. These are observations
about the supplied rows, not database constraints or SQL NULL semantics.

The result contains complete counts and bounded ordinal witnesses.
Witnesses list invalid reference rows first, then every child row, each
in original input order. Row and key ordinals start at 1. A malformed
row has a key ordinal and no match count; a well-formed child has a match
count and no key ordinal. The report never contains source values, and
it does not join, mutate, or discard the source data. It does not prove
the supplied reference set is complete.

At most 2,048 rows per side, 128 UTF-8 bytes per selected field name,
512 UTF-8 bytes per selected string value, and 0–64 returned witnesses.
Bound errors reject the whole operation, including oversized selected
strings after an earlier field issue. Counts remain complete when
witnesses are truncated or disabled.

Inspect or edit `flow.loom` and use the synthetic `input.json`.
`python -IB check.py` checks only the independent pairwise Python oracle
against the handwritten expected result. To verify actual native text
and portable runs with the installed compact SDK, use
`python -IB check.py /absolute/path/to/loomtext --binary-sha256 TRUSTED_NATIVE_SHA`.
The executable must include this atom. No database or network is used.
