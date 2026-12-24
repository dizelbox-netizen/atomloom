# Survival and reliability laboratory

This synthetic fixture inspects delayed-entry survival, recurrent events,
multi-state histories, grouped life table, event trend, renewal count,
age-replacement candidate costs, and shared-cause network connectivity.
Examples include survival 1/2 at the first delayed-entry event, recurrent
mean 5/2, renewal count mean 11/8, best supplied age 2 (rate 2), and network
reliability 3/8 under an explicit independent common-cause model.

Both formula forms are editable; expected JSON is exact. The Python
checker uses independently reconstructed pre-tick risk sets, eventwise
mean cumulative sums, direct multi-state flow update, first-lifetime
conditioning for renewal counts and exhaustive switch/path enumeration
for reliability. It compares raw stdout and type-exact JSON for both DSLs.

```sh
python3 -B check.py --oracle-only
python3 -B check.py /absolute/path/to/atomloom EXPECTED_BINARY_SHA256
```

Standalone oracle ran: 91 case oracles and eight-operation fixture.
Native dual-DSL, 12 refusals and focused Go checks remain pending.
