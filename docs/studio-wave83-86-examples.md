# Four inspectable research examples (waves 83–86)

These stock formulas use fictional finite inputs. Open Studio, search the catalog by the ID below, select **Open in editor**, and use **Inspect** for the exact typed graph. Opening and Inspect do not execute any atom; a separate explicit Preview runs only the supplied synthetic sample.

| ID | Steps | Outputs | Topic |
| --- | ---: | ---: | --- |
| `test-engineering-wave83` | 13 | 12 | Исследовать тестовые планы и соответствие моделям |
| `spectral-wave84` | 11 | 11 | Исследовать спектральные свойства матриц |
| `tensor-wave85` | 13 | 12 | Исследовать тензорные операции и представления |
| `factor-wave86` | 11 | 11 | Исследовать вероятностные факторы и перенос информации |

The fixture files in `examples/<id>/` remain byte-identical to the reviewed sources. Both DSLs, input and expected result have exact SHA-256 pins. The draft does not claim native or actual browser verification yet.

Native gate after review:

```sh
go test ./studio -run 'TestStudioWave83To86ManagedFixtures|TestStudioManagedGalleryBoundedMetadataAndClosedLoader' -count=1
go test -tags atomloom_experimental_minimal_managed_gallery ./studio -run 'ManagedGallery' -count=1
go test -tags atomloom_experimental_no_legacy_gallery ./studio -run 'ManagedGallery|ExperimentalNoLegacyGallery' -count=1
python3 scripts/check-wave83-86-gallery-browser.py --binary /absolute/path/to/atomloom --binary-sha256 <sha256> --tree /absolute/path/to/source
```

Default and no-legacy variants retain managed fixtures, while the minimal variant excludes all four. The browser test verifies metadata-only lookup, decline on dirty editor, explicit opening, typed graph, separate Preview and exact output. No external requests or real test execution.
