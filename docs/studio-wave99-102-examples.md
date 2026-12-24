# Four inspectable research examples (waves 99–102)

These stock formulas use fictional finite inputs. Open Studio, search the catalog by the ID below, select **Open in editor**, and use **Inspect** for the exact typed graph. Opening and Inspect do not execute any atom; a separate explicit Preview runs only the supplied synthetic sample.

| ID | Steps | Outputs | Topic |
| --- | ---: | ---: | --- |
| `storage-wave99` | 11 | 11 | Исследовать индексы и версии данных |
| `spatial-cad-wave100` | 11 | 11 | Исследовать пересечения и объёмы в 3D |
| `privacy-wave101` | 13 | 11 | Исследовать условные модели защиты агрегатов |
| `formal-wave102` | 11 | 11 | Проверить конечную модель процесса |

The fixture files in `examples/<id>/` remain byte-identical to the reviewed sources. Both DSLs, input and expected result have exact SHA-256 pins. The draft does not claim native or actual browser verification yet.

Native gate after review:

```sh
go test ./studio -run 'TestStudioWave99To102ManagedFixtures|TestStudioManagedGalleryBoundedMetadataAndClosedLoader' -count=1
go test -tags atomloom_experimental_minimal_managed_gallery ./studio -run 'ManagedGallery' -count=1
go test -tags atomloom_experimental_no_legacy_gallery ./studio -run 'ManagedGallery|ExperimentalNoLegacyGallery' -count=1
python3 scripts/check-wave99-102-gallery-browser.py --binary /absolute/path/to/atomloom --binary-sha256 <sha256> --tree /absolute/path/to/source
```

Default and no-legacy variants retain managed fixtures, while the minimal variant excludes all four. The browser test verifies metadata-only lookup, decline on dirty editor, explicit opening, typed graph, separate Preview and exact output. No real databases, files, devices, personal records, privacy guarantees, physical certification, or external requests. Formal conclusions apply only to the supplied finite model.
