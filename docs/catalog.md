# Operation catalog

Reproduce the signatures with `go run ./cmd/atomloom atoms`. To regenerate the table from the local CLI, run `python3 scripts/update-catalog.py`; add `--check` to detect stale documentation without editing it. The generator works offline when the Go toolchain and dependencies are already available. Set `GO` if your Go executable is not on PATH.

<!-- BEGIN GENERATED NATIVE CATALOG -->

**508 native operations** registered by the CLI. This generated count excludes composed formulas, packs, and host-only connectors.

| Operation@version | Required ports | Result | Effect |
| --- | --- | --- | --- |
| `archive.cpio_newc_create_bytes@1.0.0` | `entries`: `records` | `string` | `pure` |
| `archive.cpio_newc_list@1.0.0` | `data`: `string` | `records` | `pure` |
| `archive.cpio_newc_read_bytes@1.0.0` | `data`: `string`, `path`: `string` | `string` | `pure` |
| `archive.cpio_newc_read_text@1.0.0` | `data`: `string`, `path`: `string` | `string` | `pure` |
| `archive.gzip_decode_bytes@1.0.0` | `data`: `string` | `string` | `pure` |
| `archive.gzip_decode_text@1.0.0` | `data`: `string` | `string` | `pure` |
| `archive.gzip_encode_bytes@1.0.0` | `data`: `string` | `string` | `pure` |
| `archive.gzip_encode_text@1.0.0` | `text`: `string` | `string` | `pure` |
| `archive.tar_create_bytes@1.0.0` | `entries`: `records` | `string` | `pure` |
| `archive.tar_list@1.0.0` | `data`: `string` | `records` | `pure` |
| `archive.tar_read_bytes@1.0.0` | `data`: `string`, `path`: `string` | `string` | `pure` |
| `archive.tar_read_text@1.0.0` | `data`: `string`, `path`: `string` | `string` | `pure` |
| `archive.zip_create_bytes@1.0.0` | `entries`: `records` | `string` | `pure` |
| `archive.zip_create_text@1.0.0` | `entries`: `records` | `string` | `pure` |
| `archive.zip_list@1.0.0` | `data`: `string` | `records` | `pure` |
| `archive.zip_metadata_changes@1.0.0` | `after`: `string`, `before`: `string` | `records` | `pure` |
| `archive.zip_read_bytes@1.0.0` | `data`: `string`, `path`: `string` | `string` | `pure` |
| `archive.zip_read_text@1.0.0` | `data`: `string`, `path`: `string` | `string` | `pure` |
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
| `audio.wav_pcm16_clip@1.0.0` | `data`: `string`, `end_frame`: `int64`, `start_frame`: `int64` | `string` | `pure` |
| `audio.wav_pcm16_info@1.0.0` | `data`: `string` | `object` | `pure` |
| `audio.wav_pcm16_mono_summary@1.0.0` | `data`: `string` | `object` | `pure` |
| `audio.wav_pcm16_quiet_runs@1.0.0` | `data`: `string`, `min_frames`: `int64`, `threshold_abs`: `int64` | `records` | `pure` |
| `audio.wav_pcm16_stereo_balance_windows@1.0.0` | `data`: `string`, `window_frames`: `int64` | `records` | `pure` |
| `audio.wav_pcm16_window_levels@1.0.0` | `data`: `string`, `window_frames`: `int64` | `records` | `pure` |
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
| `contact.decode_vcard@1.0.0` | `text`: `string` | `records` | `pure` |
| `contact.encode_vcard@1.0.0` | `contacts`: `records` | `string` | `pure` |
| `csv.decode@1.0.0` | `text`: `string` | `records` | `pure` |
| `csv.decode_typed@1.0.0` | `schema`: `object`, `text`: `string` | `records` | `pure` |
| `csv.export@1.0.0` | `columns`: `array`, `rows`: `records` | `string` | `pure` |
| `csv.export_escape_locations@1.0.0` | `columns`: `array`, `rows`: `records` | `records` | `pure` |
| `csv.export_typed@1.0.0` | `columns`: `array`, `rows`: `records`, `schema`: `object` | `string` | `pure` |
| `csv.inspect@1.0.0` | `text`: `string` | `object` | `pure` |
| `csv.require_header@1.0.0` | `columns`: `array`, `text`: `string` | `string` | `pure` |
| `digest.sha256@1.0.0` | `text`: `string` | `string` | `pure` |
| `dsv.audit_delimiters@1.0.0` | `candidates`: `array`, `columns`: `array`, `schema`: `object`, `text`: `string` | `object` | `pure` |
| `dsv.audit_typed_cells@1.0.0` | `delimiter`: `string`, `example_limit`: `int64`, `schema`: `object`, `text`: `string` | `object` | `pure` |
| `dsv.decode_typed@1.0.0` | `delimiter`: `string`, `schema`: `object`, `text`: `string` | `records` | `pure` |
| `dsv.export_typed@1.0.0` | `columns`: `array`, `delimiter`: `string`, `rows`: `records`, `schema`: `object` | `string` | `pure` |
| `encoding.base64_decode@1.0.0` | `text`: `string` | `string` | `pure` |
| `encoding.base64_encode@1.0.0` | `text`: `string` | `string` | `pure` |
| `encoding.utf16_decode@1.0.0` | `bom`: `string`, `data`: `string`, `endian`: `string` | `string` | `pure` |
| `encoding.utf16_encode@1.0.0` | `bom`: `string`, `endian`: `string`, `text`: `string` | `string` | `pure` |
| `encoding.windows1251_decode@1.0.0` | `data`: `string` | `string` | `pure` |
| `epub.spine_members@1.0.0` | `container`: `string`, `package`: `string` | `records` | `pure` |
| `feed.changed_content@1.0.0` | `after`: `records`, `before`: `records` | `records` | `pure` |
| `feed.merge_identity@1.0.0` | `first`: `records`, `second`: `records` | `records` | `pure` |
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
| `git.decode_numstat_z@1.0.0` | `data`: `string` | `records` | `pure` |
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
| `graph.reachable@1.0.0` | `edges`: `records`, `nodes`: `records`, `start`: `string` | `array` | `pure` |
| `graph.ready_after@1.0.0` | `completed`: `array`, `edges`: `records`, `nodes`: `records` | `array` | `pure` |
| `graph.ready_batches@1.0.0` | `edges`: `records`, `nodes`: `records` | `records` | `pure` |
| `graph.required_path_nodes@1.0.0` | `edges`: `records`, `nodes`: `records`, `start`: `string`, `target`: `string` | `object` | `pure` |
| `graph.shortest_path_hops@1.0.0` | `edges`: `records`, `nodes`: `records`, `start`: `string`, `target`: `string` | `object` | `pure` |
| `graph.strong_components@1.0.0` | `edges`: `records`, `nodes`: `records` | `records` | `pure` |
| `graph.transitive_redundancies@1.0.0` | `edges`: `records`, `nodes`: `records` | `records` | `pure` |
| `history.append_int_changes@1.0.0` | `at`: `int64`, `capacity`: `int64`, `history`: `object`, `key`: `string`, `point_value`: `string`, `rows`: `records`, `value`: `string` | `object` | `pure` |
| `history.seed_int_points@1.0.0` | `at`: `int64`, `capacity`: `int64`, `history`: `object`, `key`: `string`, `point_value`: `string`, `rows`: `records`, `value`: `string` | `object` | `pure` |
| `html.card_fields@1.0.0` | `card_selector`: `string`, `fields`: `records`, `html`: `string` | `records` | `pure` |
| `html.document_metadata@1.0.0` | `html`: `string` | `object` | `pure` |
| `html.extract@1.0.0` | `html`: `string` | `object` | `pure` |
| `html.feed@1.0.0` | `html`: `string`, `page`: `int64`, `pages`: `int64` | `records` | `pure` |
| `html.inline_script_text@1.0.0` | `html`: `string`, `type`: `string` | `records` | `pure` |
| `html.jsonld_blocks@1.0.0` | `html`: `string` | `records` | `pure` |
| `html.outline@1.0.0` | `html`: `string` | `records` | `pure` |
| `html.render_static_table@1.0.0` | `caption`: `string`, `columns`: `records`, `rows`: `records` | `string` | `pure` |
| `html.select_attributes@1.0.0` | `attributes`: `array`, `html`: `string`, `selector`: `string` | `records` | `pure` |
| `html.select_elements@1.0.0` | `html`: `string`, `selector`: `string` | `records` | `pure` |
| `html.select_groups@1.0.0` | `descendant_selector`: `string`, `group_selector`: `string`, `html`: `string` | `records` | `pure` |
| `html.table_grid@1.0.0` | `html`: `string`, `index`: `int64` | `object` | `pure` |
| `html.table_grid_spans@1.0.0` | `html`: `string`, `index`: `int64` | `object` | `pure` |
| `http.decode_cache_control@1.0.0` | `lines`: `array` | `records` | `pure` |
| `http.decode_content_disposition@1.0.0` | `values`: `array` | `object` | `pure` |
| `http.decode_content_range@1.0.0` | `values`: `array` | `object` | `pure` |
| `http.decode_etag@1.0.0` | `values`: `array` | `object` | `pure` |
| `http.decode_link_header@1.0.0` | `value`: `string` | `records` | `pure` |
| `http.decode_retry_after@1.0.0` | `reference_unix`: `int64`, `values`: `array` | `object` | `pure` |
| `http.match_if_none_match@1.0.0` | `current_values`: `array`, `exists`: `bool`, `request_values`: `array` | `object` | `pure` |
| `image.contain_dimensions@1.0.0` | `box_height`: `int64`, `box_width`: `int64`, `height`: `int64`, `upscale`: `bool`, `width`: `int64` | `object` | `pure` |
| `image.crop_png@1.0.0` | `data`: `string`, `height`: `int64`, `width`: `int64`, `x`: `int64`, `y`: `int64` | `string` | `pure` |
| `image.diff_mask_png_rgba8@1.0.0` | `after`: `string`, `before`: `string` | `string` | `pure` |
| `image.diff_png_rgba8@1.0.0` | `after`: `string`, `before`: `string` | `object` | `pure` |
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
| `json.merge_three_way@1.0.0` | `base`: `object`, `left`: `object`, `right`: `object` | `object` | `pure` |
| `json.pointer_get@1.0.0` | `document`: `object`, `pointer`: `string` | `object` | `pure` |
| `json.pointer_remove@1.0.0` | `document`: `object`, `pointer`: `string` | `object` | `pure` |
| `json.pointer_replace@1.0.0` | `document`: `object`, `pointer`: `string`, `replacement`: `object` | `object` | `pure` |
| `json.profile_paths@1.0.0` | `text`: `string` | `records` | `pure` |
| `json.read_scalar_text@1.0.0` | `fallback`: `string`, `kind`: `string`, `pointer`: `string`, `text`: `string` | `string` | `pure` |
| `json.read_string_array@1.0.0` | `pointer`: `string`, `text`: `string` | `array` | `pure` |
| `json.validate_structure@1.0.0` | `schema`: `object`, `text`: `string` | `records` | `pure` |
| `jsonfeed.decode@1.0.0` | `source`: `string`, `text`: `string` | `records` | `pure` |
| `jsonl.decode@1.0.0` | `text`: `string` | `records` | `pure` |
| `jsonl.encode@1.0.0` | `rows`: `records` | `string` | `pure` |
| `jsonseq.decode@1.0.0` | `text`: `string` | `array` | `pure` |
| `jsonseq.encode@1.0.0` | `values`: `array` | `string` | `pure` |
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
| `logs.decode_syslog@1.0.0` | `text`: `string` | `records` | `pure` |
| `mail.declared_media_type@1.0.0` | `message`: `string` | `object` | `pure` |
| `mail.decode_plain_text_body@1.0.0` | `message`: `string` | `string` | `pure` |
| `mail.encode_plain_report_eml@1.0.0` | `body`: `string`, `subject`: `string` | `string` | `pure` |
| `mail.header_values@1.0.0` | `message`: `string`, `names`: `array` | `records` | `pure` |
| `mail.multipart_inventory@1.0.0` | `message`: `string` | `records` | `pure` |
| `markdown.code_blocks@1.0.0` | `text`: `string` | `records` | `pure` |
| `markdown.headings@1.0.0` | `text`: `string` | `records` | `pure` |
| `markdown.sections@1.0.0` | `level`: `int64`, `text`: `string` | `records` | `pure` |
| `metrics.binary_score_auc_int@1.0.0` | `rows`: `records` | `object` | `pure` |
| `metrics.binary_score_curve_int@1.0.0` | `rows`: `records` | `records` | `pure` |
| `metrics.bucket_last_int@1.0.0` | `origin`: `int64`, `samples`: `records`, `through`: `int64`, `width`: `int64` | `records` | `pure` |
| `metrics.bucket_regular_edges_int@1.0.0` | `end`: `int64`, `samples`: `records`, `start`: `int64`, `step`: `int64`, `width`: `int64` | `records` | `pure` |
| `metrics.bucket_regular_int@1.0.0` | `end`: `int64`, `samples`: `records`, `start`: `int64`, `step`: `int64`, `width`: `int64` | `records` | `pure` |
| `metrics.bucket_stats_int@1.0.0` | `origin`: `int64`, `samples`: `records`, `through`: `int64`, `width`: `int64` | `records` | `pure` |
| `metrics.classification_confusion@1.0.0` | `classes`: `array`, `rows`: `records` | `object` | `pure` |
| `metrics.compare_aligned_lags_int@1.0.0` | `lags`: `array`, `left`: `records`, `right`: `records` | `records` | `pure` |
| `metrics.counter_intervals_int@1.0.0` | `max_gap`: `int64`, `samples`: `records` | `records` | `pure` |
| `metrics.covariance_int@1.0.0` | `mode`: `string`, `rows`: `records`, `x`: `string`, `y`: `string` | `object` | `pure` |
| `metrics.cusum_first_signal_int@1.0.0` | `allowance`: `int64`, `samples`: `records`, `target`: `int64`, `threshold`: `int64` | `object` | `pure` |
| `metrics.deltas@1.0.0` | `samples`: `array` | `array` | `pure` |
| `metrics.fresh_value_band_runs_int@1.0.0` | `end`: `int64`, `high`: `int64`, `low`: `int64`, `max_age`: `int64`, `samples`: `records`, `start`: `int64` | `records` | `pure` |
| `metrics.freshness_profile_int@1.0.0` | `end`: `int64`, `max_age`: `int64`, `samples`: `records`, `start`: `int64` | `records` | `pure` |
| `metrics.freshness_summary@1.0.0` | `end`: `int64`, `max_age`: `int64`, `samples`: `records`, `start`: `int64` | `object` | `pure` |
| `metrics.histogram@1.0.0` | `bounds`: `array`, `samples`: `array` | `object` | `pure` |
| `metrics.hysteresis_events_int@1.0.0` | `enter_count`: `int64`, `enter_threshold`: `int64`, `exit_count`: `int64`, `exit_threshold`: `int64`, `max_interval`: `int64`, `samples`: `records` | `records` | `pure` |
| `metrics.kaplan_meier_int@1.0.0` | `observations`: `records` | `records` | `pure` |
| `metrics.linear_fit_int@1.0.0` | `rows`: `records`, `x`: `string`, `y`: `string` | `object` | `pure` |
| `metrics.linear_integral_rational_int@1.0.0` | `end`: `int64`, `max_gap`: `int64`, `samples`: `records`, `start`: `int64` | `object` | `pure` |
| `metrics.linear_resample_rational_int@1.0.0` | `max_gap`: `int64`, `samples`: `records`, `times`: `array` | `records` | `pure` |
| `metrics.max_drop_int@1.0.0` | `samples`: `array` | `object` | `pure` |
| `metrics.paired_error_int@1.0.0` | `actual`: `string`, `expected`: `string`, `rows`: `records`, `tolerance`: `int64` | `object` | `pure` |
| `metrics.paired_order_agreement_int@1.0.0` | `rows`: `records` | `object` | `pure` |
| `metrics.percentile_nearest_rank@1.0.0` | `percentile`: `int64`, `samples`: `array` | `int64` | `pure` |
| `metrics.pool_windows@1.0.0` | `windows`: `records` | `array` | `pure` |
| `metrics.prometheus_text_samples@1.0.0` | `text`: `string` | `records` | `pure` |
| `metrics.robust_spread_int@1.0.0` | `samples`: `array` | `object` | `pure` |
| `metrics.rolling_extrema_int@1.0.0` | `samples`: `array`, `size`: `int64` | `records` | `pure` |
| `metrics.rolling_sum@1.0.0` | `samples`: `array`, `size`: `int64` | `array` | `pure` |
| `metrics.step_integral_int@1.0.0` | `end`: `int64`, `samples`: `records`, `start`: `int64` | `int64` | `pure` |
| `metrics.step_resample_int@1.0.0` | `samples`: `records`, `times`: `array` | `records` | `pure` |
| `metrics.theil_sen_slope_int@1.0.0` | `rows`: `records`, `x`: `string`, `y`: `string` | `object` | `pure` |
| `metrics.threshold_count@1.0.0` | `samples`: `array`, `threshold`: `int64` | `object` | `pure` |
| `metrics.time_weighted_quantiles_int@1.0.0` | `end`: `int64`, `max_age`: `int64`, `percentiles`: `array`, `samples`: `records`, `start`: `int64` | `object` | `pure` |
| `metrics.trailing_time_stats_int@1.0.0` | `samples`: `records`, `width`: `int64` | `records` | `pure` |
| `metrics.violation_runs@1.0.0` | `samples`: `array`, `threshold`: `int64` | `records` | `pure` |
| `metrics.weighted_quantile_int@1.0.0` | `percentile`: `int64`, `samples`: `records` | `int64` | `pure` |
| `metrics.weighted_rank_int@1.0.0` | `queries`: `array`, `samples`: `records` | `records` | `pure` |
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
| `openapi.operations@1.0.0` | `text`: `string` | `records` | `pure` |
| `openapi.select_operation@1.0.0` | `method`: `string`, `path`: `string`, `text`: `string` | `object` | `pure` |
| `opml.subscriptions@1.0.0` | `text`: `string` | `records` | `pure` |
| `parcel.billable_weight_g@1.0.0` | `actual_g`: `int64`, `increment_g`: `int64`, `minimum_g`: `int64`, `rounding`: `string`, `volumetric_g`: `int64` | `int64` | `pure` |
| `parcel.dimension_check_mm@1.0.0` | `height_mm`: `int64`, `length_mm`: `int64`, `max_height_mm`: `int64`, `max_length_mm`: `int64`, `max_length_plus_girth_mm`: `int64`, `max_width_mm`: `int64`, `width_mm`: `int64` | `object` | `pure` |
| `parcel.incremental_price@1.0.0` | `base_price`: `money`, `billable_g`: `int64`, `included_g`: `int64`, `increment_g`: `int64`, `increment_price`: `money` | `money` | `pure` |
| `parcel.volumetric_weight_g@1.0.0` | `divisor_cm3_per_kg`: `int64`, `height_mm`: `int64`, `length_mm`: `int64`, `width_mm`: `int64` | `int64` | `pure` |
| `parcel.weight_band_price@1.0.0` | `bands`: `records`, `billable_g`: `int64` | `money` | `pure` |
| `plist.decode_xml_dict@1.0.0` | `text`: `string` | `object` | `pure` |
| `property.combine_house_registry@1.0.0` | `avito`: `object`, `avito_context`: `object`, `cian`: `object`, `cian_context`: `object` | `object` | `pure` |
| `property.prepare_house_polygon@1.0.0` | `capture`: `object`, `polygon`: `array`, `previous`: `object`, `source`: `string` | `object` | `pure` |
| `property.reconcile_house_capture@1.0.0` | `prepared`: `object` | `object` | `pure` |
| `property.reconcile_scan@1.0.0` | `previous`: `object`, `scan`: `object` | `object` | `pure` |
| `property.rows_from_cards@1.0.0` | `cards`: `records`, `currency`: `string`, `minor_digits`: `int64` | `records` | `pure` |
| `property.scan_from_rows@1.0.0` | `captured_at`: `int64`, `complete`: `bool`, `rows`: `records`, `scope`: `string`, `source`: `string` | `object` | `pure` |
| `quality.audit_compound_reference@1.0.0` | `children`: `records`, `keys`: `records`, `references`: `records`, `witness_limit`: `int64` | `object` | `pure` |
| `quality.audit_int_relations@1.0.0` | `rows`: `records`, `rules`: `records`, `witness_limit`: `int64` | `object` | `pure` |
| `quality.audit_portable_paths@1.0.0` | `entries`: `records`, `witness_limit`: `int64` | `object` | `pure` |
| `quality.audit_presence_rules@1.0.0` | `rows`: `records`, `rules`: `records`, `witness_limit`: `int64` | `object` | `pure` |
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
| `records.align_left_by@1.0.0` | `key`: `string`, `lookup`: `records`, `lookup_field`: `string`, `row_field`: `string`, `rows`: `records` | `records` | `pure` |
| `records.audit_release_deadlines_int@1.0.0` | `cutoff`: `int64`, `expected`: `records`, `receipts`: `records` | `records` | `pure` |
| `records.audit_rollforward_int@1.0.0` | `closing`: `records`, `movements`: `records`, `opening`: `records` | `records` | `pure` |
| `records.audit_sequence_reconciliation@1.0.0` | `first`: `int64`, `last`: `int64`, `left`: `records`, `right`: `records`, `witness_limit`: `int64` | `object` | `pure` |
| `records.audit_source_agreement@1.0.0` | `key_field`: `string`, `kind`: `string`, `rows`: `records`, `source_field`: `string`, `sources`: `array`, `value_field`: `string` | `records` | `pure` |
| `records.coalesce_fields@1.0.0` | `fields`: `array`, `output`: `string`, `rows`: `records`, `source`: `string` | `records` | `pure` |
| `records.collect_pointer_objects@1.0.0` | `pointer`: `string`, `rows`: `records`, `skip_null`: `bool` | `records` | `pure` |
| `records.collect_pointer_strings@1.0.0` | `pointer`: `string`, `rows`: `records` | `array` | `pure` |
| `records.concat@1.0.0` | `more`: `records`, `rows`: `records` | `records` | `pure` |
| `records.contains_fields@1.0.0` | `fields`: `object`, `rows`: `records` | `bool` | `pure` |
| `records.count@1.0.0` | `rows`: `records` | `int64` | `pure` |
| `records.count_distinct@1.0.0` | `field`: `string`, `rows`: `records` | `int64` | `pure` |
| `records.dense_rank_by@1.0.0` | `order`: `records`, `rows`: `records` | `records` | `pure` |
| `records.difference_by@1.0.0` | `exclude`: `records`, `key`: `string`, `rows`: `records` | `records` | `pure` |
| `records.drop_columns@1.0.0` | `columns`: `array`, `missing`: `string`, `rows`: `records` | `records` | `pure` |
| `records.expand_array_field@1.0.0` | `field`: `string`, `index_field`: `string`, `item_field`: `string`, `rows`: `records` | `records` | `pure` |
| `records.fill_missing@1.0.0` | `defaults`: `object`, `rows`: `records` | `records` | `pure` |
| `records.forward_fill_grouped@1.0.0` | `field`: `string`, `group`: `string`, `rows`: `records` | `records` | `pure` |
| `records.group_count@1.0.0` | `key`: `string`, `rows`: `records` | `object` | `pure` |
| `records.group_count_compound@1.0.0` | `keys`: `array`, `rows`: `records` | `records` | `pure` |
| `records.group_distinct_count@1.0.0` | `field`: `string`, `group`: `string`, `rows`: `records` | `records` | `pure` |
| `records.group_lag@1.0.0` | `field`: `string`, `key`: `string`, `offset`: `int64`, `output`: `string`, `rows`: `records` | `records` | `pure` |
| `records.group_percentile_int@1.0.0` | `field`: `string`, `key`: `string`, `percentile`: `int64`, `rows`: `records` | `records` | `pure` |
| `records.group_rolling_sum_int@1.0.0` | `key`: `string`, `output`: `string`, `rows`: `records`, `value`: `string`, `window`: `int64` | `records` | `pure` |
| `records.group_rows@1.0.0` | `field`: `string`, `rows`: `records` | `object` | `pure` |
| `records.group_running_sum_int@1.0.0` | `key`: `string`, `output`: `string`, `rows`: `records`, `value`: `string` | `records` | `pure` |
| `records.group_stats_int@1.0.0` | `field`: `string`, `key`: `string`, `rows`: `records` | `records` | `pure` |
| `records.group_weighted_mean_int@1.0.0` | `key`: `string`, `rows`: `records`, `value`: `string`, `weight`: `string` | `records` | `pure` |
| `records.histogram_int@1.0.0` | `edges`: `array`, `field`: `string`, `rows`: `records` | `object` | `pure` |
| `records.join@1.0.0` | `key`: `string`, `right`: `records`, `rows`: `records` | `records` | `pure` |
| `records.join_anti@1.0.0` | `left`: `records`, `left_keys`: `array`, `right`: `records`, `right_keys`: `array` | `records` | `pure` |
| `records.join_asof@1.0.0` | `left`: `records`, `left_time`: `string`, `right`: `records`, `right_time`: `string`, `tolerance`: `int64` | `records` | `pure` |
| `records.join_asof_keyed@1.0.0` | `left`: `records`, `left_key`: `string`, `left_tick`: `string`, `max_age`: `int64`, `right`: `records`, `right_key`: `string`, `right_tick`: `string` | `records` | `pure` |
| `records.join_full@1.0.0` | `left`: `records`, `left_keys`: `array`, `right`: `records`, `right_keys`: `array` | `records` | `pure` |
| `records.join_inner@1.0.0` | `left`: `records`, `left_keys`: `array`, `right`: `records`, `right_keys`: `array` | `records` | `pure` |
| `records.join_known_asof_keyed@1.0.0` | `left`: `records`, `left_decision`: `string`, `left_key`: `string`, `max_age`: `int64`, `right`: `records`, `right_available`: `string`, `right_key`: `string`, `right_observed`: `string` | `records` | `pure` |
| `records.join_left@1.0.0` | `left`: `records`, `left_keys`: `array`, `right`: `records`, `right_keys`: `array` | `records` | `pure` |
| `records.join_semi@1.0.0` | `left`: `records`, `left_keys`: `array`, `right`: `records`, `right_keys`: `array` | `records` | `pure` |
| `records.latest_by@1.0.0` | `key`: `string`, `revision`: `string`, `rows`: `records` | `records` | `pure` |
| `records.map_value_aliases@1.0.0` | `aliases`: `records`, `field`: `string`, `missing`: `string`, `output`: `string`, `rows`: `records` | `records` | `pure` |
| `records.match_ordered_quantities_int@1.0.0` | `demand`: `records`, `supply`: `records` | `object` | `pure` |
| `records.max_int@1.0.0` | `field`: `string`, `rows`: `records` | `int64` | `pure` |
| `records.mean_int@1.0.0` | `field`: `string`, `rows`: `records` | `int64` | `pure` |
| `records.median_int@1.0.0` | `field`: `string`, `rows`: `records` | `int64` | `pure` |
| `records.merge_three_way@1.0.0` | `base`: `records`, `key`: `string`, `left`: `records`, `right`: `records` | `object` | `pure` |
| `records.min_int@1.0.0` | `field`: `string`, `rows`: `records` | `int64` | `pure` |
| `records.multiset_diff@1.0.0` | `after`: `records`, `before`: `records` | `records` | `pure` |
| `records.observation_history@1.0.0` | `reports`: `records`, `subjects`: `records` | `records` | `pure` |
| `records.observation_revision_history_int@1.0.0` | `cutoff`: `int64`, `rows`: `records` | `records` | `pure` |
| `records.order_by@1.0.0` | `order`: `records`, `rows`: `records` | `records` | `pure` |
| `records.pareto_frontier_int@1.0.0` | `objectives`: `object`, `rows`: `records` | `records` | `pure` |
| `records.partition_by@1.0.0` | `keys`: `records`, `rows`: `records` | `records` | `pure` |
| `records.pivot_fields@1.0.0` | `fields`: `array`, `keys`: `array`, `rows`: `records` | `records` | `pure` |
| `records.pivot_sparse@1.0.0` | `column_field`: `string`, `columns`: `records`, `keys`: `array`, `rows`: `records`, `value_field`: `string` | `records` | `pure` |
| `records.pointer_presence@1.0.0` | `columns`: `object`, `rows`: `records` | `records` | `pure` |
| `records.project@1.0.0` | `columns`: `array`, `rows`: `records` | `records` | `pure` |
| `records.project_mapping@1.0.0` | `columns`: `object`, `rows`: `records` | `records` | `pure` |
| `records.project_pointers@1.0.0` | `columns`: `object`, `missing`: `string`, `rows`: `records` | `records` | `pure` |
| `records.rank_tag_overlap@1.0.0` | `limit`: `int64`, `query`: `array`, `rows`: `records` | `records` | `pure` |
| `records.rename_field@1.0.0` | `from`: `string`, `rows`: `records`, `to`: `string` | `records` | `pure` |
| `records.resolve_alias_chains@1.0.0` | `aliases`: `records` | `records` | `pure` |
| `records.scoped_presence@1.0.0` | `before`: `records`, `coverage`: `records`, `key_field`: `string`, `observed`: `records`, `scope_field`: `string` | `records` | `pure` |
| `records.sequence_dedup@1.0.0` | `field`: `string`, `first`: `int64`, `last`: `int64`, `rows`: `records` | `records` | `pure` |
| `records.sequence_gaps@1.0.0` | `field`: `string`, `first`: `int64`, `last`: `int64`, `rows`: `records` | `records` | `pure` |
| `records.snapshot_apply@1.0.0` | `base`: `records`, `changes`: `records`, `key`: `string` | `records` | `pure` |
| `records.snapshot_diff@1.0.0` | `after`: `records`, `before`: `records`, `key`: `string` | `records` | `pure` |
| `records.snapshot_field_changes@1.0.0` | `changes`: `records`, `fields`: `array` | `records` | `pure` |
| `records.snapshot_field_summary@1.0.0` | `changes`: `records`, `fields`: `array` | `object` | `pure` |
| `records.sort_by@1.0.0` | `key`: `string`, `rows`: `records` | `records` | `pure` |
| `records.sum@1.0.0` | `key`: `string`, `rows`: `records` | `int64` | `pure` |
| `records.top_int@1.0.0` | `count`: `int64`, `field`: `string`, `rows`: `records` | `records` | `pure` |
| `records.unique_by@1.0.0` | `key`: `string`, `policy`: `string`, `rows`: `records` | `records` | `pure` |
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
| `sitemap.decode@1.0.0` | `origin`: `string`, `text`: `string` | `object` | `pure` |
| `source.inventory@1.0.0` | `evidence`: `records`, `manifest`: `string`, `manifest_sha256`: `string`, `policy`: `string` | `object` | `pure` |
| `sql.sqlite_foreign_key_projection@1.0.0` | `rows`: `records` | `records` | `pure` |
| `sql.sqlite_guarded_update_plan@1.0.0` | `expected`: `object`, `key`: `object`, `replace`: `object`, `table`: `string` | `object` | `pure` |
| `sql.sqlite_index_projection@1.0.0` | `columns`: `records`, `indexes`: `records` | `records` | `pure` |
| `sql.sqlite_insert_plan@1.0.0` | `columns`: `array`, `rows`: `records`, `table`: `string` | `object` | `pure` |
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
| `text.collapse_space@1.0.0` | `text`: `string` | `string` | `pure` |
| `text.concat@1.0.0` | `left`: `string`, `right`: `string` | `string` | `pure` |
| `text.contains@1.0.0` | `part`: `string`, `text`: `string` | `bool` | `pure` |
| `text.cut_before@1.0.0` | `separator`: `string`, `text`: `string` | `string` | `pure` |
| `text.edit_distance@1.0.0` | `left`: `string`, `right`: `string` | `int64` | `pure` |
| `text.find_literal_spans@1.0.0` | `needle`: `string`, `text`: `string` | `records` | `pure` |
| `text.join@1.0.0` | `parts`: `array`, `separator`: `string` | `string` | `pure` |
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
| `time.interval_intersection@1.0.0` | `left`: `records`, `right`: `records` | `records` | `pure` |
| `time.interval_subtract@1.0.0` | `base`: `records`, `remove`: `records` | `records` | `pure` |
| `time.interval_union@1.0.0` | `intervals`: `records` | `records` | `pure` |
| `time.normalize@1.0.0` | `time`: `string` | `string` | `pure` |
| `time.overlap_profile@1.0.0` | `intervals`: `records`, `period`: `object` | `records` | `pure` |
| `time.pair_all_interval_overlaps@1.0.0` | `left`: `records`, `right`: `records` | `records` | `pure` |
| `time.pair_interval_overlaps@1.0.0` | `left`: `records`, `right`: `records` | `records` | `pure` |
| `time.rfc3339_to_unix@1.0.0` | `time`: `string` | `int64` | `pure` |
| `time.scheduled_capacity_profile@1.0.0` | `default_capacity`: `int64`, `demands`: `records`, `overrides`: `records`, `window`: `object` | `records` | `pure` |
| `time.scheduled_capacity_totals@1.0.0` | `default_capacity`: `int64`, `demands`: `records`, `overrides`: `records`, `window`: `object` | `object` | `pure` |
| `time.session_windows@1.0.0` | `max_gap`: `int64`, `ticks`: `array` | `records` | `pure` |
| `time.split_intervals_by_grid_int@1.0.0` | `origin`: `int64`, `rows`: `records`, `width`: `int64` | `records` | `pure` |
| `time.unix_to_rfc3339@1.0.0` | `seconds`: `int64` | `string` | `pure` |
| `time.weighted_overlap_profile@1.0.0` | `demands`: `records`, `window`: `object` | `records` | `pure` |
| `time.window@1.0.0` | `end`: `int64`, `rows`: `records`, `seconds`: `int64` | `records` | `pure` |
| `trace.decode_traceparent@1.0.0` | `value`: `string` | `object` | `pure` |
| `trace.decode_tracestate@1.0.0` | `value`: `string` | `records` | `pure` |
| `trace.span_wall_time_int@1.0.0` | `spans`: `records` | `records` | `pure` |
| `units.convert_exact@1.0.0` | `from`: `string`, `to`: `string`, `value`: `int64` | `int64` | `pure` |
| `url.encode_path_segment@1.0.0` | `segment`: `string` | `string` | `pure` |
| `url.encode_query_pairs@1.0.0` | `pairs`: `records` | `string` | `pure` |
| `url.filter_https_paths@1.0.0` | `host`: `string`, `items`: `array`, `max_bytes`: `int64`, `path_prefix`: `string` | `array` | `pure` |
| `url.parse_http@1.0.0` | `url`: `string` | `object` | `pure` |
| `url.query_pairs@1.0.0` | `query`: `string` | `records` | `pure` |
| `url.resolve_http@1.0.0` | `base`: `string`, `reference`: `string` | `string` | `pure` |
| `vtt.decode@1.0.0` | `text`: `string` | `records` | `pure` |
| `vtt.encode@1.0.0` | `rows`: `records` | `string` | `pure` |
| `wordml.direct_body_paragraphs@1.0.0` | `text`: `string` | `records` | `pure` |
| `wordml.encode_docx_text@1.0.0` | `paragraphs`: `array` | `string` | `pure` |
| `worksheet.decode_exported_cells@1.0.0` | `shared_strings`: `array`, `text`: `string` | `records` | `pure` |
| `worksheet.decode_ods_cells@1.0.0` | `column_limit`: `int64`, `row_limit`: `int64`, `sheet`: `string`, `text`: `string` | `records` | `pure` |
| `worksheet.decode_shared_strings@1.0.0` | `text`: `string` | `array` | `pure` |
| `worksheet.decode_sparse@1.0.0` | `text`: `string` | `records` | `pure` |
| `worksheet.encode_xlsx_text@1.0.0` | `columns`: `array`, `rows`: `records`, `sheet`: `string` | `string` | `pure` |
| `worksheet.encode_xlsx_typed@1.0.0` | `columns`: `records`, `rows`: `records`, `sheet`: `string` | `string` | `pure` |
| `worksheet.resolve_member@1.0.0` | `relationships`: `string`, `sheet`: `string`, `workbook`: `string` | `string` | `pure` |
| `xml.attribute_rows@1.0.0` | `columns`: `records`, `path`: `records`, `text`: `string` | `records` | `pure` |
| `xml.export_records@1.0.0` | `columns`: `array`, `root`: `string`, `row`: `string`, `rows`: `records`, `schema`: `object` | `string` | `pure` |
| `xml.import_records@1.0.0` | `columns`: `array`, `root`: `string`, `row`: `string`, `schema`: `object`, `text`: `string` | `records` | `pure` |
| `xml.profile_element_paths@1.0.0` | `text`: `string` | `records` | `pure` |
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
