# Prepare a local durable application in Studio

Studio can edit and inspect the pure formula of a durable native reducer, then
prepare its exact files and a reviewed command. It cannot start that process
or open its private Store. Use **Compose → Tools → Local application with
saved state** (Локальное приложение с сохранением состояния).

1. Select **Load counter example** or edit your own formula. The counter's four
   ordinary atoms read `state.count` and `request.delta`, add the values, and
   build the next state with the new count. The editable formula's inputs are
   `state:object`, `request:object`; its outputs are `state:object`,
   `result:int64`. Existing Inspect and Preview show the formula and ordinary
   synthetic results, but Preview never commits state.
2. Choose the synthetic initial object `{"count":0}` or select your own
   JSON object file. The button to calculate hashes reads the exact current
   UTF-8 editor bytes and selected initial bytes locally without sending them.
   Review both values and record the SHA-256 values. Enter the verified
   source and initial pins and the current independently reviewed compiled-plan
   hash from Inspect. Set the maximum retained receipts (1–32).
3. Explicitly prepare the contract. Only this action sends the selected exact
   formula and initial data to the local Studio (256 KiB each, total request
   ≤1 MiB). Studio compiles with the stock native registry used by the CLI,
   checks all three pins, the pure two-input/two-output contract, and the
   initial object using an empty in-memory admission check. It does not run
   the formula or open a persistent Store. The five-second context is checked
   before/after compilation and admission; synchronous compilation itself
   does not promise immediate cancellation.
4. Download `reducer-formula.txt`, `reducer-initial.json`, and the review
   receipt into a fresh empty directory. Check the names are exactly those
   shown (browsers may append a duplicate-file suffix). The former two
   contain exact verified bytes (the CLI detects text or portable JSON by
   content). Compare the downloaded formula file SHA-256 with
   `formula_sha256` in the review receipt before using it. Native
   `--expect-plan` checks the compiled semantic plan, not the raw source
   hash; formatting can change the raw source while leaving the compiled
   plan unchanged. `--expect-initial` checks exact initial bytes. If the
   source file changed, review and prepare again, or independently check its
   exact raw digest before use. The receipt describes input/output types,
   hashes, limits and fixed route; it is not an authentication, execution,
   readiness, sender identity, or success receipt. If the editor, inputs or
   settings change, prepare again. No token or Store path is collected in Studio.
5. In the terminal only, follow the [native CLI service instructions](durable-reducer-http.md)
   to choose a private Store and owner-private token file. Set the shell
   placeholders `PRIVATE_STORE` and `PRIVATE_TOKEN_FILE` to those paths, go to
   the directory containing the two exact files, then manually use the shown
   command. It binds only 127.0.0.1 and uses an ephemeral port. The token value
   never belongs in the browser, command line, or review receipt. The service
   is for explicit native clients, not browser requests.

The synthetic counter returns committed results 2 then 5 for distinct IDs;
replaying the first exact ID/body returns the original 2 without a new
commit. Actual request behavior depends on the reviewed formula. A formula
can intentionally return content from state or request, so review its result
for confidentiality. A client timeout is not proof of rollback. This is a
bounded local durable-service profile, not arbitrary public HTTP hosting or
external effect execution.
