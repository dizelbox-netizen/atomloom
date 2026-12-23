# Saved business and analytical text records

Six pure bounded parsers on explicit printable ASCII source text, LF or
CRLF (bare CR refused), ≤256 KiB source and ≤1 MiB compact JSON output.
No external files, links, services, account actions or execution.
Invalid, oversized and canceled operations refuse wholly.

* `file.decode_edifact_segments@1.0.0(text:string) -> object`:
  default UN/EDIFACT service characters (+ : . ? '), or explicit
  initial UNA advice with reserved space (no repetition separator).
  Distinct printable nonalphanumeric separators, decimal dot/comma;
  release quotes only service characters. Returns separator identities
  and ordered three-character segment tags with elements as arrays of
  component strings, empty fields retained. ≤4,096 segments and ≤16,384
  component cells, exact final terminators; newline allowed between
  segments. No envelope/business schema or transaction-total validation.
* `file.decode_x12_interchange@1.0.0(text:string) -> object`:
  narrow ASC X12 fixed 106-character ISA with standard separator
  positions, version00501, distinct printable element/repetition/
  component/terminator characters; one ISA-first/IEA-final interchange.
  Returns separator identities and ordered segment tags + literal
  elements (component/repetition not split). ≤4,096 segments and
  ≤16,384 elements; newlines only between segments. No control
  numbers/counts or business-type validation.
* `file.decode_qif_bank_records@1.0.0(text:string) -> records`:
  narrow !Type:Bank, exact ^ record terminator, required unique
  D date (ISO YYYY-MM-DD or explicit US M/D/YYYY, four-digit year)
  and T signed decimal amount with 0–2 fractional digits, exact
  amount_minor int64 (scale 2, no currency inference); optional unique
  P payee/M memo/N reference/L category/C cleared marker (empty,*,X,R).
  Splits, account directives and other types refused. ≤4,096 records,
  values≤4,096 bytes; original ordinal. No bank contact, account
  reconciliation, payment or financial advice.
* `file.decode_ldif_records@1.0.0(text:string) -> records`:
  narrow LDIF content entries, optional first version: 1, comments,
  single-space line continuations, blank record delimiters; DN required
  first once, ordered attributes (repeated names retained), ASCII
  attribute descriptors without options/numeric OIDs; single-colon
  literal safe values (one optional separator space) or double-colon
  canonical Base64 as {bytes_base64}. DN same representation. Reject
  URL-valued data, change/control/version directives inside entries
  and invalid folded lines. ≤1,024 entries, ≤8,192 attributes.
  No LDAP/server lookup or changes.
* `file.decode_fasta_records@1.0.0(text:string) -> records`: generic
  FASTA, > header ID plus optional description, one or more nonempty
  sequence lines ASCII letters/*/./-, concatenate preserving case,
  ≤1,024 records, repeated IDs retained. Return id,description,sequence;
  no sequence interpretation, design or biological quality inference.
* `file.decode_fastq_records@1.0.0(text:string) -> records`: strict
  four-line FASTQ, @ header, one sequence line, plus line (optional
  exact repeated header), one quality line ASCII33–126 with byte length
  equal sequence. Same sequence alphabet/record caps; return
  id,description,sequence,quality unchanged. No Phred version guessing,
  read alignment or biological interpretation.

Editable example:
```loom
loom 1;
formula inspect_saved_edifact;
input text: string;
let report = file.decode_edifact_segments@1.0.0(text=$inputs.text);
output report=$steps.report;
```
