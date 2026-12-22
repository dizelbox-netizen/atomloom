# Build an address match key from editable atoms

In Studio choose **Ключ адреса из открытых атомов**. The example is one
bundle containing the street/number checks, the successful key builder
and blank-result branches. The sample returns `макетоблочная#12/2`.
Without an explicit street and number it returns no key. This is a
candidate key, not a geocoder or proof that two properties match.
No data are fetched or saved.

```sh
atomloom run-text examples/address-key-review/address-key.loom \
  --input examples/address-key-review/input.json
go test ./examples/kirov-houses -run TestAddressKeyBundleMatchesLegacy
```

The comparison covers 308 synthetic prefix/street/number combinations
and four malformed or unusual cases against the existing local rule.
It does not change the live listings formula or claim all forms of a
postal address are handled.

## Match a batch of captured rows

Choose **Совпадения адресов и координат** in Studio. It embeds the same
address derivation inside a bundle that first filters a supplied polygon,
then maps each candidate address and compares coordinate differences.
The fixture has seven rows: one outside the boundary, one without a
usable address and three with an ambiguous group. Only one cross-source
pair is proposed. There is no automatic merge, sale status or registry
write. Download the .loom document from Studio to reuse it on reviewed
input. The composed fixture is tested with
`go test ./examples/address-key-review`.
