# Four inspectable research examples (waves 103–106)

These stock formulas use fictional finite inputs. Open Studio, search the catalog by the ID below, select **Open in editor**, and use **Inspect** for the exact typed graph. Opening and Inspect do not execute any atom; a separate explicit Preview runs only the supplied synthetic sample.

| ID | Steps | Outputs | Topic |
| --- | ---: | ---: | --- |
| `experiment-wave103` | 12 | 11 | Исследовать план эксперимента и калибровку |
| `ingestion-wave104` | 11 | 11 | Исследовать изменения схемы и записей |
| `planning-wave105` | 11 | 11 | Исследовать расписания и ресурсные конфликты |
| `dom-wave106` | 12 | 11 | Проверить структуру сохранённой HTML-выборки |

The original fixture files in `examples/<id>/` remain byte-identical to the reviewed sources. Both DSLs, input and expected result have exact SHA-256 pins. The draft does not claim native or actual browser verification yet.

Native gate after review:

```sh
go test ./studio -run 'TestStudioWave103To106ManagedFixtures|TestStudioManagedGalleryBoundedMetadataAndClosedLoader' -count=1
go test -tags atomloom_experimental_minimal_managed_gallery ./studio -run 'ManagedGallery' -count=1
go test -tags atomloom_experimental_no_legacy_gallery ./studio -run 'ManagedGallery|ExperimentalNoLegacyGallery' -count=1
python3 scripts/check-wave103-106-gallery-browser.py --binary /absolute/path/to/atomloom --binary-sha256 <sha256> --tree /absolute/path/to/source
```

Default and no-legacy variants retain managed fixtures, while the minimal variant excludes all four. The browser test verifies metadata-only lookup, decline on dirty editor, explicit opening, typed graph, separate Preview and exact output. No actual database, live site access, resource control, physical certification, causal inference or external requests. Conclusions apply only to the supplied synthetic models.

The DOM source fixture input remains byte-identical to its original. Studio embeds a separate gallery-input.json containing exactly the original token stream with only insignificant JSON whitespace changed. Both hashes are pinned; the compact sample fits the 12 KiB lazy limit.
