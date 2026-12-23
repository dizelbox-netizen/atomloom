# Operation catalog

Reproduce the signatures with `go run ./cmd/atomloom atoms`. To regenerate the table from the local CLI, run `python3 scripts/update-catalog.py`; add `--check` to detect stale documentation without editing it. The generator works offline when the Go toolchain and dependencies are already available. Set `GO` if your Go executable is not on PATH.

<!-- BEGIN GENERATED NATIVE CATALOG -->

**1538 native operations** registered by the CLI. This generated count excludes composed formulas, packs, and host-only connectors.

| Operation@version | Required ports | Result | Effect |
| --- | --- | --- | --- |
| `api.audit_saved_graphql_batch_shape@1.0.0` | `expected_count`: `int64`, `text`: `string` | `object` | `pure` |
| `api.audit_saved_graphql_envelope@1.0.0` | `text`: `string` | `object` | `pure` |
| `api.audit_saved_grpc_status@1.0.0` | `rows`: `records` | `object` | `pure` |
| `api.audit_saved_jsonapi_relationships@1.0.0` | `text`: `string` | `object` | `pure` |
| `api.audit_saved_jsonrpc@1.0.0` | `rows`: `records` | `object` | `pure` |
| `api.audit_saved_offset_pages@1.0.0` | `pages`: `records`, `total`: `int64` | `object` | `pure` |
| `api.audit_saved_replay_outcomes@1.0.0` | `expected`: `records`, `observed`: `records` | `object` | `pure` |
| `api.project_saved_json_patch_footprint@1.0.0` | `text`: `string` | `records` | `pure` |
| `archive.ar_member_manifest@1.0.0` | `data`: `string` | `records` | `pure` |
| `archive.cpio_newc_content_manifest@1.0.0` | `data`: `string` | `records` | `pure` |
| `archive.cpio_newc_create_bytes@1.0.0` | `entries`: `records` | `string` | `pure` |
| `archive.cpio_newc_list@1.0.0` | `data`: `string` | `records` | `pure` |
| `archive.cpio_newc_read_bytes@1.0.0` | `data`: `string`, `path`: `string` | `string` | `pure` |
| `archive.cpio_newc_read_text@1.0.0` | `data`: `string`, `path`: `string` | `string` | `pure` |
| `archive.decode_ar_members@1.0.0` | `bytes_base64`: `string` | `records` | `pure` |
| `archive.encode_ar_members@1.0.0` | `records`: `records` | `string` | `pure` |
| `archive.group_identical_content@1.0.0` | `manifest`: `records` | `records` | `pure` |
| `archive.gzip_decode_bytes@1.0.0` | `data`: `string` | `string` | `pure` |
| `archive.gzip_decode_text@1.0.0` | `data`: `string` | `string` | `pure` |
| `archive.gzip_encode_bytes@1.0.0` | `data`: `string` | `string` | `pure` |
| `archive.gzip_encode_text@1.0.0` | `text`: `string` | `string` | `pure` |
| `archive.inspect_7z_start_header@1.0.0` | `data`: `string` | `object` | `pure` |
| `archive.tar_content_manifest@1.0.0` | `data`: `string` | `records` | `pure` |
| `archive.tar_create_bytes@1.0.0` | `entries`: `records` | `string` | `pure` |
| `archive.tar_list@1.0.0` | `data`: `string` | `records` | `pure` |
| `archive.tar_read_bytes@1.0.0` | `data`: `string`, `path`: `string` | `string` | `pure` |
| `archive.tar_read_text@1.0.0` | `data`: `string`, `path`: `string` | `string` | `pure` |
| `archive.zip_content_manifest@1.0.0` | `data`: `string` | `records` | `pure` |
| `archive.zip_create_bytes@1.0.0` | `entries`: `records` | `string` | `pure` |
| `archive.zip_create_text@1.0.0` | `entries`: `records` | `string` | `pure` |
| `archive.zip_list@1.0.0` | `data`: `string` | `records` | `pure` |
| `archive.zip_metadata_changes@1.0.0` | `after`: `string`, `before`: `string` | `records` | `pure` |
| `archive.zip_read_bytes@1.0.0` | `data`: `string`, `path`: `string` | `string` | `pure` |
| `archive.zip_read_text@1.0.0` | `data`: `string`, `path`: `string` | `string` | `pure` |
| `archive.zlib_decode_bytes@1.0.0` | `data`: `string` | `string` | `pure` |
| `array.choose@1.0.0` | `condition`: `bool`, `no`: `array`, `yes`: `array` | `array` | `pure` |
| `array.chunk@1.0.0` | `items`: `array`, `size`: `int64` | `array` | `pure` |
| `array.difference@1.0.0` | `left`: `array`, `right`: `array` | `array` | `pure` |
| `array.distinct@1.0.0` | `items`: `array` | `array` | `pure` |
| `array.drop@1.0.0` | `count`: `int64`, `items`: `array` | `array` | `pure` |
| `array.flatten@1.0.0` | `items`: `array` | `array` | `pure` |
| `array.intersection@1.0.0` | `left`: `array`, `right`: `array` | `array` | `pure` |
| `array.last_string_or@1.0.0` | `fallback`: `string`, `items`: `array` | `string` | `pure` |
| `array.matrix_columns@1.0.0` | `columns`: `array`, `rows`: `array` | `array` | `pure` |
| `array.matrix_shape@1.0.0` | `rows`: `array` | `object` | `pure` |
| `array.matrix_transpose@1.0.0` | `rows`: `array` | `array` | `pure` |
| `array.prefix_strings@1.0.0` | `items`: `array`, `prefix`: `string` | `array` | `pure` |
| `array.reverse@1.0.0` | `items`: `array` | `array` | `pure` |
| `array.splice_apply@1.0.0` | `base`: `array`, `patch`: `object` | `array` | `pure` |
| `array.splice_diff@1.0.0` | `after`: `array`, `before`: `array` | `object` | `pure` |
| `array.splice_invert@1.0.0` | `patch`: `object` | `object` | `pure` |
| `array.string_records@1.0.0` | `field`: `string`, `items`: `array` | `records` | `pure` |
| `array.strip_string_prefix@1.0.0` | `items`: `array`, `prefix`: `string` | `array` | `pure` |
| `array.take@1.0.0` | `count`: `int64`, `items`: `array` | `array` | `pure` |
| `array.union@1.0.0` | `left`: `array`, `right`: `array` | `array` | `pure` |
| `array.zip@1.0.0` | `left`: `array`, `right`: `array` | `records` | `pure` |
| `atomfeed.decode@1.0.0` | `source`: `string`, `text`: `string` | `records` | `pure` |
| `audio.inspect_flac_metadata@1.0.0` | `data`: `string` | `object` | `pure` |
| `audio.inspect_id3v2_frames@1.0.0` | `data`: `string` | `object` | `pure` |
| `audio.wav_pcm16_clip@1.0.0` | `data`: `string`, `end_frame`: `int64`, `start_frame`: `int64` | `string` | `pure` |
| `audio.wav_pcm16_decode_samples@1.0.0` | `data`: `string` | `object` | `pure` |
| `audio.wav_pcm16_info@1.0.0` | `data`: `string` | `object` | `pure` |
| `audio.wav_pcm16_mono_summary@1.0.0` | `data`: `string` | `object` | `pure` |
| `audio.wav_pcm16_quiet_runs@1.0.0` | `data`: `string`, `min_frames`: `int64`, `threshold_abs`: `int64` | `records` | `pure` |
| `audio.wav_pcm16_stereo_balance_windows@1.0.0` | `data`: `string`, `window_frames`: `int64` | `records` | `pure` |
| `audio.wav_pcm16_window_levels@1.0.0` | `data`: `string`, `window_frames`: `int64` | `records` | `pure` |
| `binary.apply_saved_byte_splices@1.0.0` | `data`: `string`, `edits`: `records` | `string` | `pure` |
| `binary.audit_crc32_frames@1.0.0` | `data`: `string`, `endian`: `string`, `frames`: `records` | `object` | `pure` |
| `binary.decode_fixed_integer_words@1.0.0` | `data`: `string`, `endian`: `string`, `signed`: `bool`, `width`: `int64` | `records` | `pure` |
| `binary.decode_uvarint_stream@1.0.0` | `data`: `string` | `records` | `pure` |
| `binary.diff_changed_byte_ranges@1.0.0` | `after`: `string`, `before`: `string` | `object` | `pure` |
| `binary.encode_fixed_integer_words@1.0.0` | `endian`: `string`, `signed`: `bool`, `values`: `array`, `width`: `int64` | `string` | `pure` |
| `binary.encode_uvarint_stream@1.0.0` | `values`: `array` | `string` | `pure` |
| `binary.extract_bit_fields_u64@1.0.0` | `fields`: `records`, `value`: `string` | `records` | `pure` |
| `binary.find_zero_byte_runs@1.0.0` | `data`: `string`, `minimum`: `int64` | `records` | `pure` |
| `binary.inspect_unicode_bom@1.0.0` | `data`: `string` | `object` | `pure` |
| `binary.pack_set_bit_ordinals@1.0.0` | `byte_count`: `int64`, `positions`: `array` | `string` | `pure` |
| `binary.slice_saved_byte_ranges@1.0.0` | `data`: `string`, `ranges`: `records` | `records` | `pure` |
| `binary.unpack_set_bit_ordinals@1.0.0` | `data`: `string` | `array` | `pure` |
| `build.audit_go_coverprofile@1.0.0` | `text`: `string` | `object` | `pure` |
| `build.audit_make_depfile@1.0.0` | `text`: `string` | `object` | `pure` |
| `build.audit_saved_c_preprocessor_definitions@1.0.0` | `text`: `string` | `object` | `pure` |
| `build.audit_saved_compile_commands@1.0.0` | `text`: `string` | `object` | `pure` |
| `build.audit_saved_dockerfile_stages@1.0.0` | `text`: `string` | `object` | `pure` |
| `build.audit_saved_go_sum@1.0.0` | `text`: `string` | `object` | `pure` |
| `build.audit_saved_ldd_lines@1.0.0` | `text`: `string` | `object` | `pure` |
| `build.audit_saved_oci_index@1.0.0` | `text`: `string` | `object` | `pure` |
| `build.audit_saved_pip_freeze@1.0.0` | `text`: `string` | `object` | `pure` |
| `build.audit_saved_tsc_diagnostics@1.0.0` | `text`: `string` | `object` | `pure` |
| `build.decode_saved_berkeley_size@1.0.0` | `text`: `string` | `records` | `pure` |
| `build.decode_saved_du_kib@1.0.0` | `text`: `string` | `records` | `pure` |
| `build.decode_saved_eslint_compact@1.0.0` | `text`: `string` | `records` | `pure` |
| `build.decode_saved_go_benchmark@1.0.0` | `text`: `string` | `records` | `pure` |
| `build.decode_saved_lcov_lines@1.0.0` | `text`: `string` | `records` | `pure` |
| `build.decode_saved_mypy_summary@1.0.0` | `text`: `string` | `object` | `pure` |
| `build.decode_saved_ninja_log@1.0.0` | `text`: `string` | `object` | `pure` |
| `build.decode_saved_ninja_stats@1.0.0` | `text`: `string` | `records` | `pure` |
| `build.decode_saved_posix_nm@1.0.0` | `text`: `string` | `records` | `pure` |
| `build.decode_saved_posix_time@1.0.0` | `text`: `string` | `object` | `pure` |
| `build.decode_saved_stack_usage@1.0.0` | `text`: `string` | `records` | `pure` |
| `calendar.decode_ics@1.0.0` | `text`: `string` | `records` | `pure` |
| `calendar.decode_ics_freebusy@1.0.0` | `text`: `string` | `records` | `pure` |
| `calendar.encode_ics@1.0.0` | `dtstamp`: `string`, `events`: `records` | `string` | `pure` |
| `chart.bar_layout_int@1.0.0` | `height`: `int64`, `label`: `string`, `rows`: `records`, `title`: `string`, `value`: `string`, `width`: `int64` | `object` | `pure` |
| `chart.svg_bar_int@1.0.0` | `height`: `int64`, `label`: `string`, `rows`: `records`, `title`: `string`, `value`: `string`, `width`: `int64` | `string` | `pure` |
| `chart.svg_points_int@1.0.0` | `height`: `int64`, `rows`: `records`, `time`: `string`, `time_label`: `string`, `title`: `string`, `value`: `string`, `value_label`: `string`, `width`: `int64` | `string` | `pure` |
| `civil.add_business_days@1.0.0` | `date`: `string`, `days`: `int64`, `holidays`: `array` | `string` | `pure` |
| `civil.add_days@1.0.0` | `date`: `string`, `days`: `int64` | `string` | `pure` |
| `civil.add_months_clamped@1.0.0` | `date`: `string`, `months`: `int64` | `string` | `pure` |
| `civil.business_days_between@1.0.0` | `end`: `string`, `holidays`: `array`, `start`: `string` | `int64` | `pure` |
| `civil.date_range@1.0.0` | `end`: `string`, `start`: `string`, `step`: `int64` | `array` | `pure` |
| `civil.days_between@1.0.0` | `end`: `string`, `start`: `string` | `int64` | `pure` |
| `civil.from_iso_week@1.0.0` | `week`: `int64`, `weekday`: `int64`, `year`: `int64` | `string` | `pure` |
| `civil.from_ordinal_day@1.0.0` | `day`: `int64`, `year`: `int64` | `string` | `pure` |
| `civil.is_business_day@1.0.0` | `date`: `string`, `holidays`: `array` | `bool` | `pure` |
| `civil.iso_week@1.0.0` | `date`: `string` | `object` | `pure` |
| `civil.month_bounds@1.0.0` | `date`: `string` | `object` | `pure` |
| `civil.month_weekdates@1.0.0` | `month`: `int64`, `weekday`: `int64`, `year`: `int64` | `array` | `pure` |
| `civil.ordinal_day@1.0.0` | `date`: `string` | `object` | `pure` |
| `civil.recurrence_dates@1.0.0` | `dtstart`: `string`, `exclude`: `array`, `schedule`: `object`, `window_end`: `string`, `window_start`: `string` | `records` | `pure` |
| `civil.resolve_wall_minutes@1.0.0` | `dates`: `array`, `minute_of_day`: `int64`, `utc_offsets`: `records` | `records` | `pure` |
| `civil.work_calendar_add@1.0.0` | `date`: `string`, `days`: `int64`, `overrides`: `records`, `workweek`: `array` | `string` | `pure` |
| `civil.work_calendar_count@1.0.0` | `end`: `string`, `overrides`: `records`, `start`: `string`, `workweek`: `array` | `int64` | `pure` |
| `civil.work_calendar_profile@1.0.0` | `end`: `string`, `overrides`: `records`, `start`: `string`, `workweek`: `array` | `records` | `pure` |
| `config.audit_dotenv_keys@1.0.0` | `text`: `string` | `object` | `pure` |
| `config.audit_saved_cron_table@1.0.0` | `text`: `string` | `object` | `pure` |
| `config.audit_saved_editorconfig@1.0.0` | `text`: `string` | `object` | `pure` |
| `config.audit_saved_fstab@1.0.0` | `text`: `string` | `object` | `pure` |
| `config.audit_saved_hosts_table@1.0.0` | `text`: `string` | `object` | `pure` |
| `config.audit_saved_java_properties@1.0.0` | `text`: `string` | `object` | `pure` |
| `config.audit_saved_systemd_unit@1.0.0` | `singleton_keys`: `array`, `text`: `string` | `object` | `pure` |
| `contact.decode_vcard@1.0.0` | `text`: `string` | `records` | `pure` |
| `contact.encode_vcard@1.0.0` | `contacts`: `records` | `string` | `pure` |
| `csv.decode@1.0.0` | `text`: `string` | `records` | `pure` |
| `csv.decode_typed@1.0.0` | `schema`: `object`, `text`: `string` | `records` | `pure` |
| `csv.export@1.0.0` | `columns`: `array`, `rows`: `records` | `string` | `pure` |
| `csv.export_escape_locations@1.0.0` | `columns`: `array`, `rows`: `records` | `records` | `pure` |
| `csv.export_typed@1.0.0` | `columns`: `array`, `rows`: `records`, `schema`: `object` | `string` | `pure` |
| `csv.inspect@1.0.0` | `text`: `string` | `object` | `pure` |
| `csv.require_header@1.0.0` | `columns`: `array`, `text`: `string` | `string` | `pure` |
| `design.audit_pairwise_coverage_int@1.0.0` | `level_counts`: `array`, `rows`: `records` | `object` | `pure` |
| `design.d_optimal_subset_int@1.0.0` | `candidates`: `array`, `count`: `int64` | `object` | `pure` |
| `design.greedy_pairwise_cover_int@1.0.0` | `level_counts`: `array` | `records` | `pure` |
| `digest.sha256@1.0.0` | `text`: `string` | `string` | `pure` |
| `digest.sha256_base64@1.0.0` | `data`: `string` | `object` | `pure` |
| `dsv.audit_delimiters@1.0.0` | `candidates`: `array`, `columns`: `array`, `schema`: `object`, `text`: `string` | `object` | `pure` |
| `dsv.audit_typed_cells@1.0.0` | `delimiter`: `string`, `example_limit`: `int64`, `schema`: `object`, `text`: `string` | `object` | `pure` |
| `dsv.decode_typed@1.0.0` | `delimiter`: `string`, `schema`: `object`, `text`: `string` | `records` | `pure` |
| `dsv.export_typed@1.0.0` | `columns`: `array`, `delimiter`: `string`, `rows`: `records`, `schema`: `object` | `string` | `pure` |
| `encoding.ascii85_decode_bytes@1.0.0` | `text`: `string` | `string` | `pure` |
| `encoding.ascii85_encode_bytes@1.0.0` | `data`: `string` | `string` | `pure` |
| `encoding.base32_decode_bytes@1.0.0` | `text`: `string` | `string` | `pure` |
| `encoding.base32_encode_bytes@1.0.0` | `data`: `string` | `string` | `pure` |
| `encoding.base58btc_decode_bytes@1.0.0` | `text`: `string` | `string` | `pure` |
| `encoding.base58btc_encode_bytes@1.0.0` | `data`: `string` | `string` | `pure` |
| `encoding.base64_decode@1.0.0` | `text`: `string` | `string` | `pure` |
| `encoding.base64_encode@1.0.0` | `text`: `string` | `string` | `pure` |
| `encoding.deflate_raw_decode_bytes@1.0.0` | `bytes_base64`: `string`, `expected_size`: `int64` | `string` | `pure` |
| `encoding.deflate_raw_encode_bytes@1.0.0` | `bytes_base64`: `string`, `level`: `int64` | `string` | `pure` |
| `encoding.hex_decode_bytes@1.0.0` | `text`: `string` | `string` | `pure` |
| `encoding.hex_encode_bytes@1.0.0` | `data`: `string` | `string` | `pure` |
| `encoding.inspect_text_bytes@1.0.0` | `data`: `string` | `object` | `pure` |
| `encoding.lz4_block_decode_bytes@1.0.0` | `bytes_base64`: `string`, `expected_size`: `int64` | `string` | `pure` |
| `encoding.lz4_block_encode_bytes@1.0.0` | `bytes_base64`: `string` | `string` | `pure` |
| `encoding.lzw_raw_decode_bytes@1.0.0` | `bit_order`: `string`, `bytes_base64`: `string`, `expected_size`: `int64`, `literal_width`: `int64` | `string` | `pure` |
| `encoding.lzw_raw_encode_bytes@1.0.0` | `bit_order`: `string`, `bytes_base64`: `string`, `literal_width`: `int64` | `string` | `pure` |
| `encoding.openpgp_armor_decode_bytes@1.0.0` | `text`: `string` | `object` | `pure` |
| `encoding.openpgp_armor_encode_bytes@1.0.0` | `document`: `object` | `string` | `pure` |
| `encoding.packbits_decode_bytes@1.0.0` | `bytes_base64`: `string`, `expected_size`: `int64` | `string` | `pure` |
| `encoding.packbits_encode_bytes@1.0.0` | `bytes_base64`: `string` | `string` | `pure` |
| `encoding.quoted_printable_decode_bytes@1.0.0` | `text`: `string` | `string` | `pure` |
| `encoding.quoted_printable_encode_bytes@1.0.0` | `data`: `string` | `string` | `pure` |
| `encoding.snappy_block_decode_bytes@1.0.0` | `bytes_base64`: `string` | `string` | `pure` |
| `encoding.snappy_block_encode_bytes@1.0.0` | `bytes_base64`: `string` | `string` | `pure` |
| `encoding.utf16_decode@1.0.0` | `bom`: `string`, `data`: `string`, `endian`: `string` | `string` | `pure` |
| `encoding.utf16_encode@1.0.0` | `bom`: `string`, `endian`: `string`, `text`: `string` | `string` | `pure` |
| `encoding.utf32_decode@1.0.0` | `data`: `string` | `string` | `pure` |
| `encoding.utf32_encode@1.0.0` | `endian`: `string`, `text`: `string` | `string` | `pure` |
| `encoding.uu_decode_bytes@1.0.0` | `text`: `string` | `string` | `pure` |
| `encoding.uu_encode_bytes@1.0.0` | `data`: `string` | `string` | `pure` |
| `encoding.windows1251_decode@1.0.0` | `data`: `string` | `string` | `pure` |
| `encoding.windows1251_encode@1.0.0` | `text`: `string` | `string` | `pure` |
| `encoding.windows1252_decode@1.0.0` | `data`: `string` | `string` | `pure` |
| `encoding.windows1252_encode@1.0.0` | `text`: `string` | `string` | `pure` |
| `epub.spine_members@1.0.0` | `container`: `string`, `package`: `string` | `records` | `pure` |
| `feed.audit_enclosure_metadata@1.0.0` | `rows`: `records` | `object` | `pure` |
| `feed.audit_guid_link_bindings@1.0.0` | `rows`: `records` | `object` | `pure` |
| `feed.audit_page_overlap@1.0.0` | `after`: `array`, `before`: `array` | `object` | `pure` |
| `feed.audit_timestamp_order@1.0.0` | `earliest`: `int64`, `latest`: `int64`, `rows`: `records` | `object` | `pure` |
| `feed.changed_content@1.0.0` | `after`: `records`, `before`: `records` | `records` | `pure` |
| `feed.merge_identity@1.0.0` | `first`: `records`, `second`: `records` | `records` | `pure` |
| `feed.normalize_enclosure_declarations@1.0.0` | `rows`: `records` | `records` | `pure` |
| `file.decode_aiff_pcm16_samples@1.0.0` | `bytes_base64`: `string` | `object` | `pure` |
| `file.decode_arff_dense_records@1.0.0` | `text`: `string` | `object` | `pure` |
| `file.decode_au_pcm16_samples@1.0.0` | `data`: `string` | `object` | `pure` |
| `file.decode_avro_primitive_record@1.0.0` | `data`: `string`, `schema`: `records` | `object` | `pure` |
| `file.decode_bencode_value@1.0.0` | `data`: `string` | `object` | `pure` |
| `file.decode_bibtex_entries@1.0.0` | `text`: `string` | `records` | `pure` |
| `file.decode_binary_plist_value@1.0.0` | `bytes_base64`: `string` | `object` | `pure` |
| `file.decode_bson_document@1.0.0` | `data`: `string` | `object` | `pure` |
| `file.decode_caf_pcm16_samples@1.0.0` | `bytes_base64`: `string` | `object` | `pure` |
| `file.decode_cbor_value@1.0.0` | `data`: `string` | `object` | `pure` |
| `file.decode_dxf_pairs@1.0.0` | `text`: `string` | `records` | `pure` |
| `file.decode_ebml_elements@1.0.0` | `bytes_base64`: `string` | `records` | `pure` |
| `file.decode_edifact_segments@1.0.0` | `text`: `string` | `object` | `pure` |
| `file.decode_extended_m3u_playlist@1.0.0` | `text`: `string` | `records` | `pure` |
| `file.decode_fasta_records@1.0.0` | `text`: `string` | `records` | `pure` |
| `file.decode_fastq_records@1.0.0` | `text`: `string` | `records` | `pure` |
| `file.decode_fits_integer_image@1.0.0` | `bytes_base64`: `string` | `object` | `pure` |
| `file.decode_gettext_singular_catalog@1.0.0` | `text`: `string` | `records` | `pure` |
| `file.decode_gnu_mo_catalog@1.0.0` | `bytes_base64`: `string` | `object` | `pure` |
| `file.decode_id3v1_tag@1.0.0` | `bytes_base64`: `string` | `object` | `pure` |
| `file.decode_idx_integer_tensor@1.0.0` | `data`: `string` | `object` | `pure` |
| `file.decode_intel_hex_segments@1.0.0` | `text`: `string` | `object` | `pure` |
| `file.decode_iso_bmff_boxes@1.0.0` | `bytes_base64`: `string` | `records` | `pure` |
| `file.decode_ldif_records@1.0.0` | `text`: `string` | `records` | `pure` |
| `file.decode_libsvm_sparse_rows@1.0.0` | `text`: `string` | `records` | `pure` |
| `file.decode_marc21_directory@1.0.0` | `bytes_base64`: `string` | `records` | `pure` |
| `file.decode_mat_v4_integer_matrix@1.0.0` | `data`: `string` | `object` | `pure` |
| `file.decode_matrix_market_integer_coordinates@1.0.0` | `text`: `string` | `object` | `pure` |
| `file.decode_mboxrd_messages@1.0.0` | `bytes_base64`: `string` | `records` | `pure` |
| `file.decode_messagepack_value@1.0.0` | `data`: `string` | `object` | `pure` |
| `file.decode_midi_note_events@1.0.0` | `data`: `string` | `object` | `pure` |
| `file.decode_motorola_srec_segments@1.0.0` | `text`: `string` | `object` | `pure` |
| `file.decode_netcdf_classic_integer_variable@1.0.0` | `bytes_base64`: `string` | `object` | `pure` |
| `file.decode_netstring_sequence@1.0.0` | `bytes_base64`: `string` | `array` | `pure` |
| `file.decode_nmea_sentences@1.0.0` | `text`: `string` | `records` | `pure` |
| `file.decode_npy_integer_tensor@1.0.0` | `data`: `string` | `object` | `pure` |
| `file.decode_nrrd_integer_tensor@1.0.0` | `data`: `string` | `object` | `pure` |
| `file.decode_ntriples_records@1.0.0` | `text`: `string` | `records` | `pure` |
| `file.decode_obj_mesh@1.0.0` | `text`: `string` | `object` | `pure` |
| `file.decode_ogg_packets@1.0.0` | `bytes_base64`: `string` | `object` | `pure` |
| `file.decode_pcap_packet_payloads@1.0.0` | `bytes_base64`: `string` | `object` | `pure` |
| `file.decode_pcapng_enhanced_packets@1.0.0` | `bytes_base64`: `string` | `object` | `pure` |
| `file.decode_pls_playlist@1.0.0` | `text`: `string` | `records` | `pure` |
| `file.decode_ply_ascii_mesh@1.0.0` | `text`: `string` | `object` | `pure` |
| `file.decode_postgresql_copy_binary@1.0.0` | `columns`: `int64`, `data`: `string` | `object` | `pure` |
| `file.decode_protobuf_wire@1.0.0` | `data`: `string` | `records` | `pure` |
| `file.decode_qif_bank_records@1.0.0` | `text`: `string` | `records` | `pure` |
| `file.decode_resp2_value@1.0.0` | `data`: `string` | `object` | `pure` |
| `file.decode_ris_records@1.0.0` | `text`: `string` | `records` | `pure` |
| `file.decode_rtf_plain@1.0.0` | `text`: `string` | `string` | `pure` |
| `file.decode_safetensors_integer_tensor@1.0.0` | `data`: `string`, `name`: `string` | `object` | `pure` |
| `file.decode_sdp_session@1.0.0` | `text`: `string` | `object` | `pure` |
| `file.decode_sqlite_record_payload@1.0.0` | `data`: `string` | `object` | `pure` |
| `file.decode_stl_binary_triangles@1.0.0` | `data`: `string` | `object` | `pure` |
| `file.decode_touchstone_s2p@1.0.0` | `text`: `string` | `object` | `pure` |
| `file.decode_vtk_legacy_mesh@1.0.0` | `text`: `string` | `object` | `pure` |
| `file.decode_warc_records@1.0.0` | `bytes_base64`: `string` | `records` | `pure` |
| `file.decode_wkb_geometry@1.0.0` | `data`: `string` | `object` | `pure` |
| `file.decode_woff1_tables@1.0.0` | `bytes_base64`: `string` | `object` | `pure` |
| `file.decode_x12_interchange@1.0.0` | `text`: `string` | `object` | `pure` |
| `file.decode_xdr_record@1.0.0` | `data`: `string`, `schema`: `records` | `object` | `pure` |
| `file.encode_aiff_pcm16_samples@1.0.0` | `audio`: `object` | `string` | `pure` |
| `file.encode_arff_dense_records@1.0.0` | `dataset`: `object` | `string` | `pure` |
| `file.encode_au_pcm16_samples@1.0.0` | `audio`: `object` | `string` | `pure` |
| `file.encode_avro_primitive_record@1.0.0` | `schema`: `records`, `values`: `object` | `string` | `pure` |
| `file.encode_bencode_value@1.0.0` | `document`: `object` | `string` | `pure` |
| `file.encode_binary_plist_value@1.0.0` | `value`: `object` | `string` | `pure` |
| `file.encode_bson_document@1.0.0` | `document`: `object` | `string` | `pure` |
| `file.encode_caf_pcm16_samples@1.0.0` | `audio`: `object` | `string` | `pure` |
| `file.encode_cbor_value@1.0.0` | `document`: `object` | `string` | `pure` |
| `file.encode_ebml_elements@1.0.0` | `records`: `records` | `string` | `pure` |
| `file.encode_edifact_segments@1.0.0` | `document`: `object` | `string` | `pure` |
| `file.encode_extended_m3u_playlist@1.0.0` | `records`: `records` | `string` | `pure` |
| `file.encode_fasta_records@1.0.0` | `records`: `records` | `string` | `pure` |
| `file.encode_fastq_records@1.0.0` | `records`: `records` | `string` | `pure` |
| `file.encode_fits_integer_image@1.0.0` | `image`: `object` | `string` | `pure` |
| `file.encode_gettext_singular_catalog@1.0.0` | `records`: `records` | `string` | `pure` |
| `file.encode_gnu_mo_catalog@1.0.0` | `catalog`: `object` | `string` | `pure` |
| `file.encode_id3v1_tag@1.0.0` | `tag`: `object` | `string` | `pure` |
| `file.encode_idx_integer_tensor@1.0.0` | `kind`: `string`, `shape`: `array`, `values`: `array` | `string` | `pure` |
| `file.encode_intel_hex_segments@1.0.0` | `document`: `object` | `string` | `pure` |
| `file.encode_iso_bmff_boxes@1.0.0` | `records`: `records` | `string` | `pure` |
| `file.encode_ldif_records@1.0.0` | `records`: `records` | `string` | `pure` |
| `file.encode_libsvm_sparse_rows@1.0.0` | `rows`: `records` | `string` | `pure` |
| `file.encode_marc21_records@1.0.0` | `records`: `records` | `string` | `pure` |
| `file.encode_mat_v4_integer_matrix@1.0.0` | `matrix`: `object` | `string` | `pure` |
| `file.encode_matrix_market_integer_coordinates@1.0.0` | `matrix`: `object` | `string` | `pure` |
| `file.encode_mboxrd_messages@1.0.0` | `records`: `records` | `string` | `pure` |
| `file.encode_messagepack_value@1.0.0` | `document`: `object` | `string` | `pure` |
| `file.encode_netcdf_classic_integer_variable@1.0.0` | `variable`: `object` | `string` | `pure` |
| `file.encode_netstring_sequence@1.0.0` | `items`: `array` | `string` | `pure` |
| `file.encode_nmea_sentences@1.0.0` | `records`: `records` | `string` | `pure` |
| `file.encode_npy_integer_tensor@1.0.0` | `descr`: `string`, `shape`: `array`, `values`: `array` | `string` | `pure` |
| `file.encode_nrrd_integer_tensor@1.0.0` | `endian`: `string`, `kind`: `string`, `shape`: `array`, `values`: `array` | `string` | `pure` |
| `file.encode_ntriples_records@1.0.0` | `records`: `records` | `string` | `pure` |
| `file.encode_obj_mesh@1.0.0` | `mesh`: `object` | `string` | `pure` |
| `file.encode_ogg_packets@1.0.0` | `stream`: `object` | `string` | `pure` |
| `file.encode_pcap_packet_payloads@1.0.0` | `capture`: `object` | `string` | `pure` |
| `file.encode_pcapng_enhanced_packets@1.0.0` | `capture`: `object` | `string` | `pure` |
| `file.encode_pls_playlist@1.0.0` | `records`: `records` | `string` | `pure` |
| `file.encode_ply_ascii_mesh@1.0.0` | `mesh`: `object` | `string` | `pure` |
| `file.encode_postgresql_copy_binary@1.0.0` | `columns`: `int64`, `rows`: `array` | `string` | `pure` |
| `file.encode_protobuf_wire@1.0.0` | `fields`: `records` | `string` | `pure` |
| `file.encode_qif_bank_records@1.0.0` | `records`: `records` | `string` | `pure` |
| `file.encode_resp2_value@1.0.0` | `document`: `object` | `string` | `pure` |
| `file.encode_ris_records@1.0.0` | `records`: `records` | `string` | `pure` |
| `file.encode_safetensors_integer_tensor@1.0.0` | `tensor`: `object` | `string` | `pure` |
| `file.encode_sqlite_record_payload@1.0.0` | `fields`: `records` | `string` | `pure` |
| `file.encode_stl_binary_triangles@1.0.0` | `mesh`: `object` | `string` | `pure` |
| `file.encode_vtk_legacy_mesh@1.0.0` | `mesh`: `object` | `string` | `pure` |
| `file.encode_warc_records@1.0.0` | `records`: `records` | `string` | `pure` |
| `file.encode_wkb_geometry@1.0.0` | `geometry`: `object` | `string` | `pure` |
| `file.encode_woff1_tables@1.0.0` | `font`: `object` | `string` | `pure` |
| `file.encode_x12_interchange@1.0.0` | `document`: `object` | `string` | `pure` |
| `file.encode_xdr_record@1.0.0` | `schema`: `records`, `values`: `object` | `string` | `pure` |
| `file.inspect_midi_tracks@1.0.0` | `data`: `string` | `object` | `pure` |
| `file.inspect_ogg_pages@1.0.0` | `data`: `string` | `records` | `pure` |
| `file.inspect_pcap_records@1.0.0` | `data`: `string` | `object` | `pure` |
| `file.inspect_riff_chunks@1.0.0` | `data`: `string` | `object` | `pure` |
| `file.inspect_safetensors_manifest@1.0.0` | `data`: `string` | `object` | `pure` |
| `file.inspect_sfnt_tables@1.0.0` | `data`: `string` | `object` | `pure` |
| `file.inspect_sqlite_header@1.0.0` | `data`: `string` | `object` | `pure` |
| `fixedwidth.decode@1.0.0` | `fields`: `records`, `text`: `string`, `width`: `int64` | `records` | `pure` |
| `fixedwidth.inspect@1.0.0` | `fields`: `records`, `text`: `string`, `width`: `int64` | `records` | `pure` |
| `geo.classify_areas_e6@1.0.0` | `areas`: `records`, `rows`: `records` | `records` | `pure` |
| `geo.cross_source_pairs_e6@1.0.0` | `lat_tolerance_e6`: `int64`, `lon_tolerance_e6`: `int64`, `rows`: `records` | `records` | `pure` |
| `geo.decode_points_geojson_e6@1.0.0` | `text`: `string` | `records` | `pure` |
| `geo.decode_polygon_geojson_e6@1.0.0` | `text`: `string` | `array` | `pure` |
| `geo.encode_points_geojson_e6@1.0.0` | `rows`: `records` | `string` | `pure` |
| `geo.encode_polygon_geojson_e6@1.0.0` | `polygon`: `array` | `string` | `pure` |
| `geo.filter_polygon_e6@1.0.0` | `polygon`: `array`, `rows`: `records` | `records` | `pure` |
| `geo.great_circle_m_e6@1.0.0` | `first`: `object`, `second`: `object` | `int64` | `pure` |
| `git.audit_saved_ignore_rules@1.0.0` | `text`: `string` | `object` | `pure` |
| `git.audit_saved_submodule_status@1.0.0` | `text`: `string` | `object` | `pure` |
| `git.audit_saved_unified_hunks@1.0.0` | `text`: `string` | `object` | `pure` |
| `git.audit_unmerged_stages@1.0.0` | `rows`: `records` | `object` | `pure` |
| `git.decode_numstat_z@1.0.0` | `data`: `string` | `records` | `pure` |
| `git.decode_saved_ls_tree@1.0.0` | `text`: `string` | `records` | `pure` |
| `git.decode_saved_name_status@1.0.0` | `text`: `string` | `records` | `pure` |
| `git.decode_saved_numstat@1.0.0` | `text`: `string` | `records` | `pure` |
| `git.decode_saved_shortstat@1.0.0` | `text`: `string` | `object` | `pure` |
| `git.decode_status_v1_z@1.0.0` | `data`: `string` | `records` | `pure` |
| `gpx.decode_trackpoints_e6@1.0.0` | `text`: `string` | `records` | `pure` |
| `graph.bipartite_match@1.0.0` | `edges`: `records`, `left`: `array`, `right`: `array` | `object` | `pure` |
| `graph.bipartite_match_min_cost@1.0.0` | `edges`: `records`, `left`: `array`, `right`: `array` | `object` | `pure` |
| `graph.check_schedule_int@1.0.0` | `edges`: `records`, `intervals`: `records`, `nodes`: `records`, `slots`: `int64` | `object` | `pure` |
| `graph.critical_path_int@1.0.0` | `edges`: `records`, `nodes`: `records` | `object` | `pure` |
| `graph.critical_slack_int@1.0.0` | `edges`: `records`, `nodes`: `records` | `records` | `pure` |
| `graph.cycle_impact@1.0.0` | `edges`: `records`, `nodes`: `records` | `object` | `pure` |
| `graph.dag_path_summary_hops@1.0.0` | `edges`: `records`, `nodes`: `records`, `start`: `string`, `target`: `string` | `object` | `pure` |
| `graph.list_schedule_int@1.0.0` | `edges`: `records`, `nodes`: `records`, `slots`: `int64` | `object` | `pure` |
| `graph.maximum_flow_int@1.0.0` | `edges`: `records`, `node_count`: `int64`, `source`: `int64`, `target`: `int64` | `object` | `pure` |
| `graph.minimum_spanning_forest_int@1.0.0` | `edges`: `records`, `node_count`: `int64` | `object` | `pure` |
| `graph.reachable@1.0.0` | `edges`: `records`, `nodes`: `records`, `start`: `string` | `array` | `pure` |
| `graph.ready_after@1.0.0` | `completed`: `array`, `edges`: `records`, `nodes`: `records` | `array` | `pure` |
| `graph.ready_batches@1.0.0` | `edges`: `records`, `nodes`: `records` | `records` | `pure` |
| `graph.required_path_nodes@1.0.0` | `edges`: `records`, `nodes`: `records`, `start`: `string`, `target`: `string` | `object` | `pure` |
| `graph.shortest_path_hops@1.0.0` | `edges`: `records`, `nodes`: `records`, `start`: `string`, `target`: `string` | `object` | `pure` |
| `graph.shortest_weighted_path_int@1.0.0` | `edges`: `records`, `node_count`: `int64`, `source`: `int64`, `target`: `int64` | `object` | `pure` |
| `graph.strong_components@1.0.0` | `edges`: `records`, `nodes`: `records` | `records` | `pure` |
| `graph.transitive_redundancies@1.0.0` | `edges`: `records`, `nodes`: `records` | `records` | `pure` |
| `history.append_int_changes@1.0.0` | `at`: `int64`, `capacity`: `int64`, `history`: `object`, `key`: `string`, `point_value`: `string`, `rows`: `records`, `value`: `string` | `object` | `pure` |
| `history.seed_int_points@1.0.0` | `at`: `int64`, `capacity`: `int64`, `history`: `object`, `key`: `string`, `point_value`: `string`, `rows`: `records`, `value`: `string` | `object` | `pure` |
| `html.audit_authored_aria_ownership@1.0.0` | `html`: `string` | `object` | `pure` |
| `html.audit_canonical_targets@1.0.0` | `expected`: `string`, `html`: `string` | `object` | `pure` |
| `html.audit_document_ids@1.0.0` | `html`: `string` | `object` | `pure` |
| `html.audit_id_references@1.0.0` | `html`: `string` | `object` | `pure` |
| `html.audit_image_alt_coverage@1.0.0` | `html`: `string` | `object` | `pure` |
| `html.audit_label_bindings@1.0.0` | `html`: `string` | `object` | `pure` |
| `html.audit_local_fragment_targets@1.0.0` | `html`: `string` | `object` | `pure` |
| `html.build_heading_hierarchy@1.0.0` | `html`: `string` | `records` | `pure` |
| `html.card_fields@1.0.0` | `card_selector`: `string`, `fields`: `records`, `html`: `string` | `records` | `pure` |
| `html.compare_form_control_shapes@1.0.0` | `after`: `string`, `before`: `string`, `form_id`: `string` | `object` | `pure` |
| `html.compare_selector_coverage@1.0.0` | `after`: `string`, `before`: `string`, `max_matches`: `int64`, `min_matches`: `int64`, `selector`: `string` | `object` | `pure` |
| `html.document_metadata@1.0.0` | `html`: `string` | `object` | `pure` |
| `html.evaluate_selector_contract@1.0.0` | `html`: `string`, `rules`: `records` | `records` | `pure` |
| `html.extract@1.0.0` | `html`: `string` | `object` | `pure` |
| `html.extract_definition_list_groups@1.0.0` | `html`: `string`, `index`: `int64` | `records` | `pure` |
| `html.extract_embedded_json_object@1.0.0` | `html`: `string`, `id`: `string` | `object` | `pure` |
| `html.extract_heading_sections@1.0.0` | `html`: `string` | `records` | `pure` |
| `html.extract_hreflang_alternates@1.0.0` | `html`: `string` | `records` | `pure` |
| `html.extract_marked_code_blocks@1.0.0` | `class`: `string`, `html`: `string` | `records` | `pure` |
| `html.extract_ordered_list_tree@1.0.0` | `html`: `string` | `records` | `pure` |
| `html.extract_schema_type_records@1.0.0` | `html`: `string` | `records` | `pure` |
| `html.extract_time_values@1.0.0` | `html`: `string` | `records` | `pure` |
| `html.feed@1.0.0` | `html`: `string`, `page`: `int64`, `pages`: `int64` | `records` | `pure` |
| `html.inline_script_text@1.0.0` | `html`: `string`, `type`: `string` | `records` | `pure` |
| `html.inspect_form_controls@1.0.0` | `form_id`: `string`, `html`: `string` | `records` | `pure` |
| `html.jsonld_blocks@1.0.0` | `html`: `string` | `records` | `pure` |
| `html.outline@1.0.0` | `html`: `string` | `records` | `pure` |
| `html.parse_srcset@1.0.0` | `srcset`: `string` | `records` | `pure` |
| `html.project_abbreviation_records@1.0.0` | `html`: `string` | `records` | `pure` |
| `html.project_attribute_tokens@1.0.0` | `attribute`: `string`, `html`: `string`, `selector`: `string` | `records` | `pure` |
| `html.project_authored_autocomplete_sections@1.0.0` | `html`: `string` | `records` | `pure` |
| `html.project_authored_datalist_bindings@1.0.0` | `html`: `string` | `records` | `pure` |
| `html.project_authored_direction_scopes@1.0.0` | `html`: `string` | `records` | `pure` |
| `html.project_authored_download_links@1.0.0` | `html`: `string` | `records` | `pure` |
| `html.project_authored_iframe_sandbox_profile@1.0.0` | `html`: `string` | `records` | `pure` |
| `html.project_authored_labelledby_text@1.0.0` | `html`: `string`, `id`: `string` | `records` | `pure` |
| `html.project_authored_meter_progress@1.0.0` | `html`: `string` | `records` | `pure` |
| `html.project_authored_popover_bindings@1.0.0` | `html`: `string` | `records` | `pure` |
| `html.project_authored_quotation_sources@1.0.0` | `html`: `string` | `records` | `pure` |
| `html.project_authored_refresh_metadata@1.0.0` | `html`: `string` | `records` | `pure` |
| `html.project_authored_shadow_slot_inventory@1.0.0` | `host_id`: `string`, `html`: `string` | `object` | `pure` |
| `html.project_control_form_owners@1.0.0` | `html`: `string` | `records` | `pure` |
| `html.project_details_disclosures@1.0.0` | `html`: `string` | `records` | `pure` |
| `html.project_fieldset_legends@1.0.0` | `html`: `string` | `records` | `pure` |
| `html.project_figure_records@1.0.0` | `html`: `string` | `records` | `pure` |
| `html.project_form_button_labels@1.0.0` | `form_id`: `string`, `html`: `string` | `records` | `pure` |
| `html.project_form_label_associations@1.0.0` | `form_id`: `string`, `html`: `string` | `records` | `pure` |
| `html.project_form_scalar_constraints@1.0.0` | `form_id`: `string`, `html`: `string` | `records` | `pure` |
| `html.project_head_icon_candidates@1.0.0` | `html`: `string` | `records` | `pure` |
| `html.project_heading_link_sections@1.0.0` | `html`: `string` | `records` | `pure` |
| `html.project_image_map_regions@1.0.0` | `html`: `string`, `name`: `string` | `records` | `pure` |
| `html.project_jsonld_breadcrumb_paths@1.0.0` | `html`: `string` | `records` | `pure` |
| `html.project_jsonld_named_properties@1.0.0` | `fields`: `array`, `html`: `string`, `type`: `string` | `records` | `pure` |
| `html.project_jsonld_offer_price_records@1.0.0` | `html`: `string` | `records` | `pure` |
| `html.project_landmark_paths@1.0.0` | `html`: `string` | `records` | `pure` |
| `html.project_media_track_records@1.0.0` | `html`: `string` | `records` | `pure` |
| `html.project_named_meta_fields@1.0.0` | `html`: `string`, `names`: `array` | `object` | `pure` |
| `html.project_navigation_link_groups@1.0.0` | `html`: `string` | `records` | `pure` |
| `html.project_open_graph_images@1.0.0` | `html`: `string` | `records` | `pure` |
| `html.project_output_dependency_edges@1.0.0` | `html`: `string` | `records` | `pure` |
| `html.project_picture_source_sets@1.0.0` | `html`: `string` | `records` | `pure` |
| `html.project_resource_declarations@1.0.0` | `html`: `string` | `records` | `pure` |
| `html.project_saved_text_blocks@1.0.0` | `html`: `string` | `records` | `pure` |
| `html.project_scoped_microdata_properties@1.0.0` | `html`: `string`, `id`: `string`, `properties`: `array` | `object` | `pure` |
| `html.project_select_option_labels@1.0.0` | `html`: `string`, `id`: `string` | `records` | `pure` |
| `html.project_selected_boolean_attributes@1.0.0` | `attributes`: `array`, `html`: `string`, `selector`: `string` | `records` | `pure` |
| `html.project_selected_data_records@1.0.0` | `columns`: `records`, `html`: `string`, `selector`: `string` | `records` | `pure` |
| `html.project_selected_link_records@1.0.0` | `html`: `string`, `selector`: `string` | `records` | `pure` |
| `html.project_selected_text_fields@1.0.0` | `fields`: `records`, `html`: `string` | `object` | `pure` |
| `html.project_svg_viewbox_records@1.0.0` | `html`: `string` | `records` | `pure` |
| `html.project_table_body_records@1.0.0` | `columns`: `array`, `html`: `string`, `index`: `int64`, `skip_rows`: `int64` | `records` | `pure` |
| `html.project_table_caption_records@1.0.0` | `html`: `string` | `records` | `pure` |
| `html.project_table_column_group_ranges@1.0.0` | `html`: `string`, `index`: `int64` | `records` | `pure` |
| `html.project_table_header_associations@1.0.0` | `html`: `string`, `index`: `int64` | `records` | `pure` |
| `html.project_table_header_keys@1.0.0` | `header_rows`: `int64`, `html`: `string`, `index`: `int64` | `records` | `pure` |
| `html.project_table_row_groups@1.0.0` | `html`: `string`, `index`: `int64` | `records` | `pure` |
| `html.render_static_table@1.0.0` | `caption`: `string`, `columns`: `records`, `rows`: `records` | `string` | `pure` |
| `html.select_attributes@1.0.0` | `attributes`: `array`, `html`: `string`, `selector`: `string` | `records` | `pure` |
| `html.select_elements@1.0.0` | `html`: `string`, `selector`: `string` | `records` | `pure` |
| `html.select_groups@1.0.0` | `descendant_selector`: `string`, `group_selector`: `string`, `html`: `string` | `records` | `pure` |
| `html.table_grid@1.0.0` | `html`: `string`, `index`: `int64` | `object` | `pure` |
| `html.table_grid_spans@1.0.0` | `html`: `string`, `index`: `int64` | `object` | `pure` |
| `http.audit_saved_age_budget@1.0.0` | `budget_seconds`: `int64`, `elapsed_seconds`: `int64`, `values`: `array` | `object` | `pure` |
| `http.audit_saved_conditional_response@1.0.0` | `body_bytes`: `int64`, `current_values`: `array`, `method`: `string`, `request_values`: `array`, `response_values`: `array`, `status`: `int64` | `object` | `pure` |
| `http.audit_saved_content_decode_stages@1.0.0` | `body_bytes`: `int64`, `codings`: `array`, `stages`: `records`, `wire_bytes`: `int64` | `object` | `pure` |
| `http.audit_saved_content_length@1.0.0` | `body_bytes`: `int64`, `values`: `array` | `object` | `pure` |
| `http.audit_saved_etag_variants@1.0.0` | `observations`: `records` | `object` | `pure` |
| `http.audit_saved_exchange_correlation@1.0.0` | `requests`: `array`, `responses`: `records` | `object` | `pure` |
| `http.audit_saved_header_shape@1.0.0` | `names`: `array`, `rules`: `records` | `object` | `pure` |
| `http.audit_saved_if_range_response@1.0.0` | `condition`: `array`, `current_etag`: `array`, `last_modified`: `object`, `status`: `int64` | `object` | `pure` |
| `http.audit_saved_media_type@1.0.0` | `after`: `array`, `before`: `array` | `object` | `pure` |
| `http.audit_saved_method_status_body@1.0.0` | `body_bytes`: `int64`, `method`: `string`, `status`: `int64` | `object` | `pure` |
| `http.audit_saved_partial_content_window@1.0.0` | `body_bytes`: `int64`, `complete_length`: `int64`, `content_range`: `array`, `end_exclusive`: `int64`, `start`: `int64` | `object` | `pure` |
| `http.audit_saved_preflight_methods_headers@1.0.0` | `allowed_headers`: `array`, `allowed_methods`: `array`, `method`: `string`, `requested_headers`: `array` | `object` | `pure` |
| `http.audit_saved_range_set@1.0.0` | `complete_length`: `int64`, `parts`: `records`, `strong_etag`: `string` | `object` | `pure` |
| `http.audit_saved_redirect_chain@1.0.0` | `rows`: `records` | `object` | `pure` |
| `http.audit_saved_response_status_sequence@1.0.0` | `statuses`: `array` | `object` | `pure` |
| `http.audit_saved_retry_attempts_int@1.0.0` | `min_delay`: `int64`, `rows`: `records` | `object` | `pure` |
| `http.audit_saved_trailer_declarations@1.0.0` | `declared`: `array`, `observed`: `array` | `object` | `pure` |
| `http.audit_saved_vary_coverage@1.0.0` | `observed_names`: `array`, `vary`: `array` | `object` | `pure` |
| `http.choose_offered_content_coding@1.0.0` | `offers`: `array`, `values`: `array` | `object` | `pure` |
| `http.choose_offered_media_type@1.0.0` | `offers`: `array`, `values`: `array` | `object` | `pure` |
| `http.choose_saved_language_offer@1.0.0` | `offers`: `array`, `values`: `array` | `object` | `pure` |
| `http.choose_saved_representation_variant@1.0.0` | `accept`: `array`, `accept_encoding`: `array`, `variants`: `records` | `object` | `pure` |
| `http.compare_content_coding_chains@1.0.0` | `after`: `array`, `before`: `array` | `object` | `pure` |
| `http.compare_saved_content_language_sets@1.0.0` | `after`: `array`, `before`: `array` | `object` | `pure` |
| `http.compare_saved_early_hint_preloads@1.0.0` | `final`: `records`, `hints`: `records` | `object` | `pure` |
| `http.compare_saved_header_occurrence_profiles@1.0.0` | `after`: `string`, `before`: `string` | `object` | `pure` |
| `http.compare_saved_media_parameters@1.0.0` | `after`: `array`, `before`: `array` | `object` | `pure` |
| `http.compare_saved_vary_dimensions@1.0.0` | `after`: `object`, `before`: `object`, `dimensions`: `array` | `object` | `pure` |
| `http.decode_accept_language_ranges@1.0.0` | `values`: `array` | `records` | `pure` |
| `http.decode_accept_ranges@1.0.0` | `values`: `array` | `records` | `pure` |
| `http.decode_cache_control@1.0.0` | `lines`: `array` | `records` | `pure` |
| `http.decode_common_preferences@1.0.0` | `values`: `array` | `object` | `pure` |
| `http.decode_content_disposition@1.0.0` | `values`: `array` | `object` | `pure` |
| `http.decode_content_languages@1.0.0` | `values`: `array` | `array` | `pure` |
| `http.decode_content_range@1.0.0` | `values`: `array` | `object` | `pure` |
| `http.decode_content_type@1.0.0` | `values`: `array` | `object` | `pure` |
| `http.decode_cors_metadata_shape@1.0.0` | `allow_credentials`: `array`, `allow_origin`: `array` | `object` | `pure` |
| `http.decode_cross_origin_isolation_metadata@1.0.0` | `coep`: `array`, `coop`: `array` | `object` | `pure` |
| `http.decode_etag@1.0.0` | `values`: `array` | `object` | `pure` |
| `http.decode_link_header@1.0.0` | `value`: `string` | `records` | `pure` |
| `http.decode_referrer_policy_tokens@1.0.0` | `values`: `array` | `object` | `pure` |
| `http.decode_retry_after@1.0.0` | `reference_unix`: `int64`, `values`: `array` | `object` | `pure` |
| `http.decode_saved_cache_status@1.0.0` | `values`: `array` | `records` | `pure` |
| `http.decode_saved_chunked_body@1.0.0` | `wire_base64`: `string` | `object` | `pure` |
| `http.decode_saved_header_occurrences@1.0.0` | `text`: `string` | `records` | `pure` |
| `http.decode_saved_hsts_directives@1.0.0` | `values`: `array` | `object` | `pure` |
| `http.decode_saved_origin_request_line@1.0.0` | `line`: `string` | `object` | `pure` |
| `http.decode_saved_priority_metadata@1.0.0` | `values`: `array` | `object` | `pure` |
| `http.decode_saved_proxy_status_shape@1.0.0` | `values`: `array` | `records` | `pure` |
| `http.decode_saved_server_timing@1.0.0` | `values`: `array` | `records` | `pure` |
| `http.decode_saved_sse_events@1.0.0` | `text`: `string` | `records` | `pure` |
| `http.decode_saved_structured_boolean_dictionary@1.0.0` | `values`: `array` | `records` | `pure` |
| `http.evaluate_saved_retry_window@1.0.0` | `deadline`: `int64`, `earliest`: `int64`, `reference_unix`: `int64`, `values`: `array` | `object` | `pure` |
| `http.group_saved_content_type_observations@1.0.0` | `rows`: `records` | `object` | `pure` |
| `http.inventory_allow_methods@1.0.0` | `values`: `array` | `object` | `pure` |
| `http.inventory_saved_form_parts@1.0.0` | `body_base64`: `string`, `content_type_values`: `array` | `records` | `pure` |
| `http.match_if_none_match@1.0.0` | `current_values`: `array`, `exists`: `bool`, `request_values`: `array` | `object` | `pure` |
| `http.normalize_rate_limit_counters@1.0.0` | `limit`: `int64`, `reference_unix`: `int64`, `remaining`: `int64`, `reset`: `int64`, `reset_kind`: `string` | `object` | `pure` |
| `http.normalize_saved_date_window@1.0.0` | `date`: `array`, `expires`: `array`, `last_modified`: `array` | `object` | `pure` |
| `http.normalize_saved_deprecation_window@1.0.0` | `as_of`: `int64`, `deprecation`: `array`, `sunset`: `array` | `object` | `pure` |
| `http.project_cache_control_budget@1.0.0` | `scope`: `string`, `values`: `array` | `object` | `pure` |
| `http.project_link_relation_targets@1.0.0` | `relation`: `string`, `value`: `string` | `records` | `pure` |
| `http.project_saved_alt_svc_metadata@1.0.0` | `values`: `array` | `object` | `pure` |
| `http.project_saved_forwarded_shape@1.0.0` | `values`: `array` | `records` | `pure` |
| `http.project_saved_har_timings@1.0.0` | `text`: `string` | `records` | `pure` |
| `http.project_saved_problem_metadata@1.0.0` | `observed_status`: `int64`, `text`: `string` | `object` | `pure` |
| `http.project_saved_robots_directives@1.0.0` | `values`: `array` | `object` | `pure` |
| `http.reconcile_saved_cache_age@1.0.0` | `clock`: `object` | `object` | `pure` |
| `http.reconcile_saved_rate_limit_observations@1.0.0` | `rows`: `records` | `records` | `pure` |
| `http.resolve_saved_byte_range_request@1.0.0` | `complete_length`: `int64`, `values`: `array` | `object` | `pure` |
| `image.contain_dimensions@1.0.0` | `box_height`: `int64`, `box_width`: `int64`, `height`: `int64`, `upscale`: `bool`, `width`: `int64` | `object` | `pure` |
| `image.crop_png@1.0.0` | `data`: `string`, `height`: `int64`, `width`: `int64`, `x`: `int64`, `y`: `int64` | `string` | `pure` |
| `image.decode_bmp_rgb24@1.0.0` | `data`: `string` | `object` | `pure` |
| `image.decode_farbfeld_rgba16@1.0.0` | `data`: `string` | `object` | `pure` |
| `image.decode_ico_rgba32@1.0.0` | `bytes_base64`: `string` | `object` | `pure` |
| `image.decode_netpbm_raw_samples@1.0.0` | `data`: `string` | `object` | `pure` |
| `image.decode_pam_raw_samples@1.0.0` | `bytes_base64`: `string` | `object` | `pure` |
| `image.decode_pbm_bitmap@1.0.0` | `data`: `string` | `object` | `pure` |
| `image.decode_pcx_rgb24@1.0.0` | `bytes_base64`: `string` | `object` | `pure` |
| `image.decode_pfm_samples@1.0.0` | `data`: `string` | `object` | `pure` |
| `image.decode_psd_raw_samples@1.0.0` | `bytes_base64`: `string` | `object` | `pure` |
| `image.decode_qoi_rgba@1.0.0` | `data`: `string` | `object` | `pure` |
| `image.decode_sgi_raw_samples@1.0.0` | `bytes_base64`: `string` | `object` | `pure` |
| `image.decode_sun_raster_rgb24@1.0.0` | `bytes_base64`: `string` | `object` | `pure` |
| `image.decode_tga_rgba@1.0.0` | `data`: `string` | `object` | `pure` |
| `image.decode_tiff_uncompressed_samples@1.0.0` | `bytes_base64`: `string` | `object` | `pure` |
| `image.decode_xbm_bitmap@1.0.0` | `text`: `string` | `object` | `pure` |
| `image.decode_xpm2_rgba@1.0.0` | `text`: `string` | `object` | `pure` |
| `image.diff_mask_png_rgba8@1.0.0` | `after`: `string`, `before`: `string` | `string` | `pure` |
| `image.diff_png_rgba8@1.0.0` | `after`: `string`, `before`: `string` | `object` | `pure` |
| `image.encode_bmp_rgb24@1.0.0` | `height`: `int64`, `rgb_base64`: `string`, `width`: `int64` | `string` | `pure` |
| `image.encode_farbfeld_rgba16@1.0.0` | `height`: `int64`, `rgba16`: `array`, `width`: `int64` | `string` | `pure` |
| `image.encode_ico_rgba32@1.0.0` | `image`: `object` | `string` | `pure` |
| `image.encode_netpbm_raw_samples@1.0.0` | `image`: `object` | `string` | `pure` |
| `image.encode_pam_raw_samples@1.0.0` | `image`: `object` | `string` | `pure` |
| `image.encode_pbm_bitmap@1.0.0` | `image`: `object` | `string` | `pure` |
| `image.encode_pcx_rgb24@1.0.0` | `image`: `object` | `string` | `pure` |
| `image.encode_pfm_samples@1.0.0` | `image`: `object` | `string` | `pure` |
| `image.encode_psd_raw_samples@1.0.0` | `image`: `object` | `string` | `pure` |
| `image.encode_qoi_rgba@1.0.0` | `height`: `int64`, `rgba_base64`: `string`, `width`: `int64` | `string` | `pure` |
| `image.encode_sgi_raw_samples@1.0.0` | `image`: `object` | `string` | `pure` |
| `image.encode_sun_raster_rgb24@1.0.0` | `image`: `object` | `string` | `pure` |
| `image.encode_tga_rgba@1.0.0` | `height`: `int64`, `rgba_base64`: `string`, `width`: `int64` | `string` | `pure` |
| `image.encode_tiff_uncompressed_samples@1.0.0` | `image`: `object` | `string` | `pure` |
| `image.encode_xbm_bitmap@1.0.0` | `image`: `object` | `string` | `pure` |
| `image.encode_xpm2_rgba@1.0.0` | `height`: `int64`, `rgba_base64`: `string`, `width`: `int64` | `string` | `pure` |
| `image.inspect_gif_frames@1.0.0` | `data`: `string` | `object` | `pure` |
| `image.inspect_ico_directory@1.0.0` | `data`: `string` | `records` | `pure` |
| `image.inspect_png_chunks@1.0.0` | `data`: `string` | `records` | `pure` |
| `image.inspect_psd_sections@1.0.0` | `data`: `string` | `object` | `pure` |
| `image.inspect_tiff_ifds@1.0.0` | `data`: `string` | `object` | `pure` |
| `image.jpeg_orientation@1.0.0` | `data`: `string` | `object` | `pure` |
| `image.jpeg_oriented_png@1.0.0` | `data`: `string` | `string` | `pure` |
| `image.jpeg_thumbnail_png@1.0.0` | `box_height`: `int64`, `box_width`: `int64`, `data`: `string` | `object` | `pure` |
| `image.netpbm_to_png@1.0.0` | `data`: `string` | `object` | `pure` |
| `image.pad_png_transparent@1.0.0` | `bottom`: `int64`, `data`: `string`, `left`: `int64`, `right`: `int64`, `top`: `int64` | `string` | `pure` |
| `image.png_alpha_bounds@1.0.0` | `data`: `string`, `min_alpha_u16`: `int64` | `object` | `pure` |
| `image.raster_header@1.0.0` | `data`: `string` | `object` | `pure` |
| `image.resize_png_contain@1.0.0` | `box_height`: `int64`, `box_width`: `int64`, `data`: `string`, `upscale`: `bool` | `string` | `pure` |
| `image.rotate_png@1.0.0` | `clockwise_degrees`: `int64`, `data`: `string` | `string` | `pure` |
| `image.tile_png@1.0.0` | `columns`: `int64`, `tiles`: `array` | `string` | `pure` |
| `ini.decode_literal@1.0.0` | `text`: `string` | `records` | `pure` |
| `ini.encode_literal@1.0.0` | `entries`: `records` | `string` | `pure` |
| `integer.add@1.0.0` | `left`: `int64`, `right`: `int64` | `int64` | `pure` |
| `integer.multiply@1.0.0` | `left`: `int64`, `right`: `int64` | `int64` | `pure` |
| `integer.parse_decimal@1.0.0` | `text`: `string` | `int64` | `pure` |
| `integer.parse_scaled_decimal@1.0.0` | `group`: `string`, `point`: `string`, `scale`: `int64`, `text`: `string` | `int64` | `pure` |
| `integer.series_records@1.0.0` | `count`: `int64`, `start`: `int64`, `step`: `int64` | `records` | `pure` |
| `json.apply_checked_changes@1.0.0` | `changes`: `records`, `document`: `object` | `object` | `pure` |
| `json.compare_structure_contracts@1.0.0` | `after`: `object`, `before`: `object` | `object` | `pure` |
| `json.decode@1.0.0` | `text`: `string` | `object` | `pure` |
| `json.decode_array@1.0.0` | `text`: `string` | `array` | `pure` |
| `json.decode_records@1.0.0` | `text`: `string` | `records` | `pure` |
| `json.diff_leaf_changes@1.0.0` | `after`: `object`, `before`: `object` | `records` | `pure` |
| `json.encode_array@1.0.0` | `value`: `array` | `string` | `pure` |
| `json.encode_bool@1.0.0` | `value`: `bool` | `string` | `pure` |
| `json.encode_int64@1.0.0` | `value`: `int64` | `string` | `pure` |
| `json.encode_money@1.0.0` | `value`: `money` | `string` | `pure` |
| `json.encode_null@1.0.0` | `value`: `null` | `string` | `pure` |
| `json.encode_object@1.0.0` | `value`: `object` | `string` | `pure` |
| `json.encode_records@1.0.0` | `value`: `records` | `string` | `pure` |
| `json.encode_string@1.0.0` | `value`: `string` | `string` | `pure` |
| `json.inspect_document@1.0.0` | `text`: `string` | `object` | `pure` |
| `json.leaf_paths@1.0.0` | `document`: `object` | `records` | `pure` |
| `json.merge_three_way@1.0.0` | `base`: `object`, `left`: `object`, `right`: `object` | `object` | `pure` |
| `json.pointer_get@1.0.0` | `document`: `object`, `pointer`: `string` | `object` | `pure` |
| `json.pointer_remove@1.0.0` | `document`: `object`, `pointer`: `string` | `object` | `pure` |
| `json.pointer_replace@1.0.0` | `document`: `object`, `pointer`: `string`, `replacement`: `object` | `object` | `pure` |
| `json.profile_paths@1.0.0` | `text`: `string` | `records` | `pure` |
| `json.read_scalar_text@1.0.0` | `fallback`: `string`, `kind`: `string`, `pointer`: `string`, `text`: `string` | `string` | `pure` |
| `json.read_string_array@1.0.0` | `pointer`: `string`, `text`: `string` | `array` | `pure` |
| `json.validate_structure@1.0.0` | `schema`: `object`, `text`: `string` | `records` | `pure` |
| `jsonfeed.decode@1.0.0` | `source`: `string`, `text`: `string` | `records` | `pure` |
| `jsonl.audit_record_structure@1.0.0` | `schema`: `object`, `text`: `string` | `object` | `pure` |
| `jsonl.decode@1.0.0` | `text`: `string` | `records` | `pure` |
| `jsonl.encode@1.0.0` | `rows`: `records` | `string` | `pure` |
| `jsonseq.decode@1.0.0` | `text`: `string` | `array` | `pure` |
| `jsonseq.encode@1.0.0` | `values`: `array` | `string` | `pure` |
| `linux.decode_saved_cgroup_pids@1.0.0` | `current`: `string`, `events`: `string`, `maximum`: `string` | `object` | `pure` |
| `linux.decode_saved_cpu_max@1.0.0` | `text`: `string` | `object` | `pure` |
| `linux.decode_saved_cpu_stat@1.0.0` | `text`: `string` | `object` | `pure` |
| `linux.decode_saved_df_posix_kib@1.0.0` | `text`: `string` | `records` | `pure` |
| `linux.decode_saved_diskstats@1.0.0` | `text`: `string` | `records` | `pure` |
| `linux.decode_saved_file_nr@1.0.0` | `text`: `string` | `object` | `pure` |
| `linux.decode_saved_io_stat@1.0.0` | `text`: `string` | `records` | `pure` |
| `linux.decode_saved_loadavg@1.0.0` | `text`: `string` | `object` | `pure` |
| `linux.decode_saved_meminfo_bytes@1.0.0` | `text`: `string` | `object` | `pure` |
| `linux.decode_saved_memory_events@1.0.0` | `text`: `string` | `object` | `pure` |
| `linux.decode_saved_memory_stat_bytes@1.0.0` | `text`: `string` | `object` | `pure` |
| `linux.decode_saved_net_dev@1.0.0` | `text`: `string` | `records` | `pure` |
| `linux.decode_saved_pressure@1.0.0` | `text`: `string` | `records` | `pure` |
| `linux.decode_saved_proc_limits@1.0.0` | `text`: `string` | `records` | `pure` |
| `linux.decode_saved_schedstat@1.0.0` | `text`: `string` | `object` | `pure` |
| `linux.decode_saved_smaps_rollup@1.0.0` | `text`: `string` | `object` | `pure` |
| `linux.decode_saved_statm_pages@1.0.0` | `text`: `string` | `object` | `pure` |
| `linux.decode_saved_uptime_ticks@1.0.0` | `text`: `string` | `object` | `pure` |
| `linux.decode_saved_vmstat_rows@1.0.0` | `text`: `string` | `records` | `pure` |
| `logic.and@1.0.0` | `a`: `bool`, `b`: `bool` | `bool` | `pure` |
| `logic.choose_object@1.0.0` | `condition`: `bool`, `no`: `object`, `yes`: `object` | `object` | `pure` |
| `logic.choose_string@1.0.0` | `condition`: `bool`, `no`: `string`, `yes`: `string` | `string` | `pure` |
| `logic.equal_array@1.0.0` | `a`: `array`, `b`: `array` | `bool` | `pure` |
| `logic.equal_bool@1.0.0` | `a`: `bool`, `b`: `bool` | `bool` | `pure` |
| `logic.equal_int64@1.0.0` | `a`: `int64`, `b`: `int64` | `bool` | `pure` |
| `logic.equal_money@1.0.0` | `a`: `money`, `b`: `money` | `bool` | `pure` |
| `logic.equal_object@1.0.0` | `a`: `object`, `b`: `object` | `bool` | `pure` |
| `logic.equal_records@1.0.0` | `a`: `records`, `b`: `records` | `bool` | `pure` |
| `logic.equal_string@1.0.0` | `a`: `string`, `b`: `string` | `bool` | `pure` |
| `logic.greater@1.0.0` | `a`: `int64`, `b`: `int64` | `bool` | `pure` |
| `logic.has@1.0.0` | `field`: `string`, `object`: `object` | `bool` | `pure` |
| `logic.in@1.0.0` | `set`: `array`, `text`: `string` | `bool` | `pure` |
| `logic.less@1.0.0` | `a`: `int64`, `b`: `int64` | `bool` | `pure` |
| `logic.not@1.0.0` | `a`: `bool` | `bool` | `pure` |
| `logic.or@1.0.0` | `a`: `bool`, `b`: `bool` | `bool` | `pure` |
| `logs.audit_failure_episodes_int@1.0.0` | `max_gap`: `int64`, `rows`: `records` | `object` | `pure` |
| `logs.audit_saved_segment_offsets_int@1.0.0` | `length`: `int64`, `rows`: `records` | `object` | `pure` |
| `logs.audit_saved_statsd@1.0.0` | `text`: `string` | `object` | `pure` |
| `logs.decode_saved_docker_json_metadata@1.0.0` | `text`: `string` | `records` | `pure` |
| `logs.decode_syslog@1.0.0` | `text`: `string` | `records` | `pure` |
| `mail.declared_media_type@1.0.0` | `message`: `string` | `object` | `pure` |
| `mail.decode_plain_text_body@1.0.0` | `message`: `string` | `string` | `pure` |
| `mail.encode_plain_report_eml@1.0.0` | `body`: `string`, `subject`: `string` | `string` | `pure` |
| `mail.header_values@1.0.0` | `message`: `string`, `names`: `array` | `records` | `pure` |
| `mail.multipart_inventory@1.0.0` | `message`: `string` | `records` | `pure` |
| `markdown.code_blocks@1.0.0` | `text`: `string` | `records` | `pure` |
| `markdown.headings@1.0.0` | `text`: `string` | `records` | `pure` |
| `markdown.sections@1.0.0` | `level`: `int64`, `text`: `string` | `records` | `pure` |
| `math.bezier_evaluate_rational_int@1.0.0` | `denominator`: `int64`, `numerator`: `int64`, `points`: `records` | `object` | `pure` |
| `math.binomial_transform_int@1.0.0` | `inverse`: `bool`, `values`: `array` | `array` | `pure` |
| `math.bounded_composition_count_int@1.0.0` | `capacities`: `array`, `target`: `int64` | `string` | `pure` |
| `math.bounded_diophantine_count_int@1.0.0` | `a`: `int64`, `b`: `int64`, `c`: `int64`, `x_max`: `int64`, `x_min`: `int64`, `y_max`: `int64`, `y_min`: `int64` | `string` | `pure` |
| `math.chinese_remainder_int@1.0.0` | `rows`: `records` | `object` | `pure` |
| `math.combination_rank_int@1.0.0` | `population`: `int64`, `selected`: `array` | `object` | `pure` |
| `math.combination_unrank_int@1.0.0` | `choose`: `int64`, `population`: `int64`, `rank`: `string` | `array` | `pure` |
| `math.convolve_int@1.0.0` | `left`: `array`, `right`: `array` | `array` | `pure` |
| `math.divisor_zeta_transform_int@1.0.0` | `inverse`: `bool`, `values`: `array` | `array` | `pure` |
| `math.extended_gcd_int@1.0.0` | `left`: `int64`, `right`: `int64` | `object` | `pure` |
| `math.finite_difference_derivative_weights_int@1.0.0` | `at`: `int64`, `nodes`: `array`, `order`: `int64` | `array` | `pure` |
| `math.finite_difference_table_int@1.0.0` | `samples`: `array` | `object` | `pure` |
| `math.integer_nth_root_int@1.0.0` | `degree`: `int64`, `value`: `int64` | `object` | `pure` |
| `math.integer_partition_count_int@1.0.0` | `distinct`: `bool`, `max_part`: `int64`, `n`: `int64` | `string` | `pure` |
| `math.interpolate_polynomial_int@1.0.0` | `points`: `records`, `queries`: `array` | `records` | `pure` |
| `math.linear_congruence_int@1.0.0` | `a`: `int64`, `b`: `int64`, `modulus`: `int64` | `object` | `pure` |
| `math.linear_recurrence_mod_int@1.0.0` | `coefficients`: `array`, `index`: `int64`, `initial`: `array`, `modulus`: `int64` | `int64` | `pure` |
| `math.matrix_adjugate_int@1.0.0` | `matrix`: `array` | `array` | `pure` |
| `math.matrix_characteristic_polynomial_int@1.0.0` | `matrix`: `array` | `array` | `pure` |
| `math.matrix_column_orthogonal_basis_int@1.0.0` | `matrix`: `array` | `object` | `pure` |
| `math.matrix_determinant_int@1.0.0` | `matrix`: `array` | `string` | `pure` |
| `math.matrix_inverse_int@1.0.0` | `matrix`: `array` | `object` | `pure` |
| `math.matrix_ldlt_positive_definite_int@1.0.0` | `matrix`: `array` | `object` | `pure` |
| `math.matrix_least_squares_full_rank_int@1.0.0` | `matrix`: `array`, `rhs`: `array` | `object` | `pure` |
| `math.matrix_multiply_int@1.0.0` | `left`: `array`, `right`: `array` | `array` | `pure` |
| `math.matrix_nullspace_basis_int@1.0.0` | `matrix`: `array` | `object` | `pure` |
| `math.matrix_permanent_int@1.0.0` | `matrix`: `array` | `string` | `pure` |
| `math.matrix_power_int@1.0.0` | `exponent`: `int64`, `matrix`: `array` | `array` | `pure` |
| `math.matrix_rank_int@1.0.0` | `matrix`: `array` | `int64` | `pure` |
| `math.matrix_ridge_regression_int@1.0.0` | `lambda_denominator`: `int64`, `lambda_numerator`: `int64`, `matrix`: `array`, `rhs`: `array` | `object` | `pure` |
| `math.matrix_smith_invariants_int@1.0.0` | `matrix`: `array` | `object` | `pure` |
| `math.matrix_sylvester_solve_int@1.0.0` | `left`: `array`, `rhs`: `array`, `right`: `array` | `object` | `pure` |
| `math.matrix_symmetric_inertia_int@1.0.0` | `matrix`: `array` | `object` | `pure` |
| `math.modular_linear_system_prime_int@1.0.0` | `matrix`: `array`, `prime`: `int64`, `rhs`: `array` | `object` | `pure` |
| `math.multiset_permutation_rank_int@1.0.0` | `sequence`: `array` | `object` | `pure` |
| `math.multiset_permutation_unrank_int@1.0.0` | `multiset`: `array`, `rank`: `string` | `array` | `pure` |
| `math.network_effective_resistance_int@1.0.0` | `edges`: `records`, `node_count`: `int64`, `source`: `int64`, `target`: `int64` | `object` | `pure` |
| `math.number_theoretic_transform_int@1.0.0` | `inverse`: `bool`, `prime`: `int64`, `root`: `int64`, `values`: `array` | `array` | `pure` |
| `math.pade_approximant_int@1.0.0` | `coefficients`: `array`, `denominator_degree`: `int64`, `numerator_degree`: `int64` | `object` | `pure` |
| `math.planar_affine_map_int@1.0.0` | `correspondences`: `records`, `queries`: `records` | `object` | `pure` |
| `math.planar_clip_segment_rectangle_int@1.0.0` | `a`: `object`, `b`: `object`, `rectangle`: `object` | `object` | `pure` |
| `math.planar_closest_pair_int@1.0.0` | `points`: `records` | `object` | `pure` |
| `math.planar_convex_hull_int@1.0.0` | `points`: `records` | `object` | `pure` |
| `math.planar_convex_intersection_area_int@1.0.0` | `left`: `records`, `right`: `records` | `object` | `pure` |
| `math.planar_minimum_area_rectangle_int@1.0.0` | `points`: `records` | `object` | `pure` |
| `math.planar_point_segment_distance_int@1.0.0` | `a`: `object`, `b`: `object`, `point`: `object` | `object` | `pure` |
| `math.planar_polygon_centroid_int@1.0.0` | `points`: `records` | `object` | `pure` |
| `math.planar_polygon_lattice_counts_int@1.0.0` | `points`: `records` | `object` | `pure` |
| `math.planar_rectangle_iou_int@1.0.0` | `left`: `object`, `right`: `object` | `object` | `pure` |
| `math.planar_rectangle_union_area_int@1.0.0` | `rectangles`: `records` | `string` | `pure` |
| `math.planar_segment_distance_int@1.0.0` | `a`: `object`, `b`: `object`, `c`: `object`, `d`: `object` | `object` | `pure` |
| `math.planar_segment_intersection_int@1.0.0` | `a`: `object`, `b`: `object`, `c`: `object`, `d`: `object` | `object` | `pure` |
| `math.planar_simplify_polyline_int@1.0.0` | `points`: `records`, `tolerance_squared`: `int64` | `object` | `pure` |
| `math.planar_triangle_barycentric_int@1.0.0` | `a`: `object`, `b`: `object`, `c`: `object`, `point`: `object` | `object` | `pure` |
| `math.polynomial_bernstein_bounds_int@1.0.0` | `coefficients`: `array` | `object` | `pure` |
| `math.polynomial_chebyshev_coefficients_int@1.0.0` | `coefficients`: `array` | `array` | `pure` |
| `math.polynomial_compose_int@1.0.0` | `inner`: `array`, `outer`: `array` | `array` | `pure` |
| `math.polynomial_deflate_int@1.0.0` | `coefficients`: `array`, `root`: `int64` | `object` | `pure` |
| `math.polynomial_divmod_int@1.0.0` | `dividend`: `array`, `divisor`: `array` | `object` | `pure` |
| `math.polynomial_gcd_int@1.0.0` | `left`: `array`, `right`: `array` | `array` | `pure` |
| `math.polynomial_integral_rational_int@1.0.0` | `coefficients`: `array`, `end`: `object`, `start`: `object` | `object` | `pure` |
| `math.polynomial_real_root_count_int@1.0.0` | `coefficients`: `array`, `lower`: `int64`, `upper`: `int64` | `int64` | `pure` |
| `math.polynomial_resultant_int@1.0.0` | `left`: `array`, `right`: `array` | `string` | `pure` |
| `math.polynomial_root_bisection_int@1.0.0` | `coefficients`: `array`, `iterations`: `int64`, `lower`: `object`, `upper`: `object` | `object` | `pure` |
| `math.polynomial_series_reciprocal_int@1.0.0` | `coefficients`: `array`, `terms`: `int64` | `array` | `pure` |
| `math.polynomial_series_reversion_int@1.0.0` | `coefficients`: `array`, `terms`: `int64` | `array` | `pure` |
| `math.rational_continued_fraction_int@1.0.0` | `denominator`: `int64`, `numerator`: `int64` | `array` | `pure` |
| `math.romberg_integral_samples_int@1.0.0` | `end`: `object`, `samples`: `array`, `start`: `object` | `object` | `pure` |
| `math.set_partition_block_counts_int@1.0.0` | `elements`: `int64` | `array` | `pure` |
| `math.solve_linear_system_int@1.0.0` | `matrix`: `array`, `rhs`: `array` | `object` | `pure` |
| `math.subset_sum_count_int@1.0.0` | `samples`: `array`, `target`: `int64` | `string` | `pure` |
| `math.subset_zeta_transform_int@1.0.0` | `inverse`: `bool`, `values`: `array` | `array` | `pure` |
| `math.walsh_hadamard_transform_int@1.0.0` | `samples`: `array` | `array` | `pure` |
| `math.weighted_spanning_tree_sum_int@1.0.0` | `edges`: `records`, `node_count`: `int64` | `string` | `pure` |
| `metrics.adjust_p_values@1.0.0` | `rows`: `records` | `records` | `pure` |
| `metrics.aligned_batch_padding_int@1.0.0` | `alignment`: `int64`, `batches`: `records` | `records` | `pure` |
| `metrics.apdex_exact_int@1.0.0` | `samples`: `array`, `satisfied_max`: `int64`, `tolerated_max`: `int64` | `object` | `pure` |
| `metrics.audit_assignment_pair_swaps_int@1.0.0` | `assignment`: `array`, `costs`: `array` | `object` | `pure` |
| `metrics.audit_binary_design_aliases_int@1.0.0` | `runs`: `array` | `object` | `pure` |
| `metrics.audit_binary_rule_coverage_int@1.0.0` | `feature_count`: `int64`, `rules`: `records` | `object` | `pure` |
| `metrics.audit_deadline_outcomes_int@1.0.0` | `as_of`: `int64`, `rows`: `records` | `records` | `pure` |
| `metrics.audit_directed_flow_balance_int@1.0.0` | `edges`: `records`, `expected_net_out`: `array` | `records` | `pure` |
| `metrics.audit_directed_latency_triangles_int@1.0.0` | `latencies`: `array` | `object` | `pure` |
| `metrics.audit_finite_queue_area_int@1.0.0` | `windows`: `records` | `records` | `pure` |
| `metrics.audit_histogram_refinement_int@1.0.0` | `coarse`: `records`, `fine`: `records` | `records` | `pure` |
| `metrics.audit_latin_square_balance_int@1.0.0` | `schedule`: `array` | `object` | `pure` |
| `metrics.audit_quantile_crossings_int@1.0.0` | `levels_basis_points`: `array`, `rows`: `records` | `records` | `pure` |
| `metrics.audit_queue_conservation_int@1.0.0` | `rows`: `records` | `records` | `pure` |
| `metrics.audit_replica_failure_scenarios_int@1.0.0` | `node_count`: `int64`, `placements`: `records`, `required`: `array`, `scenarios`: `array` | `records` | `pure` |
| `metrics.audit_sparse_contingency_margins_int@1.0.0` | `cells`: `records`, `column_totals`: `array`, `row_totals`: `array` | `object` | `pure` |
| `metrics.audit_token_bucket_schedule_int@1.0.0` | `capacity`: `int64`, `initial`: `int64`, `refill_per_tick`: `int64`, `rows`: `records`, `start`: `int64` | `records` | `pure` |
| `metrics.audit_two_anchor_clock_residuals_int@1.0.0` | `anchors`: `records`, `samples`: `records` | `records` | `pure` |
| `metrics.audit_weighted_service_prefix_int@1.0.0` | `weights`: `array`, `work`: `records` | `records` | `pure` |
| `metrics.autocovariance_int@1.0.0` | `lags`: `array`, `samples`: `array` | `records` | `pure` |
| `metrics.best_mean_split_sse_int@1.0.0` | `minimum_side`: `int64`, `samples`: `array` | `object` | `pure` |
| `metrics.binary_average_precision_int@1.0.0` | `rows`: `records` | `object` | `pure` |
| `metrics.binary_brier_decomposition_int@1.0.0` | `rows`: `records`, `scale`: `int64` | `object` | `pure` |
| `metrics.binary_probability_calibration_int@1.0.0` | `bins`: `int64`, `rows`: `records`, `scale`: `int64` | `object` | `pure` |
| `metrics.binary_runs_test_exact_int@1.0.0` | `samples`: `array` | `object` | `pure` |
| `metrics.binary_score_auc_int@1.0.0` | `rows`: `records` | `object` | `pure` |
| `metrics.binary_score_curve_int@1.0.0` | `rows`: `records` | `records` | `pure` |
| `metrics.blocked_treatment_effect_int@1.0.0` | `rows`: `records` | `object` | `pure` |
| `metrics.bounded_single_wrap_counter_delta@1.0.0` | `max_increment`: `string`, `rows`: `records`, `width`: `int64` | `records` | `pure` |
| `metrics.bracket_equal_error_threshold_int@1.0.0` | `negatives`: `int64`, `points`: `records`, `positives`: `int64` | `object` | `pure` |
| `metrics.bucket_last_int@1.0.0` | `origin`: `int64`, `samples`: `records`, `through`: `int64`, `width`: `int64` | `records` | `pure` |
| `metrics.bucket_regular_edges_int@1.0.0` | `end`: `int64`, `samples`: `records`, `start`: `int64`, `step`: `int64`, `width`: `int64` | `records` | `pure` |
| `metrics.bucket_regular_int@1.0.0` | `end`: `int64`, `samples`: `records`, `start`: `int64`, `step`: `int64`, `width`: `int64` | `records` | `pure` |
| `metrics.bucket_stats_int@1.0.0` | `origin`: `int64`, `samples`: `records`, `through`: `int64`, `width`: `int64` | `records` | `pure` |
| `metrics.capacity_normalized_jain_exact@1.0.0` | `workers`: `records` | `object` | `pure` |
| `metrics.categorical_total_variation@1.0.0` | `left`: `array`, `right`: `array` | `object` | `pure` |
| `metrics.censored_latency_slo_bounds_int@1.0.0` | `limit`: `int64`, `rows`: `records` | `object` | `pure` |
| `metrics.circular_transport_cost_int@1.0.0` | `period`: `int64`, `rows`: `records` | `object` | `pure` |
| `metrics.classification_class_scores@1.0.0` | `class_count`: `int64`, `rows`: `records` | `records` | `pure` |
| `metrics.classification_confusion@1.0.0` | `classes`: `array`, `rows`: `records` | `object` | `pure` |
| `metrics.cluster_robust_mean_variance_int@1.0.0` | `rows`: `records` | `object` | `pure` |
| `metrics.cmh_score_statistic_int@1.0.0` | `strata`: `records` | `object` | `pure` |
| `metrics.cochran_q_statistic_int@1.0.0` | `blocks`: `array` | `object` | `pure` |
| `metrics.cohen_kappa_int@1.0.0` | `class_count`: `int64`, `rows`: `records` | `object` | `pure` |
| `metrics.cohort_activity_bounds_int@1.0.0` | `cohort`: `records`, `max_age`: `int64` | `records` | `pure` |
| `metrics.compare_aligned_lags_int@1.0.0` | `lags`: `array`, `left`: `records`, `right`: `records` | `records` | `pure` |
| `metrics.compare_empirical_int@1.0.0` | `left`: `array`, `right`: `array` | `object` | `pure` |
| `metrics.competing_risk_incidence_int@1.0.0` | `cause_count`: `int64`, `observations`: `records` | `records` | `pure` |
| `metrics.concordance_correlation_int@1.0.0` | `rows`: `records` | `object` | `pure` |
| `metrics.contingency_association_int@1.0.0` | `cells`: `records`, `column_count`: `int64`, `row_count`: `int64` | `object` | `pure` |
| `metrics.count_weighted_quorum_pivotal_coalitions_int@1.0.0` | `threshold`: `int64`, `weights`: `array` | `records` | `pure` |
| `metrics.counter_intervals_int@1.0.0` | `max_gap`: `int64`, `samples`: `records` | `records` | `pure` |
| `metrics.covariance_int@1.0.0` | `mode`: `string`, `rows`: `records`, `x`: `string`, `y`: `string` | `object` | `pure` |
| `metrics.cross_event_lag_histogram_int@1.0.0` | `boundaries`: `array`, `left`: `array`, `right`: `array` | `object` | `pure` |
| `metrics.cumulative_histogram_delta_int@1.0.0` | `rows`: `records` | `records` | `pure` |
| `metrics.cusum_first_signal_int@1.0.0` | `allowance`: `int64`, `samples`: `records`, `target`: `int64`, `threshold`: `int64` | `object` | `pure` |
| `metrics.decompose_latency_stages_int@1.0.0` | `ticks`: `array` | `records` | `pure` |
| `metrics.decompose_rate_shift_share_int@1.0.0` | `strata`: `records` | `object` | `pure` |
| `metrics.decompose_replicate_sse_int@1.0.0` | `groups`: `records` | `object` | `pure` |
| `metrics.deltas@1.0.0` | `samples`: `array` | `array` | `pure` |
| `metrics.difference_in_differences_int@1.0.0` | `rows`: `records` | `object` | `pure` |
| `metrics.discrete_convexity_witness_int@1.0.0` | `points`: `records` | `records` | `pure` |
| `metrics.drawdown_episodes_int@1.0.0` | `samples`: `array` | `records` | `pure` |
| `metrics.durbin_watson_int@1.0.0` | `samples`: `array` | `object` | `pure` |
| `metrics.empirical_service_envelope_int@1.0.0` | `service`: `array` | `records` | `pure` |
| `metrics.energy_distance_squared_int@1.0.0` | `left`: `array`, `right`: `array` | `object` | `pure` |
| `metrics.ensemble_crps_int@1.0.0` | `rows`: `records` | `object` | `pure` |
| `metrics.ensemble_rank_tie_histogram_int@1.0.0` | `cases`: `records` | `object` | `pure` |
| `metrics.factorial_two_level_effects_int@1.0.0` | `rows`: `records` | `object` | `pure` |
| `metrics.fisher_exact_2x2@1.0.0` | `table`: `object` | `object` | `pure` |
| `metrics.fresh_value_band_runs_int@1.0.0` | `end`: `int64`, `high`: `int64`, `low`: `int64`, `max_age`: `int64`, `samples`: `records`, `start`: `int64` | `records` | `pure` |
| `metrics.freshness_profile_int@1.0.0` | `end`: `int64`, `max_age`: `int64`, `samples`: `records`, `start`: `int64` | `records` | `pure` |
| `metrics.freshness_summary@1.0.0` | `end`: `int64`, `max_age`: `int64`, `samples`: `records`, `start`: `int64` | `object` | `pure` |
| `metrics.friedman_rank_statistic_int@1.0.0` | `blocks`: `array` | `object` | `pure` |
| `metrics.gini_mean_difference_int@1.0.0` | `samples`: `array` | `object` | `pure` |
| `metrics.grouped_residual_decomposition_int@1.0.0` | `rows`: `records` | `object` | `pure` |
| `metrics.haar_multiscale_energy_int@1.0.0` | `samples`: `array` | `object` | `pure` |
| `metrics.harrell_survival_concordance_int@1.0.0` | `observations`: `records` | `object` | `pure` |
| `metrics.histogram@1.0.0` | `bounds`: `array`, `samples`: `array` | `object` | `pure` |
| `metrics.histogram_threshold_bounds_int@1.0.0` | `buckets`: `records`, `threshold`: `int64` | `object` | `pure` |
| `metrics.hodges_lehmann_shift_int@1.0.0` | `left`: `array`, `right`: `array` | `object` | `pure` |
| `metrics.hysteresis_events_int@1.0.0` | `enter_count`: `int64`, `enter_threshold`: `int64`, `exit_count`: `int64`, `exit_threshold`: `int64`, `max_interval`: `int64`, `samples`: `records` | `records` | `pure` |
| `metrics.importance_weight_support_exact@1.0.0` | `weights`: `array` | `object` | `pure` |
| `metrics.interval_forecast_score_int@1.0.0` | `alpha`: `int64`, `rows`: `records`, `scale`: `int64` | `object` | `pure` |
| `metrics.interval_krippendorff_alpha_int@1.0.0` | `units`: `records` | `object` | `pure` |
| `metrics.interval_linear_objective_bounds_int@1.0.0` | `terms`: `records` | `object` | `pure` |
| `metrics.interval_mean_identification_bounds_int@1.0.0` | `rows`: `records` | `object` | `pure` |
| `metrics.intraclass_absolute_agreement_int@1.0.0` | `ratings`: `array` | `object` | `pure` |
| `metrics.inverse_probability_weighted_effect_int@1.0.0` | `rows`: `records` | `object` | `pure` |
| `metrics.jackknife_ratio_of_sums_int@1.0.0` | `rows`: `records` | `object` | `pure` |
| `metrics.kaplan_meier_int@1.0.0` | `observations`: `records` | `records` | `pure` |
| `metrics.kendall_concordance_int@1.0.0` | `ratings`: `array` | `object` | `pure` |
| `metrics.ks_two_sample_exact_int@1.0.0` | `left`: `array`, `right`: `array` | `object` | `pure` |
| `metrics.lagged_state_transition_matrix_int@1.0.0` | `lag`: `int64`, `samples`: `array`, `state_count`: `int64` | `object` | `pure` |
| `metrics.leave_one_group_weighted_mean_int@1.0.0` | `groups`: `records` | `object` | `pure` |
| `metrics.leave_one_out_linear_prediction_int@1.0.0` | `rows`: `records` | `object` | `pure` |
| `metrics.leave_one_source_consensus_int@1.0.0` | `votes`: `array` | `object` | `pure` |
| `metrics.linear_fit_int@1.0.0` | `rows`: `records`, `x`: `string`, `y`: `string` | `object` | `pure` |
| `metrics.linear_integral_rational_int@1.0.0` | `end`: `int64`, `max_gap`: `int64`, `samples`: `records`, `start`: `int64` | `object` | `pure` |
| `metrics.linear_resample_rational_int@1.0.0` | `max_gap`: `int64`, `samples`: `records`, `times`: `array` | `records` | `pure` |
| `metrics.ljung_box_statistic_int@1.0.0` | `max_lag`: `int64`, `samples`: `array` | `object` | `pure` |
| `metrics.lorenz_concentration_curve_int@1.0.0` | `loads`: `array` | `records` | `pure` |
| `metrics.mahalanobis_squared_int@1.0.0` | `query`: `array`, `samples`: `array` | `object` | `pure` |
| `metrics.mann_whitney_exact_int@1.0.0` | `left`: `array`, `right`: `array` | `object` | `pure` |
| `metrics.mantel_haenszel_odds_ratio_int@1.0.0` | `strata`: `records` | `object` | `pure` |
| `metrics.marginal_union_intersection_bounds_int@1.0.0` | `marginal_basis_points`: `array` | `object` | `pure` |
| `metrics.max_drop_int@1.0.0` | `samples`: `array` | `object` | `pure` |
| `metrics.mean_absolute_scaled_error_int@1.0.0` | `lag`: `int64`, `rows`: `records`, `training`: `array` | `object` | `pure` |
| `metrics.mean_reciprocal_rank@1.0.0` | `ranks`: `array` | `object` | `pure` |
| `metrics.minimal_failure_witness_sets@1.0.0` | `sets`: `array` | `records` | `pure` |
| `metrics.missing_stratum_standardized_rate_bounds_int@1.0.0` | `strata`: `records` | `object` | `pure` |
| `metrics.multiclass_brier_int@1.0.0` | `class_count`: `int64`, `rows`: `records`, `scale`: `int64` | `object` | `pure` |
| `metrics.multiclass_matthews_squared_int@1.0.0` | `class_count`: `int64`, `rows`: `records` | `object` | `pure` |
| `metrics.nearest_rank_delete_one_sensitivity_int@1.0.0` | `denominator`: `int64`, `numerator`: `int64`, `values`: `array` | `object` | `pure` |
| `metrics.nelson_aalen_hazard_int@1.0.0` | `observations`: `records` | `records` | `pure` |
| `metrics.nested_trace_exclusive_ticks_int@1.0.0` | `events`: `records` | `records` | `pure` |
| `metrics.nominal_alpha_int@1.0.0` | `class_count`: `int64`, `units`: `records` | `object` | `pure` |
| `metrics.offline_optimal_cache_misses@1.0.0` | `accesses`: `array`, `capacity`: `int64` | `object` | `pure` |
| `metrics.offline_penalty_optimal_cache_int@1.0.0` | `capacity`: `int64`, `penalties`: `array`, `requests`: `array` | `object` | `pure` |
| `metrics.ordinal_pattern_distribution_int@1.0.0` | `samples`: `array`, `window`: `int64` | `records` | `pure` |
| `metrics.overlapping_allan_variance_int@1.0.0` | `block_size`: `int64`, `samples`: `array` | `object` | `pure` |
| `metrics.paired_binary_contrast_bounds@1.0.0` | `pairs`: `records` | `object` | `pure` |
| `metrics.paired_classification_transitions@1.0.0` | `classes`: `array`, `rows`: `records`, `witness_limit`: `int64` | `object` | `pure` |
| `metrics.paired_error_int@1.0.0` | `actual`: `string`, `expected`: `string`, `rows`: `records`, `tolerance`: `int64` | `object` | `pure` |
| `metrics.paired_interval_median_bounds_int@1.0.0` | `pairs`: `records` | `object` | `pure` |
| `metrics.paired_order_agreement_int@1.0.0` | `rows`: `records` | `object` | `pure` |
| `metrics.paired_resample_effect_int@1.0.0` | `draws`: `array`, `rows`: `records` | `object` | `pure` |
| `metrics.paired_sign_test_int@1.0.0` | `rows`: `records` | `object` | `pure` |
| `metrics.paired_swap_test_int@1.0.0` | `rows`: `records` | `object` | `pure` |
| `metrics.parallel_scaling_profile_int@1.0.0` | `rows`: `records`, `serial_ticks`: `int64` | `records` | `pure` |
| `metrics.partial_pearson_squared_int@1.0.0` | `rows`: `records` | `object` | `pure` |
| `metrics.pearson_permutation_exact_int@1.0.0` | `rows`: `records` | `object` | `pure` |
| `metrics.pearson_r_squared_int@1.0.0` | `rows`: `records` | `object` | `pure` |
| `metrics.percentile_nearest_rank@1.0.0` | `percentile`: `int64`, `samples`: `array` | `int64` | `pure` |
| `metrics.permutation_mean_difference_int@1.0.0` | `left`: `array`, `right`: `array` | `object` | `pure` |
| `metrics.pool_windows@1.0.0` | `windows`: `records` | `array` | `pure` |
| `metrics.prometheus_text_samples@1.0.0` | `text`: `string` | `records` | `pure` |
| `metrics.quadratic_weighted_kappa_int@1.0.0` | `class_count`: `int64`, `rows`: `records` | `object` | `pure` |
| `metrics.quantile_forecast_consistency_int@1.0.0` | `quantiles`: `array`, `rows`: `records`, `scale`: `int64` | `object` | `pure` |
| `metrics.quantile_loss_int@1.0.0` | `quantile`: `int64`, `rows`: `records`, `scale`: `int64` | `object` | `pure` |
| `metrics.rank_bucket_bounds_int@1.0.0` | `buckets`: `records`, `rank`: `int64` | `object` | `pure` |
| `metrics.rank_prefix_overlap@1.0.0` | `depth`: `int64`, `left`: `array`, `persistence`: `int64`, `right`: `array`, `scale`: `int64` | `object` | `pure` |
| `metrics.reconcile_partitioned_sli_int@1.0.0` | `reported_failed`: `int64`, `reported_total`: `int64`, `rows`: `records` | `object` | `pure` |
| `metrics.reference_reuse_distance_int@1.0.0` | `references`: `array` | `records` | `pure` |
| `metrics.regression_discontinuity_local_linear_int@1.0.0` | `bandwidth`: `int64`, `rows`: `records`, `threshold`: `int64` | `object` | `pure` |
| `metrics.replay_capacity_leases_int@1.0.0` | `capacity`: `int64`, `events`: `records` | `records` | `pure` |
| `metrics.replay_lru_cache@1.0.0` | `accesses`: `array`, `capacity`: `int64` | `records` | `pure` |
| `metrics.replay_reflected_queue_int@1.0.0` | `initial`: `int64`, `rows`: `records` | `records` | `pure` |
| `metrics.request_error_budget_exact@1.0.0` | `failed`: `int64`, `target_basis_points`: `int64`, `total`: `int64` | `object` | `pure` |
| `metrics.restricted_mean_survival_int@1.0.0` | `horizon`: `int64`, `observations`: `records` | `object` | `pure` |
| `metrics.retry_amplification_exact@1.0.0` | `attempts`: `array` | `object` | `pure` |
| `metrics.robust_spread_int@1.0.0` | `samples`: `array` | `object` | `pure` |
| `metrics.rolling_beta_int@1.0.0` | `rows`: `records`, `window`: `int64` | `records` | `pure` |
| `metrics.rolling_extrema_int@1.0.0` | `samples`: `array`, `size`: `int64` | `records` | `pure` |
| `metrics.rolling_median_int@1.0.0` | `samples`: `array`, `window`: `int64` | `records` | `pure` |
| `metrics.rolling_ordinal_slope_int@1.0.0` | `samples`: `array`, `window`: `int64` | `records` | `pure` |
| `metrics.rolling_sum@1.0.0` | `samples`: `array`, `size`: `int64` | `array` | `pure` |
| `metrics.sample_template_match_counts_int@1.0.0` | `samples`: `array`, `template_size`: `int64`, `tolerance`: `int64` | `object` | `pure` |
| `metrics.shortest_rate_violation_int@1.0.0` | `failure_ceiling_basis_points`: `int64`, `minimum_rows`: `int64`, `rows`: `records` | `object` | `pure` |
| `metrics.simulate_priority_service_int@1.0.0` | `jobs`: `records` | `records` | `pure` |
| `metrics.spearman_rank_squared_int@1.0.0` | `rows`: `records` | `object` | `pure` |
| `metrics.squared_error_skill_int@1.0.0` | `rows`: `records` | `object` | `pure` |
| `metrics.standardized_mean_difference_squared_int@1.0.0` | `left`: `array`, `right`: `array` | `object` | `pure` |
| `metrics.step_integral_int@1.0.0` | `end`: `int64`, `samples`: `records`, `start`: `int64` | `int64` | `pure` |
| `metrics.step_resample_int@1.0.0` | `samples`: `records`, `times`: `array` | `records` | `pure` |
| `metrics.symmetric_absolute_percentage_error_int@1.0.0` | `rows`: `records` | `object` | `pure` |
| `metrics.theil_sen_slope_int@1.0.0` | `rows`: `records`, `x`: `string`, `y`: `string` | `object` | `pure` |
| `metrics.threshold_count@1.0.0` | `samples`: `array`, `threshold`: `int64` | `object` | `pure` |
| `metrics.time_weighted_quantiles_int@1.0.0` | `end`: `int64`, `max_age`: `int64`, `percentiles`: `array`, `samples`: `records`, `start`: `int64` | `object` | `pure` |
| `metrics.top_k_tie_exposure_bounds_int@1.0.0` | `k`: `int64`, `rows`: `records` | `object` | `pure` |
| `metrics.trailing_time_stats_int@1.0.0` | `samples`: `records`, `width`: `int64` | `records` | `pure` |
| `metrics.transit_variation_int@1.0.0` | `rows`: `records` | `records` | `pure` |
| `metrics.trimmed_winsorized_mean_int@1.0.0` | `samples`: `array`, `trim`: `int64` | `object` | `pure` |
| `metrics.tukey_fences_int@1.0.0` | `multiplier`: `int64`, `samples`: `array`, `scale`: `int64` | `object` | `pure` |
| `metrics.two_cause_cumulative_incidence_int@1.0.0` | `observations`: `records` | `records` | `pure` |
| `metrics.two_group_logrank_statistic_int@1.0.0` | `observations`: `records` | `object` | `pure` |
| `metrics.two_period_crossover_contrasts_int@1.0.0` | `rows`: `records` | `object` | `pure` |
| `metrics.uncertain_time_precedence_int@1.0.0` | `windows`: `records` | `records` | `pure` |
| `metrics.violation_runs@1.0.0` | `samples`: `array`, `threshold`: `int64` | `records` | `pure` |
| `metrics.weighted_concurrency_duration_histogram_int@1.0.0` | `intervals`: `records` | `records` | `pure` |
| `metrics.weighted_moments_int@1.0.0` | `rows`: `records` | `object` | `pure` |
| `metrics.weighted_quantile_int@1.0.0` | `percentile`: `int64`, `samples`: `records` | `int64` | `pure` |
| `metrics.weighted_rank_int@1.0.0` | `queries`: `array`, `samples`: `records` | `records` | `pure` |
| `metrics.wilcoxon_signed_rank_exact_int@1.0.0` | `rows`: `records` | `object` | `pure` |
| `metrics.window_percentiles@1.0.0` | `percentile`: `int64`, `windows`: `records` | `records` | `pure` |
| `money.add@1.0.0` | `left`: `money`, `right`: `money` | `money` | `pure` |
| `money.allocate@1.0.0` | `amount`: `money`, `weights`: `array` | `records` | `pure` |
| `money.compare@1.0.0` | `left`: `money`, `right`: `money` | `int64` | `pure` |
| `money.multiply@1.0.0` | `amount`: `money`, `factor`: `int64` | `money` | `pure` |
| `money.scale@1.0.0` | `amount`: `money`, `denominator`: `int64`, `numerator`: `int64`, `rounding`: `string` | `money` | `pure` |
| `money.subtract@1.0.0` | `left`: `money`, `right`: `money` | `money` | `pure` |
| `money.sum@1.0.0` | `amounts`: `array`, `currency`: `string` | `money` | `pure` |
| `money.totals_by_currency@1.0.0` | `amounts`: `array` | `records` | `pure` |
| `monitor.alerts@1.0.0` | `field`: `string`, `limit`: `int64`, `rows`: `records` | `records` | `pure` |
| `monitor.changes@1.0.0` | `field`: `string`, `rows`: `records`, `terminal`: `string` | `records` | `pure` |
| `monitor.crossed@1.0.0` | `base`: `int64`, `current`: `int64`, `threshold`: `int64` | `bool` | `pure` |
| `number.round_scaled@1.0.0` | `max_abs`: `int64`, `scale`: `int64`, `text`: `string` | `int64` | `pure` |
| `object.conditional_field@1.0.0` | `condition`: `bool`, `field`: `string`, `value`: `object` | `object` | `pure` |
| `object.get_array@1.0.0` | `field`: `string`, `object`: `object` | `array` | `pure` |
| `object.get_bool@1.0.0` | `field`: `string`, `object`: `object` | `bool` | `pure` |
| `object.get_int64@1.0.0` | `field`: `string`, `object`: `object` | `int64` | `pure` |
| `object.get_money@1.0.0` | `field`: `string`, `object`: `object` | `money` | `pure` |
| `object.get_object@1.0.0` | `field`: `string`, `object`: `object` | `object` | `pure` |
| `object.get_records@1.0.0` | `field`: `string`, `object`: `object` | `records` | `pure` |
| `object.get_string@1.0.0` | `field`: `string`, `object`: `object` | `string` | `pure` |
| `object.keys@1.0.0` | `object`: `object` | `array` | `pure` |
| `object.merge_disjoint@1.0.0` | `left`: `object`, `right`: `object` | `object` | `pure` |
| `object.remove@1.0.0` | `fields`: `array`, `object`: `object` | `object` | `pure` |
| `object.set_array@1.0.0` | `field`: `string`, `object`: `object`, `value`: `array` | `object` | `pure` |
| `object.set_bool@1.0.0` | `field`: `string`, `object`: `object`, `value`: `bool` | `object` | `pure` |
| `object.set_int64@1.0.0` | `field`: `string`, `object`: `object`, `value`: `int64` | `object` | `pure` |
| `object.set_money@1.0.0` | `field`: `string`, `object`: `object`, `value`: `money` | `object` | `pure` |
| `object.set_null@1.0.0` | `field`: `string`, `object`: `object`, `value`: `null` | `object` | `pure` |
| `object.set_object@1.0.0` | `field`: `string`, `object`: `object`, `value`: `object` | `object` | `pure` |
| `object.set_records@1.0.0` | `field`: `string`, `object`: `object`, `value`: `records` | `object` | `pure` |
| `object.set_string@1.0.0` | `field`: `string`, `object`: `object`, `value`: `string` | `object` | `pure` |
| `odf.direct_text_paragraphs@1.0.0` | `text`: `string` | `records` | `pure` |
| `openapi.audit_declared_request_media@1.0.0` | `body_present`: `bool`, `content_type`: `array`, `method`: `string`, `path`: `string`, `text`: `string` | `object` | `pure` |
| `openapi.audit_declared_required_response_headers@1.0.0` | `method`: `string`, `observed_names`: `array`, `path`: `string`, `status_selector`: `string`, `text`: `string` | `object` | `pure` |
| `openapi.audit_saved_discriminator_mapping@1.0.0` | `name`: `string`, `text`: `string` | `object` | `pure` |
| `openapi.audit_saved_operation_observations@1.0.0` | `rows`: `records`, `text`: `string` | `records` | `pure` |
| `openapi.audit_saved_response_media_profile@1.0.0` | `body_present`: `bool`, `content_type`: `array`, `method`: `string`, `path`: `string`, `status`: `int64`, `text`: `string` | `object` | `pure` |
| `openapi.audit_saved_scalar_response_header_inputs@1.0.0` | `method`: `string`, `observations`: `records`, `path`: `string`, `status_selector`: `string`, `text`: `string` | `object` | `pure` |
| `openapi.bind_declared_path_segments@1.0.0` | `parameters`: `object`, `template`: `string` | `string` | `pure` |
| `openapi.bind_saved_form_scalar_inputs@1.0.0` | `body`: `string`, `method`: `string`, `path`: `string`, `text`: `string` | `object` | `pure` |
| `openapi.bind_saved_json_request_body@1.0.0` | `body`: `string`, `method`: `string`, `path`: `string`, `text`: `string` | `object` | `pure` |
| `openapi.bind_saved_json_response_body@1.0.0` | `body`: `string`, `method`: `string`, `path`: `string`, `status`: `int64`, `text`: `string` | `object` | `pure` |
| `openapi.bind_saved_scalar_path_inputs@1.0.0` | `method`: `string`, `saved_path`: `string`, `template`: `string`, `text`: `string` | `object` | `pure` |
| `openapi.bind_saved_scalar_query_inputs@1.0.0` | `method`: `string`, `path`: `string`, `query`: `string`, `text`: `string` | `object` | `pure` |
| `openapi.compare_declared_operations@1.0.0` | `after`: `string`, `before`: `string` | `object` | `pure` |
| `openapi.compare_declared_request_media_profiles@1.0.0` | `after`: `string`, `before`: `string`, `method`: `string`, `path`: `string` | `object` | `pure` |
| `openapi.compare_scalar_query_contracts@1.0.0` | `after`: `records`, `before`: `records` | `object` | `pure` |
| `openapi.compile_closed_scalar_body_rule@1.0.0` | `body`: `string`, `method`: `string`, `path`: `string`, `text`: `string` | `object` | `pure` |
| `openapi.compile_saved_response_header_rules@1.0.0` | `method`: `string`, `path`: `string`, `status_selector`: `string`, `text`: `string` | `records` | `pure` |
| `openapi.compile_saved_scalar_query_rule@1.0.0` | `method`: `string`, `path`: `string`, `text`: `string` | `object` | `pure` |
| `openapi.match_saved_path_segments@1.0.0` | `path`: `string`, `template`: `string` | `object` | `pure` |
| `openapi.operations@1.0.0` | `text`: `string` | `records` | `pure` |
| `openapi.prepare_local_request_record@1.0.0` | `method`: `string`, `path_values`: `object`, `query_values`: `object`, `template`: `string`, `text`: `string` | `object` | `pure` |
| `openapi.prepare_saved_scalar_query@1.0.0` | `method`: `string`, `path`: `string`, `text`: `string`, `values`: `object` | `string` | `pure` |
| `openapi.project_declared_form_fields@1.0.0` | `method`: `string`, `path`: `string`, `text`: `string` | `records` | `pure` |
| `openapi.project_declared_operation_links@1.0.0` | `method`: `string`, `path`: `string`, `status_selector`: `string`, `text`: `string` | `records` | `pure` |
| `openapi.project_declared_parameter_requirements@1.0.0` | `method`: `string`, `path`: `string`, `text`: `string` | `records` | `pure` |
| `openapi.project_declared_request_media@1.0.0` | `method`: `string`, `path`: `string`, `text`: `string` | `object` | `pure` |
| `openapi.project_declared_response_headers@1.0.0` | `method`: `string`, `path`: `string`, `status_selector`: `string`, `text`: `string` | `records` | `pure` |
| `openapi.project_declared_response_media@1.0.0` | `method`: `string`, `path`: `string`, `status_selector`: `string`, `text`: `string` | `object` | `pure` |
| `openapi.project_declared_response_statuses@1.0.0` | `method`: `string`, `path`: `string`, `text`: `string` | `records` | `pure` |
| `openapi.project_declared_server_template_variables@1.0.0` | `text`: `string` | `records` | `pure` |
| `openapi.project_response_header_matrix@1.0.0` | `method`: `string`, `path`: `string`, `text`: `string` | `records` | `pure` |
| `openapi.project_response_status_intervals@1.0.0` | `method`: `string`, `path`: `string`, `text`: `string` | `records` | `pure` |
| `openapi.project_saved_dependent_required_edges@1.0.0` | `name`: `string`, `text`: `string` | `records` | `pure` |
| `openapi.project_saved_operation_tags@1.0.0` | `method`: `string`, `path`: `string`, `text`: `string` | `records` | `pure` |
| `openapi.project_saved_schema_composition@1.0.0` | `name`: `string`, `text`: `string` | `records` | `pure` |
| `openapi.project_saved_security_requirement_shape@1.0.0` | `method`: `string`, `path`: `string`, `text`: `string` | `object` | `pure` |
| `openapi.resolve_declared_status_selector@1.0.0` | `method`: `string`, `path`: `string`, `status`: `int64`, `text`: `string` | `object` | `pure` |
| `openapi.select_operation@1.0.0` | `method`: `string`, `path`: `string`, `text`: `string` | `object` | `pure` |
| `opml.subscriptions@1.0.0` | `text`: `string` | `records` | `pure` |
| `optimization.balanced_partition_int@1.0.0` | `samples`: `array` | `object` | `pure` |
| `optimization.bottleneck_perfect_assignment_int@1.0.0` | `matrix`: `array` | `object` | `pure` |
| `optimization.bounded_linear_program_int@1.0.0` | `constraints`: `records`, `lower`: `array`, `maximize`: `bool`, `objective`: `array`, `upper`: `array` | `object` | `pure` |
| `optimization.bounded_quadratic_allocation_int@1.0.0` | `rows`: `records`, `target`: `int64` | `object` | `pure` |
| `optimization.capped_integer_max_min_shares_int@1.0.0` | `budget`: `int64`, `demands`: `array` | `records` | `pure` |
| `optimization.cluster_1d_k_median_int@1.0.0` | `cluster_count`: `int64`, `samples`: `array` | `object` | `pure` |
| `optimization.count_dag_complete_orders@1.0.0` | `arcs`: `records`, `node_count`: `int64` | `object` | `pure` |
| `optimization.directed_capacity_bottleneck_route_int@1.0.0` | `arcs`: `records`, `node_count`: `int64`, `source`: `int64`, `target`: `int64` | `object` | `pure` |
| `optimization.first_fit_two_resource_bins_int@1.0.0` | `capacity_a`: `int64`, `capacity_b`: `int64`, `items`: `records` | `records` | `pure` |
| `optimization.huffman_code_lengths_int@1.0.0` | `weights`: `array` | `object` | `pure` |
| `optimization.isotonic_regression_int@1.0.0` | `rows`: `records` | `object` | `pure` |
| `optimization.knapsack_01_int@1.0.0` | `capacity`: `int64`, `rows`: `records` | `object` | `pure` |
| `optimization.layout_aligned_power_of_two_blocks_int@1.0.0` | `base`: `int64`, `sizes`: `array` | `object` | `pure` |
| `optimization.maximum_bipartite_matching_int@1.0.0` | `edges`: `records`, `left_count`: `int64`, `right_count`: `int64` | `object` | `pure` |
| `optimization.maximum_bounded_subarray_int@1.0.0` | `max_length`: `int64`, `min_length`: `int64`, `samples`: `array` | `object` | `pure` |
| `optimization.maximum_disjoint_pairs_under_sum_int@1.0.0` | `limit`: `int64`, `values`: `array` | `records` | `pure` |
| `optimization.maximum_fixed_cardinality_tree_pruning_int@1.0.0` | `count`: `int64`, `nodes`: `records` | `object` | `pure` |
| `optimization.maximum_interval_slot_matching_int@1.0.0` | `requests`: `records`, `slots`: `records` | `object` | `pure` |
| `optimization.maximum_series_reliability_budget_int@1.0.0` | `budget`: `int64`, `groups`: `records` | `object` | `pure` |
| `optimization.maximum_signed_grid_rectangle_int@1.0.0` | `grid`: `array` | `object` | `pure` |
| `optimization.maximum_true_grid_rectangle@1.0.0` | `grid`: `array` | `object` | `pure` |
| `optimization.maximum_weight_clique_int@1.0.0` | `edges`: `records`, `weights`: `array` | `object` | `pure` |
| `optimization.maximum_weight_cut_int@1.0.0` | `edges`: `records`, `node_count`: `int64` | `object` | `pure` |
| `optimization.maximum_weight_independent_path_int@1.0.0` | `weights`: `array` | `object` | `pure` |
| `optimization.minimax_contiguous_partition_int@1.0.0` | `partition_count`: `int64`, `samples`: `array` | `object` | `pure` |
| `optimization.minimax_regret_choice_int@1.0.0` | `costs`: `array` | `object` | `pure` |
| `optimization.minimize_cyclic_aggregate_peak_int@1.0.0` | `base`: `array`, `shifted`: `array` | `object` | `pure` |
| `optimization.minimum_adjacent_merge_cost_int@1.0.0` | `weights`: `array` | `object` | `pure` |
| `optimization.minimum_binary_probe_depth@1.0.0` | `signatures`: `array` | `object` | `pure` |
| `optimization.minimum_coin_change_int@1.0.0` | `denominations`: `array`, `target`: `int64` | `object` | `pure` |
| `optimization.minimum_cost_assignment_int@1.0.0` | `costs`: `array` | `object` | `pure` |
| `optimization.minimum_cost_interval_cover_int@1.0.0` | `end`: `int64`, `rows`: `records`, `start`: `int64` | `object` | `pure` |
| `optimization.minimum_cost_inventory_plan_int@1.0.0` | `capacity`: `int64`, `initial_stock`: `int64`, `periods`: `records`, `terminal_stock`: `int64` | `object` | `pure` |
| `optimization.minimum_cost_multicover_int@1.0.0` | `requirements`: `array`, `sets`: `records` | `object` | `pure` |
| `optimization.minimum_cost_sequence_labeling_int@1.0.0` | `emission_costs`: `array`, `initial_costs`: `array`, `terminal_costs`: `array`, `transition_costs`: `array` | `object` | `pure` |
| `optimization.minimum_cost_transport_int@1.0.0` | `costs`: `array`, `demand`: `array`, `supply`: `array` | `object` | `pure` |
| `optimization.minimum_dag_live_output_peak_int@1.0.0` | `arcs`: `records`, `sizes`: `array` | `object` | `pure` |
| `optimization.minimum_dag_path_cover@1.0.0` | `edges`: `records`, `node_count`: `int64` | `object` | `pure` |
| `optimization.minimum_directional_changeover_order_int@1.0.0` | `costs`: `array` | `object` | `pure` |
| `optimization.minimum_feedback_vertex_set_int@1.0.0` | `edges`: `records`, `weights`: `array` | `object` | `pure` |
| `optimization.minimum_graph_coloring_int@1.0.0` | `edges`: `records`, `node_count`: `int64` | `object` | `pure` |
| `optimization.minimum_identical_machine_makespan_int@1.0.0` | `durations`: `array`, `machines`: `int64` | `object` | `pure` |
| `optimization.minimum_initial_stock_order_int@1.0.0` | `actions`: `records` | `object` | `pure` |
| `optimization.minimum_interval_stabbing_int@1.0.0` | `rows`: `records` | `object` | `pure` |
| `optimization.minimum_kemeny_disagreements_int@1.0.0` | `ballots`: `array`, `candidate_count`: `int64` | `object` | `pure` |
| `optimization.minimum_late_jobs_int@1.0.0` | `jobs`: `records` | `object` | `pure` |
| `optimization.minimum_matrix_chain_scalar_work_int@1.0.0` | `dimensions`: `array` | `object` | `pure` |
| `optimization.minimum_refuel_stops_int@1.0.0` | `initial`: `int64`, `stations`: `records`, `target`: `int64` | `object` | `pure` |
| `optimization.minimum_rooted_arborescence_int@1.0.0` | `arcs`: `records`, `node_count`: `int64`, `root`: `int64` | `object` | `pure` |
| `optimization.minimum_set_cover_int@1.0.0` | `rows`: `records`, `universe_count`: `int64` | `object` | `pure` |
| `optimization.minimum_tree_k_center_radius_hops@1.0.0` | `count`: `int64`, `parents`: `array` | `object` | `pure` |
| `optimization.minimum_weight_dominating_path_int@1.0.0` | `weights`: `array` | `object` | `pure` |
| `optimization.minimum_weight_vertex_cover_tree_int@1.0.0` | `edges`: `records`, `weights`: `array` | `object` | `pure` |
| `optimization.minimum_weighted_restart_work_int@1.0.0` | `checkpoints`: `int64`, `steps`: `records` | `object` | `pure` |
| `optimization.minimum_weighted_tardiness_int@1.0.0` | `jobs`: `records` | `object` | `pure` |
| `optimization.multiple_choice_budget_int@1.0.0` | `budget`: `int64`, `groups`: `records` | `object` | `pure` |
| `optimization.optimal_search_tree_int@1.0.0` | `frequencies`: `array` | `object` | `pure` |
| `optimization.permutation_minimum_swaps_int@1.0.0` | `order`: `array` | `records` | `pure` |
| `optimization.preemptive_deadline_feasibility_int@1.0.0` | `jobs`: `records` | `object` | `pure` |
| `optimization.replay_blocked_tandem_int@1.0.0` | `durations`: `array` | `records` | `pure` |
| `optimization.segment_least_absolute_deviation_int@1.0.0` | `samples`: `array`, `segment_count`: `int64` | `object` | `pure` |
| `optimization.segment_least_squares_int@1.0.0` | `samples`: `array`, `segment_count`: `int64` | `object` | `pure` |
| `optimization.simplex_projection_int@1.0.0` | `samples`: `array`, `target`: `int64` | `object` | `pure` |
| `optimization.solve_difference_constraints_int@1.0.0` | `constraints`: `records`, `variable_count`: `int64` | `object` | `pure` |
| `optimization.stable_ordinal_preferences@1.0.0` | `left`: `array`, `right`: `array` | `records` | `pure` |
| `optimization.synthetic_control_grid_int@1.0.0` | `donors`: `array`, `grid_total`: `int64`, `pre_count`: `int64`, `targets`: `array` | `object` | `pure` |
| `optimization.true_grid_regions@1.0.0` | `grid`: `array` | `records` | `pure` |
| `optimization.two_stage_flow_shop_int@1.0.0` | `jobs`: `records` | `object` | `pure` |
| `optimization.weighted_completion_order_int@1.0.0` | `jobs`: `records` | `object` | `pure` |
| `optimization.weighted_interval_schedule_int@1.0.0` | `rows`: `records` | `object` | `pure` |
| `parcel.billable_weight_g@1.0.0` | `actual_g`: `int64`, `increment_g`: `int64`, `minimum_g`: `int64`, `rounding`: `string`, `volumetric_g`: `int64` | `int64` | `pure` |
| `parcel.dimension_check_mm@1.0.0` | `height_mm`: `int64`, `length_mm`: `int64`, `max_height_mm`: `int64`, `max_length_mm`: `int64`, `max_length_plus_girth_mm`: `int64`, `max_width_mm`: `int64`, `width_mm`: `int64` | `object` | `pure` |
| `parcel.incremental_price@1.0.0` | `base_price`: `money`, `billable_g`: `int64`, `included_g`: `int64`, `increment_g`: `int64`, `increment_price`: `money` | `money` | `pure` |
| `parcel.volumetric_weight_g@1.0.0` | `divisor_cm3_per_kg`: `int64`, `height_mm`: `int64`, `length_mm`: `int64`, `width_mm`: `int64` | `int64` | `pure` |
| `parcel.weight_band_price@1.0.0` | `bands`: `records`, `billable_g`: `int64` | `money` | `pure` |
| `plist.decode_xml_dict@1.0.0` | `text`: `string` | `object` | `pure` |
| `probability.beta_binomial_pmf_int@1.0.0` | `alpha`: `int64`, `beta`: `int64`, `trials`: `int64` | `records` | `pure` |
| `probability.dirichlet_multinomial_count_probability_int@1.0.0` | `rows`: `records` | `object` | `pure` |
| `probability.first_success_pmf_int@1.0.0` | `trials`: `records` | `object` | `pure` |
| `probability.hypergeometric_pmf_int@1.0.0` | `draws`: `int64`, `population`: `int64`, `successes`: `int64` | `records` | `pure` |
| `probability.independent_system_reliability_int@1.0.0` | `nodes`: `records` | `object` | `pure` |
| `probability.markov_expected_first_hit_int@1.0.0` | `targets`: `array`, `transition_weights`: `array` | `records` | `pure` |
| `probability.markov_first_hit_cdf_int@1.0.0` | `initial_weights`: `array`, `steps`: `int64`, `targets`: `array`, `transition_weights`: `array` | `records` | `pure` |
| `probability.markov_stationary_irreducible_int@1.0.0` | `transition_weights`: `array` | `records` | `pure` |
| `probability.markov_steps_int@1.0.0` | `initial_weights`: `array`, `steps`: `int64`, `transition_weights`: `array` | `records` | `pure` |
| `probability.multinomial_count_probability_int@1.0.0` | `rows`: `records` | `object` | `pure` |
| `probability.poisson_binomial_pmf_int@1.0.0` | `trials`: `records` | `records` | `pure` |
| `probability.uniform_occupancy_pmf_int@1.0.0` | `boxes`: `int64`, `draws`: `int64` | `records` | `pure` |
| `probability.weighted_sum_distribution_int@1.0.0` | `left`: `records`, `right`: `records` | `records` | `pure` |
| `property.combine_house_registry@1.0.0` | `avito`: `object`, `avito_context`: `object`, `cian`: `object`, `cian_context`: `object` | `object` | `pure` |
| `property.prepare_house_polygon@1.0.0` | `capture`: `object`, `polygon`: `array`, `previous`: `object`, `source`: `string` | `object` | `pure` |
| `property.reconcile_house_capture@1.0.0` | `prepared`: `object` | `object` | `pure` |
| `property.reconcile_scan@1.0.0` | `previous`: `object`, `scan`: `object` | `object` | `pure` |
| `property.rows_from_cards@1.0.0` | `cards`: `records`, `currency`: `string`, `minor_digits`: `int64` | `records` | `pure` |
| `property.scan_from_rows@1.0.0` | `captured_at`: `int64`, `complete`: `bool`, `rows`: `records`, `scope`: `string`, `source`: `string` | `object` | `pure` |
| `quality.audit_bipartite_candidates@1.0.0` | `edges`: `records`, `left`: `array`, `right`: `array`, `witness_limit`: `int64` | `object` | `pure` |
| `quality.audit_compound_reference@1.0.0` | `children`: `records`, `keys`: `records`, `references`: `records`, `witness_limit`: `int64` | `object` | `pure` |
| `quality.audit_int_relations@1.0.0` | `rows`: `records`, `rules`: `records`, `witness_limit`: `int64` | `object` | `pure` |
| `quality.audit_keyed_intervals_int@1.0.0` | `key_field`: `string`, `key_kind`: `string`, `rows`: `records`, `witness_limit`: `int64` | `object` | `pure` |
| `quality.audit_partition_isolation@1.0.0` | `partitions`: `array`, `rows`: `records`, `witness_limit`: `int64` | `object` | `pure` |
| `quality.audit_portable_paths@1.0.0` | `entries`: `records`, `witness_limit`: `int64` | `object` | `pure` |
| `quality.audit_presence_rules@1.0.0` | `rows`: `records`, `rules`: `records`, `witness_limit`: `int64` | `object` | `pure` |
| `quality.audit_saved_sarif_results@1.0.0` | `text`: `string` | `object` | `pure` |
| `quality.audit_session_buckets_int@1.0.0` | `calendar_date`: `string`, `end`: `int64`, `origin`: `int64`, `rows`: `records`, `session`: `string`, `session_end`: `int64`, `session_start`: `int64`, `start`: `int64`, `step`: `int64`, `trade_date`: `string`, `width`: `int64` | `records` | `pure` |
| `quality.column_profile@1.0.0` | `field`: `string`, `rows`: `records` | `object` | `pure` |
| `quality.column_text_profile@1.0.0` | `columns`: `array`, `rows`: `records` | `records` | `pure` |
| `quality.column_types@1.0.0` | `rows`: `records`, `schema`: `object` | `records` | `pure` |
| `quality.compare_observed_schema@1.0.0` | `after`: `records`, `before`: `records` | `records` | `pure` |
| `quality.declared_field_changes@1.0.0` | `after`: `object`, `before`: `object` | `records` | `pure` |
| `quality.duplicate_keys@1.0.0` | `fields`: `array`, `rows`: `records` | `records` | `pure` |
| `quality.functional_dependency@1.0.0` | `dependents`: `array`, `determinants`: `array`, `rows`: `records`, `witness_limit`: `int64` | `object` | `pure` |
| `quality.int_range_issues@1.0.0` | `field`: `string`, `max`: `int64`, `min`: `int64`, `rows`: `records` | `records` | `pure` |
| `quality.join_coverage@1.0.0` | `left`: `records`, `left_keys`: `array`, `right`: `records`, `right_keys`: `array` | `object` | `pure` |
| `quality.join_expansion@1.0.0` | `left`: `records`, `left_keys`: `array`, `right`: `records`, `right_keys`: `array` | `object` | `pure` |
| `quality.observed_schema@1.0.0` | `rows`: `records` | `records` | `pure` |
| `quality.referential_integrity@1.0.0` | `field`: `string`, `reference`: `records`, `reference_field`: `string`, `rows`: `records` | `records` | `pure` |
| `quality.required_fields@1.0.0` | `fields`: `array`, `rows`: `records` | `records` | `pure` |
| `quality.unexpected_columns@1.0.0` | `fields`: `array`, `rows`: `records` | `records` | `pure` |
| `records.add_labeled_sparse_matrices_int@1.0.0` | `left`: `object`, `right`: `object` | `object` | `pure` |
| `records.advance_sequence_frontier_int@1.0.0` | `seen`: `array`, `state`: `object` | `object` | `pure` |
| `records.aggregate_record_tree_subtotals_int@1.0.0` | `amount_field`: `string`, `rows`: `records` | `records` | `pure` |
| `records.align_channel_tick_grid_int@1.0.0` | `channels`: `array`, `rows`: `records`, `ticks`: `array` | `records` | `pure` |
| `records.align_left_by@1.0.0` | `key`: `string`, `lookup`: `records`, `lookup_field`: `string`, `row_field`: `string`, `rows`: `records` | `records` | `pure` |
| `records.align_nested_child_arrays@1.0.0` | `left_array`: `string`, `left_fields`: `array`, `right_array`: `string`, `right_fields`: `array`, `rows`: `records` | `records` | `pure` |
| `records.align_occurrences_by_key@1.0.0` | `left`: `records`, `right`: `records` | `records` | `pure` |
| `records.align_ranked_list_positions@1.0.0` | `after`: `array`, `before`: `array` | `records` | `pure` |
| `records.allocate_integer_budget_int@1.0.0` | `total`: `int64`, `weights`: `array` | `records` | `pure` |
| `records.apply_checked_field_patches@1.0.0` | `base`: `records`, `key_field`: `string`, `patches`: `records` | `records` | `pure` |
| `records.apply_empirical_cdf_table_int@1.0.0` | `field`: `string`, `reference`: `object`, `rows`: `records` | `records` | `pure` |
| `records.apply_membership_deltas@1.0.0` | `base`: `records`, `deltas`: `records` | `records` | `pure` |
| `records.assign_cost_balanced_group_shards_int@1.0.0` | `rows`: `records`, `shard_count`: `int64` | `records` | `pure` |
| `records.assign_entity_continuity_labels@1.0.0` | `after`: `records`, `before`: `records`, `min_overlap`: `int64` | `records` | `pure` |
| `records.assign_group_buckets@1.0.0` | `bucket_count`: `int64`, `field`: `string`, `namespace`: `string`, `rows`: `records` | `records` | `pure` |
| `records.assign_group_sessions_int@1.0.0` | `max_gap`: `int64`, `rows`: `records` | `records` | `pure` |
| `records.assign_interval_lanes_int@1.0.0` | `intervals`: `records` | `records` | `pure` |
| `records.assign_stratified_folds@1.0.0` | `fold_count`: `int64`, `rows`: `records` | `records` | `pure` |
| `records.assign_threshold_bins_int@1.0.0` | `edges`: `array`, `field`: `string`, `rows`: `records` | `records` | `pure` |
| `records.audit_append_prefix@1.0.0` | `after`: `records`, `before`: `records` | `object` | `pure` |
| `records.audit_arrival_order_int@1.0.0` | `ticks`: `array` | `object` | `pure` |
| `records.audit_bitemporal_cutoff_int@1.0.0` | `rows`: `records` | `records` | `pure` |
| `records.audit_causal_links_int@1.0.0` | `events`: `records`, `links`: `records` | `records` | `pure` |
| `records.audit_cumulative_budget_int@1.0.0` | `initial`: `int64`, `maximum`: `int64`, `minimum`: `int64`, `movements`: `array` | `object` | `pure` |
| `records.audit_cursor_walk@1.0.0` | `pages`: `records` | `object` | `pure` |
| `records.audit_event_watermarks_int@1.0.0` | `allowed_lateness`: `int64`, `ticks`: `array` | `records` | `pure` |
| `records.audit_fifo_queue@1.0.0` | `events`: `records`, `initial`: `array` | `object` | `pure` |
| `records.audit_group_cardinality@1.0.0` | `rows`: `records`, `rules`: `records` | `records` | `pure` |
| `records.audit_idempotent_batch@1.0.0` | `baseline`: `records`, `batch`: `records` | `object` | `pure` |
| `records.audit_ordered_manifest@1.0.0` | `expected`: `array`, `observed`: `array` | `object` | `pure` |
| `records.audit_parallel_stage_access_conflicts_int@1.0.0` | `operations`: `records` | `records` | `pure` |
| `records.audit_release_deadlines_int@1.0.0` | `cutoff`: `int64`, `expected`: `records`, `receipts`: `records` | `records` | `pure` |
| `records.audit_revision_forks_int@1.0.0` | `rows`: `records` | `records` | `pure` |
| `records.audit_rollforward_int@1.0.0` | `closing`: `records`, `movements`: `records`, `opening`: `records` | `records` | `pure` |
| `records.audit_sequence_reconciliation@1.0.0` | `first`: `int64`, `last`: `int64`, `left`: `records`, `right`: `records`, `witness_limit`: `int64` | `object` | `pure` |
| `records.audit_snapshot_revisions_int@1.0.0` | `after`: `records`, `before`: `records` | `records` | `pure` |
| `records.audit_source_agreement@1.0.0` | `key_field`: `string`, `kind`: `string`, `rows`: `records`, `source_field`: `string`, `sources`: `array`, `value_field`: `string` | `records` | `pure` |
| `records.audit_state_chain_int@1.0.0` | `rows`: `records` | `records` | `pure` |
| `records.build_checked_field_patches@1.0.0` | `after`: `records`, `before`: `records`, `key_field`: `string` | `records` | `pure` |
| `records.build_group_cross_moment_states_int@1.0.0` | `rows`: `records` | `records` | `pure` |
| `records.build_group_histogram_states_int@1.0.0` | `edges`: `array`, `rows`: `records` | `object` | `pure` |
| `records.build_group_moment_states_int@1.0.0` | `rows`: `records` | `records` | `pure` |
| `records.build_itemset_inclusion_edges@1.0.0` | `sets`: `records` | `records` | `pure` |
| `records.build_keyed_validity_int@1.0.0` | `end`: `int64`, `events`: `records` | `records` | `pure` |
| `records.build_labeled_sparse_matrix_int@1.0.0` | `columns`: `array`, `entries`: `records`, `rows`: `array` | `object` | `pure` |
| `records.build_nested_record_forest@1.0.0` | `rows`: `records` | `records` | `pure` |
| `records.build_observed_presence_cohorts_int@1.0.0` | `keys`: `array`, `rows`: `records`, `ticks`: `array` | `records` | `pure` |
| `records.build_scalar_postings@1.0.0` | `field`: `string`, `rows`: `records` | `records` | `pure` |
| `records.cartesian_dimensions@1.0.0` | `dimensions`: `records` | `records` | `pure` |
| `records.case_regret_vectors_int@1.0.0` | `cases`: `array`, `higher_is_better`: `bool`, `rows`: `records`, `variants`: `array` | `records` | `pure` |
| `records.classify_integer_rules@1.0.0` | `rows`: `records`, `rules`: `records` | `records` | `pure` |
| `records.classify_interval_pairs_int@1.0.0` | `pairs`: `records` | `records` | `pure` |
| `records.coalesce_fields@1.0.0` | `fields`: `array`, `output`: `string`, `rows`: `records`, `source`: `string` | `records` | `pure` |
| `records.coarsen_group_histogram_states_int@1.0.0` | `edges`: `array`, `table`: `object` | `object` | `pure` |
| `records.collect_pointer_objects@1.0.0` | `pointer`: `string`, `rows`: `records`, `skip_null`: `bool` | `records` | `pure` |
| `records.collect_pointer_strings@1.0.0` | `pointer`: `string`, `rows`: `records` | `array` | `pure` |
| `records.compare_entity_partitions@1.0.0` | `after`: `records`, `before`: `records` | `records` | `pure` |
| `records.compare_experiment_win_matrix_int@1.0.0` | `cases`: `array`, `higher_is_better`: `bool`, `rows`: `records`, `variants`: `array` | `records` | `pure` |
| `records.compare_itemset_support_int@1.0.0` | `left`: `records`, `queries`: `array`, `right`: `records` | `records` | `pure` |
| `records.compose_ordinal_lineage@1.0.0` | `first`: `records`, `middle_count`: `int64`, `second`: `records`, `source_count`: `int64`, `target_count`: `int64` | `records` | `pure` |
| `records.compress_equal_runs@1.0.0` | `rows`: `records` | `records` | `pure` |
| `records.compute_itemset_closures@1.0.0` | `queries`: `array`, `transactions`: `records` | `records` | `pure` |
| `records.concat@1.0.0` | `more`: `records`, `rows`: `records` | `records` | `pure` |
| `records.contains_fields@1.0.0` | `fields`: `object`, `rows`: `records` | `bool` | `pure` |
| `records.convert_affine_integer_fields@1.0.0` | `rows`: `records`, `rules`: `records` | `records` | `pure` |
| `records.count@1.0.0` | `rows`: `records` | `int64` | `pure` |
| `records.count_distinct@1.0.0` | `field`: `string`, `rows`: `records` | `int64` | `pure` |
| `records.count_snapshot_presence_transitions_int@1.0.0` | `keys`: `array`, `rows`: `records`, `ticks`: `array` | `records` | `pure` |
| `records.cross_tabulate_scalars@1.0.0` | `column_field`: `string`, `row_field`: `string`, `rows`: `records` | `records` | `pure` |
| `records.decode_categories@1.0.0` | `categories`: `array`, `codes`: `records`, `field`: `string` | `records` | `pure` |
| `records.decode_compound_keys@1.0.0` | `fields`: `array`, `keys`: `array`, `kinds`: `array` | `records` | `pure` |
| `records.decode_grouped_integer_deltas_int@1.0.0` | `rows`: `records` | `records` | `pure` |
| `records.dense_rank_by@1.0.0` | `order`: `records`, `rows`: `records` | `records` | `pure` |
| `records.diff_membership_sets@1.0.0` | `after`: `records`, `before`: `records` | `records` | `pure` |
| `records.difference_by@1.0.0` | `exclude`: `records`, `key`: `string`, `rows`: `records` | `records` | `pure` |
| `records.drop_columns@1.0.0` | `columns`: `array`, `missing`: `string`, `rows`: `records` | `records` | `pure` |
| `records.encode_categories@1.0.0` | `categories`: `array`, `field`: `string`, `rows`: `records` | `records` | `pure` |
| `records.encode_compound_keys@1.0.0` | `fields`: `array`, `kinds`: `array`, `rows`: `records` | `array` | `pure` |
| `records.encode_grouped_integer_deltas_int@1.0.0` | `rows`: `records` | `records` | `pure` |
| `records.enumerate_frequent_itemsets_int@1.0.0` | `max_size`: `int64`, `min_support`: `int64`, `transactions`: `records` | `records` | `pure` |
| `records.enumerate_group_windows@1.0.0` | `group_field`: `string`, `rows`: `records`, `stride`: `int64`, `width`: `int64` | `records` | `pure` |
| `records.enumerate_row_windows@1.0.0` | `rows`: `records`, `stride`: `int64`, `width`: `int64` | `records` | `pure` |
| `records.evaluate_itemset_association_rules_int@1.0.0` | `rules`: `records`, `transactions`: `records` | `records` | `pure` |
| `records.exact_lag_features_int@1.0.0` | `lags`: `array`, `rows`: `records` | `records` | `pure` |
| `records.expand_array_field@1.0.0` | `field`: `string`, `index_field`: `string`, `item_field`: `string`, `rows`: `records` | `records` | `pure` |
| `records.expand_equal_runs@1.0.0` | `runs`: `records` | `records` | `pure` |
| `records.expand_match_pairs@1.0.0` | `left`: `records`, `pairs`: `records`, `right`: `records` | `records` | `pure` |
| `records.expand_representative_rows@1.0.0` | `mapping`: `array`, `representatives`: `records` | `records` | `pure` |
| `records.expand_sparse_indicator_features@1.0.0` | `data`: `object` | `records` | `pure` |
| `records.explode_parallel_arrays@1.0.0` | `fields`: `array`, `rows`: `records` | `records` | `pure` |
| `records.extract_nested_object_columns@1.0.0` | `columns`: `records`, `rows`: `records` | `object` | `pure` |
| `records.extract_presence_spell_windows_int@1.0.0` | `end`: `int64`, `keys`: `array`, `rows`: `records`, `ticks`: `array` | `records` | `pure` |
| `records.extract_record_tree_subforest@1.0.0` | `roots`: `array`, `rows`: `records` | `records` | `pure` |
| `records.factor_common_fields@1.0.0` | `rows`: `records` | `object` | `pure` |
| `records.factor_representative_rows@1.0.0` | `rows`: `records` | `object` | `pure` |
| `records.fill_missing@1.0.0` | `defaults`: `object`, `rows`: `records` | `records` | `pure` |
| `records.finalize_group_moment_states_int@1.0.0` | `states`: `records` | `records` | `pure` |
| `records.find_compound_key_collisions@1.0.0` | `fields`: `array`, `rows`: `records` | `records` | `pure` |
| `records.fingerprint_selected_fields@1.0.0` | `fields`: `array`, `rows`: `records` | `records` | `pure` |
| `records.fit_empirical_cdf_table_int@1.0.0` | `field`: `string`, `rows`: `records` | `object` | `pure` |
| `records.flatten_nested_record_forest@1.0.0` | `forest`: `records` | `records` | `pure` |
| `records.flatten_rectangular_tensor_field_int@1.0.0` | `field`: `string`, `rows`: `records`, `shape`: `array` | `records` | `pure` |
| `records.fold_grouped_state_machine@1.0.0` | `initial`: `string`, `rows`: `records`, `transitions`: `records` | `records` | `pure` |
| `records.forward_fill_grouped@1.0.0` | `field`: `string`, `group`: `string`, `rows`: `records` | `records` | `pure` |
| `records.from_sparse_columns@1.0.0` | `table`: `object` | `records` | `pure` |
| `records.full_join_keyed_interval_timelines_int@1.0.0` | `left`: `records`, `right`: `records` | `records` | `pure` |
| `records.gather_ordinal_plan@1.0.0` | `ordinals`: `array`, `rows`: `records` | `records` | `pure` |
| `records.generate_compound_block_candidates@1.0.0` | `left`: `records`, `passes`: `records`, `right`: `records` | `records` | `pure` |
| `records.group_array_category_counts@1.0.0` | `array_field`: `string`, `group_field`: `string`, `rows`: `records` | `records` | `pure` |
| `records.group_coalesce_intervals_int@1.0.0` | `intervals`: `records` | `records` | `pure` |
| `records.group_count@1.0.0` | `key`: `string`, `rows`: `records` | `object` | `pure` |
| `records.group_count_compound@1.0.0` | `keys`: `array`, `rows`: `records` | `records` | `pure` |
| `records.group_cumulative_shares_int@1.0.0` | `rows`: `records` | `records` | `pure` |
| `records.group_distinct_count@1.0.0` | `field`: `string`, `group`: `string`, `rows`: `records` | `records` | `pure` |
| `records.group_field_presence_patterns@1.0.0` | `fields`: `array`, `group_field`: `string`, `rows`: `records` | `records` | `pure` |
| `records.group_first_last_change_int@1.0.0` | `rows`: `records` | `records` | `pure` |
| `records.group_frequency_table@1.0.0` | `category_field`: `string`, `group_field`: `string`, `rows`: `records` | `records` | `pure` |
| `records.group_hysteresis_int@1.0.0` | `group_field`: `string`, `high`: `int64`, `initial`: `bool`, `low`: `int64`, `rows`: `records`, `value_field`: `string` | `records` | `pure` |
| `records.group_interval_integral_int@1.0.0` | `rows`: `records` | `records` | `pure` |
| `records.group_lag@1.0.0` | `field`: `string`, `key`: `string`, `offset`: `int64`, `output`: `string`, `rows`: `records` | `records` | `pure` |
| `records.group_materialize_value_runs@1.0.0` | `group_field`: `string`, `rows`: `records`, `value_field`: `string` | `records` | `pure` |
| `records.group_pairwise_deltas_int@1.0.0` | `rows`: `records` | `records` | `pure` |
| `records.group_percentile_int@1.0.0` | `field`: `string`, `key`: `string`, `percentile`: `int64`, `rows`: `records` | `records` | `pure` |
| `records.group_rank_intervals_int@1.0.0` | `rows`: `records` | `records` | `pure` |
| `records.group_ratio_of_sums_int@1.0.0` | `rows`: `records` | `records` | `pure` |
| `records.group_rolling_change_count@1.0.0` | `group_field`: `string`, `rows`: `records`, `value_field`: `string`, `width`: `int64` | `records` | `pure` |
| `records.group_rolling_distinct_count@1.0.0` | `group_field`: `string`, `rows`: `records`, `value_field`: `string`, `width`: `int64` | `records` | `pure` |
| `records.group_rolling_extrema_int@1.0.0` | `group_field`: `string`, `rows`: `records`, `value_field`: `string`, `width`: `int64` | `records` | `pure` |
| `records.group_rolling_sum_int@1.0.0` | `key`: `string`, `output`: `string`, `rows`: `records`, `value`: `string`, `window`: `int64` | `records` | `pure` |
| `records.group_rows@1.0.0` | `field`: `string`, `rows`: `records` | `object` | `pure` |
| `records.group_running_distinct@1.0.0` | `rows`: `records` | `records` | `pure` |
| `records.group_running_sum_int@1.0.0` | `key`: `string`, `output`: `string`, `rows`: `records`, `value`: `string` | `records` | `pure` |
| `records.group_source_freshness_int@1.0.0` | `cutoff`: `int64`, `keys`: `array`, `max_age`: `int64`, `rows`: `records`, `sources`: `array` | `records` | `pure` |
| `records.group_stats_int@1.0.0` | `field`: `string`, `key`: `string`, `rows`: `records` | `records` | `pure` |
| `records.group_temporal_value_exposures_int@1.0.0` | `end`: `int64`, `max_age`: `int64`, `rows`: `records` | `records` | `pure` |
| `records.group_time_weighted_categories_int@1.0.0` | `intervals`: `records` | `records` | `pure` |
| `records.group_transition_matrix@1.0.0` | `group_field`: `string`, `rows`: `records`, `value_field`: `string` | `records` | `pure` |
| `records.group_value_shares_int@1.0.0` | `rows`: `records` | `records` | `pure` |
| `records.group_value_transition_pairs@1.0.0` | `group_field`: `string`, `rows`: `records`, `value_field`: `string` | `records` | `pure` |
| `records.group_weighted_mean_int@1.0.0` | `key`: `string`, `rows`: `records`, `value`: `string`, `weight`: `string` | `records` | `pure` |
| `records.histogram_int@1.0.0` | `edges`: `array`, `field`: `string`, `rows`: `records` | `object` | `pure` |
| `records.index_record_tree_preorder@1.0.0` | `rows`: `records` | `records` | `pure` |
| `records.interleave_batches@1.0.0` | `batches`: `records` | `records` | `pure` |
| `records.interpolate_missing_group_values_int@1.0.0` | `rows`: `records` | `records` | `pure` |
| `records.invert_checked_field_patches@1.0.0` | `key_field`: `string`, `patches`: `records` | `records` | `pure` |
| `records.join@1.0.0` | `key`: `string`, `right`: `records`, `rows`: `records` | `records` | `pure` |
| `records.join_anti@1.0.0` | `left`: `records`, `left_keys`: `array`, `right`: `records`, `right_keys`: `array` | `records` | `pure` |
| `records.join_asof@1.0.0` | `left`: `records`, `left_time`: `string`, `right`: `records`, `right_time`: `string`, `tolerance`: `int64` | `records` | `pure` |
| `records.join_asof_keyed@1.0.0` | `left`: `records`, `left_key`: `string`, `left_tick`: `string`, `max_age`: `int64`, `right`: `records`, `right_key`: `string`, `right_tick`: `string` | `records` | `pure` |
| `records.join_full@1.0.0` | `left`: `records`, `left_keys`: `array`, `right`: `records`, `right_keys`: `array` | `records` | `pure` |
| `records.join_inner@1.0.0` | `left`: `records`, `left_keys`: `array`, `right`: `records`, `right_keys`: `array` | `records` | `pure` |
| `records.join_known_asof_keyed@1.0.0` | `left`: `records`, `left_decision`: `string`, `left_key`: `string`, `max_age`: `int64`, `right`: `records`, `right_available`: `string`, `right_key`: `string`, `right_observed`: `string` | `records` | `pure` |
| `records.join_left@1.0.0` | `left`: `records`, `left_keys`: `array`, `right`: `records`, `right_keys`: `array` | `records` | `pure` |
| `records.join_nearest_keyed_int@1.0.0` | `left`: `records`, `right`: `records`, `tolerance`: `int64` | `records` | `pure` |
| `records.join_semi@1.0.0` | `left`: `records`, `left_keys`: `array`, `right`: `records`, `right_keys`: `array` | `records` | `pure` |
| `records.keyed_numeric_change_vectors_int@1.0.0` | `after`: `records`, `before`: `records`, `fields`: `array`, `key_field`: `string` | `records` | `pure` |
| `records.keyed_observation_value_ages_int@1.0.0` | `rows`: `records` | `records` | `pure` |
| `records.latest_by@1.0.0` | `key`: `string`, `revision`: `string`, `rows`: `records` | `records` | `pure` |
| `records.map_value_aliases@1.0.0` | `aliases`: `records`, `field`: `string`, `missing`: `string`, `output`: `string`, `rows`: `records` | `records` | `pure` |
| `records.match_compound_reference_ordinals@1.0.0` | `child_fields`: `array`, `children`: `records`, `parent_fields`: `array`, `parents`: `records` | `records` | `pure` |
| `records.match_grouped_scalar_patterns@1.0.0` | `group_field`: `string`, `pattern`: `array`, `rows`: `records`, `value_field`: `string` | `records` | `pure` |
| `records.match_keyed_interval_containment_int@1.0.0` | `children`: `records`, `parents`: `records` | `records` | `pure` |
| `records.match_keyed_interval_overlaps_int@1.0.0` | `left`: `records`, `right`: `records` | `records` | `pure` |
| `records.match_keyed_timed_event_patterns_int@1.0.0` | `max_gap`: `int64`, `max_span`: `int64`, `pattern`: `array`, `rows`: `records` | `records` | `pure` |
| `records.match_keyed_validity_int@1.0.0` | `events`: `records`, `intervals`: `records`, `key_kinds`: `array` | `records` | `pure` |
| `records.match_lifecycle_ids_int@1.0.0` | `ends`: `records`, `starts`: `records` | `records` | `pure` |
| `records.match_mutual_best_pairs_int@1.0.0` | `pairs`: `records` | `records` | `pure` |
| `records.match_ordered_quantities_int@1.0.0` | `demand`: `records`, `supply`: `records` | `object` | `pure` |
| `records.match_scalar_templates@1.0.0` | `rows`: `records`, `templates`: `records` | `records` | `pure` |
| `records.match_tag_sets@1.0.0` | `denominator`: `int64`, `left`: `records`, `numerator`: `int64`, `right`: `records` | `records` | `pure` |
| `records.match_weighted_field_evidence@1.0.0` | `fields`: `records`, `left`: `records`, `min_weight`: `int64`, `right`: `records` | `records` | `pure` |
| `records.match_weighted_numeric_neighbors_int@1.0.0` | `fields`: `records`, `left`: `records`, `limit`: `int64`, `right`: `records` | `records` | `pure` |
| `records.materialize_entity_field_evidence@1.0.0` | `entities`: `records`, `fields`: `array`, `id_field`: `string`, `rows`: `records` | `records` | `pure` |
| `records.materialize_experiment_grid_int@1.0.0` | `cases`: `array`, `rows`: `records`, `variants`: `array` | `records` | `pure` |
| `records.materialize_group_fold_split@1.0.0` | `assignments`: `records`, `group_field`: `string`, `holdout_fold`: `int64`, `rows`: `records` | `object` | `pure` |
| `records.materialize_labeled_sparse_matrix_int@1.0.0` | `matrix`: `object` | `object` | `pure` |
| `records.materialize_ordinal_alignment@1.0.0` | `left`: `records`, `pairs`: `records`, `right`: `records` | `records` | `pure` |
| `records.materialize_pairwise_complete_samples_int@1.0.0` | `pairs`: `records`, `rows`: `records` | `records` | `pure` |
| `records.materialize_record_tree_paths@1.0.0` | `rows`: `records` | `records` | `pure` |
| `records.materialize_sequence_grid_int@1.0.0` | `first`: `int64`, `last`: `int64`, `rows`: `records` | `records` | `pure` |
| `records.materialize_snapshot_presence_int@1.0.0` | `keys`: `array`, `observed`: `records`, `snapshots`: `records` | `records` | `pure` |
| `records.materialize_sparse_indicator_features@1.0.0` | `features`: `records`, `rows`: `records` | `object` | `pure` |
| `records.max_int@1.0.0` | `field`: `string`, `rows`: `records` | `int64` | `pure` |
| `records.mean_int@1.0.0` | `field`: `string`, `rows`: `records` | `int64` | `pure` |
| `records.median_int@1.0.0` | `field`: `string`, `rows`: `records` | `int64` | `pure` |
| `records.merge_group_distinct_states@1.0.0` | `states`: `records` | `records` | `pure` |
| `records.merge_group_frequency_tables_int@1.0.0` | `rows`: `records` | `records` | `pure` |
| `records.merge_group_histogram_states_int@1.0.0` | `tables`: `array` | `object` | `pure` |
| `records.merge_group_moment_states_int@1.0.0` | `states`: `records` | `records` | `pure` |
| `records.merge_labeled_sparse_matrix_tiles_int@1.0.0` | `columns`: `array`, `rows`: `array`, `tiles`: `array` | `object` | `pure` |
| `records.merge_sorted_runs_int@1.0.0` | `field`: `string`, `runs`: `array` | `records` | `pure` |
| `records.merge_sparse_column_tables@1.0.0` | `tables`: `array` | `object` | `pure` |
| `records.merge_sparse_fragments@1.0.0` | `rows`: `records` | `records` | `pure` |
| `records.merge_three_way@1.0.0` | `base`: `records`, `key`: `string`, `left`: `records`, `right`: `records` | `object` | `pure` |
| `records.min_int@1.0.0` | `field`: `string`, `rows`: `records` | `int64` | `pure` |
| `records.multiply_labeled_sparse_matrices_int@1.0.0` | `left`: `object`, `right`: `object` | `object` | `pure` |
| `records.multiset_diff@1.0.0` | `after`: `records`, `before`: `records` | `records` | `pure` |
| `records.nest_children_by_key@1.0.0` | `child_key`: `string`, `children`: `records`, `parent_key`: `string`, `parents`: `records` | `object` | `pure` |
| `records.observation_history@1.0.0` | `reports`: `records`, `subjects`: `records` | `records` | `pure` |
| `records.observation_revision_history_int@1.0.0` | `cutoff`: `int64`, `rows`: `records` | `records` | `pure` |
| `records.order_by@1.0.0` | `order`: `records`, `rows`: `records` | `records` | `pure` |
| `records.overlay_keyed_interval_priorities_int@1.0.0` | `intervals`: `records` | `records` | `pure` |
| `records.pack_dictionary_field@1.0.0` | `field`: `string`, `rows`: `records` | `object` | `pure` |
| `records.pack_extra_fields@1.0.0` | `extras_field`: `string`, `fields`: `array`, `rows`: `records` | `records` | `pure` |
| `records.pack_integer_reference_blocks_int@1.0.0` | `block_size`: `int64`, `values`: `array` | `records` | `pure` |
| `records.pair_experiment_scores_int@1.0.0` | `cases`: `array`, `left`: `string`, `right`: `string`, `rows`: `records` | `records` | `pure` |
| `records.pareto_frontier_int@1.0.0` | `objectives`: `object`, `rows`: `records` | `records` | `pure` |
| `records.parse_canonical_scalar_columns@1.0.0` | `rows`: `records`, `rules`: `records` | `records` | `pure` |
| `records.partition_by@1.0.0` | `keys`: `records`, `rows`: `records` | `records` | `pure` |
| `records.partition_by_field_contract@1.0.0` | `allow_extra`: `bool`, `rows`: `records`, `rules`: `records` | `object` | `pure` |
| `records.partition_by_time_boundaries_int@1.0.0` | `boundaries`: `array`, `field`: `string`, `rows`: `records` | `records` | `pure` |
| `records.partition_integer_field_constraints@1.0.0` | `rows`: `records`, `rules`: `records` | `object` | `pure` |
| `records.partition_json_byte_batches@1.0.0` | `max_bytes`: `int64`, `rows`: `records` | `records` | `pure` |
| `records.partition_ordinal_mask@1.0.0` | `mask`: `array`, `rows`: `records` | `object` | `pure` |
| `records.partition_scalar_collections@1.0.0` | `field`: `string`, `mode`: `string`, `needles`: `array`, `rows`: `records` | `object` | `pure` |
| `records.partition_value_runs@1.0.0` | `field`: `string`, `kind`: `string`, `rows`: `records` | `records` | `pure` |
| `records.pivot_fields@1.0.0` | `fields`: `array`, `keys`: `array`, `rows`: `records` | `records` | `pure` |
| `records.pivot_sparse@1.0.0` | `column_field`: `string`, `columns`: `records`, `keys`: `array`, `rows`: `records`, `value_field`: `string` | `records` | `pure` |
| `records.pivot_sum_int@1.0.0` | `columns`: `array`, `rows`: `records` | `records` | `pure` |
| `records.plan_atomic_group_batches_int@1.0.0` | `capacity`: `int64`, `rows`: `records` | `records` | `pure` |
| `records.plan_capacity_batches_int@1.0.0` | `capacity`: `int64`, `costs`: `array`, `max_count`: `int64` | `records` | `pure` |
| `records.plan_keyed_rank_reorder@1.0.0` | `after`: `array`, `before`: `array` | `object` | `pure` |
| `records.pointer_presence@1.0.0` | `columns`: `object`, `rows`: `records` | `records` | `pure` |
| `records.profile_functional_dependencies@1.0.0` | `dependents`: `array`, `determinants`: `array`, `rows`: `records` | `records` | `pure` |
| `records.project@1.0.0` | `columns`: `array`, `rows`: `records` | `records` | `pure` |
| `records.project_mapping@1.0.0` | `columns`: `object`, `rows`: `records` | `records` | `pure` |
| `records.project_pointers@1.0.0` | `columns`: `object`, `missing`: `string`, `rows`: `records` | `records` | `pure` |
| `records.propagate_lineage_labels@1.0.0` | `labels`: `array`, `links`: `records`, `target_count`: `int64` | `records` | `pure` |
| `records.prorate_interval_amount_int@1.0.0` | `amount`: `int64`, `boundaries`: `array`, `end`: `int64`, `start`: `int64` | `records` | `pure` |
| `records.purge_overlapping_windows_int@1.0.0` | `candidates`: `records`, `holdout`: `records` | `object` | `pure` |
| `records.query_posting_quorum@1.0.0` | `postings`: `array`, `quorum`: `int64`, `universe_count`: `int64` | `records` | `pure` |
| `records.range_join_int@1.0.0` | `points`: `records`, `ranges`: `records` | `records` | `pure` |
| `records.rank_tag_overlap@1.0.0` | `limit`: `int64`, `query`: `array`, `rows`: `records` | `records` | `pure` |
| `records.reassemble_interval_pieces_int@1.0.0` | `pieces`: `records` | `records` | `pure` |
| `records.reassemble_parallel_arrays@1.0.0` | `fields`: `array`, `row_count`: `int64`, `rows`: `records` | `records` | `pure` |
| `records.rebase_group_values_int@1.0.0` | `baselines`: `records`, `rows`: `records` | `records` | `pure` |
| `records.reconcile_group_totals_int@1.0.0` | `left`: `records`, `right`: `records` | `records` | `pure` |
| `records.rename_field@1.0.0` | `from`: `string`, `rows`: `records`, `to`: `string` | `records` | `pure` |
| `records.rename_fields_simultaneous@1.0.0` | `mappings`: `records`, `rows`: `records` | `records` | `pure` |
| `records.resolve_alias_chains@1.0.0` | `aliases`: `records` | `records` | `pure` |
| `records.resolve_constrained_entity_links@1.0.0` | `cannot_link`: `records`, `edges`: `records`, `nodes`: `records` | `object` | `pure` |
| `records.resolve_fields_by_source@1.0.0` | `rows`: `records`, `rules`: `records` | `records` | `pure` |
| `records.resolve_weighted_scalar_votes@1.0.0` | `min_weight`: `int64`, `rows`: `records`, `weights`: `records` | `records` | `pure` |
| `records.restore_nested_object_columns@1.0.0` | `data`: `object` | `records` | `pure` |
| `records.rollup_grouping_sets_int@1.0.0` | `groupings`: `array`, `rows`: `records`, `value_field`: `string` | `records` | `pure` |
| `records.scatter_by_ordinal@1.0.0` | `rows`: `records`, `size`: `int64` | `records` | `pure` |
| `records.scoped_presence@1.0.0` | `before`: `records`, `coverage`: `records`, `key_field`: `string`, `observed`: `records`, `scope_field`: `string` | `records` | `pure` |
| `records.score_candidate_field_evidence_int@1.0.0` | `left`: `records`, `pairs`: `records`, `right`: `records`, `rules`: `records` | `records` | `pure` |
| `records.score_explicit_linear_models_int@1.0.0` | `models`: `records`, `rows`: `records` | `records` | `pure` |
| `records.select_diverse_itemset_coverage_int@1.0.0` | `limit`: `int64`, `rows`: `records`, `weights`: `records` | `records` | `pure` |
| `records.select_keyset_page@1.0.0` | `cursor`: `array`, `key_fields`: `array`, `key_kinds`: `array`, `limit`: `int64`, `rows`: `records` | `object` | `pure` |
| `records.select_rows_in_windows_int@1.0.0` | `field`: `string`, `rows`: `records`, `windows`: `records` | `records` | `pure` |
| `records.select_stratified_quota_sample@1.0.0` | `id_field`: `string`, `namespace`: `string`, `quotas`: `records`, `rows`: `records`, `stratum_field`: `string` | `records` | `pure` |
| `records.sequence_dedup@1.0.0` | `field`: `string`, `first`: `int64`, `last`: `int64`, `rows`: `records` | `records` | `pure` |
| `records.sequence_gaps@1.0.0` | `field`: `string`, `first`: `int64`, `last`: `int64`, `rows`: `records` | `records` | `pure` |
| `records.slice_labeled_sparse_matrix_int@1.0.0` | `columns`: `array`, `matrix`: `object`, `rows`: `array` | `object` | `pure` |
| `records.snapshot_apply@1.0.0` | `base`: `records`, `changes`: `records`, `key`: `string` | `records` | `pure` |
| `records.snapshot_diff@1.0.0` | `after`: `records`, `before`: `records`, `key`: `string` | `records` | `pure` |
| `records.snapshot_field_changes@1.0.0` | `changes`: `records`, `fields`: `array` | `records` | `pure` |
| `records.snapshot_field_summary@1.0.0` | `changes`: `records`, `fields`: `array` | `object` | `pure` |
| `records.sort_by@1.0.0` | `key`: `string`, `rows`: `records` | `records` | `pure` |
| `records.source_overlap_matrix@1.0.0` | `rows`: `records`, `sources`: `array` | `records` | `pure` |
| `records.split_intervals_by_boundaries_int@1.0.0` | `boundaries`: `array`, `intervals`: `records` | `records` | `pure` |
| `records.subtract_keyed_intervals_int@1.0.0` | `blockers`: `records`, `candidates`: `records` | `records` | `pure` |
| `records.sum@1.0.0` | `key`: `string`, `rows`: `records` | `int64` | `pure` |
| `records.sweep_keyed_interval_memberships_int@1.0.0` | `intervals`: `records` | `records` | `pure` |
| `records.to_sparse_columns@1.0.0` | `fields`: `array`, `rows`: `records` | `object` | `pure` |
| `records.top_int@1.0.0` | `count`: `int64`, `field`: `string`, `rows`: `records` | `records` | `pure` |
| `records.top_per_group_int@1.0.0` | `group_field`: `string`, `limit`: `int64`, `rows`: `records`, `score_field`: `string` | `records` | `pure` |
| `records.trace_revision_ancestry_int@1.0.0` | `head`: `int64`, `key`: `string`, `rows`: `records` | `object` | `pure` |
| `records.unfactor_common_fields@1.0.0` | `data`: `object` | `records` | `pure` |
| `records.unique_by@1.0.0` | `key`: `string`, `policy`: `string`, `rows`: `records` | `records` | `pure` |
| `records.unpack_dictionary_field@1.0.0` | `data`: `object` | `records` | `pure` |
| `records.unpack_extra_fields@1.0.0` | `extras_field`: `string`, `rows`: `records` | `records` | `pure` |
| `records.unpack_integer_reference_blocks_int@1.0.0` | `blocks`: `records` | `array` | `pure` |
| `records.unpivot_fields@1.0.0` | `fields`: `array`, `keys`: `array`, `rows`: `records` | `records` | `pure` |
| `records.unpivot_sparse@1.0.0` | `column_field`: `string`, `columns`: `records`, `keys`: `array`, `rows`: `records`, `value_field`: `string` | `records` | `pure` |
| `records.where_bool@1.0.0` | `equals`: `bool`, `field`: `string`, `rows`: `records` | `records` | `pure` |
| `records.where_equal@1.0.0` | `equals`: `string`, `field`: `string`, `rows`: `records` | `records` | `pure` |
| `records.where_fields_differ@1.0.0` | `first`: `string`, `rows`: `records`, `second`: `string` | `records` | `pure` |
| `records.where_int_range@1.0.0` | `field`: `string`, `lower`: `int64`, `rows`: `records`, `upper`: `int64` | `records` | `pure` |
| `records.where_json_string_equals@1.0.0` | `equals`: `string`, `pointer`: `string`, `raw_field`: `string`, `rows`: `records` | `records` | `pure` |
| `records.where_not_equal@1.0.0` | `field`: `string`, `rows`: `records`, `value`: `string` | `records` | `pure` |
| `records.where_pointer_byte_limit@1.0.0` | `max_bytes`: `int64`, `pointer`: `string`, `rows`: `records` | `records` | `pure` |
| `records.where_pointer_regex@1.0.0` | `pattern`: `string`, `pointer`: `string`, `rows`: `records` | `records` | `pure` |
| `records.where_present@1.0.0` | `field`: `string`, `rows`: `records` | `records` | `pure` |
| `render.table_page@1.0.0` | `columns`: `array`, `rows`: `records`, `title`: `string` | `string` | `pure` |
| `review.mr_policy_decide@1.0.0` | `current`: `object`, `event`: `object`, `prior`: `object`, `rule`: `object` | `object` | `pure` |
| `review.mr_reference@1.0.0` | `links`: `array`, `origin`: `string` | `object` | `pure` |
| `rss.decode@1.0.0` | `source`: `string`, `text`: `string` | `records` | `pure` |
| `sequence.global_alignment_int@1.0.0` | `delete_cost`: `int64`, `insert_cost`: `int64`, `left`: `array`, `right`: `array`, `substitute_cost`: `int64` | `object` | `pure` |
| `sequence.longest_common_subsequence_int@1.0.0` | `left`: `array`, `right`: `array` | `object` | `pure` |
| `sequence.longest_increasing_subsequence_int@1.0.0` | `samples`: `array` | `object` | `pure` |
| `sequence.minimum_cyclic_rotation_int@1.0.0` | `samples`: `array` | `object` | `pure` |
| `sitemap.audit_saved_topology@1.0.0` | `documents`: `records`, `root`: `string` | `object` | `pure` |
| `sitemap.compare_observed_lastmod@1.0.0` | `after`: `records`, `before`: `records` | `object` | `pure` |
| `sitemap.decode@1.0.0` | `origin`: `string`, `text`: `string` | `object` | `pure` |
| `source.inventory@1.0.0` | `evidence`: `records`, `manifest`: `string`, `manifest_sha256`: `string`, `policy`: `string` | `object` | `pure` |
| `sql.sqlite_foreign_key_projection@1.0.0` | `rows`: `records` | `records` | `pure` |
| `sql.sqlite_guarded_update_plan@1.0.0` | `expected`: `object`, `key`: `object`, `replace`: `object`, `table`: `string` | `object` | `pure` |
| `sql.sqlite_index_projection@1.0.0` | `columns`: `records`, `indexes`: `records` | `records` | `pure` |
| `sql.sqlite_insert_plan@1.0.0` | `columns`: `array`, `rows`: `records`, `table`: `string` | `object` | `pure` |
| `sql.sqlite_query_plan_projection@1.0.0` | `rows`: `records` | `records` | `pure` |
| `sql.sqlite_schema_projection@1.0.0` | `rows`: `records` | `records` | `pure` |
| `sql.sqlite_select_plan@1.0.0` | `columns`: `array`, `limit`: `int64`, `offset`: `int64`, `order`: `records`, `table`: `string`, `where`: `records` | `object` | `pure` |
| `srt.decode@1.0.0` | `text`: `string` | `records` | `pure` |
| `srt.decode_timing_for_audit@1.0.0` | `text`: `string` | `records` | `pure` |
| `srt.encode@1.0.0` | `rows`: `records` | `string` | `pure` |
| `sse.decode@1.0.0` | `text`: `string` | `records` | `pure` |
| `sse.encode@1.0.0` | `rows`: `records` | `string` | `pure` |
| `state.compare_segments@1.0.0` | `actual`: `records`, `expected`: `records` | `records` | `pure` |
| `state.dwell_durations@1.0.0` | `end`: `int64`, `events`: `records`, `initial`: `string`, `start`: `int64` | `records` | `pure` |
| `state.segments@1.0.0` | `end`: `int64`, `events`: `records`, `initial`: `string`, `start`: `int64` | `records` | `pure` |
| `state.transition_violations@1.0.0` | `allowed`: `records`, `end`: `int64`, `events`: `records`, `initial`: `string`, `start`: `int64` | `records` | `pure` |
| `table.align_headers@1.0.0` | `columns`: `records`, `headers`: `array` | `object` | `pure` |
| `test.audit_go_test_json@1.0.0` | `text`: `string` | `object` | `pure` |
| `test.audit_junit_summary@1.0.0` | `text`: `string` | `object` | `pure` |
| `test.audit_saved_tap@1.0.0` | `text`: `string` | `object` | `pure` |
| `test.decode_saved_ctest_progress@1.0.0` | `text`: `string` | `records` | `pure` |
| `test.decode_saved_libtest_rows@1.0.0` | `text`: `string` | `records` | `pure` |
| `test.decode_saved_pytest_counts@1.0.0` | `text`: `string` | `object` | `pure` |
| `test.decode_saved_unittest_summary@1.0.0` | `text`: `string` | `object` | `pure` |
| `text.audit_saved_conflict_markers@1.0.0` | `text`: `string` | `object` | `pure` |
| `text.collapse_space@1.0.0` | `text`: `string` | `string` | `pure` |
| `text.concat@1.0.0` | `left`: `string`, `right`: `string` | `string` | `pure` |
| `text.contains@1.0.0` | `part`: `string`, `text`: `string` | `bool` | `pure` |
| `text.cut_before@1.0.0` | `separator`: `string`, `text`: `string` | `string` | `pure` |
| `text.edit_distance@1.0.0` | `left`: `string`, `right`: `string` | `int64` | `pure` |
| `text.find_literal_spans@1.0.0` | `needle`: `string`, `text`: `string` | `records` | `pure` |
| `text.join@1.0.0` | `parts`: `array`, `separator`: `string` | `string` | `pure` |
| `text.line_byte_spans@1.0.0` | `text`: `string` | `records` | `pure` |
| `text.line_diff@1.0.0` | `after`: `string`, `before`: `string` | `records` | `pure` |
| `text.line_metrics@1.0.0` | `text`: `string` | `object` | `pure` |
| `text.line_records_exact@1.0.0` | `text`: `string` | `records` | `pure` |
| `text.lines@1.0.0` | `text`: `string` | `array` | `pure` |
| `text.lower@1.0.0` | `text`: `string` | `string` | `pure` |
| `text.match@1.0.0` | `pattern`: `string`, `text`: `string` | `bool` | `pure` |
| `text.normalize_newlines@1.0.0` | `text`: `string` | `string` | `pure` |
| `text.redact_spans@1.0.0` | `marker`: `string`, `spans`: `records`, `text`: `string` | `string` | `pure` |
| `text.regex_capture@1.0.0` | `group`: `int64`, `pattern`: `string`, `text`: `string` | `string` | `pure` |
| `text.regex_match@1.0.0` | `pattern`: `string`, `text`: `string` | `bool` | `pure` |
| `text.regex_replace_literal@1.0.0` | `pattern`: `string`, `replacement`: `string`, `text`: `string` | `string` | `pure` |
| `text.replace@1.0.0` | `new`: `string`, `old`: `string`, `text`: `string` | `string` | `pure` |
| `text.rune_count@1.0.0` | `text`: `string` | `int64` | `pure` |
| `text.rune_slice@1.0.0` | `end`: `int64`, `start`: `int64`, `text`: `string` | `string` | `pure` |
| `text.split_exact@1.0.0` | `separator`: `string`, `text`: `string` | `array` | `pure` |
| `text.strip_bidi_controls@1.0.0` | `text`: `string` | `string` | `pure` |
| `text.strip_common_indent@1.0.0` | `text`: `string` | `string` | `pure` |
| `text.strip_controls@1.0.0` | `text`: `string` | `string` | `pure` |
| `text.trim@1.0.0` | `text`: `string` | `string` | `pure` |
| `text.truncate_runes@1.0.0` | `limit`: `int64`, `text`: `string` | `string` | `pure` |
| `text.utf16_offsets_to_utf8@1.0.0` | `offsets`: `array`, `text`: `string` | `records` | `pure` |
| `text.word_frequency@1.0.0` | `text`: `string` | `records` | `pure` |
| `text.word_spans@1.0.0` | `text`: `string` | `records` | `pure` |
| `text.word_windows@1.0.0` | `text`: `string`, `width`: `int64` | `records` | `pure` |
| `time.bucket_bounds@1.0.0` | `origin`: `int64`, `time`: `int64`, `width`: `int64` | `object` | `pure` |
| `time.capacity_violations@1.0.0` | `capacity`: `int64`, `demands`: `records`, `window`: `object` | `records` | `pure` |
| `time.coalesce_labeled_intervals@1.0.0` | `join_touching`: `bool`, `rows`: `records` | `records` | `pure` |
| `time.count_interval_overlaps@1.0.0` | `rows`: `records`, `witness_limit`: `int64` | `object` | `pure` |
| `time.decode_elapsed_duration@1.0.0` | `text`: `string` | `object` | `pure` |
| `time.decode_rfc3339_instant@1.0.0` | `text`: `string` | `object` | `pure` |
| `time.delta@1.0.0` | `end`: `string`, `start`: `string` | `int64` | `pure` |
| `time.earliest_free_slot@1.0.0` | `duration`: `int64`, `intervals`: `records`, `period`: `object` | `object` | `pure` |
| `time.event_gaps@1.0.0` | `max_gap`: `int64`, `ticks`: `array` | `records` | `pure` |
| `time.internal_interval_gaps@1.0.0` | `intervals`: `records`, `shorter_than`: `int64` | `records` | `pure` |
| `time.interval_coverage@1.0.0` | `intervals`: `records`, `period`: `object` | `object` | `pure` |
| `time.interval_depth_histogram_int@1.0.0` | `intervals`: `records`, `period`: `object` | `records` | `pure` |
| `time.interval_intersection@1.0.0` | `left`: `records`, `right`: `records` | `records` | `pure` |
| `time.interval_subtract@1.0.0` | `base`: `records`, `remove`: `records` | `records` | `pure` |
| `time.interval_union@1.0.0` | `intervals`: `records` | `records` | `pure` |
| `time.match_event_ticks_int@1.0.0` | `early`: `int64`, `expected`: `array`, `late`: `int64`, `observed`: `array` | `object` | `pure` |
| `time.normalize@1.0.0` | `time`: `string` | `string` | `pure` |
| `time.overlap_profile@1.0.0` | `intervals`: `records`, `period`: `object` | `records` | `pure` |
| `time.pair_all_interval_overlaps@1.0.0` | `left`: `records`, `right`: `records` | `records` | `pure` |
| `time.pair_interval_overlaps@1.0.0` | `left`: `records`, `right`: `records` | `records` | `pure` |
| `time.quorum_availability_int@1.0.0` | `intervals`: `records`, `period`: `object`, `quorum`: `int64` | `records` | `pure` |
| `time.rfc3339_to_unix@1.0.0` | `time`: `string` | `int64` | `pure` |
| `time.scheduled_capacity_profile@1.0.0` | `default_capacity`: `int64`, `demands`: `records`, `overrides`: `records`, `window`: `object` | `records` | `pure` |
| `time.scheduled_capacity_totals@1.0.0` | `default_capacity`: `int64`, `demands`: `records`, `overrides`: `records`, `window`: `object` | `object` | `pure` |
| `time.session_windows@1.0.0` | `max_gap`: `int64`, `ticks`: `array` | `records` | `pure` |
| `time.source_coverage_histogram_int@1.0.0` | `intervals`: `records`, `period`: `object` | `records` | `pure` |
| `time.split_intervals_by_grid_int@1.0.0` | `origin`: `int64`, `rows`: `records`, `width`: `int64` | `records` | `pure` |
| `time.unix_to_rfc3339@1.0.0` | `seconds`: `int64` | `string` | `pure` |
| `time.walk_forward_windows_int@1.0.0` | `end`: `int64`, `expanding`: `bool`, `gap`: `int64`, `start`: `int64`, `step`: `int64`, `train_width`: `int64`, `validation_width`: `int64` | `records` | `pure` |
| `time.weighted_overlap_profile@1.0.0` | `demands`: `records`, `window`: `object` | `records` | `pure` |
| `time.window@1.0.0` | `end`: `int64`, `rows`: `records`, `seconds`: `int64` | `records` | `pure` |
| `trace.audit_parent_relationships@1.0.0` | `rows`: `records` | `object` | `pure` |
| `trace.decode_traceparent@1.0.0` | `value`: `string` | `object` | `pure` |
| `trace.decode_tracestate@1.0.0` | `value`: `string` | `records` | `pure` |
| `trace.span_wall_time_int@1.0.0` | `spans`: `records` | `records` | `pure` |
| `units.convert_exact@1.0.0` | `from`: `string`, `to`: `string`, `value`: `int64` | `int64` | `pure` |
| `units.parse_byte_quantity@1.0.0` | `text`: `string` | `int64` | `pure` |
| `url.audit_query_key_shape@1.0.0` | `query`: `string`, `rules`: `records` | `object` | `pure` |
| `url.compare_query_multisets@1.0.0` | `after`: `string`, `before`: `string` | `object` | `pure` |
| `url.encode_path_segment@1.0.0` | `segment`: `string` | `string` | `pure` |
| `url.encode_query_pairs@1.0.0` | `pairs`: `records` | `string` | `pure` |
| `url.filter_https_paths@1.0.0` | `host`: `string`, `items`: `array`, `max_bytes`: `int64`, `path_prefix`: `string` | `array` | `pure` |
| `url.parse_http@1.0.0` | `url`: `string` | `object` | `pure` |
| `url.query_pairs@1.0.0` | `query`: `string` | `records` | `pure` |
| `url.resolve_http@1.0.0` | `base`: `string`, `reference`: `string` | `string` | `pure` |
| `version.order_saved_semver@1.0.0` | `versions`: `array` | `records` | `pure` |
| `vtt.decode@1.0.0` | `text`: `string` | `records` | `pure` |
| `vtt.encode@1.0.0` | `rows`: `records` | `string` | `pure` |
| `wordml.direct_body_paragraphs@1.0.0` | `text`: `string` | `records` | `pure` |
| `wordml.direct_body_table_cells@1.0.0` | `text`: `string` | `records` | `pure` |
| `wordml.encode_docx_text@1.0.0` | `paragraphs`: `array` | `string` | `pure` |
| `worksheet.decode_dbf_records@1.0.0` | `data`: `string` | `records` | `pure` |
| `worksheet.decode_exported_cells@1.0.0` | `shared_strings`: `array`, `text`: `string` | `records` | `pure` |
| `worksheet.decode_ods_cells@1.0.0` | `column_limit`: `int64`, `row_limit`: `int64`, `sheet`: `string`, `text`: `string` | `records` | `pure` |
| `worksheet.decode_shared_strings@1.0.0` | `text`: `string` | `array` | `pure` |
| `worksheet.decode_sparse@1.0.0` | `text`: `string` | `records` | `pure` |
| `worksheet.decode_sylk_cells@1.0.0` | `text`: `string` | `records` | `pure` |
| `worksheet.encode_xlsx_text@1.0.0` | `columns`: `array`, `rows`: `records`, `sheet`: `string` | `string` | `pure` |
| `worksheet.encode_xlsx_typed@1.0.0` | `columns`: `records`, `rows`: `records`, `sheet`: `string` | `string` | `pure` |
| `worksheet.inspect_dbf_schema@1.0.0` | `data`: `string` | `object` | `pure` |
| `worksheet.resolve_member@1.0.0` | `relationships`: `string`, `sheet`: `string`, `workbook`: `string` | `string` | `pure` |
| `xml.attribute_rows@1.0.0` | `columns`: `records`, `path`: `records`, `text`: `string` | `records` | `pure` |
| `xml.audit_direct_child_cardinality@1.0.0` | `child`: `object`, `max`: `int64`, `min`: `int64`, `parent`: `object`, `text`: `string` | `object` | `pure` |
| `xml.audit_expanded_namespace_usage@1.0.0` | `allowed_namespaces`: `array`, `text`: `string` | `object` | `pure` |
| `xml.audit_xsi_nil_content@1.0.0` | `text`: `string` | `records` | `pure` |
| `xml.compare_keyed_attribute_observations@1.0.0` | `after`: `string`, `attribute`: `object`, `before`: `string`, `element`: `object`, `key`: `object` | `object` | `pure` |
| `xml.export_records@1.0.0` | `columns`: `array`, `root`: `string`, `row`: `string`, `rows`: `records`, `schema`: `object` | `string` | `pure` |
| `xml.group_leaf_text_by_qualified_attribute@1.0.0` | `attribute`: `object`, `element`: `object`, `text`: `string` | `records` | `pure` |
| `xml.group_leaf_values_by_parent_name@1.0.0` | `target`: `object`, `text`: `string` | `records` | `pure` |
| `xml.import_records@1.0.0` | `columns`: `array`, `root`: `string`, `row`: `string`, `schema`: `object`, `text`: `string` | `records` | `pure` |
| `xml.join_leaf_text_by_sibling_key@1.0.0` | `key`: `object`, `parent`: `object`, `text`: `string`, `value`: `object` | `records` | `pure` |
| `xml.profile_element_paths@1.0.0` | `text`: `string` | `records` | `pure` |
| `xml.project_base_declaration_trails@1.0.0` | `text`: `string` | `records` | `pure` |
| `xml.project_direct_child_attributes@1.0.0` | `child`: `object`, `columns`: `records`, `parent`: `object`, `text`: `string` | `records` | `pure` |
| `xml.project_direct_child_text@1.0.0` | `columns`: `records`, `parent`: `object`, `text`: `string` | `records` | `pure` |
| `xml.project_effective_space_policy@1.0.0` | `text`: `string` | `records` | `pure` |
| `xml.project_expanded_ancestor_paths@1.0.0` | `target`: `object`, `text`: `string` | `records` | `pure` |
| `xml.project_expanded_child_sequence@1.0.0` | `parent`: `object`, `text`: `string` | `records` | `pure` |
| `xml.project_expanded_tree_index@1.0.0` | `text`: `string` | `records` | `pure` |
| `xml.project_inherited_language_records@1.0.0` | `target`: `object`, `text`: `string` | `records` | `pure` |
| `xml.project_linked_attribute_reference_edges@1.0.0` | `element`: `object`, `id`: `object`, `refs`: `object`, `text`: `string` | `object` | `pure` |
| `xml.project_named_leaf_values@1.0.0` | `target`: `object`, `text`: `string` | `records` | `pure` |
| `xml.project_namespace_declaration_scopes@1.0.0` | `text`: `string` | `records` | `pure` |
| `xml.project_qualified_attribute_tokens@1.0.0` | `attribute`: `object`, `element`: `object`, `text`: `string` | `records` | `pure` |
| `xml.project_qualified_path_attribute_presence@1.0.0` | `columns`: `records`, `path`: `array`, `text`: `string` | `records` | `pure` |
| `xml.project_relative_leaf_paths@1.0.0` | `columns`: `records`, `parent`: `object`, `text`: `string` | `records` | `pure` |
| `xml.project_repeated_child_values@1.0.0` | `child`: `object`, `parent`: `object`, `text`: `string` | `records` | `pure` |
| `xml.project_scalar_content_runs@1.0.0` | `target`: `object`, `text`: `string` | `records` | `pure` |
| `xml.project_schema_location_declarations@1.0.0` | `text`: `string` | `records` | `pure` |
| `xml.root_name@1.0.0` | `text`: `string` | `object` | `pure` |
| `xml.select_attribute@1.0.0` | `attribute`: `object`, `path`: `records`, `text`: `string` | `array` | `pure` |
| `xml.select_text@1.0.0` | `path`: `records`, `text`: `string` | `array` | `pure` |
<!-- END GENERATED NATIVE CATALOG -->

## Contracts

All rows inherit the [runtime bounds](formulas.md). Invalid types, absent required fields, invalid patterns or malformed formats return `invalid_input`. Excessive sizes return `limit`. Conflicting IDs return `conflict`. HTML checks can return `source_unavailable`. No row grants access to a service.

- `records.difference_by` requires unique, homogeneous string or integer keys on both sides and preserves left order. `records.unique_by` accepts `first`, `last` or `error`. Sorting is stable. Join uses unique right keys and emits matching pairs. Project keeps only the named columns. Sum and integer arithmetic reject overflow.
- `object.get_*` requires an existing field of the specified type. `object.set_*` returns a modified copy. Equality compares normalized values. Strings and IDs are case-sensitive. Regex matching uses Go syntax with a 1,024-byte pattern limit.
- JSON decoding expects one object. JSON Lines skips empty lines and accepts up to 50,000 objects. Each line is at most 65,536 bytes. CSV uses at most 256 named columns, enforces record width, and escapes formula-like cells when exporting for a spreadsheet. CSV input and output are intended for text fields.
- Time normalization accepts RFC 3339 with optional fractional seconds. Delta subtracts Unix seconds. Windows include events in `(end - seconds, end]` received by `end`. Alert emits once per key at the selected count. Change detection stops at the terminal status. A threshold crossing is an upward transition.
- HTML extraction omits script and style text. Links remain untrusted strings. Feed validates one current and complete section, page number, page count and number of articles. These checks detect format changes. Confidence in the source must come from the reader.
- `http.get@1.0.0` is registered only by an explicit host. It requires `network.get` and a URL string. It returns text for status 200, bounds decompressed content to 1 MiB, and checks each redirect against the origin allowlist. See `TestReaderAndFeed` for the local transport.

## Find operations by their ports

```sh
atomloom atom-search --text geo. --input polygon:array --output records
atomloom atom-search --text geo. --output records --limit 1
```

The search returns pure native atom descriptors only. Repeat `--input`
for additional required name/type pairs. The result shows all matching
atoms as a count and returns up to the requested page length (default
32, maximum 128). If `next` is present, use that exact key with
`--after` and the same filters. Keep the same runtime catalog across
pages. Matching ports are a discovery aid, not a proof that two
operations do the same work.

### Request data and response checks

These pure operations build or check data. They never contact a service. Try the editable
[saved inventory evidence example](../examples/local-inventory-evidence/README.md)
for one typed match and a path segment with reserved characters.

| Operation | Contract and example |
| --- | --- |
| `logic.choose_object@1.0.0` | Takes a boolean `condition` and objects `yes` and `no`. Returns the selected object. Both inputs have already been evaluated. Use a control operator to skip execution of a branch. |
| `records.contains_fields@1.0.0` | Tests whether a single row of `rows` contains all key/value pairs in the nonempty object `fields`. Values use structural equality. A missing field differs from null, and number 7 differs from string "7". Up to 16,384 rows and 128 fields. |
| `url.encode_path_segment@1.0.0` | Encodes one raw `segment` as a URI path component. For example, `a/b` becomes `a%2Fb`. A literal percent sign is escaped again. Empty, dot, dot-dot and control characters are invalid. Limit 4,096 input bytes. Validate the complete destination separately. |

For data revisions with separate observation and availability times, see the
[release-aware keyed join](known-asof.md) and its
[editable monitoring example](../examples/release-aware-monitoring/README.md).

For a local saved UTF-8 multipart email, the [mail inventory](mail-multipart-inventory.md)
reports only declared part types, dispositions and encoded body sizes.

For gradual deviation in ordered signed integer samples, see the
[first cumulative drift signal](metrics-cusum.md), checked with independent
synthetic cases and not a statistical calibration.

Use [literal tag-overlap ranking](record-tag-overlap.md) for a local shortlist
with exact shared and union counts, not an automatic choice or a search fetch.

For confirmation before changing a monitoring state, see
[hysteresis over timestamped readings](metrics-hysteresis.md).
