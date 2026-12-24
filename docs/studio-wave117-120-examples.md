# Four inspectable research examples (waves 117–120)

These stock formulas use fictional finite inputs. Open Studio, search the catalog by the ID below, select **Open in editor**, and use **Inspect** for the exact typed graph. Opening and Inspect do not execute any atom; a separate explicit Preview runs only the supplied synthetic sample.

| ID | Steps | Outputs | Topic |
| --- | ---: | ---: | --- |
| `policy-wave117` | 11 | 11 | Исследовать правила и конфликт решений |
| `workflow-wave118` | 11 | 11 | Исследовать последовательности и сбои процессов |
| `ledger-wave119` | 11 | 11 | Исследовать сверку и расчёт учётных записей |
| `astronomy-wave120` | 11 | 11 | Исследовать астрономические наблюдения |

The fixture files in `examples/<id>/` remain byte-identical to the reviewed sources. Both DSLs, input and expected result have exact SHA-256 pins. The draft does not claim native or actual browser verification yet.

Native gate after review:

```sh
go test ./studio -run 'TestStudioWave117To120ManagedFixtures|TestStudioManagedGalleryBoundedMetadataAndClosedLoader' -count=1
go test -tags atomloom_experimental_minimal_managed_gallery ./studio -run 'ManagedGallery' -count=1
go test -tags atomloom_experimental_no_legacy_gallery ./studio -run 'ManagedGallery|ExperimentalNoLegacyGallery' -count=1
python3 scripts/check-wave117-120-gallery-browser.py --binary /absolute/path/to/atomloom --binary-sha256 <sha256> --tree /absolute/path/to/source
```

Default and no-legacy variants retain managed fixtures, while the minimal variant excludes all four. The browser test verifies metadata-only lookup, decline on dirty editor, explicit opening, typed graph, separate Preview and exact output. No actual approvals, workflow execution, payments, telescope operations, external data access or scientific discovery claim. Formal conclusions apply only to the supplied finite model.
