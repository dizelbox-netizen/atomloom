# Four inspectable research examples (waves 91–94)

These stock formulas use fictional finite inputs. Open Studio, search the catalog by the ID below, select **Open in editor**, and use **Inspect** for the exact typed graph. Opening and Inspect do not execute any atom; a separate explicit Preview runs only the supplied synthetic sample.

| ID | Steps | Outputs | Topic |
| --- | ---: | ---: | --- |
| `energy-wave91` | 13 | 11 | Исследовать показания счётчиков и условные тарифы |
| `topology-wave92` | 11 | 11 | Исследовать топологию конечных комплексов |
| `inspection-wave93` | 12 | 12 | Исследовать конечные планы выборочного контроля |
| `codec-wave94` | 14 | 11 | Исследовать обратимые кодирования данных |

The fixture files in `examples/<id>/` remain byte-identical to the reviewed sources. Both DSLs, input and expected result have exact SHA-256 pins. The draft does not claim native or actual browser verification yet.

Native gate after review:

```sh
go test ./studio -run 'TestStudioWave91To94ManagedFixtures|TestStudioManagedGalleryBoundedMetadataAndClosedLoader' -count=1
go test -tags atomloom_experimental_minimal_managed_gallery ./studio -run 'ManagedGallery' -count=1
go test -tags atomloom_experimental_no_legacy_gallery ./studio -run 'ManagedGallery|ExperimentalNoLegacyGallery' -count=1
python3 scripts/check-wave91-94-gallery-browser.py --binary /absolute/path/to/atomloom --binary-sha256 <sha256> --tree /absolute/path/to/source
```

Default and no-legacy variants retain managed fixtures, while the minimal variant excludes all four. The browser test verifies metadata-only lookup, decline on dirty editor, explicit opening, typed graph, separate Preview and exact output. No external requests, device control, real inspections, audio generation, real tariff advice or empirical guarantees.
