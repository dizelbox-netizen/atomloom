# Acknowledgement is not a verified result

This test uses only a mock provider, an independent in-memory authoritative
read and an in-memory guard store. The standard guard requests one explicit
synthetic approval. After a confirmed acknowledgement, the read still
reports pending: no output is returned. An explicit evaluation remains
blocked while policy is revoked. With policy restored and the read verified,
the same business write reuses its confirmed receipt; only the verified
native int64 count is returned.

A separate branch keeps both the first receipt and later provider lookup
unconfirmed. Both evaluations stop with unknown_outcome before the read
or report. The write is not attempted a second time.

Run the focused check from the repository root:

```sh
go test -race -count=1 -run '^TestVerifiedActionLifecycle$' .
```

The fixture proves neither real action recovery nor exactly-once effects.
It does not modify a real record, publish a report, contact a provider,
or establish provider trust or deployment. Do not include local scratch
paths, owner records, approval history or credentials in a published artifact.
