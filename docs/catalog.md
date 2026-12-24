# Operation catalog

Reproduce the signatures with `go run ./cmd/atomloom atoms`. To regenerate the table from the local CLI, run `python3 scripts/update-catalog.py`; add `--check` to detect stale documentation without editing it. The generator works offline when the Go toolchain and dependencies are already available. Set `GO` if your Go executable is not on PATH.

<!-- BEGIN GENERATED NATIVE CATALOG -->

**2951 native operations** registered by the CLI. This generated count excludes composed formulas, packs, and host-only connectors.

| Operation@version | Required ports | Result | Effect |
| --- | --- | --- | --- |
| `accounting.allocate_dated_receivable_payments_int@1.0.0` | `invoices`: `records`, `payments`: `records` | `object` | `pure` |
| `accounting.allocate_service_period_accrual_int@1.0.0` | `amount`: `int64`, `boundaries`: `array`, `observed`: `records` | `object` | `pure` |
| `accounting.audit_declared_three_way_purchase_match_int@1.0.0` | `invoices`: `records`, `orders`: `records`, `receipts`: `records` | `object` | `pure` |
| `accounting.audit_multicurrency_double_entry_int@1.0.0` | `opening`: `records`, `postings`: `records` | `object` | `pure` |
| `accounting.audit_referenced_journal_reversals_int@1.0.0` | `original`: `records`, `reversals`: `records` | `object` | `pure` |
| `accounting.invoice_tax_rounding_components_int@1.0.0` | `lines`: `records`, `rounding`: `string` | `object` | `pure` |
| `accounting.match_disjoint_statement_line_subsets_int@1.0.0` | `lines`: `records`, `maximum_lag`: `int64`, `statements`: `records` | `object` | `pure` |
| `accounting.partial_foreign_settlement_difference_int@1.0.0` | `book_denominator`: `int64`, `book_numerator`: `int64`, `quantity`: `int64`, `settlements`: `records`, `side`: `string` | `object` | `pure` |
| `accounting.perpetual_fifo_inventory_cost_int@1.0.0` | `events`: `records` | `object` | `pure` |
| `accounting.perpetual_weighted_average_cost_int@1.0.0` | `events`: `records` | `object` | `pure` |
| `accounting.receivable_aging_asof_int@1.0.0` | `allocations`: `records`, `as_of`: `int64`, `invoices`: `records`, `overdue_boundaries`: `array` | `object` | `pure` |
| `api.audit_declared_graphql_null_propagation@1.0.0` | `declarations`: `records`, `envelope`: `object`, `error_paths`: `array` | `object` | `pure` |
| `api.audit_declared_query_name_collisions@1.0.0` | `rules`: `records` | `object` | `pure` |
| `api.audit_route_table_intersections@1.0.0` | `routes`: `records` | `records` | `pure` |
| `api.audit_saved_graphql_argument_requirements@1.0.0` | `definitions`: `records`, `supplied`: `array` | `object` | `pure` |
| `api.audit_saved_graphql_batch_shape@1.0.0` | `expected_count`: `int64`, `text`: `string` | `object` | `pure` |
| `api.audit_saved_graphql_connection_edges@1.0.0` | `text`: `string` | `object` | `pure` |
| `api.audit_saved_graphql_directive_locations@1.0.0` | `definitions`: `records`, `uses`: `records` | `records` | `pure` |
| `api.audit_saved_graphql_enum_observation_coverage@1.0.0` | `text`: `string`, `values`: `array` | `records` | `pure` |
| `api.audit_saved_graphql_envelope@1.0.0` | `text`: `string` | `object` | `pure` |
| `api.audit_saved_graphql_error_data_paths@1.0.0` | `text`: `string` | `records` | `pure` |
| `api.audit_saved_graphql_error_location_bounds@1.0.0` | `text`: `string` | `records` | `pure` |
| `api.audit_saved_graphql_fragment_type_coverage@1.0.0` | `covered`: `array`, `possible`: `array` | `object` | `pure` |
| `api.audit_saved_graphql_page_overlap@1.0.0` | `after`: `array`, `before`: `array` | `object` | `pure` |
| `api.audit_saved_grpc_status@1.0.0` | `rows`: `records` | `object` | `pure` |
| `api.audit_saved_jsonapi_member_collisions@1.0.0` | `text`: `string` | `records` | `pure` |
| `api.audit_saved_jsonapi_relationship_cardinality@1.0.0` | `rules`: `records`, `text`: `string` | `records` | `pure` |
| `api.audit_saved_jsonapi_relationships@1.0.0` | `text`: `string` | `object` | `pure` |
| `api.audit_saved_jsonapi_sparse_fields@1.0.0` | `fields`: `object`, `text`: `string` | `records` | `pure` |
| `api.audit_saved_jsonrpc@1.0.0` | `rows`: `records` | `object` | `pure` |
| `api.audit_saved_offset_pages@1.0.0` | `pages`: `records`, `total`: `int64` | `object` | `pure` |
| `api.audit_saved_replay_outcomes@1.0.0` | `expected`: `records`, `observed`: `records` | `object` | `pure` |
| `api.bind_declared_simple_header_collection@1.0.0` | `rule`: `object`, `wire`: `string` | `object` | `pure` |
| `api.bind_declared_structured_path_segment@1.0.0` | `rule`: `object`, `wire`: `string` | `object` | `pure` |
| `api.bind_declared_structured_query@1.0.0` | `rules`: `records`, `wire`: `string` | `object` | `pure` |
| `api.coerce_declared_graphql_input_values@1.0.0` | `schema`: `object`, `values`: `object` | `object` | `pure` |
| `api.compare_declared_structured_parameter_wire_contracts@1.0.0` | `after`: `records`, `before`: `records`, `witnesses`: `array` | `object` | `pure` |
| `api.compare_saved_jsonapi_resource_identities@1.0.0` | `after`: `string`, `before`: `string` | `object` | `pure` |
| `api.dispatch_decoded_route_table@1.0.0` | `method`: `string`, `routes`: `records`, `segments`: `array` | `object` | `pure` |
| `api.encode_declared_simple_header_collection@1.0.0` | `input`: `object`, `rule`: `object` | `object` | `pure` |
| `api.encode_declared_structured_path_segment@1.0.0` | `input`: `object`, `rule`: `object` | `object` | `pure` |
| `api.encode_declared_structured_query@1.0.0` | `rules`: `records`, `values`: `object` | `object` | `pure` |
| `api.evaluate_saved_link_runtime_expression@1.0.0` | `exchange`: `object`, `expression`: `string` | `object` | `pure` |
| `api.project_saved_graphql_argument_deprecations@1.0.0` | `text`: `string` | `records` | `pure` |
| `api.project_saved_graphql_directive_argument_shapes@1.0.0` | `text`: `string` | `records` | `pure` |
| `api.project_saved_graphql_enum_inventory@1.0.0` | `text`: `string` | `records` | `pure` |
| `api.project_saved_graphql_error_extension_codes@1.0.0` | `text`: `string` | `records` | `pure` |
| `api.project_saved_graphql_error_paths@1.0.0` | `text`: `string` | `records` | `pure` |
| `api.project_saved_graphql_field_deprecations@1.0.0` | `text`: `string` | `records` | `pure` |
| `api.project_saved_graphql_field_type_inventory@1.0.0` | `text`: `string` | `records` | `pure` |
| `api.project_saved_graphql_input_defaults@1.0.0` | `text`: `string` | `records` | `pure` |
| `api.project_saved_graphql_interface_edges@1.0.0` | `text`: `string` | `records` | `pure` |
| `api.project_saved_graphql_possible_types@1.0.0` | `text`: `string` | `records` | `pure` |
| `api.project_saved_graphql_root_types@1.0.0` | `text`: `string` | `records` | `pure` |
| `api.project_saved_graphql_type_wrappers@1.0.0` | `text`: `string` | `object` | `pure` |
| `api.project_saved_json_patch_footprint@1.0.0` | `text`: `string` | `records` | `pure` |
| `api.project_saved_jsonapi_error_sources@1.0.0` | `text`: `string` | `records` | `pure` |
| `api.project_saved_jsonapi_pagination_link_shapes@1.0.0` | `text`: `string` | `records` | `pure` |
| `api.synthesize_exclusive_route_paths@1.0.0` | `routes`: `records` | `records` | `pure` |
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
| `astro.annular_median_mad_background_int@1.0.0` | `center_x`: `int64`, `center_y`: `int64`, `clip_mad`: `int64`, `eligible`: `array`, `inner_squared`: `int64`, `outer_squared`: `int64`, `pixels`: `array` | `object` | `pure` |
| `astro.aperture_mean_background_photometry_int@1.0.0` | `background_mask`: `array`, `pixels`: `array`, `source_mask`: `array`, `variances`: `array` | `object` | `pure` |
| `astro.bias_dark_flat_correct_saved_frames_int@1.0.0` | `bias`: `array`, `dark`: `array`, `exposure_denominator`: `int64`, `exposure_numerator`: `int64`, `flat`: `array`, `flat_reference`: `int64`, `science`: `array` | `object` | `pure` |
| `astro.catalogue_signed_angular_similarity_int@1.0.0` | `catalogue`: `records`, `query`: `array` | `object` | `pure` |
| `astro.coadd_saved_aligned_inverse_variance_int@1.0.0` | `frames`: `records` | `object` | `pure` |
| `astro.difference_saved_frames_known_offset_int@1.0.0` | `moving`: `array`, `offset_x`: `int64`, `offset_y`: `int64`, `reference`: `array`, `scale_denominator`: `int64`, `scale_numerator`: `int64` | `object` | `pure` |
| `astro.periodic_window_exposure_coverage_int@1.0.0` | `duration`: `int64`, `end`: `int64`, `epoch`: `int64`, `exposures`: `records`, `period`: `int64`, `start`: `int64` | `object` | `pure` |
| `astro.phase_fold_weighted_bins_int@1.0.0` | `bins`: `int64`, `epoch`: `int64`, `observations`: `records`, `period`: `int64` | `object` | `pure` |
| `astro.spectral_equivalent_width_trapezoids_int@1.0.0` | `samples`: `records` | `object` | `pure` |
| `astro.spectral_excess_centroid_shift_int@1.0.0` | `kind`: `string`, `lower`: `int64`, `rest`: `int64`, `samples`: `records`, `upper`: `int64` | `object` | `pure` |
| `astro.training_box_depth_holdout_int@1.0.0` | `candidates`: `records`, `holdout`: `records`, `minimum_count`: `int64`, `training`: `records` | `object` | `pure` |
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
| `bibliography.audit_declared_identifier_checksums@1.0.0` | `identifiers`: `records` | `object` | `pure` |
| `bibliography.classify_declared_citation_author_overlap@1.0.0` | `citations`: `records`, `works`: `records` | `object` | `pure` |
| `bibliography.corrected_review_study_overlap@1.0.0` | `reviews`: `records` | `object` | `pure` |
| `bibliography.finite_citation_disruption_contrast_int@1.0.0` | `end_year`: `int64`, `focal`: `string`, `papers`: `records` | `object` | `pure` |
| `bibliography.finite_cited_core_indices_int@1.0.0` | `counts`: `array` | `object` | `pure` |
| `bibliography.fractional_cocitation_pair_support@1.0.0` | `papers`: `records` | `object` | `pure` |
| `bibliography.fractional_paper_citation_credit_int@1.0.0` | `papers`: `records` | `object` | `pure` |
| `bibliography.inverse_frequency_weighted_coupling@1.0.0` | `papers`: `records` | `object` | `pure` |
| `bibliography.observed_citation_age_coverage_int@1.0.0` | `age_starts`: `array`, `citations`: `records`, `cutoff_year`: `int64`, `works`: `records` | `object` | `pure` |
| `bibliography.rao_stirling_reference_diversity_int@1.0.0` | `categories`: `array`, `distances`: `array`, `observations`: `array` | `object` | `pure` |
| `bibliography.reference_field_year_normalization_int@1.0.0` | `reference`: `records`, `targets`: `records` | `object` | `pure` |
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
| `binary.locate_rolling_block_matches@1.0.0` | `block_size`: `int64`, `reference_base64`: `string`, `target_base64`: `string` | `object` | `pure` |
| `binary.pack_set_bit_ordinals@1.0.0` | `byte_count`: `int64`, `positions`: `array` | `string` | `pure` |
| `binary.plan_content_defined_chunks@1.0.0` | `data_base64`: `string`, `mask_bits`: `int64`, `max_size`: `int64`, `min_size`: `int64` | `records` | `pure` |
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
| `build.plan_saved_content_addressed_rebuild@1.0.0` | `tasks`: `records` | `object` | `pure` |
| `calendar.decode_ics@1.0.0` | `text`: `string` | `records` | `pure` |
| `calendar.decode_ics_freebusy@1.0.0` | `text`: `string` | `records` | `pure` |
| `calendar.encode_ics@1.0.0` | `dtstamp`: `string`, `events`: `records` | `string` | `pure` |
| `causal.audit_d_separation@1.0.0` | `arcs`: `records`, `conditioned`: `array`, `left`: `array`, `node_count`: `int64`, `right`: `array` | `object` | `pure` |
| `causal.audit_dag_markov_equivalence@1.0.0` | `arcs`: `records`, `node_count`: `int64`, `other_arcs`: `records` | `object` | `pure` |
| `causal.audit_frontdoor_criterion@1.0.0` | `arcs`: `records`, `exposure`: `int64`, `mediators`: `array`, `node_count`: `int64`, `outcome`: `int64` | `object` | `pure` |
| `causal.audit_graphical_instrument_criterion@1.0.0` | `arcs`: `records`, `conditioned`: `array`, `exposure`: `int64`, `instrument`: `int64`, `node_count`: `int64`, `outcome`: `int64` | `object` | `pure` |
| `causal.binary_iv_response_type_ate_bounds_int@1.0.0` | `table`: `array` | `object` | `pure` |
| `causal.binary_scm_counterfactual_int@1.0.0` | `arcs`: `records`, `evidence`: `records`, `intervention`: `records`, `mechanisms`: `array`, `node_count`: `int64`, `noise_weights`: `array`, `query`: `records`, `scale`: `int64` | `object` | `pure` |
| `causal.declared_mediation_g_formula_contrasts_int@1.0.0` | `mediator_control`: `array`, `mediator_treated`: `array`, `outcome_control`: `array`, `outcome_treated`: `array`, `scale`: `int64` | `object` | `pure` |
| `causal.enumerate_minimal_backdoor_sets@1.0.0` | `arcs`: `records`, `candidates`: `array`, `exposure`: `int64`, `node_count`: `int64`, `outcome`: `int64` | `object` | `pure` |
| `causal.monotone_binary_iv_principal_strata_int@1.0.0` | `table`: `array` | `object` | `pure` |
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
| `decision.audit_additive_envy_ef1_efx_int@1.0.0` | `owners`: `array`, `valuations`: `array` | `object` | `pure` |
| `decision.audit_many_to_one_blocking_pairs_int@1.0.0` | `applicant_preferences`: `array`, `assignment`: `array`, `capacities`: `array`, `recipient_preferences`: `array` | `object` | `pure` |
| `decision.electre_concordance_veto_int@1.0.0` | `concordance_denominator`: `int64`, `concordance_numerator`: `int64`, `costs`: `array`, `veto`: `array`, `weights`: `array` | `records` | `pure` |
| `decision.expected_value_sample_information_int@1.0.0` | `information_cost`: `int64`, `payoffs`: `array`, `prior_weights`: `array`, `scale`: `int64`, `signal_weights`: `array` | `object` | `pure` |
| `decision.finite_weight_grid_winner_robustness_int@1.0.0` | `costs`: `array`, `units`: `int64` | `object` | `pure` |
| `decision.hamilton_largest_remainder_int@1.0.0` | `seats`: `int64`, `weights`: `array` | `object` | `pure` |
| `decision.majority_grade_median_sequence_int@1.0.0` | `grades`: `array` | `object` | `pure` |
| `decision.many_to_one_deferred_acceptance_int@1.0.0` | `applicant_preferences`: `array`, `capacities`: `array`, `recipient_preferences`: `array` | `object` | `pure` |
| `decision.maximum_positive_nash_welfare_int@1.0.0` | `valuations`: `array` | `object` | `pure` |
| `decision.maximum_proportional_approval_committee_int@1.0.0` | `ballots`: `records`, `candidate_count`: `int64`, `committee_size`: `int64` | `object` | `pure` |
| `decision.minimum_conflicting_preference_row_removal_int@1.0.0` | `ballots`: `records`, `candidate`: `int64`, `candidate_count`: `int64` | `object` | `pure` |
| `decision.promethee_linear_net_flows_int@1.0.0` | `costs`: `array`, `indifference`: `array`, `preference`: `array`, `weights`: `array` | `records` | `pure` |
| `decision.ranked_pairs_lock_trace_int@1.0.0` | `preferences`: `array` | `object` | `pure` |
| `decision.sainte_lague_divisor_allocation_int@1.0.0` | `seats`: `int64`, `weights`: `array` | `object` | `pure` |
| `decision.single_peaked_axis_audit_int@1.0.0` | `axis`: `array`, `ballots`: `array` | `object` | `pure` |
| `decision.topsis_vector_normalized_int@1.0.0` | `costs`: `array`, `weights`: `array` | `records` | `pure` |
| `decision.weighted_chebyshev_compromise_int@1.0.0` | `costs`: `array`, `ideal`: `array`, `weights`: `array` | `object` | `pure` |
| `design.a_optimal_subset_int@1.0.0` | `candidates`: `array`, `count`: `int64` | `object` | `pure` |
| `design.audit_balanced_incomplete_block_int@1.0.0` | `blocks`: `array`, `treatments`: `int64` | `object` | `pure` |
| `design.audit_crossover_period_carryover_balance_int@1.0.0` | `sequences`: `records`, `treatments`: `int64` | `object` | `pure` |
| `design.audit_feasible_t_way_test_coverage_int@1.0.0` | `feasible_rows`: `array`, `level_counts`: `array`, `selected`: `array`, `strength`: `int64` | `object` | `pure` |
| `design.audit_finite_subset_law_group_exchangeability_int@1.0.0` | `groups`: `array`, `mask_weights`: `array`, `unit_count`: `int64` | `object` | `pure` |
| `design.audit_linear_contrast_estimability_int@1.0.0` | `contrasts`: `array`, `matrix`: `array` | `object` | `pure` |
| `design.audit_pairwise_coverage_int@1.0.0` | `level_counts`: `array`, `rows`: `records` | `object` | `pure` |
| `design.audit_unique_cause_mcdc_int@1.0.0` | `outputs`: `array`, `selected`: `array`, `variable_count`: `int64` | `object` | `pure` |
| `design.audit_weighted_contrast_orthogonality_int@1.0.0` | `contrasts`: `array`, `weights`: `array` | `object` | `pure` |
| `design.balanced_product_grid_sobol_components_int@1.0.0` | `levels`: `array`, `responses`: `array` | `object` | `pure` |
| `design.c_optimal_subset_int@1.0.0` | `candidates`: `array`, `contrast`: `array`, `count`: `int64` | `object` | `pure` |
| `design.count_balanced_binary_allocations_int@1.0.0` | `bound_a`: `int64`, `bound_b`: `int64`, `rows`: `records`, `treated`: `int64` | `object` | `pure` |
| `design.d_optimal_subset_int@1.0.0` | `candidates`: `array`, `count`: `int64` | `object` | `pure` |
| `design.finite_mahalanobis_rerandomization_distribution_int@1.0.0` | `assignments`: `array`, `covariates`: `array`, `threshold`: `object` | `object` | `pure` |
| `design.g_optimal_subset_int@1.0.0` | `candidates`: `array`, `count`: `int64`, `evaluation`: `array` | `object` | `pure` |
| `design.greedy_pairwise_cover_int@1.0.0` | `level_counts`: `array` | `records` | `pure` |
| `design.incomplete_block_treatment_information_int@1.0.0` | `blocks`: `array`, `contrasts`: `array`, `treatments`: `int64` | `object` | `pure` |
| `design.independent_nonresponse_thinned_subset_law_int@1.0.0` | `denominator`: `int64`, `mask_weights`: `array`, `response_numerators`: `array`, `unit_count`: `int64` | `object` | `pure` |
| `design.independent_overlapping_frame_srs_union_law_int@1.0.0` | `count_a`: `int64`, `count_b`: `int64`, `frame_a`: `int64`, `frame_b`: `int64`, `unit_count`: `int64` | `object` | `pure` |
| `design.latin_hypercube_centered_discrepancy_int@1.0.0` | `ranks`: `array` | `object` | `pure` |
| `design.linear_chi_square_calibration_int@1.0.0` | `allow_negative`: `bool`, `base_weights`: `array`, `features`: `array`, `target`: `array` | `object` | `pure` |
| `design.minimum_cost_contrast_estimability_augmentation_int@1.0.0` | `candidates`: `records`, `contrasts`: `array`, `existing`: `array` | `object` | `pure` |
| `design.minimum_cost_crossover_sequence_allocation_int@1.0.0` | `candidates`: `records`, `carryover_target`: `array`, `period_target`: `array`, `subjects`: `int64`, `treatments`: `int64` | `object` | `pure` |
| `design.minimum_feasible_t_way_test_suite_int@1.0.0` | `feasible_rows`: `array`, `level_counts`: `array`, `strength`: `int64` | `object` | `pure` |
| `design.minimum_finite_conjunctive_mutation_database_suite_int@1.0.0` | `constraints`: `records`, `model`: `object`, `mutants`: `array`, `reference`: `object` | `object` | `pure` |
| `design.minimum_interaction_foldover_mask_int@1.0.0` | `effect_pairs`: `records`, `runs`: `array` | `object` | `pure` |
| `design.minimum_saved_mealy_transition_pair_suite_int@1.0.0` | `machine`: `object`, `words`: `array` | `object` | `pure` |
| `design.minimum_unique_cause_mcdc_suite_int@1.0.0` | `outputs`: `array`, `variable_count`: `int64` | `object` | `pure` |
| `design.minimum_variance_stratified_allocation_int@1.0.0` | `budget`: `int64`, `strata`: `records` | `object` | `pure` |
| `design.morris_declared_trajectory_effects_int@1.0.0` | `trajectories`: `array` | `object` | `pure` |
| `design.ordered_pivotal_subset_law_int@1.0.0` | `denominator`: `int64`, `inclusion_numerators`: `array` | `object` | `pure` |
| `design.orthogonal_array_strength_audit_int@1.0.0` | `levels`: `int64`, `runs`: `array`, `strength`: `int64` | `object` | `pure` |
| `design.product_weight_fixed_size_inclusion_int@1.0.0` | `count`: `int64`, `weights`: `array` | `object` | `pure` |
| `design.regular_fractional_factorial_generators_int@1.0.0` | `factors`: `int64`, `generators`: `records` | `object` | `pure` |
| `design.shrink_mealy_terminal_output_mismatch_word_int@1.0.0` | `left`: `object`, `right`: `object`, `word`: `array` | `object` | `pure` |
| `design.successive_pps_subset_law_int@1.0.0` | `count`: `int64`, `weights`: `array` | `object` | `pure` |
| `design.systematic_pps_inclusion_int@1.0.0` | `count`: `int64`, `sizes`: `array` | `object` | `pure` |
| `design.two_stage_srs_total_int@1.0.0` | `draws`: `array`, `population`: `array`, `units_per_cluster`: `int64` | `object` | `pure` |
| `design.uniform_joint_quota_subset_law_int@1.0.0` | `count`: `int64`, `quotas`: `array`, `unit_count`: `int64` | `object` | `pure` |
| `design.weighted_dependent_explained_variance_shapley_int@1.0.0` | `rows`: `records` | `object` | `pure` |
| `design.weighted_omitted_term_alias_matrix_int@1.0.0` | `included`: `array`, `omitted`: `array`, `weights`: `array` | `object` | `pure` |
| `digest.build_saved_merkle_leaf_proof@1.0.0` | `index`: `int64`, `leaves`: `array` | `object` | `pure` |
| `digest.fingerprint_declared_artifact_dependency_graph@1.0.0` | `artifacts`: `records` | `object` | `pure` |
| `digest.sha256@1.0.0` | `text`: `string` | `string` | `pure` |
| `digest.sha256_base64@1.0.0` | `data`: `string` | `object` | `pure` |
| `digest.verify_saved_merkle_leaf_proof@1.0.0` | `count`: `int64`, `expected_root`: `string`, `index`: `int64`, `leaf_base64`: `string`, `siblings`: `array` | `bool` | `pure` |
| `digest.verify_saved_merkle_prefix_frontier_consistency@1.0.0` | `new_count`: `int64`, `new_root`: `string`, `old_count`: `int64`, `old_frontier`: `array`, `old_root`: `string`, `suffix`: `array` | `object` | `pure` |
| `dsv.audit_delimiters@1.0.0` | `candidates`: `array`, `columns`: `array`, `schema`: `object`, `text`: `string` | `object` | `pure` |
| `dsv.audit_typed_cells@1.0.0` | `delimiter`: `string`, `example_limit`: `int64`, `schema`: `object`, `text`: `string` | `object` | `pure` |
| `dsv.decode_typed@1.0.0` | `delimiter`: `string`, `schema`: `object`, `text`: `string` | `records` | `pure` |
| `dsv.export_typed@1.0.0` | `columns`: `array`, `delimiter`: `string`, `rows`: `records`, `schema`: `object` | `string` | `pure` |
| `encoding.ascii85_decode_bytes@1.0.0` | `text`: `string` | `string` | `pure` |
| `encoding.ascii85_encode_bytes@1.0.0` | `data`: `string` | `string` | `pure` |
| `encoding.base32_decode_bytes@1.0.0` | `text`: `string` | `string` | `pure` |
| `encoding.base32_encode_bytes@1.0.0` | `data`: `string` | `string` | `pure` |
| `encoding.base45_decode_bytes@1.0.0` | `text`: `string` | `string` | `pure` |
| `encoding.base45_encode_bytes@1.0.0` | `data`: `string` | `string` | `pure` |
| `encoding.base58btc_decode_bytes@1.0.0` | `text`: `string` | `string` | `pure` |
| `encoding.base58btc_encode_bytes@1.0.0` | `data`: `string` | `string` | `pure` |
| `encoding.base64_decode@1.0.0` | `text`: `string` | `string` | `pure` |
| `encoding.base64_encode@1.0.0` | `text`: `string` | `string` | `pure` |
| `encoding.build_systematic_erasure_shards@1.0.0` | `data`: `array`, `parity_count`: `int64` | `object` | `pure` |
| `encoding.byte_move_to_front_decode@1.0.0` | `indices_base64`: `string` | `object` | `pure` |
| `encoding.byte_move_to_front_encode@1.0.0` | `data_base64`: `string` | `object` | `pure` |
| `encoding.canonical_prefix_codebook_int@1.0.0` | `lengths`: `array` | `object` | `pure` |
| `encoding.canonical_prefix_decode_bytes@1.0.0` | `lengths`: `array`, `stream`: `object` | `object` | `pure` |
| `encoding.canonical_prefix_encode_bytes@1.0.0` | `data_base64`: `string`, `lengths`: `array` | `object` | `pure` |
| `encoding.decode_hamming_secded_words@1.0.0` | `code_base64`: `string` | `object` | `pure` |
| `encoding.deflate_raw_decode_bytes@1.0.0` | `bytes_base64`: `string`, `expected_size`: `int64` | `string` | `pure` |
| `encoding.deflate_raw_encode_bytes@1.0.0` | `bytes_base64`: `string`, `level`: `int64` | `string` | `pure` |
| `encoding.encode_hamming_secded_words@1.0.0` | `data_base64`: `string` | `object` | `pure` |
| `encoding.hex_decode_bytes@1.0.0` | `text`: `string` | `string` | `pure` |
| `encoding.hex_encode_bytes@1.0.0` | `data`: `string` | `string` | `pure` |
| `encoding.inspect_text_bytes@1.0.0` | `data`: `string` | `object` | `pure` |
| `encoding.lz4_block_decode_bytes@1.0.0` | `bytes_base64`: `string`, `expected_size`: `int64` | `string` | `pure` |
| `encoding.lz4_block_encode_bytes@1.0.0` | `bytes_base64`: `string` | `string` | `pure` |
| `encoding.lz77_greedy_tokenize_bytes@1.0.0` | `data_base64`: `string`, `maximum_match`: `int64`, `window`: `int64` | `object` | `pure` |
| `encoding.lz77_reconstruct_tokens_bytes@1.0.0` | `expected_size`: `int64`, `tokens`: `records` | `object` | `pure` |
| `encoding.lzw_raw_decode_bytes@1.0.0` | `bit_order`: `string`, `bytes_base64`: `string`, `expected_size`: `int64`, `literal_width`: `int64` | `string` | `pure` |
| `encoding.lzw_raw_encode_bytes@1.0.0` | `bit_order`: `string`, `bytes_base64`: `string`, `literal_width`: `int64` | `string` | `pure` |
| `encoding.openpgp_armor_decode_bytes@1.0.0` | `text`: `string` | `object` | `pure` |
| `encoding.openpgp_armor_encode_bytes@1.0.0` | `document`: `object` | `string` | `pure` |
| `encoding.packbits_decode_bytes@1.0.0` | `bytes_base64`: `string`, `expected_size`: `int64` | `string` | `pure` |
| `encoding.packbits_encode_bytes@1.0.0` | `bytes_base64`: `string` | `string` | `pure` |
| `encoding.quoted_printable_decode_bytes@1.0.0` | `text`: `string` | `string` | `pure` |
| `encoding.quoted_printable_encode_bytes@1.0.0` | `data`: `string` | `string` | `pure` |
| `encoding.recover_systematic_erasure_shards@1.0.0` | `data_count`: `int64`, `parity_count`: `int64`, `shards`: `array` | `object` | `pure` |
| `encoding.signed_delta2_decode_int@1.0.0` | `stream`: `object` | `object` | `pure` |
| `encoding.signed_delta2_encode_int@1.0.0` | `values`: `array` | `object` | `pure` |
| `encoding.signed_rice_decode_int@1.0.0` | `remainder_bits`: `int64`, `stream`: `object` | `object` | `pure` |
| `encoding.signed_rice_encode_int@1.0.0` | `remainder_bits`: `int64`, `values`: `array` | `object` | `pure` |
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
| `encoding.z85_decode_bytes@1.0.0` | `text`: `string` | `string` | `pure` |
| `encoding.z85_encode_bytes@1.0.0` | `data`: `string` | `string` | `pure` |
| `energy.bill_piecewise_usage_int@1.0.0` | `rates`: `records`, `usage`: `records` | `object` | `pure` |
| `energy.coincident_channel_peak_int@1.0.0` | `intervals`: `records` | `object` | `pure` |
| `energy.compare_progressive_tariff_regions_int@1.0.0` | `left`: `object`, `maximum_usage`: `int64`, `right`: `object` | `object` | `pure` |
| `energy.continuous_rolling_peak_int@1.0.0` | `rates`: `records`, `window`: `int64` | `object` | `pure` |
| `energy.degree_time_linear_knots_int@1.0.0` | `knots`: `records`, `threshold`: `int64` | `object` | `pure` |
| `energy.duration_weighted_load_curve_int@1.0.0` | `intervals`: `records` | `object` | `pure` |
| `energy.minimum_continuous_curtailment_peak_int@1.0.0` | `intervals`: `records`, `remaining_energy`: `int64` | `object` | `pure` |
| `energy.net_contiguous_import_export_int@1.0.0` | `exports`: `records`, `imports`: `records` | `object` | `pure` |
| `energy.progressive_tier_charge_int@1.0.0` | `fixed`: `int64`, `tiers`: `records`, `usage`: `int64` | `object` | `pure` |
| `energy.replay_lossy_storage_int@1.0.0` | `capacity`: `int64`, `charge_efficiency`: `object`, `discharge_efficiency`: `object`, `initial`: `int64`, `retention`: `object`, `steps`: `records` | `object` | `pure` |
| `epub.spine_members@1.0.0` | `container`: `string`, `package`: `string` | `records` | `pure` |
| `feed.audit_enclosure_metadata@1.0.0` | `rows`: `records` | `object` | `pure` |
| `feed.audit_guid_link_bindings@1.0.0` | `rows`: `records` | `object` | `pure` |
| `feed.audit_page_overlap@1.0.0` | `after`: `array`, `before`: `array` | `object` | `pure` |
| `feed.audit_timestamp_order@1.0.0` | `earliest`: `int64`, `latest`: `int64`, `rows`: `records` | `object` | `pure` |
| `feed.changed_content@1.0.0` | `after`: `records`, `before`: `records` | `records` | `pure` |
| `feed.merge_identity@1.0.0` | `first`: `records`, `second`: `records` | `records` | `pure` |
| `feed.normalize_enclosure_declarations@1.0.0` | `rows`: `records` | `records` | `pure` |
| `file.decode_aiff_pcm16_samples@1.0.0` | `bytes_base64`: `string` | `object` | `pure` |
| `file.decode_appledouble_entries@1.0.0` | `data`: `string` | `records` | `pure` |
| `file.decode_arff_dense_records@1.0.0` | `text`: `string` | `object` | `pure` |
| `file.decode_asn1_definite_tlv_records@1.0.0` | `data`: `string` | `records` | `pure` |
| `file.decode_au_pcm16_samples@1.0.0` | `data`: `string` | `object` | `pure` |
| `file.decode_avro_object_container_blocks@1.0.0` | `data`: `string` | `object` | `pure` |
| `file.decode_avro_primitive_record@1.0.0` | `data`: `string`, `schema`: `records` | `object` | `pure` |
| `file.decode_bed3_intervals_int@1.0.0` | `text`: `string` | `records` | `pure` |
| `file.decode_bencode_value@1.0.0` | `data`: `string` | `object` | `pure` |
| `file.decode_bibtex_entries@1.0.0` | `text`: `string` | `records` | `pure` |
| `file.decode_binary_plist_value@1.0.0` | `bytes_base64`: `string` | `object` | `pure` |
| `file.decode_bson_document@1.0.0` | `data`: `string` | `object` | `pure` |
| `file.decode_caf_pcm16_samples@1.0.0` | `bytes_base64`: `string` | `object` | `pure` |
| `file.decode_cbor_value@1.0.0` | `data`: `string` | `object` | `pure` |
| `file.decode_cue_audio_sheet@1.0.0` | `text`: `string` | `object` | `pure` |
| `file.decode_dot_directed_graph@1.0.0` | `text`: `string` | `object` | `pure` |
| `file.decode_dxf_pairs@1.0.0` | `text`: `string` | `records` | `pure` |
| `file.decode_ebml_elements@1.0.0` | `bytes_base64`: `string` | `records` | `pure` |
| `file.decode_edifact_segments@1.0.0` | `text`: `string` | `object` | `pure` |
| `file.decode_esri_ascii_grid_int@1.0.0` | `text`: `string` | `object` | `pure` |
| `file.decode_esri_shapefile_point_records@1.0.0` | `data`: `string` | `records` | `pure` |
| `file.decode_extended_m3u_playlist@1.0.0` | `text`: `string` | `records` | `pure` |
| `file.decode_fasta_records@1.0.0` | `text`: `string` | `records` | `pure` |
| `file.decode_fastq_records@1.0.0` | `text`: `string` | `records` | `pure` |
| `file.decode_fits_integer_image@1.0.0` | `bytes_base64`: `string` | `object` | `pure` |
| `file.decode_gettext_singular_catalog@1.0.0` | `text`: `string` | `records` | `pure` |
| `file.decode_glb_chunks@1.0.0` | `data`: `string` | `object` | `pure` |
| `file.decode_gnu_mo_catalog@1.0.0` | `bytes_base64`: `string` | `object` | `pure` |
| `file.decode_id3v1_tag@1.0.0` | `bytes_base64`: `string` | `object` | `pure` |
| `file.decode_idx_integer_tensor@1.0.0` | `data`: `string` | `object` | `pure` |
| `file.decode_iff_form_chunks@1.0.0` | `data`: `string` | `object` | `pure` |
| `file.decode_intel_hex_segments@1.0.0` | `text`: `string` | `object` | `pure` |
| `file.decode_iso_bmff_boxes@1.0.0` | `bytes_base64`: `string` | `records` | `pure` |
| `file.decode_java_properties_literal@1.0.0` | `text`: `string` | `records` | `pure` |
| `file.decode_kml_point_document@1.0.0` | `text`: `string` | `object` | `pure` |
| `file.decode_ldif_records@1.0.0` | `text`: `string` | `records` | `pure` |
| `file.decode_libsvm_sparse_rows@1.0.0` | `text`: `string` | `records` | `pure` |
| `file.decode_marc21_directory@1.0.0` | `bytes_base64`: `string` | `records` | `pure` |
| `file.decode_markdown_pipe_table@1.0.0` | `text`: `string` | `object` | `pure` |
| `file.decode_mat_v4_integer_matrix@1.0.0` | `data`: `string` | `object` | `pure` |
| `file.decode_matrix_market_integer_coordinates@1.0.0` | `text`: `string` | `object` | `pure` |
| `file.decode_mboxrd_messages@1.0.0` | `bytes_base64`: `string` | `records` | `pure` |
| `file.decode_messagepack_value@1.0.0` | `data`: `string` | `object` | `pure` |
| `file.decode_midi_note_events@1.0.0` | `data`: `string` | `object` | `pure` |
| `file.decode_motorola_srec_segments@1.0.0` | `text`: `string` | `object` | `pure` |
| `file.decode_mrc_integer_volume@1.0.0` | `data`: `string` | `object` | `pure` |
| `file.decode_netcdf_classic_integer_variable@1.0.0` | `bytes_base64`: `string` | `object` | `pure` |
| `file.decode_netstring_sequence@1.0.0` | `bytes_base64`: `string` | `array` | `pure` |
| `file.decode_newick_labeled_tree@1.0.0` | `text`: `string` | `records` | `pure` |
| `file.decode_nifti1_integer_volume@1.0.0` | `data`: `string` | `object` | `pure` |
| `file.decode_nmea_sentences@1.0.0` | `text`: `string` | `records` | `pure` |
| `file.decode_npy_integer_tensor@1.0.0` | `data`: `string` | `object` | `pure` |
| `file.decode_nrrd_integer_tensor@1.0.0` | `data`: `string` | `object` | `pure` |
| `file.decode_ntriples_records@1.0.0` | `text`: `string` | `records` | `pure` |
| `file.decode_obj_mesh@1.0.0` | `text`: `string` | `object` | `pure` |
| `file.decode_ogg_packets@1.0.0` | `bytes_base64`: `string` | `object` | `pure` |
| `file.decode_openpgp_message_armor_crc24@1.0.0` | `text`: `string` | `string` | `pure` |
| `file.decode_opml_outline_tree@1.0.0` | `text`: `string` | `object` | `pure` |
| `file.decode_pcap_packet_payloads@1.0.0` | `bytes_base64`: `string` | `object` | `pure` |
| `file.decode_pcapng_enhanced_packets@1.0.0` | `bytes_base64`: `string` | `object` | `pure` |
| `file.decode_pcd_ascii_xyz_int@1.0.0` | `text`: `string` | `object` | `pure` |
| `file.decode_pls_playlist@1.0.0` | `text`: `string` | `records` | `pure` |
| `file.decode_ply_ascii_mesh@1.0.0` | `text`: `string` | `object` | `pure` |
| `file.decode_posix_pax_extended_records@1.0.0` | `text`: `string` | `records` | `pure` |
| `file.decode_postgresql_copy_binary@1.0.0` | `columns`: `int64`, `data`: `string` | `object` | `pure` |
| `file.decode_protobuf_wire@1.0.0` | `data`: `string` | `records` | `pure` |
| `file.decode_qif_bank_records@1.0.0` | `text`: `string` | `records` | `pure` |
| `file.decode_resp2_value@1.0.0` | `data`: `string` | `object` | `pure` |
| `file.decode_rfc2047_utf8_b_words@1.0.0` | `text`: `string` | `string` | `pure` |
| `file.decode_rfc2397_base64_data_url@1.0.0` | `text`: `string` | `object` | `pure` |
| `file.decode_rfc4571_frames@1.0.0` | `data`: `string` | `records` | `pure` |
| `file.decode_rfc7464_json_sequence@1.0.0` | `text`: `string` | `records` | `pure` |
| `file.decode_rfc7468_textual_blocks@1.0.0` | `text`: `string` | `records` | `pure` |
| `file.decode_rfc8187_ext_value_utf8@1.0.0` | `text`: `string` | `object` | `pure` |
| `file.decode_riff_form_chunks@1.0.0` | `data`: `string` | `object` | `pure` |
| `file.decode_ris_records@1.0.0` | `text`: `string` | `records` | `pure` |
| `file.decode_rtf_plain@1.0.0` | `text`: `string` | `string` | `pure` |
| `file.decode_safetensors_integer_tensor@1.0.0` | `data`: `string`, `name`: `string` | `object` | `pure` |
| `file.decode_sdp_session@1.0.0` | `text`: `string` | `object` | `pure` |
| `file.decode_sfnt_table_payloads@1.0.0` | `bytes_base64`: `string` | `object` | `pure` |
| `file.decode_sha256sum_manifest@1.0.0` | `text`: `string` | `records` | `pure` |
| `file.decode_smpte_klv_triplets@1.0.0` | `data`: `string` | `records` | `pure` |
| `file.decode_sourcemap_vlq_mappings@1.0.0` | `mappings`: `string` | `object` | `pure` |
| `file.decode_sqlite_record_payload@1.0.0` | `data`: `string` | `object` | `pure` |
| `file.decode_stl_binary_triangles@1.0.0` | `data`: `string` | `object` | `pure` |
| `file.decode_tfrecord_frames@1.0.0` | `data`: `string` | `records` | `pure` |
| `file.decode_toml_scalar_sections@1.0.0` | `text`: `string` | `records` | `pure` |
| `file.decode_touchstone_s2p@1.0.0` | `text`: `string` | `object` | `pure` |
| `file.decode_vtk_legacy_mesh@1.0.0` | `text`: `string` | `object` | `pure` |
| `file.decode_warc_records@1.0.0` | `bytes_base64`: `string` | `records` | `pure` |
| `file.decode_wasm_core_sections@1.0.0` | `data`: `string` | `records` | `pure` |
| `file.decode_wave_pcm8_samples@1.0.0` | `data`: `string` | `object` | `pure` |
| `file.decode_wig_fixed_step_int@1.0.0` | `text`: `string` | `records` | `pure` |
| `file.decode_wkb_geometry@1.0.0` | `data`: `string` | `object` | `pure` |
| `file.decode_woff1_tables@1.0.0` | `bytes_base64`: `string` | `object` | `pure` |
| `file.decode_x12_interchange@1.0.0` | `text`: `string` | `object` | `pure` |
| `file.decode_xdr_record@1.0.0` | `data`: `string`, `schema`: `records` | `object` | `pure` |
| `file.decode_xspf_playlist@1.0.0` | `text`: `string` | `object` | `pure` |
| `file.decode_y4m_420_frames@1.0.0` | `data`: `string` | `object` | `pure` |
| `file.encode_aiff_pcm16_samples@1.0.0` | `audio`: `object` | `string` | `pure` |
| `file.encode_appledouble_entries@1.0.0` | `entries`: `records` | `string` | `pure` |
| `file.encode_arff_dense_records@1.0.0` | `dataset`: `object` | `string` | `pure` |
| `file.encode_asn1_definite_tlv_records@1.0.0` | `records`: `records` | `string` | `pure` |
| `file.encode_au_pcm16_samples@1.0.0` | `audio`: `object` | `string` | `pure` |
| `file.encode_avro_object_container_blocks@1.0.0` | `document`: `object` | `string` | `pure` |
| `file.encode_avro_primitive_record@1.0.0` | `schema`: `records`, `values`: `object` | `string` | `pure` |
| `file.encode_bed3_intervals_int@1.0.0` | `rows`: `records` | `string` | `pure` |
| `file.encode_bencode_value@1.0.0` | `document`: `object` | `string` | `pure` |
| `file.encode_binary_plist_value@1.0.0` | `value`: `object` | `string` | `pure` |
| `file.encode_bson_document@1.0.0` | `document`: `object` | `string` | `pure` |
| `file.encode_caf_pcm16_samples@1.0.0` | `audio`: `object` | `string` | `pure` |
| `file.encode_cbor_value@1.0.0` | `document`: `object` | `string` | `pure` |
| `file.encode_cue_audio_sheet@1.0.0` | `sheet`: `object` | `string` | `pure` |
| `file.encode_dot_directed_graph@1.0.0` | `graph`: `object` | `string` | `pure` |
| `file.encode_ebml_elements@1.0.0` | `records`: `records` | `string` | `pure` |
| `file.encode_edifact_segments@1.0.0` | `document`: `object` | `string` | `pure` |
| `file.encode_esri_ascii_grid_int@1.0.0` | `grid`: `object` | `string` | `pure` |
| `file.encode_esri_shapefile_point_records@1.0.0` | `records`: `records` | `string` | `pure` |
| `file.encode_extended_m3u_playlist@1.0.0` | `records`: `records` | `string` | `pure` |
| `file.encode_fasta_records@1.0.0` | `records`: `records` | `string` | `pure` |
| `file.encode_fastq_records@1.0.0` | `records`: `records` | `string` | `pure` |
| `file.encode_fits_integer_image@1.0.0` | `image`: `object` | `string` | `pure` |
| `file.encode_gettext_singular_catalog@1.0.0` | `records`: `records` | `string` | `pure` |
| `file.encode_glb_chunks@1.0.0` | `document`: `object` | `string` | `pure` |
| `file.encode_gnu_mo_catalog@1.0.0` | `catalog`: `object` | `string` | `pure` |
| `file.encode_id3v1_tag@1.0.0` | `tag`: `object` | `string` | `pure` |
| `file.encode_idx_integer_tensor@1.0.0` | `kind`: `string`, `shape`: `array`, `values`: `array` | `string` | `pure` |
| `file.encode_iff_form_chunks@1.0.0` | `document`: `object` | `string` | `pure` |
| `file.encode_intel_hex_segments@1.0.0` | `document`: `object` | `string` | `pure` |
| `file.encode_iso_bmff_boxes@1.0.0` | `records`: `records` | `string` | `pure` |
| `file.encode_java_properties_literal@1.0.0` | `records`: `records` | `string` | `pure` |
| `file.encode_kml_point_document@1.0.0` | `document`: `object` | `string` | `pure` |
| `file.encode_ldif_records@1.0.0` | `records`: `records` | `string` | `pure` |
| `file.encode_libsvm_sparse_rows@1.0.0` | `rows`: `records` | `string` | `pure` |
| `file.encode_marc21_records@1.0.0` | `records`: `records` | `string` | `pure` |
| `file.encode_markdown_pipe_table@1.0.0` | `table`: `object` | `string` | `pure` |
| `file.encode_mat_v4_integer_matrix@1.0.0` | `matrix`: `object` | `string` | `pure` |
| `file.encode_matrix_market_integer_coordinates@1.0.0` | `matrix`: `object` | `string` | `pure` |
| `file.encode_mboxrd_messages@1.0.0` | `records`: `records` | `string` | `pure` |
| `file.encode_messagepack_value@1.0.0` | `document`: `object` | `string` | `pure` |
| `file.encode_motorola_srec_segments@1.0.0` | `document`: `object` | `string` | `pure` |
| `file.encode_mrc_integer_volume@1.0.0` | `volume`: `object` | `string` | `pure` |
| `file.encode_netcdf_classic_integer_variable@1.0.0` | `variable`: `object` | `string` | `pure` |
| `file.encode_netstring_sequence@1.0.0` | `items`: `array` | `string` | `pure` |
| `file.encode_newick_labeled_tree@1.0.0` | `nodes`: `records` | `string` | `pure` |
| `file.encode_nifti1_integer_volume@1.0.0` | `volume`: `object` | `string` | `pure` |
| `file.encode_nmea_sentences@1.0.0` | `records`: `records` | `string` | `pure` |
| `file.encode_npy_integer_tensor@1.0.0` | `descr`: `string`, `shape`: `array`, `values`: `array` | `string` | `pure` |
| `file.encode_nrrd_integer_tensor@1.0.0` | `endian`: `string`, `kind`: `string`, `shape`: `array`, `values`: `array` | `string` | `pure` |
| `file.encode_ntriples_records@1.0.0` | `records`: `records` | `string` | `pure` |
| `file.encode_obj_mesh@1.0.0` | `mesh`: `object` | `string` | `pure` |
| `file.encode_ogg_packets@1.0.0` | `stream`: `object` | `string` | `pure` |
| `file.encode_openpgp_message_armor_crc24@1.0.0` | `data`: `string` | `string` | `pure` |
| `file.encode_opml_outline_tree@1.0.0` | `document`: `object` | `string` | `pure` |
| `file.encode_pcap_packet_payloads@1.0.0` | `capture`: `object` | `string` | `pure` |
| `file.encode_pcapng_enhanced_packets@1.0.0` | `capture`: `object` | `string` | `pure` |
| `file.encode_pcd_ascii_xyz_int@1.0.0` | `cloud`: `object` | `string` | `pure` |
| `file.encode_pls_playlist@1.0.0` | `records`: `records` | `string` | `pure` |
| `file.encode_ply_ascii_mesh@1.0.0` | `mesh`: `object` | `string` | `pure` |
| `file.encode_posix_pax_extended_records@1.0.0` | `records`: `records` | `string` | `pure` |
| `file.encode_postgresql_copy_binary@1.0.0` | `columns`: `int64`, `rows`: `array` | `string` | `pure` |
| `file.encode_protobuf_wire@1.0.0` | `fields`: `records` | `string` | `pure` |
| `file.encode_qif_bank_records@1.0.0` | `records`: `records` | `string` | `pure` |
| `file.encode_resp2_value@1.0.0` | `document`: `object` | `string` | `pure` |
| `file.encode_rfc2047_utf8_b_words@1.0.0` | `value`: `string` | `string` | `pure` |
| `file.encode_rfc2397_base64_data_url@1.0.0` | `document`: `object` | `string` | `pure` |
| `file.encode_rfc4571_frames@1.0.0` | `frames`: `records` | `string` | `pure` |
| `file.encode_rfc7464_json_sequence@1.0.0` | `records`: `records` | `string` | `pure` |
| `file.encode_rfc7468_textual_blocks@1.0.0` | `blocks`: `records` | `string` | `pure` |
| `file.encode_rfc8187_ext_value_utf8@1.0.0` | `document`: `object` | `string` | `pure` |
| `file.encode_riff_form_chunks@1.0.0` | `document`: `object` | `string` | `pure` |
| `file.encode_ris_records@1.0.0` | `records`: `records` | `string` | `pure` |
| `file.encode_rtf_plain@1.0.0` | `text`: `string` | `string` | `pure` |
| `file.encode_safetensors_integer_tensor@1.0.0` | `tensor`: `object` | `string` | `pure` |
| `file.encode_sfnt_table_payloads@1.0.0` | `font`: `object` | `string` | `pure` |
| `file.encode_sha256sum_manifest@1.0.0` | `records`: `records` | `string` | `pure` |
| `file.encode_smpte_klv_triplets@1.0.0` | `triplets`: `records` | `string` | `pure` |
| `file.encode_sourcemap_vlq_mappings@1.0.0` | `document`: `object` | `string` | `pure` |
| `file.encode_sqlite_record_payload@1.0.0` | `fields`: `records` | `string` | `pure` |
| `file.encode_stl_binary_triangles@1.0.0` | `mesh`: `object` | `string` | `pure` |
| `file.encode_tfrecord_frames@1.0.0` | `records`: `records` | `string` | `pure` |
| `file.encode_toml_scalar_sections@1.0.0` | `sections`: `records` | `string` | `pure` |
| `file.encode_vtk_legacy_mesh@1.0.0` | `mesh`: `object` | `string` | `pure` |
| `file.encode_warc_records@1.0.0` | `records`: `records` | `string` | `pure` |
| `file.encode_wasm_core_sections@1.0.0` | `sections`: `records` | `string` | `pure` |
| `file.encode_wave_pcm8_samples@1.0.0` | `audio`: `object` | `string` | `pure` |
| `file.encode_wig_fixed_step_int@1.0.0` | `blocks`: `records` | `string` | `pure` |
| `file.encode_wkb_geometry@1.0.0` | `geometry`: `object` | `string` | `pure` |
| `file.encode_woff1_tables@1.0.0` | `font`: `object` | `string` | `pure` |
| `file.encode_x12_interchange@1.0.0` | `document`: `object` | `string` | `pure` |
| `file.encode_xdr_record@1.0.0` | `schema`: `records`, `values`: `object` | `string` | `pure` |
| `file.encode_xspf_playlist@1.0.0` | `document`: `object` | `string` | `pure` |
| `file.encode_y4m_420_frames@1.0.0` | `video`: `object` | `string` | `pure` |
| `file.inspect_midi_tracks@1.0.0` | `data`: `string` | `object` | `pure` |
| `file.inspect_ogg_pages@1.0.0` | `data`: `string` | `records` | `pure` |
| `file.inspect_pcap_records@1.0.0` | `data`: `string` | `object` | `pure` |
| `file.inspect_riff_chunks@1.0.0` | `data`: `string` | `object` | `pure` |
| `file.inspect_safetensors_manifest@1.0.0` | `data`: `string` | `object` | `pure` |
| `file.inspect_sfnt_tables@1.0.0` | `data`: `string` | `object` | `pure` |
| `file.inspect_sqlite_header@1.0.0` | `data`: `string` | `object` | `pure` |
| `finance.active_tracking_risk_int@1.0.0` | `benchmark`: `array`, `portfolio`: `array` | `object` | `pure` |
| `finance.boundary_time_weighted_return_int@1.0.0` | `periods`: `records` | `object` | `pure` |
| `finance.brinson_fachler_attribution_int@1.0.0` | `rows`: `records`, `scale`: `int64` | `object` | `pure` |
| `finance.hypothetical_drift_turnover_int@1.0.0` | `cost_denominator`: `int64`, `cost_numerator`: `int64`, `gross_returns`: `array`, `scale`: `int64`, `target_weights`: `array`, `weights`: `array` | `object` | `pure` |
| `finance.minimum_variance_weight_grid_int@1.0.0` | `minimum_mean`: `int64`, `returns`: `array`, `units`: `int64` | `object` | `pure` |
| `finance.modified_dietz_return_int@1.0.0` | `final`: `int64`, `flows`: `records`, `horizon`: `int64`, `initial`: `int64` | `object` | `pure` |
| `finance.periodic_cashflow_duration_convexity_int@1.0.0` | `cashflows`: `records`, `yield_denominator`: `int64`, `yield_numerator`: `int64` | `object` | `pure` |
| `finance.portfolio_variance_contributions_int@1.0.0` | `returns`: `array`, `scale`: `int64`, `weights`: `array` | `object` | `pure` |
| `finance.saved_execution_shortfall_int@1.0.0` | `decision_price`: `int64`, `fills`: `records`, `final_price`: `int64`, `planned_quantity`: `int64`, `side`: `string` | `object` | `pure` |
| `finance.scenario_shortfall_contributions_int@1.0.0` | `losses`: `array`, `tail_denominator`: `int64`, `tail_numerator`: `int64`, `weights`: `array` | `object` | `pure` |
| `finance.target_partial_moments_int@1.0.0` | `samples`: `array`, `target`: `int64` | `object` | `pure` |
| `fixedwidth.decode@1.0.0` | `fields`: `records`, `text`: `string`, `width`: `int64` | `records` | `pure` |
| `fixedwidth.inspect@1.0.0` | `fields`: `records`, `text`: `string`, `width`: `int64` | `records` | `pure` |
| `geo.classify_areas_e6@1.0.0` | `areas`: `records`, `rows`: `records` | `records` | `pure` |
| `geo.contract_single_receiver_stream_segments_int@1.0.0` | `receivers`: `array` | `object` | `pure` |
| `geo.cross_source_pairs_e6@1.0.0` | `lat_tolerance_e6`: `int64`, `lon_tolerance_e6`: `int64`, `rows`: `records` | `records` | `pure` |
| `geo.declared_cumulative_curve_runoff_trace_int@1.0.0` | `initial_abstraction`: `int64`, `rainfall`: `array`, `retention`: `int64` | `object` | `pure` |
| `geo.decode_points_geojson_e6@1.0.0` | `text`: `string` | `records` | `pure` |
| `geo.decode_polygon_geojson_e6@1.0.0` | `text`: `string` | `array` | `pure` |
| `geo.encode_points_geojson_e6@1.0.0` | `rows`: `records` | `string` | `pure` |
| `geo.encode_polygon_geojson_e6@1.0.0` | `polygon`: `array` | `string` | `pure` |
| `geo.exact_triangular_surface_contour_int@1.0.0` | `faces`: `array`, `level`: `int64`, `vertices`: `array` | `object` | `pure` |
| `geo.filter_polygon_e6@1.0.0` | `polygon`: `array`, `rows`: `records` | `records` | `pure` |
| `geo.finite_fractional_drainage_arrival_distribution_int@1.0.0` | `events`: `records`, `horizon`: `int64`, `nodes`: `records` | `object` | `pure` |
| `geo.fractional_drainage_source_accumulation_int@1.0.0` | `nodes`: `records`, `source_mass`: `array` | `object` | `pure` |
| `geo.great_circle_m_e6@1.0.0` | `first`: `object`, `second`: `object` | `int64` | `pure` |
| `geo.interval_d8_receiver_possibility_witnesses_int@1.0.0` | `grid`: `array` | `object` | `pure` |
| `geo.pareto_simple_grid_distance_ascent_routes_int@1.0.0` | `grid`: `array`, `source`: `int64`, `target`: `int64` | `object` | `pure` |
| `geo.piecewise_affine_terrain_stage_storage_int@1.0.0` | `faces`: `array`, `levels`: `array`, `vertices`: `array` | `object` | `pure` |
| `geo.sampled_profile_line_of_sight_envelope_int@1.0.0` | `observer_height`: `int64`, `profile`: `records` | `object` | `pure` |
| `geo.single_receiver_stream_orders_int@1.0.0` | `receivers`: `array` | `object` | `pure` |
| `geo.strict_d8_downhill_receivers_int@1.0.0` | `grid`: `array` | `object` | `pure` |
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
| `graph.bipartite_minimum_vertex_cover@1.0.0` | `edges`: `records`, `left`: `array`, `right`: `array` | `object` | `pure` |
| `graph.check_schedule_int@1.0.0` | `edges`: `records`, `intervals`: `records`, `nodes`: `records`, `slots`: `int64` | `object` | `pure` |
| `graph.critical_path_int@1.0.0` | `edges`: `records`, `nodes`: `records` | `object` | `pure` |
| `graph.critical_slack_int@1.0.0` | `edges`: `records`, `nodes`: `records` | `records` | `pure` |
| `graph.cycle_impact@1.0.0` | `edges`: `records`, `nodes`: `records` | `object` | `pure` |
| `graph.dag_maximum_antichain@1.0.0` | `edges`: `records`, `nodes`: `array` | `object` | `pure` |
| `graph.dag_minimum_chain_cover@1.0.0` | `edges`: `records`, `nodes`: `array` | `object` | `pure` |
| `graph.dag_path_summary_hops@1.0.0` | `edges`: `records`, `nodes`: `records`, `start`: `string`, `target`: `string` | `object` | `pure` |
| `graph.dag_topological_order_count_int@1.0.0` | `edges`: `records`, `nodes`: `array` | `int64` | `pure` |
| `graph.directed_immediate_dominators@1.0.0` | `edges`: `records`, `nodes`: `array`, `start`: `string` | `records` | `pure` |
| `graph.directed_induced_triad_census_int@1.0.0` | `edges`: `records`, `node_count`: `int64` | `object` | `pure` |
| `graph.directed_pagerank_exact_int@1.0.0` | `damping_denominator`: `int64`, `damping_numerator`: `int64`, `edges`: `records`, `node_count`: `int64` | `object` | `pure` |
| `graph.list_schedule_int@1.0.0` | `edges`: `records`, `nodes`: `records`, `slots`: `int64` | `object` | `pure` |
| `graph.maximum_flow_int@1.0.0` | `edges`: `records`, `node_count`: `int64`, `source`: `int64`, `target`: `int64` | `object` | `pure` |
| `graph.maximum_hoffman_circulation_cut_deficit_int@1.0.0` | `arcs`: `records`, `balances`: `array` | `object` | `pure` |
| `graph.minimum_spanning_forest_int@1.0.0` | `edges`: `records`, `node_count`: `int64` | `object` | `pure` |
| `graph.reachable@1.0.0` | `edges`: `records`, `nodes`: `records`, `start`: `string` | `array` | `pure` |
| `graph.ready_after@1.0.0` | `completed`: `array`, `edges`: `records`, `nodes`: `records` | `array` | `pure` |
| `graph.ready_batches@1.0.0` | `edges`: `records`, `nodes`: `records` | `records` | `pure` |
| `graph.required_path_nodes@1.0.0` | `edges`: `records`, `nodes`: `records`, `start`: `string`, `target`: `string` | `object` | `pure` |
| `graph.shortest_path_hops@1.0.0` | `edges`: `records`, `nodes`: `records`, `start`: `string`, `target`: `string` | `object` | `pure` |
| `graph.shortest_weighted_path_int@1.0.0` | `edges`: `records`, `node_count`: `int64`, `source`: `int64`, `target`: `int64` | `object` | `pure` |
| `graph.strong_components@1.0.0` | `edges`: `records`, `nodes`: `records` | `records` | `pure` |
| `graph.transitive_redundancies@1.0.0` | `edges`: `records`, `nodes`: `records` | `records` | `pure` |
| `graph.undirected_bipartite_witness@1.0.0` | `edges`: `records`, `nodes`: `array` | `object` | `pure` |
| `graph.undirected_burt_constraint_int@1.0.0` | `edges`: `records`, `node_count`: `int64` | `object` | `pure` |
| `graph.undirected_core_numbers_int@1.0.0` | `edges`: `records`, `nodes`: `array` | `records` | `pure` |
| `graph.undirected_cut_failures_int@1.0.0` | `edges`: `records`, `nodes`: `array` | `object` | `pure` |
| `graph.undirected_degree_assortativity_int@1.0.0` | `edges`: `records`, `node_count`: `int64` | `object` | `pure` |
| `graph.undirected_edge_truss_numbers_int@1.0.0` | `edges`: `records`, `node_count`: `int64` | `object` | `pure` |
| `graph.undirected_euler_trail@1.0.0` | `edges`: `records`, `nodes`: `array` | `object` | `pure` |
| `graph.undirected_greedy_modularity_merge_int@1.0.0` | `edges`: `records`, `node_count`: `int64` | `object` | `pure` |
| `graph.undirected_harmonic_distance_profile_int@1.0.0` | `edges`: `records`, `node_count`: `int64` | `object` | `pure` |
| `graph.undirected_katz_centrality_exact_int@1.0.0` | `alpha_denominator`: `int64`, `alpha_numerator`: `int64`, `edges`: `records`, `node_count`: `int64` | `object` | `pure` |
| `graph.undirected_minimum_normalized_cut_int@1.0.0` | `edges`: `records`, `node_count`: `int64` | `object` | `pure` |
| `graph.undirected_partition_modularity_int@1.0.0` | `edges`: `records`, `labels`: `array`, `node_count`: `int64` | `object` | `pure` |
| `graph.undirected_shortest_path_betweenness_int@1.0.0` | `edges`: `records`, `node_count`: `int64` | `object` | `pure` |
| `history.append_int_changes@1.0.0` | `at`: `int64`, `capacity`: `int64`, `history`: `object`, `key`: `string`, `point_value`: `string`, `rows`: `records`, `value`: `string` | `object` | `pure` |
| `history.seed_int_points@1.0.0` | `at`: `int64`, `capacity`: `int64`, `history`: `object`, `key`: `string`, `point_value`: `string`, `rows`: `records`, `value`: `string` | `object` | `pure` |
| `html.align_saved_hierarchical_header_rows@1.0.0` | `after`: `array`, `before`: `array`, `rows`: `array` | `object` | `pure` |
| `html.audit_authored_accesskey_collisions@1.0.0` | `html`: `string` | `records` | `pure` |
| `html.audit_authored_accesskey_conflicts@1.0.0` | `html`: `string` | `records` | `pure` |
| `html.audit_authored_aria_ownership@1.0.0` | `html`: `string` | `object` | `pure` |
| `html.audit_authored_autofocus_scope_conflicts@1.0.0` | `html`: `string` | `records` | `pure` |
| `html.audit_authored_meta_charset_conflicts@1.0.0` | `html`: `string` | `records` | `pure` |
| `html.audit_authored_script_attribute_conflicts@1.0.0` | `html`: `string` | `records` | `pure` |
| `html.audit_canonical_targets@1.0.0` | `expected`: `string`, `html`: `string` | `object` | `pure` |
| `html.audit_document_ids@1.0.0` | `html`: `string` | `object` | `pure` |
| `html.audit_id_references@1.0.0` | `html`: `string` | `object` | `pure` |
| `html.audit_image_alt_coverage@1.0.0` | `html`: `string` | `object` | `pure` |
| `html.audit_label_bindings@1.0.0` | `html`: `string` | `object` | `pure` |
| `html.audit_local_fragment_targets@1.0.0` | `html`: `string` | `object` | `pure` |
| `html.audit_owned_field_cardinality_and_uniqueness@1.0.0` | `bindings`: `records`, `owners`: `array`, `rules`: `records` | `object` | `pure` |
| `html.audit_saved_image_descriptor_dimensions_int@1.0.0` | `observations`: `records` | `object` | `pure` |
| `html.audit_saved_pagination_link_graph@1.0.0` | `pages`: `records`, `start`: `string` | `object` | `pure` |
| `html.audit_stable_identity_dom_changes@1.0.0` | `after`: `records`, `before`: `records`, `identity_attribute`: `string` | `object` | `pure` |
| `html.bind_saved_dom_fields_to_nearest_owner@1.0.0` | `candidates`: `records`, `nodes`: `records`, `owners`: `array` | `object` | `pure` |
| `html.build_heading_hierarchy@1.0.0` | `html`: `string` | `records` | `pure` |
| `html.build_unique_anchor_relative_dom_address@1.0.0` | `anchor_attribute`: `string`, `nodes`: `records`, `target`: `int64` | `object` | `pure` |
| `html.card_fields@1.0.0` | `card_selector`: `string`, `fields`: `records`, `html`: `string` | `records` | `pure` |
| `html.choose_declared_responsive_image_candidate_int@1.0.0` | `candidates`: `records`, `dpr_milli`: `int64`, `slot_width`: `int64` | `object` | `pure` |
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
| `html.group_repeated_sibling_subtree_shapes@1.0.0` | `nodes`: `records` | `object` | `pure` |
| `html.inline_script_text@1.0.0` | `html`: `string`, `type`: `string` | `records` | `pure` |
| `html.inspect_form_controls@1.0.0` | `form_id`: `string`, `html`: `string` | `records` | `pure` |
| `html.jsonld_blocks@1.0.0` | `html`: `string` | `records` | `pure` |
| `html.minimum_labeled_dom_predicate_conjunction@1.0.0` | `negative`: `array`, `nodes`: `records`, `positive`: `array`, `predicates`: `records` | `object` | `pure` |
| `html.normalize_saved_text_runs_with_source_spans@1.0.0` | `runs`: `records` | `object` | `pure` |
| `html.outline@1.0.0` | `html`: `string` | `records` | `pure` |
| `html.parse_srcset@1.0.0` | `srcset`: `string` | `records` | `pure` |
| `html.project_abbreviation_records@1.0.0` | `html`: `string` | `records` | `pure` |
| `html.project_attribute_tokens@1.0.0` | `attribute`: `string`, `html`: `string`, `selector`: `string` | `records` | `pure` |
| `html.project_authored_aria_disabled_states@1.0.0` | `html`: `string` | `records` | `pure` |
| `html.project_authored_aria_expanded_bindings@1.0.0` | `html`: `string` | `records` | `pure` |
| `html.project_authored_aria_live_regions@1.0.0` | `html`: `string` | `records` | `pure` |
| `html.project_authored_aria_pressed_states@1.0.0` | `html`: `string` | `records` | `pure` |
| `html.project_authored_autocomplete_sections@1.0.0` | `html`: `string` | `records` | `pure` |
| `html.project_authored_datalist_bindings@1.0.0` | `html`: `string` | `records` | `pure` |
| `html.project_authored_dialog_commands@1.0.0` | `html`: `string` | `records` | `pure` |
| `html.project_authored_direction_scopes@1.0.0` | `html`: `string` | `records` | `pure` |
| `html.project_authored_download_links@1.0.0` | `html`: `string` | `records` | `pure` |
| `html.project_authored_form_method_profiles@1.0.0` | `html`: `string` | `records` | `pure` |
| `html.project_authored_iframe_sandbox_profile@1.0.0` | `html`: `string` | `records` | `pure` |
| `html.project_authored_image_dimensions@1.0.0` | `html`: `string` | `records` | `pure` |
| `html.project_authored_integrity_declarations@1.0.0` | `html`: `string` | `records` | `pure` |
| `html.project_authored_labelledby_text@1.0.0` | `html`: `string`, `id`: `string` | `records` | `pure` |
| `html.project_authored_language_scopes@1.0.0` | `html`: `string` | `records` | `pure` |
| `html.project_authored_media_source_profiles@1.0.0` | `html`: `string` | `records` | `pure` |
| `html.project_authored_meter_progress@1.0.0` | `html`: `string` | `records` | `pure` |
| `html.project_authored_popover_bindings@1.0.0` | `html`: `string` | `records` | `pure` |
| `html.project_authored_quotation_sources@1.0.0` | `html`: `string` | `records` | `pure` |
| `html.project_authored_radio_groups@1.0.0` | `form_id`: `string`, `html`: `string` | `records` | `pure` |
| `html.project_authored_refresh_metadata@1.0.0` | `html`: `string` | `records` | `pure` |
| `html.project_authored_role_token_inventory@1.0.0` | `html`: `string` | `records` | `pure` |
| `html.project_authored_select_selection@1.0.0` | `html`: `string`, `select_id`: `string` | `object` | `pure` |
| `html.project_authored_shadow_slot_inventory@1.0.0` | `host_id`: `string`, `html`: `string` | `object` | `pure` |
| `html.project_authored_tabindex_bands@1.0.0` | `html`: `string` | `records` | `pure` |
| `html.project_control_form_owners@1.0.0` | `html`: `string` | `records` | `pure` |
| `html.project_details_disclosures@1.0.0` | `html`: `string` | `records` | `pure` |
| `html.project_fieldset_legends@1.0.0` | `html`: `string` | `records` | `pure` |
| `html.project_figure_records@1.0.0` | `html`: `string` | `records` | `pure` |
| `html.project_form_button_labels@1.0.0` | `form_id`: `string`, `html`: `string` | `records` | `pure` |
| `html.project_form_label_associations@1.0.0` | `form_id`: `string`, `html`: `string` | `records` | `pure` |
| `html.project_form_scalar_constraints@1.0.0` | `form_id`: `string`, `html`: `string` | `records` | `pure` |
| `html.project_form_submit_override_presence@1.0.0` | `html`: `string` | `records` | `pure` |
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
| `html.project_select_optgroup_ranges@1.0.0` | `html`: `string`, `select_id`: `string` | `records` | `pure` |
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
| `http.audit_saved_accept_patch_media_coverage@1.0.0` | `required`: `array`, `values`: `array` | `object` | `pure` |
| `http.audit_saved_age_budget@1.0.0` | `budget_seconds`: `int64`, `elapsed_seconds`: `int64`, `values`: `array` | `object` | `pure` |
| `http.audit_saved_age_progression@1.0.0` | `observations`: `records` | `records` | `pure` |
| `http.audit_saved_conditional_response@1.0.0` | `body_bytes`: `int64`, `current_values`: `array`, `method`: `string`, `request_values`: `array`, `response_values`: `array`, `status`: `int64` | `object` | `pure` |
| `http.audit_saved_connection_option_coverage@1.0.0` | `text`: `string` | `records` | `pure` |
| `http.audit_saved_content_decode_stages@1.0.0` | `body_bytes`: `int64`, `codings`: `array`, `stages`: `records`, `wire_bytes`: `int64` | `object` | `pure` |
| `http.audit_saved_content_length@1.0.0` | `body_bytes`: `int64`, `values`: `array` | `object` | `pure` |
| `http.audit_saved_cors_exposed_header_coverage@1.0.0` | `text`: `string` | `records` | `pure` |
| `http.audit_saved_etag_variants@1.0.0` | `observations`: `records` | `object` | `pure` |
| `http.audit_saved_exchange_correlation@1.0.0` | `requests`: `array`, `responses`: `records` | `object` | `pure` |
| `http.audit_saved_har_timing_total@1.0.0` | `text`: `string` | `records` | `pure` |
| `http.audit_saved_header_shape@1.0.0` | `names`: `array`, `rules`: `records` | `object` | `pure` |
| `http.audit_saved_http2_header_order@1.0.0` | `text`: `string` | `object` | `pure` |
| `http.audit_saved_if_range_response@1.0.0` | `condition`: `array`, `current_etag`: `array`, `last_modified`: `object`, `status`: `int64` | `object` | `pure` |
| `http.audit_saved_media_type@1.0.0` | `after`: `array`, `before`: `array` | `object` | `pure` |
| `http.audit_saved_method_status_body@1.0.0` | `body_bytes`: `int64`, `method`: `string`, `status`: `int64` | `object` | `pure` |
| `http.audit_saved_partial_content_window@1.0.0` | `body_bytes`: `int64`, `complete_length`: `int64`, `content_range`: `array`, `end_exclusive`: `int64`, `start`: `int64` | `object` | `pure` |
| `http.audit_saved_preference_application@1.0.0` | `applied`: `records`, `requested`: `records` | `object` | `pure` |
| `http.audit_saved_preflight_methods_headers@1.0.0` | `allowed_headers`: `array`, `allowed_methods`: `array`, `method`: `string`, `requested_headers`: `array` | `object` | `pure` |
| `http.audit_saved_range_set@1.0.0` | `complete_length`: `int64`, `parts`: `records`, `strong_etag`: `string` | `object` | `pure` |
| `http.audit_saved_redirect_chain@1.0.0` | `rows`: `records` | `object` | `pure` |
| `http.audit_saved_request_authority_observations@1.0.0` | `expected`: `string`, `headers`: `records` | `object` | `pure` |
| `http.audit_saved_response_status_sequence@1.0.0` | `statuses`: `array` | `object` | `pure` |
| `http.audit_saved_retry_attempts_int@1.0.0` | `min_delay`: `int64`, `rows`: `records` | `object` | `pure` |
| `http.audit_saved_set_cookie_name_repetitions@1.0.0` | `text`: `string` | `records` | `pure` |
| `http.audit_saved_strong_etag_lengths@1.0.0` | `observations`: `records` | `records` | `pure` |
| `http.audit_saved_trailer_declarations@1.0.0` | `declared`: `array`, `observed`: `array` | `object` | `pure` |
| `http.audit_saved_vary_coverage@1.0.0` | `observed_names`: `array`, `vary`: `array` | `object` | `pure` |
| `http.choose_offered_content_coding@1.0.0` | `offers`: `array`, `values`: `array` | `object` | `pure` |
| `http.choose_offered_media_type@1.0.0` | `offers`: `array`, `values`: `array` | `object` | `pure` |
| `http.choose_saved_language_offer@1.0.0` | `offers`: `array`, `values`: `array` | `object` | `pure` |
| `http.choose_saved_representation_variant@1.0.0` | `accept`: `array`, `accept_encoding`: `array`, `variants`: `records` | `object` | `pure` |
| `http.compare_content_coding_chains@1.0.0` | `after`: `array`, `before`: `array` | `object` | `pure` |
| `http.compare_saved_content_disposition_metadata@1.0.0` | `after`: `array`, `before`: `array` | `object` | `pure` |
| `http.compare_saved_content_language_sets@1.0.0` | `after`: `array`, `before`: `array` | `object` | `pure` |
| `http.compare_saved_early_hint_preloads@1.0.0` | `final`: `records`, `hints`: `records` | `object` | `pure` |
| `http.compare_saved_header_occurrence_profiles@1.0.0` | `after`: `string`, `before`: `string` | `object` | `pure` |
| `http.compare_saved_media_parameters@1.0.0` | `after`: `array`, `before`: `array` | `object` | `pure` |
| `http.compare_saved_validator_profiles@1.0.0` | `after`: `object`, `before`: `object` | `object` | `pure` |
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
| `http.group_saved_vary_key_observations@1.0.0` | `names`: `array`, `observations`: `records` | `records` | `pure` |
| `http.inventory_allow_methods@1.0.0` | `values`: `array` | `object` | `pure` |
| `http.inventory_saved_form_parts@1.0.0` | `body_base64`: `string`, `content_type_values`: `array` | `records` | `pure` |
| `http.match_if_none_match@1.0.0` | `current_values`: `array`, `exists`: `bool`, `request_values`: `array` | `object` | `pure` |
| `http.normalize_rate_limit_counters@1.0.0` | `limit`: `int64`, `reference_unix`: `int64`, `remaining`: `int64`, `reset`: `int64`, `reset_kind`: `string` | `object` | `pure` |
| `http.normalize_saved_date_window@1.0.0` | `date`: `array`, `expires`: `array`, `last_modified`: `array` | `object` | `pure` |
| `http.normalize_saved_deprecation_window@1.0.0` | `as_of`: `int64`, `deprecation`: `array`, `sunset`: `array` | `object` | `pure` |
| `http.project_cache_control_budget@1.0.0` | `scope`: `string`, `values`: `array` | `object` | `pure` |
| `http.project_link_relation_targets@1.0.0` | `relation`: `string`, `value`: `string` | `records` | `pure` |
| `http.project_saved_alt_svc_metadata@1.0.0` | `values`: `array` | `object` | `pure` |
| `http.project_saved_csp_directive_shape@1.0.0` | `values`: `array` | `records` | `pure` |
| `http.project_saved_forwarded_shape@1.0.0` | `values`: `array` | `records` | `pure` |
| `http.project_saved_har_size_accounting@1.0.0` | `text`: `string` | `object` | `pure` |
| `http.project_saved_har_timings@1.0.0` | `text`: `string` | `records` | `pure` |
| `http.project_saved_problem_metadata@1.0.0` | `observed_status`: `int64`, `text`: `string` | `object` | `pure` |
| `http.project_saved_robots_directives@1.0.0` | `values`: `array` | `object` | `pure` |
| `http.project_saved_sse_id_trail@1.0.0` | `initial`: `string`, `updates`: `records` | `records` | `pure` |
| `http.reassemble_saved_byte_fragments@1.0.0` | `fragments`: `records`, `total_bytes`: `int64` | `object` | `pure` |
| `http.reconcile_saved_cache_age@1.0.0` | `clock`: `object` | `object` | `pure` |
| `http.reconcile_saved_rate_limit_observations@1.0.0` | `rows`: `records` | `records` | `pure` |
| `http.resolve_saved_byte_range_request@1.0.0` | `complete_length`: `int64`, `values`: `array` | `object` | `pure` |
| `http.verify_saved_content_digest@1.0.0` | `data`: `string`, `values`: `array` | `records` | `pure` |
| `image.align_binary_masks_iou_int@1.0.0` | `moving`: `array`, `reference`: `array`, `shifts`: `records` | `object` | `pure` |
| `image.binary_mask_morphology@1.0.0` | `grid`: `array`, `offsets`: `records`, `operation`: `string` | `array` | `pure` |
| `image.contain_dimensions@1.0.0` | `box_height`: `int64`, `box_width`: `int64`, `height`: `int64`, `upscale`: `bool`, `width`: `int64` | `object` | `pure` |
| `image.convolve_integer_grid@1.0.0` | `anchor_col`: `int64`, `anchor_row`: `int64`, `grid`: `array`, `kernel`: `array` | `array` | `pure` |
| `image.crop_png@1.0.0` | `data`: `string`, `height`: `int64`, `width`: `int64`, `x`: `int64`, `y`: `int64` | `string` | `pure` |
| `image.decode_bmp_indexed8@1.0.0` | `data`: `string` | `object` | `pure` |
| `image.decode_bmp_rgb24@1.0.0` | `data`: `string` | `object` | `pure` |
| `image.decode_dds_rgba8@1.0.0` | `data`: `string` | `object` | `pure` |
| `image.decode_farbfeld_rgba16@1.0.0` | `data`: `string` | `object` | `pure` |
| `image.decode_ico_rgba32@1.0.0` | `bytes_base64`: `string` | `object` | `pure` |
| `image.decode_netpbm_ascii_samples@1.0.0` | `data`: `string` | `object` | `pure` |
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
| `image.discrete_radon_line_sums_int@1.0.0` | `dx`: `int64`, `dy`: `int64`, `grid`: `array` | `object` | `pure` |
| `image.encode_bmp_indexed8@1.0.0` | `image`: `object` | `string` | `pure` |
| `image.encode_bmp_rgb24@1.0.0` | `height`: `int64`, `rgb_base64`: `string`, `width`: `int64` | `string` | `pure` |
| `image.encode_dds_rgba8@1.0.0` | `image`: `object` | `string` | `pure` |
| `image.encode_farbfeld_rgba16@1.0.0` | `height`: `int64`, `rgba16`: `array`, `width`: `int64` | `string` | `pure` |
| `image.encode_ico_rgba32@1.0.0` | `image`: `object` | `string` | `pure` |
| `image.encode_netpbm_ascii_samples@1.0.0` | `image`: `object` | `string` | `pure` |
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
| `image.fill_enclosed_mask_holes@1.0.0` | `background_connectivity`: `int64`, `grid`: `array`, `max_area`: `int64` | `object` | `pure` |
| `image.gray_level_cooccurrence_texture_int@1.0.0` | `dx`: `int64`, `dy`: `int64`, `grid`: `array`, `levels`: `int64` | `object` | `pure` |
| `image.grayscale_geodesic_reconstruction_int@1.0.0` | `connectivity`: `int64`, `marker`: `array`, `mask`: `array`, `mode`: `string` | `object` | `pure` |
| `image.inspect_gif_frames@1.0.0` | `data`: `string` | `object` | `pure` |
| `image.inspect_ico_directory@1.0.0` | `data`: `string` | `records` | `pure` |
| `image.inspect_png_chunks@1.0.0` | `data`: `string` | `records` | `pure` |
| `image.inspect_psd_sections@1.0.0` | `data`: `string` | `object` | `pure` |
| `image.inspect_tiff_ifds@1.0.0` | `data`: `string` | `object` | `pure` |
| `image.integer_cdf53_lifting_grid_int@1.0.0` | `grid`: `array`, `inverse`: `bool` | `object` | `pure` |
| `image.jpeg_orientation@1.0.0` | `data`: `string` | `object` | `pure` |
| `image.jpeg_oriented_png@1.0.0` | `data`: `string` | `string` | `pure` |
| `image.jpeg_thumbnail_png@1.0.0` | `box_height`: `int64`, `box_width`: `int64`, `data`: `string` | `object` | `pure` |
| `image.label_grid_boundary_adjacency_int@1.0.0` | `grid`: `array` | `object` | `pure` |
| `image.label_region_geometric_moments_int@1.0.0` | `background`: `int64`, `grid`: `array` | `object` | `pure` |
| `image.local_structure_tensor_harris_int@1.0.0` | `grid`: `array`, `k_denominator`: `int64`, `k_numerator`: `int64`, `radius`: `int64` | `object` | `pure` |
| `image.mask_squared_euclidean_distance_int@1.0.0` | `grid`: `array` | `object` | `pure` |
| `image.netpbm_to_png@1.0.0` | `data`: `string` | `object` | `pure` |
| `image.otsu_integer_threshold@1.0.0` | `grid`: `array` | `object` | `pure` |
| `image.pad_png_transparent@1.0.0` | `bottom`: `int64`, `data`: `string`, `left`: `int64`, `right`: `int64`, `top`: `int64` | `string` | `pure` |
| `image.png_alpha_bounds@1.0.0` | `data`: `string`, `min_alpha_u16`: `int64` | `object` | `pure` |
| `image.raster_header@1.0.0` | `data`: `string` | `object` | `pure` |
| `image.resample_pixel_area_average_exact_int@1.0.0` | `columns`: `int64`, `grid`: `array`, `rows`: `int64` | `object` | `pure` |
| `image.resize_png_contain@1.0.0` | `box_height`: `int64`, `box_width`: `int64`, `data`: `string`, `upscale`: `bool` | `string` | `pure` |
| `image.rotate_png@1.0.0` | `clockwise_degrees`: `int64`, `data`: `string` | `string` | `pure` |
| `image.sauvola_dark_threshold_exact_int@1.0.0` | `dynamic_range`: `int64`, `grid`: `array`, `k_denominator`: `int64`, `k_numerator`: `int64`, `radius`: `int64` | `object` | `pure` |
| `image.seeded_minimax_topographic_flood_int@1.0.0` | `connectivity`: `int64`, `grid`: `array`, `seeds`: `records` | `object` | `pure` |
| `image.signed_squared_template_correlation_int@1.0.0` | `grid`: `array`, `template`: `array` | `object` | `pure` |
| `image.summed_area_rectangles_int@1.0.0` | `grid`: `array`, `rectangles`: `records` | `records` | `pure` |
| `image.superlevel_component_persistence_int@1.0.0` | `connectivity`: `int64`, `grid`: `array` | `object` | `pure` |
| `image.thin_binary_mask_zhang_suen@1.0.0` | `grid`: `array` | `object` | `pure` |
| `image.tile_png@1.0.0` | `columns`: `int64`, `tiles`: `array` | `string` | `pure` |
| `image.trace_binary_mask_boundary_loops@1.0.0` | `grid`: `array` | `records` | `pure` |
| `ini.decode_literal@1.0.0` | `text`: `string` | `records` | `pure` |
| `ini.encode_literal@1.0.0` | `entries`: `records` | `string` | `pure` |
| `inspection.binary_window_first_alarm_int@1.0.0` | `horizon`: `int64`, `minimum_ones`: `int64`, `p`: `object`, `window`: `int64` | `object` | `pure` |
| `inspection.ewma_limit_trace_int@1.0.0` | `alpha`: `object`, `initial`: `int64`, `lower`: `int64`, `samples`: `array`, `upper`: `int64` | `object` | `pure` |
| `inspection.grouped_sequential_lot_plan_int@1.0.0` | `defects`: `int64`, `population`: `int64`, `stages`: `records` | `object` | `pure` |
| `inspection.invert_lot_count_equal_tails_int@1.0.0` | `observed`: `int64`, `population`: `int64`, `sample`: `int64`, `tail`: `object` | `object` | `pure` |
| `inspection.maximum_rectified_outgoing_defects_int@1.0.0` | `accept_max`: `int64`, `population`: `int64`, `sample`: `int64` | `object` | `pure` |
| `inspection.minimum_cost_stratified_detection_int@1.0.0` | `maximum_cost`: `int64`, `minimum_detection`: `object`, `strata`: `records` | `object` | `pure` |
| `inspection.minimum_two_risk_sampling_plan_int@1.0.0` | `bad_defects`: `int64`, `good_defects`: `int64`, `max_bad_accept`: `object`, `max_good_reject`: `object`, `population`: `int64` | `object` | `pure` |
| `inspection.optimal_finite_lot_stop_policy_int@1.0.0` | `bad_accept_cost`: `int64`, `draw_cost`: `int64`, `good_max`: `int64`, `good_reject_cost`: `int64`, `max_draws`: `int64`, `population`: `int64`, `prior`: `records` | `object` | `pure` |
| `inspection.repeat_screen_binary_decision_int@1.0.0` | `defective_prior`: `object`, `false_positive`: `object`, `reject_min`: `int64`, `trials`: `int64`, `true_positive`: `object` | `object` | `pure` |
| `inspection.single_lot_rectification_int@1.0.0` | `accept_max`: `int64`, `defects`: `int64`, `population`: `int64`, `sample`: `int64` | `object` | `pure` |
| `inspection.stratified_detection_probability_int@1.0.0` | `strata`: `records` | `object` | `pure` |
| `integer.add@1.0.0` | `left`: `int64`, `right`: `int64` | `int64` | `pure` |
| `integer.multiply@1.0.0` | `left`: `int64`, `right`: `int64` | `int64` | `pure` |
| `integer.parse_decimal@1.0.0` | `text`: `string` | `int64` | `pure` |
| `integer.parse_scaled_decimal@1.0.0` | `group`: `string`, `point`: `string`, `scale`: `int64`, `text`: `string` | `int64` | `pure` |
| `integer.series_records@1.0.0` | `count`: `int64`, `start`: `int64`, `step`: `int64` | `records` | `pure` |
| `json.apply_checked_changes@1.0.0` | `changes`: `records`, `document`: `object` | `object` | `pure` |
| `json.apply_ordered_saved_patch@1.0.0` | `document`: `string`, `patch`: `string` | `object` | `pure` |
| `json.apply_saved_merge_patch@1.0.0` | `document`: `string`, `patch`: `string` | `object` | `pure` |
| `json.build_representable_merge_patch@1.0.0` | `after`: `string`, `before`: `string` | `object` | `pure` |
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
| `json.invert_ordered_saved_patch@1.0.0` | `document`: `string`, `patch`: `string` | `object` | `pure` |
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
| `layout.align_ordered_box_sequences_int@1.0.0` | `left`: `records`, `minimum_denominator`: `int64`, `minimum_numerator`: `int64`, `right`: `records` | `object` | `pure` |
| `layout.assign_boxes_to_cells_int@1.0.0` | `boxes`: `records`, `cells`: `records`, `minimum_denominator`: `int64`, `minimum_numerator`: `int64` | `object` | `pure` |
| `layout.group_baseline_token_lines_int@1.0.0` | `tokens`: `records`, `tolerance`: `int64` | `object` | `pure` |
| `layout.match_adjacent_captions_int@1.0.0` | `captions`: `records`, `direction`: `string`, `figures`: `records`, `maximum_gap`: `int64`, `minimum_denominator`: `int64`, `minimum_numerator`: `int64` | `object` | `pure` |
| `layout.maximum_empty_page_rectangle_int@1.0.0` | `obstacles`: `records`, `page`: `object` | `object` | `pure` |
| `layout.minimum_ragged_line_breaks_int@1.0.0` | `gap`: `int64`, `line_width`: `int64`, `widths`: `array` | `object` | `pure` |
| `layout.reading_order_precedence_int@1.0.0` | `boxes`: `records` | `object` | `pure` |
| `layout.reconstruct_ruled_table_cells_int@1.0.0` | `horizontal`: `records`, `vertical`: `records`, `x_edges`: `array`, `y_edges`: `array` | `object` | `pure` |
| `layout.recursive_xy_whitespace_order_int@1.0.0` | `boxes`: `records`, `minimum_gap`: `int64` | `object` | `pure` |
| `layout.repeated_margin_fingerprints_int@1.0.0` | `band_denominator`: `int64`, `band_numerator`: `int64`, `minimum_pages`: `int64`, `page_heights`: `array`, `tokens`: `records` | `object` | `pure` |
| `layout.selection_span_boxes_int@1.0.0` | `end`: `int64`, `runs`: `records`, `start`: `int64` | `object` | `pure` |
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
| `logic.analyze_cfg_available_expression_must_int@1.0.0` | `expressions`: `int64`, `gen`: `array`, `graph`: `object`, `kill`: `array` | `object` | `pure` |
| `logic.analyze_cfg_copy_equivalence_must_int@1.0.0` | `assignments`: `array`, `graph`: `object`, `variables`: `int64` | `object` | `pure` |
| `logic.analyze_cfg_live_variables@1.0.0` | `arcs`: `records`, `blocks`: `records`, `entry`: `int64` | `object` | `pure` |
| `logic.analyze_cfg_reaching_definitions@1.0.0` | `arcs`: `records`, `blocks`: `records`, `entry`: `int64` | `object` | `pure` |
| `logic.analyze_dfa_language_finiteness@1.0.0` | `dfa`: `object` | `object` | `pure` |
| `logic.and@1.0.0` | `a`: `bool`, `b`: `bool` | `bool` | `pure` |
| `logic.anti_unify_ground_type_terms@1.0.0` | `left`: `object`, `right`: `object` | `object` | `pure` |
| `logic.audit_cfg_definite_assignment@1.0.0` | `arcs`: `records`, `blocks`: `records`, `entry`: `int64`, `entry_defined`: `array` | `object` | `pure` |
| `logic.audit_cfg_natural_loop_backedge_regions_int@1.0.0` | `graph`: `object` | `object` | `pure` |
| `logic.audit_cnf_backbone@1.0.0` | `clauses`: `array`, `variable_count`: `int64` | `object` | `pure` |
| `logic.audit_declared_ssa_definition_use_dominance_int@1.0.0` | `definitions`: `array`, `graph`: `object`, `uses`: `array`, `variables`: `int64` | `object` | `pure` |
| `logic.audit_dfa_prefix_free@1.0.0` | `dfa`: `object` | `object` | `pure` |
| `logic.audit_finite_inductive_invariant@1.0.0` | `invariant`: `array`, `model`: `object` | `object` | `pure` |
| `logic.audit_partial_action_commutation_diamonds@1.0.0` | `action_pairs`: `records`, `model`: `object` | `object` | `pure` |
| `logic.audit_periodic_action_fairness@1.0.0` | `loop`: `records`, `rules`: `records` | `object` | `pure` |
| `logic.audit_reachable_nonblocking_model@1.0.0` | `model`: `object` | `object` | `pure` |
| `logic.audit_saved_mealy_trace_int@1.0.0` | `machine`: `object`, `observed`: `array`, `word`: `array` | `object` | `pure` |
| `logic.build_mealy_characterizing_suffix_suite_int@1.0.0` | `machine`: `object` | `object` | `pure` |
| `logic.choose_object@1.0.0` | `condition`: `bool`, `no`: `object`, `yes`: `object` | `object` | `pure` |
| `logic.choose_string@1.0.0` | `condition`: `bool`, `no`: `string`, `yes`: `string` | `string` | `pure` |
| `logic.classify_dfa_monitor_prefix_verdict@1.0.0` | `model`: `object`, `prefix`: `array` | `object` | `pure` |
| `logic.compare_dfa_languages@1.0.0` | `left`: `object`, `right`: `object` | `object` | `pure` |
| `logic.compare_mealy_output_languages_int@1.0.0` | `left`: `object`, `right`: `object` | `object` | `pure` |
| `logic.compile_ordered_reduced_cnf_decision_diagram@1.0.0` | `clauses`: `array`, `variable_count`: `int64` | `object` | `pure` |
| `logic.complete_shared_literal_hole_sketch_int@1.0.0` | `examples`: `records`, `holes`: `records`, `model`: `object`, `nodes`: `records` | `object` | `pure` |
| `logic.compute_cfg_exit_control_dependence_int@1.0.0` | `exit`: `int64`, `graph`: `object` | `object` | `pure` |
| `logic.compute_cfg_iterated_dominance_frontier_phi_sites_int@1.0.0` | `definitions`: `array`, `graph`: `object` | `object` | `pure` |
| `logic.count_dfa_words_by_length@1.0.0` | `dfa`: `object`, `max_length`: `int64` | `object` | `pure` |
| `logic.count_typed_expression_trees_by_size@1.0.0` | `max_nodes`: `int64`, `signatures`: `records`, `sources`: `array`, `target`: `string` | `object` | `pure` |
| `logic.derive_typed_signature_closure@1.0.0` | `signatures`: `records`, `sources`: `array` | `object` | `pure` |
| `logic.determinize_epsilon_nfa@1.0.0` | `accepting`: `array`, `alphabet_size`: `int64`, `edges`: `records`, `start`: `int64`, `state_count`: `int64` | `object` | `pure` |
| `logic.enumerate_finite_partial_dag_precondition_int@1.0.0` | `allowed`: `array`, `model`: `object`, `nodes`: `records` | `object` | `pure` |
| `logic.enumerate_first_order_rewrite_critical_overlaps_int@1.0.0` | `rules`: `records` | `object` | `pure` |
| `logic.enumerate_typed_node_rebinding_mutations@1.0.0` | `plan`: `object`, `signatures`: `records`, `step`: `int64` | `object` | `pure` |
| `logic.equal_array@1.0.0` | `a`: `array`, `b`: `array` | `bool` | `pure` |
| `logic.equal_bool@1.0.0` | `a`: `bool`, `b`: `bool` | `bool` | `pure` |
| `logic.equal_int64@1.0.0` | `a`: `int64`, `b`: `int64` | `bool` | `pure` |
| `logic.equal_money@1.0.0` | `a`: `money`, `b`: `money` | `bool` | `pure` |
| `logic.equal_object@1.0.0` | `a`: `object`, `b`: `object` | `bool` | `pure` |
| `logic.equal_records@1.0.0` | `a`: `records`, `b`: `records` | `bool` | `pure` |
| `logic.equal_string@1.0.0` | `a`: `string`, `b`: `string` | `bool` | `pure` |
| `logic.evaluate_finite_ctl_model@1.0.0` | `arcs`: `records`, `formula`: `object`, `initial`: `array`, `labels`: `array` | `object` | `pure` |
| `logic.evaluate_finite_trace_ltl@1.0.0` | `formula`: `object`, `labels`: `array` | `object` | `pure` |
| `logic.exact_shared_nondeterministic_dag_outputs_int@1.0.0` | `assignments`: `array`, `model`: `object`, `nodes`: `records` | `object` | `pure` |
| `logic.explore_bounded_ground_rewrite_graph_int@1.0.0` | `node_limit`: `int64`, `rules`: `records`, `start`: `object`, `state_limit`: `int64` | `object` | `pure` |
| `logic.explore_bounded_petri_markings@1.0.0` | `capacity`: `array`, `initial`: `array`, `transitions`: `records` | `object` | `pure` |
| `logic.find_bounded_fault_observation_ambiguity@1.0.0` | `delay`: `int64`, `fault_states`: `array`, `model`: `object` | `object` | `pure` |
| `logic.find_deletion_minimal_cnf_unsat_core@1.0.0` | `clauses`: `array`, `variable_count`: `int64` | `object` | `pure` |
| `logic.find_generalized_buchi_accepting_lasso@1.0.0` | `acceptance_sets`: `array`, `arcs`: `records`, `initial`: `array`, `node_count`: `int64` | `object` | `pure` |
| `logic.finite_bounded_cfg_interval_fixpoint_int@1.0.0` | `domain`: `array`, `graph`: `object`, `guards`: `array`, `initial`: `array`, `saturate`: `bool`, `transfers`: `array` | `object` | `pure` |
| `logic.finite_ssa_sparse_conditional_constant_propagation_int@1.0.0` | `branches`: `array`, `definitions`: `array`, `domain`: `int64`, `graph`: `object` | `object` | `pure` |
| `logic.greater@1.0.0` | `a`: `int64`, `b`: `int64` | `bool` | `pure` |
| `logic.greatest_cross_model_forward_simulation@1.0.0` | `left`: `object`, `right`: `object` | `object` | `pure` |
| `logic.has@1.0.0` | `field`: `string`, `object`: `object` | `bool` | `pure` |
| `logic.in@1.0.0` | `set`: `array`, `text`: `string` | `bool` | `pure` |
| `logic.infer_horn_least_model@1.0.0` | `clauses`: `array`, `variable_count`: `int64` | `object` | `pure` |
| `logic.inspect_typed_subgraph_cut_interface@1.0.0` | `plan`: `object`, `selected`: `array`, `signatures`: `records` | `object` | `pure` |
| `logic.less@1.0.0` | `a`: `int64`, `b`: `int64` | `bool` | `pure` |
| `logic.minimum_cost_finite_semantic_expression_int@1.0.0` | `examples`: `records`, `max_nodes`: `int64`, `model`: `object`, `target_type`: `int64` | `object` | `pure` |
| `logic.minimum_declared_dag_operator_repair_int@1.0.0` | `examples`: `records`, `model`: `object`, `nodes`: `records` | `object` | `pure` |
| `logic.minimum_feature_fixing_decision_ensemble_certificates_int@1.0.0` | `model`: `object`, `point`: `array` | `object` | `pure` |
| `logic.minimum_homomorphic_conjunctive_query_core_int@1.0.0` | `model`: `object`, `query`: `object` | `object` | `pure` |
| `logic.not@1.0.0` | `a`: `bool` | `bool` | `pure` |
| `logic.or@1.0.0` | `a`: `bool`, `b`: `bool` | `bool` | `pure` |
| `logic.rank_dfa_accepted_word@1.0.0` | `dfa`: `object`, `word`: `array` | `object` | `pure` |
| `logic.refine_labelled_strong_bisimulation@1.0.0` | `labels`: `array`, `transitions`: `records` | `object` | `pure` |
| `logic.refine_tau_weak_bisimulation@1.0.0` | `model`: `object` | `object` | `pure` |
| `logic.share_identical_typed_expression_nodes@1.0.0` | `plan`: `object`, `signatures`: `records` | `object` | `pure` |
| `logic.shortest_bounded_matched_call_return_path_int@1.0.0` | `edges`: `array`, `goal`: `int64`, `max_stack`: `int64`, `nodes`: `int64`, `start`: `int64` | `object` | `pure` |
| `logic.shortest_dfa_completion@1.0.0` | `dfa`: `object`, `prefix`: `array` | `object` | `pure` |
| `logic.shortest_dfa_synchronizing_word@1.0.0` | `dfa`: `object`, `states`: `array` | `object` | `pure` |
| `logic.shortest_mealy_homing_word_int@1.0.0` | `next`: `array`, `outputs`: `array` | `object` | `pure` |
| `logic.shortest_mealy_state_distinguishing_word_int@1.0.0` | `left`: `int64`, `machine`: `object`, `right`: `int64` | `object` | `pure` |
| `logic.shortest_mealy_transition_cover_walk_int@1.0.0` | `machine`: `object` | `object` | `pure` |
| `logic.shortest_nfa_current_state_disclosure@1.0.0` | `model`: `object`, `secret`: `array` | `object` | `pure` |
| `logic.shortest_nfa_inclusion_counterexample@1.0.0` | `left`: `object`, `right`: `object` | `object` | `pure` |
| `logic.shortest_ordered_milestone_trace@1.0.0` | `forbidden`: `array`, `milestones`: `array`, `model`: `object` | `object` | `pure` |
| `logic.solve_boolean_xor_affine@1.0.0` | `equations`: `records`, `variable_count`: `int64` | `object` | `pure` |
| `logic.solve_declared_andersen_points_to_fixedpoint_int@1.0.0` | `constraints`: `array`, `objects`: `int64`, `variables`: `int64` | `object` | `pure` |
| `logic.solve_two_sat@1.0.0` | `clauses`: `array`, `variable_count`: `int64` | `object` | `pure` |
| `logic.synthesize_turn_based_reachability_strategy@1.0.0` | `arcs`: `records`, `owners`: `array`, `targets`: `array` | `object` | `pure` |
| `logic.unify_first_order_type_terms@1.0.0` | `left`: `object`, `right`: `object` | `object` | `pure` |
| `logic.unrank_dfa_accepted_word@1.0.0` | `dfa`: `object`, `length`: `int64`, `rank`: `string` | `object` | `pure` |
| `logs.audit_failure_episodes_int@1.0.0` | `max_gap`: `int64`, `rows`: `records` | `object` | `pure` |
| `logs.audit_saved_segment_offsets_int@1.0.0` | `length`: `int64`, `rows`: `records` | `object` | `pure` |
| `logs.audit_saved_statsd@1.0.0` | `text`: `string` | `object` | `pure` |
| `logs.decode_saved_docker_json_metadata@1.0.0` | `text`: `string` | `records` | `pure` |
| `logs.decode_syslog@1.0.0` | `text`: `string` | `records` | `pure` |
| `lsp.apply_saved_semantic_token_delta@1.0.0` | `base_sha256`: `string`, `data`: `array`, `edits`: `records`, `encoding`: `string`, `legend`: `object`, `text`: `string` | `object` | `pure` |
| `lsp.apply_saved_simultaneous_text_edits@1.0.0` | `base_sha256`: `string`, `edits`: `records`, `encoding`: `string`, `text`: `string` | `object` | `pure` |
| `lsp.audit_saved_document_symbol_hierarchy@1.0.0` | `cursor`: `object`, `encoding`: `string`, `symbols`: `records`, `text`: `string` | `object` | `pure` |
| `lsp.decode_saved_content_length_frames@1.0.0` | `wire`: `string` | `object` | `pure` |
| `lsp.decode_saved_semantic_token_data@1.0.0` | `data`: `array`, `encoding`: `string`, `legend`: `object`, `text`: `string` | `object` | `pure` |
| `lsp.encode_saved_content_length_frames@1.0.0` | `bodies`: `array` | `object` | `pure` |
| `lsp.encode_saved_semantic_token_data@1.0.0` | `encoding`: `string`, `legend`: `object`, `text`: `string`, `tokens`: `records` | `object` | `pure` |
| `lsp.reconcile_saved_diagnostic_ranges@1.0.0` | `base_sha256`: `string`, `diagnostics`: `records`, `edits`: `records`, `encoding`: `string`, `text`: `string` | `object` | `pure` |
| `lsp.replay_saved_versioned_document_changes@1.0.0` | `base_sha256`: `string`, `encoding`: `string`, `text`: `string`, `updates`: `records`, `version`: `int64` | `object` | `pure` |
| `lsp.resolve_saved_byte_offsets@1.0.0` | `encoding`: `string`, `offsets`: `array`, `text`: `string` | `object` | `pure` |
| `lsp.resolve_saved_line_positions@1.0.0` | `encoding`: `string`, `positions`: `records`, `text`: `string` | `object` | `pure` |
| `mail.declared_media_type@1.0.0` | `message`: `string` | `object` | `pure` |
| `mail.decode_plain_text_body@1.0.0` | `message`: `string` | `string` | `pure` |
| `mail.encode_plain_report_eml@1.0.0` | `body`: `string`, `subject`: `string` | `string` | `pure` |
| `mail.header_values@1.0.0` | `message`: `string`, `names`: `array` | `records` | `pure` |
| `mail.multipart_inventory@1.0.0` | `message`: `string` | `records` | `pure` |
| `markdown.code_blocks@1.0.0` | `text`: `string` | `records` | `pure` |
| `markdown.headings@1.0.0` | `text`: `string` | `records` | `pure` |
| `markdown.sections@1.0.0` | `level`: `int64`, `text`: `string` | `records` | `pure` |
| `math.additive_tree_metric_four_point_audit_int@1.0.0` | `distances`: `array` | `object` | `pure` |
| `math.affine_ode_rk4_steps_int@1.0.0` | `denominator`: `int64`, `initial`: `array`, `matrix`: `array`, `numerator`: `int64`, `offset`: `array`, `steps`: `int64` | `records` | `pure` |
| `math.audit_ar_strict_schur_stability_int@1.0.0` | `coefficients`: `array`, `denominator`: `int64` | `object` | `pure` |
| `math.audit_cooperative_core_allocation_int@1.0.0` | `allocation`: `array`, `coalition_values`: `array` | `object` | `pure` |
| `math.audit_mixed_strategy_regret_int@1.0.0` | `column_payoffs`: `array`, `column_weights`: `array`, `row_payoffs`: `array`, `row_weights`: `array` | `object` | `pure` |
| `math.audit_noded_planar_graph_boundary_walks_int@1.0.0` | `edges`: `array`, `vertices`: `array` | `object` | `pure` |
| `math.audit_pure_nash_profiles_int@1.0.0` | `column_payoffs`: `array`, `row_payoffs`: `array` | `object` | `pure` |
| `math.audit_rational_expression_dag_cross_product_identity_int@1.0.0` | `left`: `object`, `right`: `object` | `object` | `pure` |
| `math.audit_total_unimodularity_minor_witness_int@1.0.0` | `matrix`: `array` | `object` | `pure` |
| `math.audit_triangle_mesh_edge_incidence_int@1.0.0` | `faces`: `array`, `vertex_count`: `int64` | `object` | `pure` |
| `math.audit_triangle_mesh_vertex_links_int@1.0.0` | `faces`: `array`, `vertex_count`: `int64` | `object` | `pure` |
| `math.bezier_evaluate_rational_int@1.0.0` | `denominator`: `int64`, `numerator`: `int64`, `points`: `records` | `object` | `pure` |
| `math.bezier_subdivide_rational_int@1.0.0` | `denominator`: `int64`, `numerator`: `int64`, `points`: `records` | `object` | `pure` |
| `math.binomial_transform_int@1.0.0` | `inverse`: `bool`, `values`: `array` | `array` | `pure` |
| `math.bounded_composition_count_int@1.0.0` | `capacities`: `array`, `target`: `int64` | `string` | `pure` |
| `math.bounded_diophantine_count_int@1.0.0` | `a`: `int64`, `b`: `int64`, `c`: `int64`, `x_max`: `int64`, `x_min`: `int64`, `y_max`: `int64`, `y_min`: `int64` | `string` | `pure` |
| `math.canonical_rank_two_lattice_column_hnf_int@1.0.0` | `generators`: `array` | `object` | `pure` |
| `math.chinese_remainder_int@1.0.0` | `rows`: `records` | `object` | `pure` |
| `math.classify_nested_planar_rings_parity_regions_int@1.0.0` | `queries`: `array`, `rings`: `array` | `object` | `pure` |
| `math.classify_segment_intervals_in_simple_planar_polygon_int@1.0.0` | `polygon`: `array`, `segment`: `array` | `object` | `pure` |
| `math.clip_planar_voronoi_cell_int@1.0.0` | `polygon`: `records`, `site`: `int64`, `sites`: `records` | `object` | `pure` |
| `math.close_declared_affine_periodic_grid_symmetry_group_int@1.0.0` | `dimension`: `int64`, `generators`: `array`, `modulus`: `int64`, `point`: `array` | `object` | `pure` |
| `math.closed_oriented_mesh_volume_centroid_int@1.0.0` | `faces`: `array`, `vertices`: `records` | `object` | `pure` |
| `math.closest_lattice_vector_proven_finite_box_int@1.0.0` | `basis`: `array`, `target`: `array` | `object` | `pure` |
| `math.combination_rank_int@1.0.0` | `population`: `int64`, `selected`: `array` | `object` | `pure` |
| `math.combination_unrank_int@1.0.0` | `choose`: `int64`, `population`: `int64`, `rank`: `string` | `array` | `pure` |
| `math.compute_integer_lattice_dual_basis_gram_int@1.0.0` | `basis`: `array` | `object` | `pure` |
| `math.conjugate_gradient_exact_trace_int@1.0.0` | `initial`: `array`, `iterations`: `int64`, `matrix`: `array`, `rhs`: `array` | `object` | `pure` |
| `math.construct_complete_planar_lattice_voronoi_cell_int@1.0.0` | `basis`: `array` | `object` | `pure` |
| `math.construct_simple_planar_polygon_vertex_visibility_graph_int@1.0.0` | `polygon`: `array` | `object` | `pure` |
| `math.contract_rational_expression_dag_root_range_int@1.0.0` | `box`: `array`, `iterations`: `int64`, `model`: `object`, `target`: `array` | `object` | `pure` |
| `math.convex_planar_minkowski_sum_int@1.0.0` | `left`: `records`, `right`: `records` | `object` | `pure` |
| `math.convolve_int@1.0.0` | `left`: `array`, `right`: `array` | `array` | `pure` |
| `math.cooperative_shapley_allocation_int@1.0.0` | `coalition_values`: `array` | `object` | `pure` |
| `math.count_integer_points_in_bounded_rational_polyhedron_int@1.0.0` | `inequalities`: `array`, `lower`: `array`, `upper`: `array` | `object` | `pure` |
| `math.discrete_lyapunov_solve_int@1.0.0` | `matrix`: `array`, `rhs`: `array` | `object` | `pure` |
| `math.divisor_zeta_transform_int@1.0.0` | `inverse`: `bool`, `values`: `array` | `array` | `pure` |
| `math.eliminate_strict_pure_dominance_int@1.0.0` | `column_payoffs`: `array`, `row_payoffs`: `array` | `object` | `pure` |
| `math.enclose_polynomial_expression_dag_correlated_affine_int@1.0.0` | `box`: `array`, `model`: `object` | `object` | `pure` |
| `math.enclose_rational_expression_dag_gradient_box_int@1.0.0` | `box`: `array`, `model`: `object` | `object` | `pure` |
| `math.enclose_rational_expression_dag_interval_int@1.0.0` | `box`: `array`, `model`: `object` | `object` | `pure` |
| `math.enumerate_finite_composite_modular_linear_system_int@1.0.0` | `matrix`: `array`, `modulus`: `int64`, `rhs`: `array`, `variables`: `int64` | `object` | `pure` |
| `math.evaluate_rational_expression_dag_directional_taylor_jet_int@1.0.0` | `direction`: `array`, `model`: `object`, `order`: `int64`, `point`: `array` | `object` | `pure` |
| `math.evaluate_rational_expression_dag_hessian_vector_int@1.0.0` | `direction`: `array`, `model`: `object`, `point`: `array` | `object` | `pure` |
| `math.evaluate_rational_expression_dag_reverse_gradient_int@1.0.0` | `model`: `object`, `point`: `array` | `object` | `pure` |
| `math.expand_multivariate_expression_dag_sparse_polynomial_int@1.0.0` | `model`: `object` | `object` | `pure` |
| `math.extended_gcd_int@1.0.0` | `left`: `int64`, `right`: `int64` | `object` | `pure` |
| `math.extract_planar_polygon_boolean_boundary_edges_int@1.0.0` | `operation`: `string`, `polygons`: `array` | `object` | `pure` |
| `math.finite_cover_nerve_simplices_int@1.0.0` | `max_dimension`: `int64`, `sets`: `array` | `object` | `pure` |
| `math.finite_difference_derivative_weights_int@1.0.0` | `at`: `int64`, `nodes`: `array`, `order`: `int64` | `array` | `pure` |
| `math.finite_difference_table_int@1.0.0` | `samples`: `array` | `object` | `pure` |
| `math.fixed_content_coloring_orbits_int@1.0.0` | `counts`: `array`, `degree`: `int64`, `generators`: `array` | `object` | `pure` |
| `math.forbidden_board_rook_polynomial_int@1.0.0` | `board`: `array` | `object` | `pure` |
| `math.generated_permutation_group_cycle_index_int@1.0.0` | `degree`: `int64`, `generators`: `array` | `object` | `pure` |
| `math.generated_permutation_group_orbits_int@1.0.0` | `degree`: `int64`, `generators`: `array` | `object` | `pure` |
| `math.hermite_interpolation_coefficients_int@1.0.0` | `points`: `records` | `array` | `pure` |
| `math.integer_haar_lifting_transform_int@1.0.0` | `inverse`: `bool`, `values`: `array` | `array` | `pure` |
| `math.integer_nth_root_int@1.0.0` | `degree`: `int64`, `value`: `int64` | `object` | `pure` |
| `math.integer_partition_count_int@1.0.0` | `distinct`: `bool`, `max_part`: `int64`, `n`: `int64` | `string` | `pure` |
| `math.interpolate_polynomial_int@1.0.0` | `points`: `records`, `queries`: `array` | `records` | `pure` |
| `math.intersect_full_rank_planar_integer_lattices_int@1.0.0` | `left`: `array`, `right`: `array` | `object` | `pure` |
| `math.jacobi_linear_iteration_int@1.0.0` | `initial`: `array`, `iterations`: `int64`, `matrix`: `array`, `rhs`: `array` | `records` | `pure` |
| `math.linear_congruence_int@1.0.0` | `a`: `int64`, `b`: `int64`, `modulus`: `int64` | `object` | `pure` |
| `math.linear_recurrence_mod_int@1.0.0` | `coefficients`: `array`, `index`: `int64`, `initial`: `array`, `modulus`: `int64` | `int64` | `pure` |
| `math.local_polynomial_derivative_weights_int@1.0.0` | `at`: `int64`, `degree`: `int64`, `nodes`: `array`, `order`: `int64` | `array` | `pure` |
| `math.matrix_adjugate_int@1.0.0` | `matrix`: `array` | `array` | `pure` |
| `math.matrix_characteristic_polynomial_int@1.0.0` | `matrix`: `array` | `array` | `pure` |
| `math.matrix_column_orthogonal_basis_int@1.0.0` | `matrix`: `array` | `object` | `pure` |
| `math.matrix_determinant_int@1.0.0` | `matrix`: `array` | `string` | `pure` |
| `math.matrix_distinct_spectrum_projectors_int@1.0.0` | `eigenvalues`: `array`, `matrix`: `array` | `object` | `pure` |
| `math.matrix_drazin_inverse_int@1.0.0` | `matrix`: `array` | `object` | `pure` |
| `math.matrix_geometric_sum_int@1.0.0` | `exponent`: `int64`, `matrix`: `array` | `array` | `pure` |
| `math.matrix_integer_spectrum_jordan_blocks_int@1.0.0` | `eigenvalues`: `array`, `matrix`: `array` | `object` | `pure` |
| `math.matrix_inverse_int@1.0.0` | `matrix`: `array` | `object` | `pure` |
| `math.matrix_kronecker_product_int@1.0.0` | `left`: `array`, `right`: `array` | `array` | `pure` |
| `math.matrix_ldlt_positive_definite_int@1.0.0` | `matrix`: `array` | `object` | `pure` |
| `math.matrix_leading_block_schur_complement_int@1.0.0` | `matrix`: `array`, `split`: `int64` | `object` | `pure` |
| `math.matrix_least_squares_full_rank_int@1.0.0` | `matrix`: `array`, `rhs`: `array` | `object` | `pure` |
| `math.matrix_minimal_polynomial_int@1.0.0` | `matrix`: `array` | `object` | `pure` |
| `math.matrix_moore_penrose_pseudoinverse_int@1.0.0` | `matrix`: `array` | `object` | `pure` |
| `math.matrix_multiply_int@1.0.0` | `left`: `array`, `right`: `array` | `array` | `pure` |
| `math.matrix_nullspace_basis_int@1.0.0` | `matrix`: `array` | `object` | `pure` |
| `math.matrix_permanent_int@1.0.0` | `matrix`: `array` | `string` | `pure` |
| `math.matrix_pivoted_plu_int@1.0.0` | `matrix`: `array` | `object` | `pure` |
| `math.matrix_power_int@1.0.0` | `exponent`: `int64`, `matrix`: `array` | `array` | `pure` |
| `math.matrix_rank_int@1.0.0` | `matrix`: `array` | `int64` | `pure` |
| `math.matrix_ridge_regression_int@1.0.0` | `lambda_denominator`: `int64`, `lambda_numerator`: `int64`, `matrix`: `array`, `rhs`: `array` | `object` | `pure` |
| `math.matrix_smith_invariants_int@1.0.0` | `matrix`: `array` | `object` | `pure` |
| `math.matrix_sylvester_solve_int@1.0.0` | `left`: `array`, `rhs`: `array`, `right`: `array` | `object` | `pure` |
| `math.matrix_symmetric_inertia_int@1.0.0` | `matrix`: `array` | `object` | `pure` |
| `math.matroid_base_family_axiom_rank_int@1.0.0` | `bases`: `array`, `ground_size`: `int64` | `object` | `pure` |
| `math.maximize_correlated_equilibrium_welfare_int@1.0.0` | `column_payoffs`: `array`, `row_payoffs`: `array` | `object` | `pure` |
| `math.measure_simple_planar_polygon_grid_cell_fractions_int@1.0.0` | `polygon`: `array`, `x_boundaries`: `array`, `y_boundaries`: `array` | `object` | `pure` |
| `math.minimum_enclosing_planar_circle_int@1.0.0` | `points`: `records` | `object` | `pure` |
| `math.minimum_nonnegative_least_core_slack_int@1.0.0` | `coalition_values`: `array` | `object` | `pure` |
| `math.minimum_squared_diagonal_simple_polygon_triangulation_int@1.0.0` | `polygon`: `array` | `object` | `pure` |
| `math.modular_linear_system_prime_int@1.0.0` | `matrix`: `array`, `prime`: `int64`, `rhs`: `array` | `object` | `pure` |
| `math.moment_matching_quadrature_weights_int@1.0.0` | `moments`: `records`, `nodes`: `array` | `object` | `pure` |
| `math.monic_orthogonal_polynomial_coefficients_int@1.0.0` | `degree`: `int64`, `moments`: `array` | `records` | `pure` |
| `math.monotone_lipschitz_interval_calibration_envelope_int@1.0.0` | `knots`: `records`, `queries`: `array`, `slope_denominator`: `int64`, `slope_numerator`: `int64` | `object` | `pure` |
| `math.monotone_pchip_cubic_segments_int@1.0.0` | `points`: `records` | `object` | `pure` |
| `math.multicombination_rank_int@1.0.0` | `alphabet_size`: `int64`, `selection`: `array` | `object` | `pure` |
| `math.multicombination_unrank_int@1.0.0` | `alphabet_size`: `int64`, `rank`: `string`, `size`: `int64` | `array` | `pure` |
| `math.multiset_inversion_distribution_int@1.0.0` | `multiset`: `array` | `object` | `pure` |
| `math.multiset_permutation_rank_int@1.0.0` | `sequence`: `array` | `object` | `pure` |
| `math.multiset_permutation_unrank_int@1.0.0` | `multiset`: `array`, `rank`: `string` | `array` | `pure` |
| `math.multivariate_expression_dag_tensor_bernstein_bounds_int@1.0.0` | `box`: `array`, `model`: `object` | `object` | `pure` |
| `math.natural_cubic_spline_coefficients_int@1.0.0` | `points`: `records` | `records` | `pure` |
| `math.neighbor_joining_distance_tree_int@1.0.0` | `distances`: `array` | `object` | `pure` |
| `math.network_effective_resistance_int@1.0.0` | `edges`: `records`, `node_count`: `int64`, `source`: `int64`, `target`: `int64` | `object` | `pure` |
| `math.newton_divided_difference_coefficients_int@1.0.0` | `points`: `records` | `records` | `pure` |
| `math.nilpotent_matrix_exponential_int@1.0.0` | `matrix`: `array` | `object` | `pure` |
| `math.node_planar_segment_arrangement_with_provenance_int@1.0.0` | `segments`: `array` | `object` | `pure` |
| `math.number_theoretic_transform_int@1.0.0` | `inverse`: `bool`, `prime`: `int64`, `root`: `int64`, `values`: `array` | `array` | `pure` |
| `math.orient_triangle_mesh_faces_int@1.0.0` | `faces`: `array`, `vertex_count`: `int64` | `object` | `pure` |
| `math.pade_approximant_int@1.0.0` | `coefficients`: `array`, `denominator_degree`: `int64`, `numerator_degree`: `int64` | `object` | `pure` |
| `math.periodic_weighted_point_difference_measure_int@1.0.0` | `moduli`: `array`, `points`: `array` | `object` | `pure` |
| `math.planar_affine_map_int@1.0.0` | `correspondences`: `records`, `queries`: `records` | `object` | `pure` |
| `math.planar_circumcircle_int@1.0.0` | `points`: `records` | `object` | `pure` |
| `math.planar_clip_segment_rectangle_int@1.0.0` | `a`: `object`, `b`: `object`, `rectangle`: `object` | `object` | `pure` |
| `math.planar_closest_pair_int@1.0.0` | `points`: `records` | `object` | `pure` |
| `math.planar_convex_hull_int@1.0.0` | `points`: `records` | `object` | `pure` |
| `math.planar_convex_intersection_area_int@1.0.0` | `left`: `records`, `right`: `records` | `object` | `pure` |
| `math.planar_minimum_area_rectangle_int@1.0.0` | `points`: `records` | `object` | `pure` |
| `math.planar_point_segment_distance_int@1.0.0` | `a`: `object`, `b`: `object`, `point`: `object` | `object` | `pure` |
| `math.planar_polygon_area_moments_int@1.0.0` | `points`: `records` | `object` | `pure` |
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
| `math.polynomial_interval_newton_contractor_int@1.0.0` | `coefficients`: `array`, `lower`: `int64`, `upper`: `int64` | `object` | `pure` |
| `math.polynomial_inverse_mod_prime_int@1.0.0` | `coefficients`: `array`, `modulus`: `array`, `prime`: `int64` | `object` | `pure` |
| `math.polynomial_irreducible_mod_prime_int@1.0.0` | `coefficients`: `array`, `prime`: `int64` | `bool` | `pure` |
| `math.polynomial_real_root_count_int@1.0.0` | `coefficients`: `array`, `lower`: `int64`, `upper`: `int64` | `int64` | `pure` |
| `math.polynomial_resultant_int@1.0.0` | `left`: `array`, `right`: `array` | `string` | `pure` |
| `math.polynomial_root_bisection_int@1.0.0` | `coefficients`: `array`, `iterations`: `int64`, `lower`: `object`, `upper`: `object` | `object` | `pure` |
| `math.polynomial_series_reciprocal_int@1.0.0` | `coefficients`: `array`, `terms`: `int64` | `array` | `pure` |
| `math.polynomial_series_reversion_int@1.0.0` | `coefficients`: `array`, `terms`: `int64` | `array` | `pure` |
| `math.quadratic_stationary_point_class_int@1.0.0` | `constant`: `int64`, `gradient`: `array`, `hessian`: `array` | `object` | `pure` |
| `math.rational_continued_fraction_int@1.0.0` | `denominator`: `int64`, `numerator`: `int64` | `array` | `pure` |
| `math.reduce_integer_lattice_basis_lll_exact_int@1.0.0` | `basis`: `array`, `delta`: `string` | `object` | `pure` |
| `math.richardson_geometric_extrapolation_table_int@1.0.0` | `order`: `int64`, `ratio`: `int64`, `samples`: `array` | `object` | `pure` |
| `math.robinson_schensted_permutation_tableaux_int@1.0.0` | `permutation`: `array` | `object` | `pure` |
| `math.romberg_integral_samples_int@1.0.0` | `end`: `object`, `samples`: `array`, `start`: `object` | `object` | `pure` |
| `math.rooted_binary_tree_reconciliation_int@1.0.0` | `leaf_mapping`: `array`, `lineage`: `object`, `reference`: `object` | `object` | `pure` |
| `math.rooted_tree_majority_consensus_clusters_int@1.0.0` | `trees`: `array` | `object` | `pure` |
| `math.rooted_tree_maximum_agreement_leaf_subset_int@1.0.0` | `left`: `object`, `right`: `object` | `object` | `pure` |
| `math.rooted_tree_optimal_state_support_int@1.0.0` | `leaf_states`: `array`, `transition_costs`: `array`, `tree`: `object` | `object` | `pure` |
| `math.sample_planar_triangle_mesh_affine_int@1.0.0` | `faces`: `array`, `queries`: `records`, `values`: `array`, `vertices`: `records` | `object` | `pure` |
| `math.semistandard_young_tableau_count_int@1.0.0` | `alphabet`: `int64`, `shape`: `array` | `object` | `pure` |
| `math.sequential_sor_exact_trace_int@1.0.0` | `initial`: `array`, `iterations`: `int64`, `matrix`: `array`, `omega_denominator`: `int64`, `omega_numerator`: `int64`, `rhs`: `array` | `object` | `pure` |
| `math.set_partition_block_counts_int@1.0.0` | `elements`: `int64` | `array` | `pure` |
| `math.simple_planar_polygon_coverage_depth_areas_int@1.0.0` | `polygons`: `array` | `object` | `pure` |
| `math.simple_planar_polygon_intersection_area_exact_int@1.0.0` | `left`: `array`, `right`: `array` | `object` | `pure` |
| `math.simplicial_betti_mod2_int@1.0.0` | `simplices`: `array` | `object` | `pure` |
| `math.simplicial_elementary_collapse_trace_int@1.0.0` | `simplices`: `array` | `object` | `pure` |
| `math.simplicial_hodge_harmonic_basis_int@1.0.0` | `dimension`: `int64`, `simplices`: `array` | `object` | `pure` |
| `math.simplicial_homology_cycle_basis_mod2_int@1.0.0` | `dimension`: `int64`, `simplices`: `array` | `object` | `pure` |
| `math.simplicial_inclusion_homology_rank_mod2_int@1.0.0` | `dimension`: `int64`, `simplices`: `array`, `subcomplex`: `array` | `object` | `pure` |
| `math.simplicial_persistence_intervals_mod2_int@1.0.0` | `filtration`: `records` | `object` | `pure` |
| `math.simplicial_relative_betti_mod2_int@1.0.0` | `simplices`: `array`, `subcomplex`: `array` | `object` | `pure` |
| `math.solve_linear_system_int@1.0.0` | `matrix`: `array`, `rhs`: `array` | `object` | `pure` |
| `math.solve_zero_sum_game_exact_int@1.0.0` | `payoffs`: `array` | `object` | `pure` |
| `math.spatial_axis_box_union_volume_int@1.0.0` | `boxes`: `records` | `object` | `pure` |
| `math.spatial_closest_point_triangle_int@1.0.0` | `point`: `array`, `triangle`: `array` | `object` | `pure` |
| `math.spatial_closest_segment_pair_int@1.0.0` | `a`: `array`, `b`: `array`, `c`: `array`, `d`: `array` | `object` | `pure` |
| `math.spatial_convex_hull_support_facets_int@1.0.0` | `points`: `array` | `object` | `pure` |
| `math.spatial_delaunay_tetrahedra_int@1.0.0` | `points`: `array` | `object` | `pure` |
| `math.spatial_minimum_enclosing_sphere_int@1.0.0` | `points`: `array` | `object` | `pure` |
| `math.spatial_segment_plane_intersection_int@1.0.0` | `a`: `array`, `b`: `array`, `normal`: `array`, `offset`: `int64` | `object` | `pure` |
| `math.spatial_segment_triangle_intersection_int@1.0.0` | `a`: `array`, `b`: `array`, `triangle`: `array` | `object` | `pure` |
| `math.spatial_tetrahedron_barycentric_int@1.0.0` | `point`: `object`, `vertices`: `records` | `object` | `pure` |
| `math.spatial_tetrahedron_plane_section_int@1.0.0` | `normal`: `array`, `offset`: `int64`, `vertices`: `array` | `object` | `pure` |
| `math.spatial_tetrahedron_uniform_second_moments_int@1.0.0` | `vertices`: `array` | `object` | `pure` |
| `math.spatial_triangle_area_squared_int@1.0.0` | `vertices`: `records` | `object` | `pure` |
| `math.standard_young_tableau_count_int@1.0.0` | `shape`: `array` | `object` | `pure` |
| `math.subset_sum_count_int@1.0.0` | `samples`: `array`, `target`: `int64` | `string` | `pure` |
| `math.subset_zeta_transform_int@1.0.0` | `inverse`: `bool`, `values`: `array` | `array` | `pure` |
| `math.symmetric_gershgorin_interval_components_int@1.0.0` | `matrix`: `array` | `object` | `pure` |
| `math.symmetric_lanczos_rational_basis_int@1.0.0` | `iterations`: `int64`, `matrix`: `array`, `seed`: `array` | `object` | `pure` |
| `math.synchronized_planar_path_closest_approach_int@1.0.0` | `left`: `records`, `right`: `records` | `object` | `pure` |
| `math.triangulate_simple_planar_polygon_int@1.0.0` | `points`: `records` | `object` | `pure` |
| `math.upgma_average_linkage_dendrogram_int@1.0.0` | `distances`: `array` | `object` | `pure` |
| `math.vietoris_rips_metric_filtration_int@1.0.0` | `distances`: `array`, `max_dimension`: `int64`, `threshold`: `int64` | `object` | `pure` |
| `math.voxel_exterior_cavity_faces_int@1.0.0` | `dimensions`: `array`, `occupied`: `array` | `object` | `pure` |
| `math.walsh_hadamard_transform_int@1.0.0` | `samples`: `array` | `array` | `pure` |
| `math.weighted_spanning_tree_sum_int@1.0.0` | `edges`: `records`, `node_count`: `int64` | `string` | `pure` |
| `media.audit_saved_packet_reorder_evidence_int@1.0.0` | `packets`: `records` | `object` | `pure` |
| `media.compose_affine_edit_lists_int@1.0.0` | `first`: `records`, `intermediate_id`: `string`, `second`: `records` | `object` | `pure` |
| `media.decode_supported_smpte_timecode@1.0.0` | `profile`: `string`, `timecode`: `string` | `object` | `pure` |
| `media.encode_supported_smpte_timecode@1.0.0` | `frame`: `int64`, `profile`: `string` | `object` | `pure` |
| `media.minimum_cost_timed_caption_line_segmentation_int@1.0.0` | `cue_cost`: `int64`, `line_width`: `int64`, `max_chars_per_second`: `int64`, `max_duration`: `int64`, `max_lines`: `int64`, `min_duration`: `int64`, `ticks_per_second`: `int64`, `tokens`: `records` | `object` | `pure` |
| `media.minimum_gop_seek_decode_cache_plan_int@1.0.0` | `cache_capacity`: `int64`, `frame_count`: `int64`, `keyframes`: `array`, `requests`: `array` | `object` | `pure` |
| `media.minimum_loss_adjacent_transition_overlaps_int@1.0.0` | `durations`: `array`, `protected`: `array`, `targets`: `array`, `weights`: `array` | `object` | `pure` |
| `media.minimum_weighted_cue_retiming_int@1.0.0` | `cues`: `records`, `min_gap`: `int64` | `object` | `pure` |
| `media.project_source_cue_intervals_through_edits_int@1.0.0` | `cues`: `records`, `edits`: `records` | `object` | `pure` |
| `media.rescale_cumulative_frame_durations_int@1.0.0` | `denominator`: `int64`, `durations`: `array`, `numerator`: `int64` | `object` | `pure` |
| `media.sample_declared_rational_frame_cadence_int@1.0.0` | `boundaries`: `array`, `count`: `int64`, `origin`: `int64`, `step_denominator`: `int64`, `step_numerator`: `int64` | `object` | `pure` |
| `messaging.audit_declared_outbox_commit_delivery_int@1.0.0` | `messages`: `records`, `observations`: `records`, `transactions`: `records` | `object` | `pure` |
| `messaging.audit_generation_fenced_partition_commits_int@1.0.0` | `events`: `records` | `object` | `pure` |
| `messaging.audit_saved_sender_qos_packet_lifecycle@1.0.0` | `events`: `records` | `object` | `pure` |
| `messaging.bounded_mqtt_filter_inclusion_witness@1.0.0` | `subset`: `string`, `superset`: `string` | `object` | `pure` |
| `messaging.match_bounded_mqtt_topic_filters@1.0.0` | `filters`: `array`, `topic`: `string` | `object` | `pure` |
| `messaging.minimum_move_partition_target_assignment_int@1.0.0` | `owners`: `array`, `targets`: `array` | `object` | `pure` |
| `messaging.plan_declared_shared_subscription_fanout@1.0.0` | `subscriptions`: `records`, `topics`: `array` | `object` | `pure` |
| `messaging.replay_contiguous_partition_ack_frontiers_int@1.0.0` | `acks`: `records`, `partitions`: `records` | `object` | `pure` |
| `messaging.replay_declared_queue_visibility_receipts_int@1.0.0` | `events`: `records`, `messages`: `records`, `visibility`: `int64` | `object` | `pure` |
| `messaging.replay_declared_retained_message_snapshot@1.0.0` | `events`: `records` | `object` | `pure` |
| `messaging.replay_fixed_expiry_message_dedup_int@1.0.0` | `events`: `records`, `ttl`: `int64` | `object` | `pure` |
| `meter.audit_register_deltas_int@1.0.0` | `modulus`: `int64`, `readings`: `records` | `object` | `pure` |
| `metrics.account_batched_parity_stripe_writes_int@1.0.0` | `data_disks`: `int64`, `writes`: `records` | `object` | `pure` |
| `metrics.additive_binary_confounding_bias_interval_int@1.0.0` | `confounder_effect`: `array`, `control_prevalence`: `array`, `observed_difference`: `int64`, `scale`: `int64`, `treated_prevalence`: `array` | `object` | `pure` |
| `metrics.adjacent_likelihood_ratio_order_int@1.0.0` | `bins`: `records` | `records` | `pure` |
| `metrics.adjust_p_values@1.0.0` | `rows`: `records` | `records` | `pure` |
| `metrics.adjusted_rand_index_exact@1.0.0` | `rows`: `records` | `object` | `pure` |
| `metrics.affine_interval_calibration_region_int@1.0.0` | `intercept_bounds`: `array`, `observations`: `records`, `slope_bounds`: `array` | `object` | `pure` |
| `metrics.affine_quantile_regression_exact_int@1.0.0` | `pairs`: `records`, `tau_denominator`: `int64`, `tau_numerator`: `int64` | `object` | `pure` |
| `metrics.aligned_batch_padding_int@1.0.0` | `alignment`: `int64`, `batches`: `records` | `records` | `pure` |
| `metrics.apdex_exact_int@1.0.0` | `samples`: `array`, `satisfied_max`: `int64`, `tolerated_max`: `int64` | `object` | `pure` |
| `metrics.audit_assignment_pair_swaps_int@1.0.0` | `assignment`: `array`, `costs`: `array` | `object` | `pure` |
| `metrics.audit_barrier_arrival_waits_int@1.0.0` | `arrivals`: `records`, `participants`: `int64` | `records` | `pure` |
| `metrics.audit_binary_design_aliases_int@1.0.0` | `runs`: `array` | `object` | `pure` |
| `metrics.audit_binary_rule_coverage_int@1.0.0` | `feature_count`: `int64`, `rules`: `records` | `object` | `pure` |
| `metrics.audit_critical_path_stage_reduction_sensitivity_int@1.0.0` | `arcs`: `records`, `durations`: `array`, `reductions`: `array` | `object` | `pure` |
| `metrics.audit_deadline_outcomes_int@1.0.0` | `as_of`: `int64`, `rows`: `records` | `records` | `pure` |
| `metrics.audit_directed_flow_balance_int@1.0.0` | `edges`: `records`, `expected_net_out`: `array` | `records` | `pure` |
| `metrics.audit_directed_latency_triangles_int@1.0.0` | `latencies`: `array` | `object` | `pure` |
| `metrics.audit_empirical_conditional_independence_int@1.0.0` | `cells`: `records` | `object` | `pure` |
| `metrics.audit_finite_ordinal_decision_ensemble_monotonicity_int@1.0.0` | `directions`: `array`, `model`: `object` | `object` | `pure` |
| `metrics.audit_finite_queue_area_int@1.0.0` | `windows`: `records` | `records` | `pure` |
| `metrics.audit_histogram_refinement_int@1.0.0` | `coarse`: `records`, `fine`: `records` | `records` | `pure` |
| `metrics.audit_latin_square_balance_int@1.0.0` | `schedule`: `array` | `object` | `pure` |
| `metrics.audit_multiwindow_slo_burn_int@1.0.0` | `allowed_den`: `int64`, `allowed_num`: `int64`, `evaluations`: `array`, `rows`: `records`, `rules`: `records` | `records` | `pure` |
| `metrics.audit_observed_precedence_gaps_int@1.0.0` | `arcs`: `records`, `nodes`: `records` | `records` | `pure` |
| `metrics.audit_polling_outage_detection_int@1.0.0` | `horizon`: `int64`, `polls`: `array`, `transitions`: `records` | `records` | `pure` |
| `metrics.audit_priority_inversion_overlap_int@1.0.0` | `running`: `records`, `waits`: `records` | `records` | `pure` |
| `metrics.audit_quantile_crossings_int@1.0.0` | `levels_basis_points`: `array`, `rows`: `records` | `records` | `pure` |
| `metrics.audit_queue_conservation_int@1.0.0` | `rows`: `records` | `records` | `pure` |
| `metrics.audit_replica_failure_scenarios_int@1.0.0` | `node_count`: `int64`, `placements`: `records`, `required`: `array`, `scenarios`: `array` | `records` | `pure` |
| `metrics.audit_sparse_contingency_margins_int@1.0.0` | `cells`: `records`, `column_totals`: `array`, `row_totals`: `array` | `object` | `pure` |
| `metrics.audit_token_bucket_schedule_int@1.0.0` | `capacity`: `int64`, `initial`: `int64`, `refill_per_tick`: `int64`, `rows`: `records`, `start`: `int64` | `records` | `pure` |
| `metrics.audit_two_anchor_clock_residuals_int@1.0.0` | `anchors`: `records`, `samples`: `records` | `records` | `pure` |
| `metrics.audit_weighted_service_prefix_int@1.0.0` | `weights`: `array`, `work`: `records` | `records` | `pure` |
| `metrics.augmented_inverse_probability_weighted_effect_int@1.0.0` | `rows`: `records` | `object` | `pure` |
| `metrics.autocovariance_int@1.0.0` | `lags`: `array`, `samples`: `array` | `records` | `pure` |
| `metrics.average_precision_unjudged_bounds_int@1.0.0` | `labels`: `array` | `object` | `pure` |
| `metrics.balanced_split_plot_error_strata_int@1.0.0` | `observations`: `array` | `object` | `pure` |
| `metrics.banded_discrete_frechet_int@1.0.0` | `left`: `array`, `radius`: `int64`, `right`: `array` | `object` | `pure` |
| `metrics.banded_dynamic_time_warp_int@1.0.0` | `left`: `array`, `radius`: `int64`, `right`: `array` | `object` | `pure` |
| `metrics.bartlett_hac_mean_variance_int@1.0.0` | `lag`: `int64`, `samples`: `array` | `object` | `pure` |
| `metrics.bcubed_partition_agreement_int@1.0.0` | `rows`: `records` | `object` | `pure` |
| `metrics.best_mean_split_sse_int@1.0.0` | `minimum_side`: `int64`, `samples`: `array` | `object` | `pure` |
| `metrics.binary_average_precision_int@1.0.0` | `rows`: `records` | `object` | `pure` |
| `metrics.binary_brier_decomposition_int@1.0.0` | `rows`: `records`, `scale`: `int64` | `object` | `pure` |
| `metrics.binary_discrete_threshold_loss_dominance_int@1.0.0` | `rows`: `records`, `scale`: `int64` | `object` | `pure` |
| `metrics.binary_likelihood_ratio_capital_path_int@1.0.0` | `alternative_probability`: `int64`, `null_probability`: `int64`, `outcomes`: `array`, `scale`: `int64` | `object` | `pure` |
| `metrics.binary_partial_roc_auc_int@1.0.0` | `fpr_denominator`: `int64`, `fpr_numerator`: `int64`, `rows`: `records` | `object` | `pure` |
| `metrics.binary_potential_outcome_benefit_harm_bounds_int@1.0.0` | `control_probability`: `int64`, `scale`: `int64`, `treated_probability`: `int64` | `object` | `pure` |
| `metrics.binary_probability_calibration_int@1.0.0` | `bins`: `int64`, `rows`: `records`, `scale`: `int64` | `object` | `pure` |
| `metrics.binary_randomized_response_prevalence_int@1.0.0` | `positive_count`: `int64`, `sample_count`: `int64`, `scale`: `int64`, `true_prevalence`: `int64`, `yes_if_false`: `int64`, `yes_if_true`: `int64` | `object` | `pure` |
| `metrics.binary_runs_test_exact_int@1.0.0` | `samples`: `array` | `object` | `pure` |
| `metrics.binary_score_auc_int@1.0.0` | `rows`: `records` | `object` | `pure` |
| `metrics.binary_score_curve_int@1.0.0` | `rows`: `records` | `records` | `pure` |
| `metrics.bland_altman_proportional_bias_int@1.0.0` | `pairs`: `records` | `object` | `pure` |
| `metrics.block_sign_flip_absolute_sum_exact_int@1.0.0` | `blocks`: `array` | `object` | `pure` |
| `metrics.blocked_treatment_effect_int@1.0.0` | `rows`: `records` | `object` | `pure` |
| `metrics.blomqvist_median_quadrant_int@1.0.0` | `pairs`: `records` | `object` | `pure` |
| `metrics.bound_discrete_outage_ticks_with_transition_budget_int@1.0.0` | `max_transitions`: `int64`, `status`: `array` | `object` | `pure` |
| `metrics.bound_missing_binary_symptom_jaccard_int@1.0.0` | `windows`: `records` | `object` | `pure` |
| `metrics.bound_modular_multiwrap_counter_deltas_int@1.0.0` | `modulus`: `int64`, `pairs`: `records` | `object` | `pure` |
| `metrics.bound_paired_latency_interval_changes_int@1.0.0` | `pairs`: `records`, `threshold`: `int64` | `object` | `pure` |
| `metrics.bound_paired_symptom_onset_leads_int@1.0.0` | `incidents`: `records` | `object` | `pure` |
| `metrics.bound_saved_message_clock_offsets_int@1.0.0` | `clocks`: `records`, `messages`: `records` | `object` | `pure` |
| `metrics.bound_uncertain_child_exclusive_wall_ticks_int@1.0.0` | `children`: `records`, `end`: `int64`, `start`: `int64` | `object` | `pure` |
| `metrics.bounded_increment_missing_bridge_int@1.0.0` | `increment`: `int64`, `samples`: `array` | `object` | `pure` |
| `metrics.bounded_outcome_manski_ate_bounds_int@1.0.0` | `lower`: `int64`, `rows`: `records`, `upper`: `int64` | `object` | `pure` |
| `metrics.bounded_single_wrap_counter_delta@1.0.0` | `max_increment`: `string`, `rows`: `records`, `width`: `int64` | `records` | `pure` |
| `metrics.bowker_symmetry_statistic_int@1.0.0` | `counts`: `array` | `object` | `pure` |
| `metrics.bracket_equal_error_threshold_int@1.0.0` | `negatives`: `int64`, `points`: `records`, `positives`: `int64` | `object` | `pure` |
| `metrics.brown_forsythe_dispersion_statistic_int@1.0.0` | `groups`: `array` | `object` | `pure` |
| `metrics.brunner_munzel_statistic_squared_int@1.0.0` | `left`: `array`, `right`: `array` | `object` | `pure` |
| `metrics.bucket_last_int@1.0.0` | `origin`: `int64`, `samples`: `records`, `through`: `int64`, `width`: `int64` | `records` | `pure` |
| `metrics.bucket_regular_edges_int@1.0.0` | `end`: `int64`, `samples`: `records`, `start`: `int64`, `step`: `int64`, `width`: `int64` | `records` | `pure` |
| `metrics.bucket_regular_int@1.0.0` | `end`: `int64`, `samples`: `records`, `start`: `int64`, `step`: `int64`, `width`: `int64` | `records` | `pure` |
| `metrics.bucket_stats_int@1.0.0` | `origin`: `int64`, `samples`: `records`, `through`: `int64`, `width`: `int64` | `records` | `pure` |
| `metrics.build_count_min_sketch_int@1.0.0` | `depth`: `int64`, `rows`: `records`, `seed`: `string`, `width`: `int64` | `object` | `pure` |
| `metrics.calibration_hysteresis_loop_area_int@1.0.0` | `knots`: `records` | `object` | `pure` |
| `metrics.calinski_harabasz_cluster_scatter_int@1.0.0` | `labels`: `array`, `points`: `array` | `object` | `pure` |
| `metrics.capacity_normalized_jain_exact@1.0.0` | `workers`: `records` | `object` | `pure` |
| `metrics.capture_recapture_chapman_int@1.0.0` | `first`: `int64`, `overlap`: `int64`, `second`: `int64` | `object` | `pure` |
| `metrics.categorical_total_variation@1.0.0` | `left`: `array`, `right`: `array` | `object` | `pure` |
| `metrics.causal_clipped_innovation_replay_int@1.0.0` | `clip`: `int64`, `gain`: `int64`, `initial`: `int64`, `samples`: `array`, `scale`: `int64` | `object` | `pure` |
| `metrics.censored_latency_slo_bounds_int@1.0.0` | `limit`: `int64`, `rows`: `records` | `object` | `pure` |
| `metrics.chao1_bias_corrected_richness_int@1.0.0` | `counts`: `array` | `object` | `pure` |
| `metrics.circular_shift_association_exact_int@1.0.0` | `left`: `array`, `right`: `array` | `object` | `pure` |
| `metrics.circular_transport_cost_int@1.0.0` | `period`: `int64`, `rows`: `records` | `object` | `pure` |
| `metrics.classical_additive_seasonal_decomposition_int@1.0.0` | `period`: `int64`, `samples`: `array` | `records` | `pure` |
| `metrics.classification_class_scores@1.0.0` | `class_count`: `int64`, `rows`: `records` | `records` | `pure` |
| `metrics.classification_confusion@1.0.0` | `classes`: `array`, `rows`: `records` | `object` | `pure` |
| `metrics.closed_testing_complete_intersection_masses_int@1.0.0` | `hypotheses`: `int64`, `intersections`: `records` | `object` | `pure` |
| `metrics.cluster_design_effect_unequal_int@1.0.0` | `rho_denominator`: `int64`, `rho_numerator`: `int64`, `sizes`: `array` | `object` | `pure` |
| `metrics.cluster_randomization_pooled_mean_exact_int@1.0.0` | `clusters`: `records` | `object` | `pure` |
| `metrics.cluster_robust_mean_variance_int@1.0.0` | `rows`: `records` | `object` | `pure` |
| `metrics.cmh_score_statistic_int@1.0.0` | `strata`: `records` | `object` | `pure` |
| `metrics.cochran_armitage_trend_statistic_int@1.0.0` | `rows`: `records` | `object` | `pure` |
| `metrics.cochran_q_statistic_int@1.0.0` | `blocks`: `array` | `object` | `pure` |
| `metrics.cochran_variance_concentration_int@1.0.0` | `groups`: `array` | `object` | `pure` |
| `metrics.cohen_kappa_int@1.0.0` | `class_count`: `int64`, `rows`: `records` | `object` | `pure` |
| `metrics.cohort_activity_bounds_int@1.0.0` | `cohort`: `records`, `max_age`: `int64` | `records` | `pure` |
| `metrics.compare_aligned_lags_int@1.0.0` | `lags`: `array`, `left`: `records`, `right`: `records` | `records` | `pure` |
| `metrics.compare_empirical_int@1.0.0` | `left`: `array`, `right`: `array` | `object` | `pure` |
| `metrics.competing_risk_incidence_int@1.0.0` | `cause_count`: `int64`, `observations`: `records` | `records` | `pure` |
| `metrics.concordance_correlation_int@1.0.0` | `rows`: `records` | `object` | `pure` |
| `metrics.conditional_autoregression_ols_int@1.0.0` | `order`: `int64`, `samples`: `array` | `object` | `pure` |
| `metrics.contingency_association_int@1.0.0` | `cells`: `records`, `column_count`: `int64`, `row_count`: `int64` | `object` | `pure` |
| `metrics.correlated_covariance_gls_int@1.0.0` | `covariance`: `array`, `matrix`: `array`, `response`: `array` | `object` | `pure` |
| `metrics.count_weighted_quorum_pivotal_coalitions_int@1.0.0` | `threshold`: `int64`, `weights`: `array` | `records` | `pure` |
| `metrics.counter_intervals_int@1.0.0` | `max_gap`: `int64`, `samples`: `records` | `records` | `pure` |
| `metrics.covariance_int@1.0.0` | `mode`: `string`, `rows`: `records`, `x`: `string`, `y`: `string` | `object` | `pure` |
| `metrics.cox_null_breslow_score_information_int@1.0.0` | `rows`: `records` | `object` | `pure` |
| `metrics.cross_event_lag_histogram_int@1.0.0` | `boundaries`: `array`, `left`: `array`, `right`: `array` | `object` | `pure` |
| `metrics.crossed_gauge_random_effects_int@1.0.0` | `measurements`: `array` | `object` | `pure` |
| `metrics.cumulative_histogram_delta_int@1.0.0` | `rows`: `records` | `records` | `pure` |
| `metrics.cuped_covariate_adjusted_contrast_int@1.0.0` | `rows`: `records` | `object` | `pure` |
| `metrics.cusum_first_signal_int@1.0.0` | `allowance`: `int64`, `samples`: `records`, `target`: `int64`, `threshold`: `int64` | `object` | `pure` |
| `metrics.decision_curve_net_benefit_int@1.0.0` | `rows`: `records`, `scale`: `int64`, `threshold`: `int64` | `object` | `pure` |
| `metrics.declared_graphical_alpha_recycling_trace_int@1.0.0` | `alpha`: `array`, `masses`: `array`, `transitions`: `array` | `object` | `pure` |
| `metrics.declared_joint_max_t_tail_masses_int@1.0.0` | `observed`: `int64`, `statistics`: `array` | `object` | `pure` |
| `metrics.decompose_latency_stages_int@1.0.0` | `ticks`: `array` | `records` | `pure` |
| `metrics.decompose_rate_shift_share_int@1.0.0` | `strata`: `records` | `object` | `pure` |
| `metrics.decompose_replicate_sse_int@1.0.0` | `groups`: `records` | `object` | `pure` |
| `metrics.delete_k_multivariate_prediction_envelope_int@1.0.0` | `delete_count`: `int64`, `matrix`: `array`, `queries`: `array`, `response`: `array` | `object` | `pure` |
| `metrics.delete_k_sample_variance_envelope_int@1.0.0` | `delete_count`: `int64`, `samples`: `array` | `object` | `pure` |
| `metrics.deltas@1.0.0` | `samples`: `array` | `array` | `pure` |
| `metrics.deming_fit_algebraic_int@1.0.0` | `lambda_denominator`: `int64`, `lambda_numerator`: `int64`, `pairs`: `records` | `object` | `pure` |
| `metrics.dendrogram_cophenetic_distortion_int@1.0.0` | `distances`: `array`, `heights`: `array`, `tree`: `object` | `object` | `pure` |
| `metrics.detrended_fluctuation_squared_profile_int@1.0.0` | `samples`: `array`, `scales`: `array` | `records` | `pure` |
| `metrics.difference_in_differences_int@1.0.0` | `rows`: `records` | `object` | `pure` |
| `metrics.directed_additive_epsilon_indicator_int@1.0.0` | `approximation`: `array`, `reference`: `array` | `object` | `pure` |
| `metrics.directional_spatial_semivariogram_int@1.0.0` | `direction`: `object`, `points`: `records`, `tan_denominator`: `int64`, `tan_numerator`: `int64`, `upper_squared`: `array` | `object` | `pure` |
| `metrics.discrete_convexity_witness_int@1.0.0` | `points`: `records` | `records` | `pure` |
| `metrics.discrete_hausdorff_witness_int@1.0.0` | `first`: `array`, `second`: `array` | `object` | `pure` |
| `metrics.discrete_unknown_state_transition_bounds_int@1.0.0` | `states`: `array` | `object` | `pure` |
| `metrics.dolan_more_performance_profiles_int@1.0.0` | `costs`: `array`, `thresholds`: `records` | `object` | `pure` |
| `metrics.dominant_two_resource_shares_int@1.0.0` | `capacity_a`: `int64`, `capacity_b`: `int64`, `rows`: `records` | `records` | `pure` |
| `metrics.dominated_hypervolume_contributions_int@1.0.0` | `points`: `array`, `reference_point`: `array` | `object` | `pure` |
| `metrics.drawdown_episodes_int@1.0.0` | `samples`: `array` | `records` | `pure` |
| `metrics.dunn_cluster_index_squared_int@1.0.0` | `labels`: `array`, `points`: `array` | `object` | `pure` |
| `metrics.durbin_watson_int@1.0.0` | `samples`: `array` | `object` | `pure` |
| `metrics.empirical_attainment_query_int@1.0.0` | `queries`: `array`, `runs`: `array` | `records` | `pure` |
| `metrics.empirical_copula_grid_int@1.0.0` | `bins`: `int64`, `rows`: `records` | `object` | `pure` |
| `metrics.empirical_service_envelope_int@1.0.0` | `service`: `array` | `records` | `pure` |
| `metrics.energy_distance_squared_int@1.0.0` | `left`: `array`, `right`: `array` | `object` | `pure` |
| `metrics.ensemble_crps_int@1.0.0` | `rows`: `records` | `object` | `pure` |
| `metrics.ensemble_rank_tie_histogram_int@1.0.0` | `cases`: `records` | `object` | `pure` |
| `metrics.exact_decision_tree_leaf_box_reachability_int@1.0.0` | `model`: `object` | `object` | `pure` |
| `metrics.exact_decision_tree_pair_disagreement_box_counts_int@1.0.0` | `model`: `object` | `object` | `pure` |
| `metrics.exact_linear_permutation_feature_importance_int@1.0.0` | `coefficients`: `array`, `features`: `array`, `intercept`: `int64`, `rows`: `records` | `records` | `pure` |
| `metrics.expected_reciprocal_rank_int@1.0.0` | `grades`: `array`, `max_grade`: `int64` | `object` | `pure` |
| `metrics.expected_value_of_perfect_information_int@1.0.0` | `payoffs`: `array`, `weights`: `array` | `object` | `pure` |
| `metrics.explicit_group_median_of_means_int@1.0.0` | `groups`: `array` | `object` | `pure` |
| `metrics.factorial_two_level_effects_int@1.0.0` | `rows`: `records` | `object` | `pure` |
| `metrics.fano_dispersion_index_int@1.0.0` | `counts`: `array` | `object` | `pure` |
| `metrics.fieller_ratio_inequality_set_int@1.0.0` | `covariance`: `int64`, `denominator_estimate`: `int64`, `multiplier`: `object`, `numerator_estimate`: `int64`, `variance_denominator`: `int64`, `variance_numerator`: `int64` | `object` | `pure` |
| `metrics.finite_anderson_rubin_assignment_inversion_int@1.0.0` | `alpha_denominator`: `int64`, `alpha_numerator`: `int64`, `assignments`: `array`, `effects`: `array`, `observed`: `array`, `outcomes`: `array`, `received`: `array` | `object` | `pure` |
| `metrics.finite_capture_overlap_population_compatibility_int@1.0.0` | `alpha_denominator`: `int64`, `alpha_numerator`: `int64`, `first`: `int64`, `maximum_population`: `int64`, `overlap`: `int64`, `second`: `int64` | `object` | `pure` |
| `metrics.finite_decision_ensemble_vote_margin_profile_int@1.0.0` | `model`: `object` | `object` | `pure` |
| `metrics.finite_decision_ensemble_vote_share_shapley_int@1.0.0` | `model`: `object`, `point`: `array`, `target_class`: `int64`, `weights`: `array` | `object` | `pure` |
| `metrics.finite_design_hajek_ratio_distribution_int@1.0.0` | `auxiliary`: `array`, `mask_weights`: `array`, `unit_count`: `int64`, `values`: `array` | `object` | `pure` |
| `metrics.finite_design_ht_box_maximum_variance_int@1.0.0` | `bounds`: `array`, `mask_weights`: `array`, `unit_count`: `int64` | `object` | `pure` |
| `metrics.finite_interval_kendall_tau_a_bounds_int@1.0.0` | `pairs`: `records` | `object` | `pure` |
| `metrics.finite_minimax_polynomial_approximation_int@1.0.0` | `degree`: `int64`, `points`: `records` | `object` | `pure` |
| `metrics.finite_moving_block_mean_distribution_int@1.0.0` | `blocks`: `int64`, `samples`: `array`, `width`: `int64` | `object` | `pure` |
| `metrics.finite_paired_vs_product_simulation_variance_int@1.0.0` | `rows`: `records` | `object` | `pure` |
| `metrics.fisher_exact_2x2@1.0.0` | `table`: `object` | `object` | `pure` |
| `metrics.fixed_order_statistic_tolerance_content_mass_int@1.0.0` | `content_denominator`: `int64`, `content_numerator`: `int64`, `lower_rank`: `int64`, `samples`: `array`, `upper_rank`: `int64` | `object` | `pure` |
| `metrics.fixed_recursive_ar_holdout_int@1.0.0` | `coefficients`: `array`, `intercept`: `int64`, `samples`: `array`, `scale`: `int64`, `split`: `int64` | `object` | `pure` |
| `metrics.fleiss_kappa_int@1.0.0` | `counts`: `array` | `object` | `pure` |
| `metrics.fresh_value_band_runs_int@1.0.0` | `end`: `int64`, `high`: `int64`, `low`: `int64`, `max_age`: `int64`, `samples`: `records`, `start`: `int64` | `records` | `pure` |
| `metrics.freshness_profile_int@1.0.0` | `end`: `int64`, `max_age`: `int64`, `samples`: `records`, `start`: `int64` | `records` | `pure` |
| `metrics.freshness_summary@1.0.0` | `end`: `int64`, `max_age`: `int64`, `samples`: `records`, `start`: `int64` | `object` | `pure` |
| `metrics.friedman_rank_statistic_int@1.0.0` | `blocks`: `array` | `object` | `pure` |
| `metrics.geary_spatial_autocorrelation_int@1.0.0` | `edges`: `records`, `values`: `array` | `object` | `pure` |
| `metrics.gehan_wilcoxon_statistic_int@1.0.0` | `left`: `records`, `right`: `records` | `object` | `pure` |
| `metrics.gini_mean_difference_int@1.0.0` | `samples`: `array` | `object` | `pure` |
| `metrics.gini_split_impurity_int@1.0.0` | `cells`: `records` | `object` | `pure` |
| `metrics.group_binary_error_rate_gaps_int@1.0.0` | `rows`: `records` | `object` | `pure` |
| `metrics.grouped_actuarial_life_table_int@1.0.0` | `initial`: `int64`, `intervals`: `records` | `records` | `pure` |
| `metrics.grouped_residual_decomposition_int@1.0.0` | `rows`: `records` | `object` | `pure` |
| `metrics.guarded_tolerance_decisions_int@1.0.0` | `lower`: `int64`, `rows`: `records`, `upper`: `int64` | `records` | `pure` |
| `metrics.haar_multiscale_energy_int@1.0.0` | `samples`: `array` | `object` | `pure` |
| `metrics.hansen_hurwitz_total_int@1.0.0` | `draws`: `array`, `values`: `array`, `weights`: `array` | `object` | `pure` |
| `metrics.harrell_survival_concordance_int@1.0.0` | `observations`: `records` | `object` | `pure` |
| `metrics.histogram@1.0.0` | `bounds`: `array`, `samples`: `array` | `object` | `pure` |
| `metrics.histogram_threshold_bounds_int@1.0.0` | `buckets`: `records`, `threshold`: `int64` | `object` | `pure` |
| `metrics.hodges_lehmann_shift_int@1.0.0` | `left`: `array`, `right`: `array` | `object` | `pure` |
| `metrics.hodrick_prescott_decomposition_int@1.0.0` | `lambda`: `object`, `samples`: `array` | `records` | `pure` |
| `metrics.horvitz_thompson_total_variance_int@1.0.0` | `joint_weights`: `array`, `scale`: `int64`, `values`: `array` | `object` | `pure` |
| `metrics.huber_location_interval_int@1.0.0` | `delta`: `int64`, `samples`: `array` | `object` | `pure` |
| `metrics.hysteresis_events_int@1.0.0` | `enter_count`: `int64`, `enter_threshold`: `int64`, `exit_count`: `int64`, `exit_threshold`: `int64`, `max_interval`: `int64`, `samples`: `records` | `records` | `pure` |
| `metrics.importance_weight_support_exact@1.0.0` | `weights`: `array` | `object` | `pure` |
| `metrics.incomplete_block_adjusted_treatments_int@1.0.0` | `block_count`: `int64`, `rows`: `records`, `treatment_count`: `int64` | `object` | `pure` |
| `metrics.interval_average_inverse_concurrency_int@1.0.0` | `intervals`: `records` | `object` | `pure` |
| `metrics.interval_forecast_score_int@1.0.0` | `alpha`: `int64`, `rows`: `records`, `scale`: `int64` | `object` | `pure` |
| `metrics.interval_krippendorff_alpha_int@1.0.0` | `units`: `records` | `object` | `pure` |
| `metrics.interval_linear_objective_bounds_int@1.0.0` | `terms`: `records` | `object` | `pure` |
| `metrics.interval_mean_identification_bounds_int@1.0.0` | `rows`: `records` | `object` | `pure` |
| `metrics.interval_weight_normalized_mean_sharp_bounds_int@1.0.0` | `rows`: `records` | `object` | `pure` |
| `metrics.intraclass_absolute_agreement_int@1.0.0` | `ratings`: `array` | `object` | `pure` |
| `metrics.inverse_probability_weighted_effect_int@1.0.0` | `rows`: `records` | `object` | `pure` |
| `metrics.inverse_variance_meta_analysis_int@1.0.0` | `studies`: `records` | `object` | `pure` |
| `metrics.inverted_generational_distance_squared_int@1.0.0` | `approximation`: `array`, `reference`: `array` | `object` | `pure` |
| `metrics.jackknife_ratio_of_sums_int@1.0.0` | `rows`: `records` | `object` | `pure` |
| `metrics.jonckheere_terpstra_ordered_int@1.0.0` | `groups`: `array` | `object` | `pure` |
| `metrics.kaplan_meier_int@1.0.0` | `observations`: `records` | `records` | `pure` |
| `metrics.kendall_concordance_int@1.0.0` | `ratings`: `array` | `object` | `pure` |
| `metrics.kruskal_wallis_rank_statistic_int@1.0.0` | `groups`: `array` | `object` | `pure` |
| `metrics.ks_two_sample_exact_int@1.0.0` | `left`: `array`, `right`: `array` | `object` | `pure` |
| `metrics.lagged_state_transition_matrix_int@1.0.0` | `lag`: `int64`, `samples`: `array`, `state_count`: `int64` | `object` | `pure` |
| `metrics.laplace_repair_event_trend_int@1.0.0` | `horizon`: `int64`, `ticks`: `array` | `object` | `pure` |
| `metrics.least_trimmed_squares_line_int@1.0.0` | `keep`: `int64`, `pairs`: `records` | `object` | `pure` |
| `metrics.leave_group_out_refit_press_int@1.0.0` | `groups`: `array`, `matrix`: `array`, `response`: `array` | `object` | `pure` |
| `metrics.leave_one_group_weighted_mean_int@1.0.0` | `groups`: `records` | `object` | `pure` |
| `metrics.leave_one_out_linear_prediction_int@1.0.0` | `rows`: `records` | `object` | `pure` |
| `metrics.leave_one_source_consensus_int@1.0.0` | `votes`: `array` | `object` | `pure` |
| `metrics.lee_monotone_selection_trim_bounds_int@1.0.0` | `control_selected`: `array`, `control_total`: `int64`, `treated_selected`: `array`, `treated_total`: `int64` | `object` | `pure` |
| `metrics.left_truncated_product_limit_int@1.0.0` | `observations`: `records` | `records` | `pure` |
| `metrics.linear_covariance_uncertainty_int@1.0.0` | `coefficients`: `array`, `covariance`: `array` | `object` | `pure` |
| `metrics.linear_fit_int@1.0.0` | `rows`: `records`, `x`: `string`, `y`: `string` | `object` | `pure` |
| `metrics.linear_integral_rational_int@1.0.0` | `end`: `int64`, `max_gap`: `int64`, `samples`: `records`, `start`: `int64` | `object` | `pure` |
| `metrics.linear_lack_of_fit_int@1.0.0` | `rows`: `records` | `object` | `pure` |
| `metrics.linear_resample_rational_int@1.0.0` | `max_gap`: `int64`, `samples`: `records`, `times`: `array` | `records` | `pure` |
| `metrics.ljung_box_statistic_int@1.0.0` | `max_lag`: `int64`, `samples`: `array` | `object` | `pure` |
| `metrics.local_moran_contributions_int@1.0.0` | `edges`: `records`, `values`: `array` | `records` | `pure` |
| `metrics.lorenz_concentration_curve_int@1.0.0` | `loads`: `array` | `records` | `pure` |
| `metrics.mahalanobis_squared_int@1.0.0` | `query`: `array`, `samples`: `array` | `object` | `pure` |
| `metrics.mandel_interlaboratory_diagnostics_int@1.0.0` | `groups`: `array` | `records` | `pure` |
| `metrics.mann_whitney_exact_int@1.0.0` | `left`: `array`, `right`: `array` | `object` | `pure` |
| `metrics.mantel_haenszel_odds_ratio_int@1.0.0` | `strata`: `records` | `object` | `pure` |
| `metrics.mantel_label_permutation_exact_int@1.0.0` | `left`: `array`, `right`: `array` | `object` | `pure` |
| `metrics.marginal_union_intersection_bounds_int@1.0.0` | `marginal_basis_points`: `array` | `object` | `pure` |
| `metrics.masked_grid_total_variation_l1_int@1.0.0` | `levels`: `array`, `penalty`: `int64`, `samples`: `array` | `object` | `pure` |
| `metrics.masked_local_quadratic_derivatives_int@1.0.0` | `centers`: `array`, `radius`: `int64`, `samples`: `array` | `object` | `pure` |
| `metrics.matched_comparable_bilateral_price_indices_int@1.0.0` | `after`: `records`, `after_tick`: `int64`, `before`: `records`, `before_tick`: `int64` | `object` | `pure` |
| `metrics.max_drop_int@1.0.0` | `samples`: `array` | `object` | `pure` |
| `metrics.mean_absolute_scaled_error_int@1.0.0` | `lag`: `int64`, `rows`: `records`, `training`: `array` | `object` | `pure` |
| `metrics.mean_reciprocal_rank@1.0.0` | `ranks`: `array` | `object` | `pure` |
| `metrics.merge_count_min_sketches_int@1.0.0` | `left`: `object`, `right`: `object` | `object` | `pure` |
| `metrics.merge_weighted_misra_gries_int@1.0.0` | `left`: `object`, `right`: `object` | `object` | `pure` |
| `metrics.minimal_failure_witness_sets@1.0.0` | `sets`: `array` | `records` | `pure` |
| `metrics.minimax_absolute_residual_line_int@1.0.0` | `pairs`: `records` | `object` | `pure` |
| `metrics.minimum_covariance_determinant_subset_int@1.0.0` | `keep`: `int64`, `points`: `array` | `object` | `pure` |
| `metrics.missing_aware_holt_replay_int@1.0.0` | `alpha`: `int64`, `beta`: `int64`, `initial_level`: `int64`, `initial_trend`: `int64`, `samples`: `array`, `scale`: `int64` | `object` | `pure` |
| `metrics.missing_stratum_standardized_rate_bounds_int@1.0.0` | `strata`: `records` | `object` | `pure` |
| `metrics.moran_spatial_autocorrelation_int@1.0.0` | `edges`: `records`, `values`: `array` | `object` | `pure` |
| `metrics.multiclass_brier_int@1.0.0` | `class_count`: `int64`, `rows`: `records`, `scale`: `int64` | `object` | `pure` |
| `metrics.multiclass_matthews_squared_int@1.0.0` | `class_count`: `int64`, `rows`: `records` | `object` | `pure` |
| `metrics.multistate_aalen_johansen_int@1.0.0` | `histories`: `records`, `state_count`: `int64` | `records` | `pure` |
| `metrics.nearest_rank_delete_one_sensitivity_int@1.0.0` | `denominator`: `int64`, `numerator`: `int64`, `values`: `array` | `object` | `pure` |
| `metrics.nelson_aalen_hazard_int@1.0.0` | `observations`: `records` | `records` | `pure` |
| `metrics.nested_gauge_random_effects_int@1.0.0` | `measurements`: `array` | `object` | `pure` |
| `metrics.nested_lag_regression_holdout_int@1.0.0` | `order`: `int64`, `predictor`: `array`, `split`: `int64`, `target`: `array` | `object` | `pure` |
| `metrics.nested_trace_exclusive_ticks_int@1.0.0` | `events`: `records` | `records` | `pure` |
| `metrics.nominal_alpha_int@1.0.0` | `class_count`: `int64`, `units`: `records` | `object` | `pure` |
| `metrics.nonnegative_pair_noise_variance_projection_int@1.0.0` | `instruments`: `int64`, `pairs`: `records` | `object` | `pure` |
| `metrics.oaxaca_blinder_two_group_linear_int@1.0.0` | `rows`: `records` | `object` | `pure` |
| `metrics.observed_pair_consensus_line_int@1.0.0` | `pairs`: `records`, `tolerance`: `int64` | `object` | `pure` |
| `metrics.offline_optimal_cache_misses@1.0.0` | `accesses`: `array`, `capacity`: `int64` | `object` | `pure` |
| `metrics.offline_penalty_optimal_cache_int@1.0.0` | `capacity`: `int64`, `penalties`: `array`, `requests`: `array` | `object` | `pure` |
| `metrics.ohlc_extremum_order_drawdown_envelope_int@1.0.0` | `bars`: `records` | `object` | `pure` |
| `metrics.one_sample_hotelling_t_squared_int@1.0.0` | `null_mean`: `array`, `observations`: `array` | `object` | `pure` |
| `metrics.online_fixed_expert_regret_int@1.0.0` | `chosen`: `array`, `losses`: `array` | `object` | `pure` |
| `metrics.optimal_convex_two_prediction_squared_mix_int@1.0.0` | `rows`: `records` | `object` | `pure` |
| `metrics.optimal_piecewise_constant_sse_int@1.0.0` | `minimum_size`: `int64`, `samples`: `array`, `segments`: `int64` | `object` | `pure` |
| `metrics.ordered_categorical_ranked_probability_score_int@1.0.0` | `classes`: `int64`, `rows`: `records`, `scale`: `int64` | `object` | `pure` |
| `metrics.ordinal_pattern_distribution_int@1.0.0` | `samples`: `array`, `window`: `int64` | `records` | `pure` |
| `metrics.overlapping_allan_variance_int@1.0.0` | `block_size`: `int64`, `samples`: `array` | `object` | `pure` |
| `metrics.overlapping_held_interval_covariance_int@1.0.0` | `left`: `records`, `right`: `records` | `object` | `pure` |
| `metrics.overlapping_step_signal_product_integral_int@1.0.0` | `first`: `records`, `second`: `records` | `object` | `pure` |
| `metrics.overlapping_variance_ratio_profile_int@1.0.0` | `increments`: `array`, `lags`: `array` | `records` | `pure` |
| `metrics.page_ordered_rank_statistic_int@1.0.0` | `blocks`: `array` | `object` | `pure` |
| `metrics.paired_binary_contrast_bounds@1.0.0` | `pairs`: `records` | `object` | `pure` |
| `metrics.paired_brier_missing_outcome_bounds_int@1.0.0` | `rows`: `records`, `scale`: `int64` | `object` | `pure` |
| `metrics.paired_classification_transitions@1.0.0` | `classes`: `array`, `rows`: `records`, `witness_limit`: `int64` | `object` | `pure` |
| `metrics.paired_error_int@1.0.0` | `actual`: `string`, `expected`: `string`, `rows`: `records`, `tolerance`: `int64` | `object` | `pure` |
| `metrics.paired_interval_median_bounds_int@1.0.0` | `pairs`: `records` | `object` | `pure` |
| `metrics.paired_order_agreement_int@1.0.0` | `rows`: `records` | `object` | `pure` |
| `metrics.paired_resample_effect_int@1.0.0` | `draws`: `array`, `rows`: `records` | `object` | `pure` |
| `metrics.paired_sign_test_int@1.0.0` | `rows`: `records` | `object` | `pure` |
| `metrics.paired_swap_test_int@1.0.0` | `rows`: `records` | `object` | `pure` |
| `metrics.parallel_scaling_profile_int@1.0.0` | `rows`: `records`, `serial_ticks`: `int64` | `records` | `pure` |
| `metrics.partial_autocorrelation_sequence_int@1.0.0` | `max_lag`: `int64`, `samples`: `array` | `records` | `pure` |
| `metrics.partial_label_rand_agreement_bounds_int@1.0.0` | `known`: `array`, `predicted`: `array` | `object` | `pure` |
| `metrics.partial_pearson_squared_int@1.0.0` | `rows`: `records` | `object` | `pure` |
| `metrics.pearson_permutation_exact_int@1.0.0` | `rows`: `records` | `object` | `pure` |
| `metrics.pearson_r_squared_int@1.0.0` | `rows`: `records` | `object` | `pure` |
| `metrics.percentile_nearest_rank@1.0.0` | `percentile`: `int64`, `samples`: `array` | `int64` | `pure` |
| `metrics.permutation_mean_difference_int@1.0.0` | `left`: `array`, `right`: `array` | `object` | `pure` |
| `metrics.persistence_diagram_bottleneck_int@1.0.0` | `left`: `records`, `right`: `records` | `object` | `pure` |
| `metrics.persistence_landscape_rank_integrals_int@1.0.0` | `diagram`: `records`, `ranks`: `int64` | `object` | `pure` |
| `metrics.planar_inverse_square_interpolation_int@1.0.0` | `queries`: `records`, `stations`: `records` | `records` | `pure` |
| `metrics.poisson_rate_conditional_exact_test_int@1.0.0` | `left_count`: `int64`, `left_exposure`: `int64`, `right_count`: `int64`, `right_exposure`: `int64` | `object` | `pure` |
| `metrics.poisson_sampling_total_variance_int@1.0.0` | `sample`: `records` | `object` | `pure` |
| `metrics.pool_windows@1.0.0` | `windows`: `records` | `array` | `pure` |
| `metrics.pooled_covariance_determinant_power_ratio_int@1.0.0` | `groups`: `array` | `object` | `pure` |
| `metrics.process_capability_squared_int@1.0.0` | `lower`: `int64`, `samples`: `array`, `upper`: `int64` | `object` | `pure` |
| `metrics.prometheus_text_samples@1.0.0` | `text`: `string` | `records` | `pure` |
| `metrics.quade_matched_rank_statistic_int@1.0.0` | `blocks`: `array` | `object` | `pure` |
| `metrics.quadratic_weighted_kappa_int@1.0.0` | `class_count`: `int64`, `rows`: `records` | `object` | `pure` |
| `metrics.quantile_forecast_consistency_int@1.0.0` | `quantiles`: `array`, `rows`: `records`, `scale`: `int64` | `object` | `pure` |
| `metrics.quantile_loss_int@1.0.0` | `quantile`: `int64`, `rows`: `records`, `scale`: `int64` | `object` | `pure` |
| `metrics.query_count_min_sketch_int@1.0.0` | `keys`: `array`, `sketch`: `object` | `records` | `pure` |
| `metrics.rank_biased_precision_int@1.0.0` | `p_den`: `int64`, `p_num`: `int64`, `relevance`: `array` | `object` | `pure` |
| `metrics.rank_bucket_bounds_int@1.0.0` | `buckets`: `records`, `rank`: `int64` | `object` | `pure` |
| `metrics.rank_prefix_overlap@1.0.0` | `depth`: `int64`, `left`: `array`, `persistence`: `int64`, `right`: `array`, `scale`: `int64` | `object` | `pure` |
| `metrics.ratio_of_means_delta_variance_int@1.0.0` | `rows`: `records` | `object` | `pure` |
| `metrics.reconcile_explicit_counter_reset_epochs_int@1.0.0` | `max_rate`: `int64`, `resets`: `records`, `samples`: `records` | `object` | `pure` |
| `metrics.reconcile_partitioned_sli_int@1.0.0` | `reported_failed`: `int64`, `reported_total`: `int64`, `rows`: `records` | `object` | `pure` |
| `metrics.rectangular_quadrat_dispersion_int@1.0.0` | `columns`: `int64`, `points`: `records`, `rectangle`: `object`, `rows`: `int64` | `object` | `pure` |
| `metrics.recurrence_quantification_int@1.0.0` | `minimum_run`: `int64`, `samples`: `array`, `theiler`: `int64`, `tolerance`: `int64` | `object` | `pure` |
| `metrics.recurrent_event_mean_cumulative_int@1.0.0` | `subjects`: `records` | `records` | `pure` |
| `metrics.reference_reuse_distance_int@1.0.0` | `references`: `array` | `records` | `pure` |
| `metrics.regression_discontinuity_local_linear_int@1.0.0` | `bandwidth`: `int64`, `rows`: `records`, `threshold`: `int64` | `object` | `pure` |
| `metrics.repeated_measures_anova_statistic_int@1.0.0` | `blocks`: `array` | `object` | `pure` |
| `metrics.replacement_contamination_quantile_bounds_int@1.0.0` | `denominator`: `int64`, `numerator`: `int64`, `replacements`: `int64`, `support_lower`: `int64`, `support_upper`: `int64`, `values`: `array` | `object` | `pure` |
| `metrics.replay_append_only_segment_cleaning_int@1.0.0` | `events`: `records`, `segment_capacity`: `int64`, `segments`: `int64` | `object` | `pure` |
| `metrics.replay_asid_tagged_tlb_int@1.0.0` | `entries`: `int64`, `events`: `records`, `walk_levels`: `int64` | `object` | `pure` |
| `metrics.replay_buddy_allocator_int@1.0.0` | `arena_order`: `int64`, `events`: `records` | `object` | `pure` |
| `metrics.replay_capacity_leases_int@1.0.0` | `capacity`: `int64`, `events`: `records` | `records` | `pure` |
| `metrics.replay_copy_on_write_pages_int@1.0.0` | `events`: `records` | `object` | `pure` |
| `metrics.replay_count_or_timeout_batches_int@1.0.0` | `arrivals`: `array`, `batch_size`: `int64`, `horizon`: `int64`, `timeout`: `int64` | `object` | `pure` |
| `metrics.replay_disk_sstf_arrivals_int@1.0.0` | `initial_head`: `int64`, `requests`: `records`, `seek_ticks`: `int64`, `service_ticks`: `int64`, `start_tick`: `int64` | `object` | `pure` |
| `metrics.replay_finite_stock_clipping_int@1.0.0` | `capacity`: `int64`, `deltas`: `array`, `initial`: `int64` | `object` | `pure` |
| `metrics.replay_lru_cache@1.0.0` | `accesses`: `array`, `capacity`: `int64` | `records` | `pure` |
| `metrics.replay_per_job_quantum_round_robin_int@1.0.0` | `jobs`: `records` | `object` | `pure` |
| `metrics.replay_reflected_queue_int@1.0.0` | `initial`: `int64`, `rows`: `records` | `records` | `pure` |
| `metrics.replay_set_associative_writeback_cache_int@1.0.0` | `block_size`: `int64`, `events`: `records`, `sets`: `int64`, `ways`: `int64` | `object` | `pure` |
| `metrics.replay_wal_checkpoint_crashes_int@1.0.0` | `events`: `records` | `object` | `pure` |
| `metrics.request_error_budget_exact@1.0.0` | `failed`: `int64`, `target_basis_points`: `int64`, `total`: `int64` | `object` | `pure` |
| `metrics.restricted_mean_survival_int@1.0.0` | `horizon`: `int64`, `observations`: `records` | `object` | `pure` |
| `metrics.retry_amplification_exact@1.0.0` | `attempts`: `array` | `object` | `pure` |
| `metrics.ripley_translation_k_int@1.0.0` | `points`: `records`, `rectangle`: `object`, `upper_squared`: `array` | `records` | `pure` |
| `metrics.robust_spread_int@1.0.0` | `samples`: `array` | `object` | `pure` |
| `metrics.rolling_beta_int@1.0.0` | `rows`: `records`, `window`: `int64` | `records` | `pure` |
| `metrics.rolling_extrema_int@1.0.0` | `samples`: `array`, `size`: `int64` | `records` | `pure` |
| `metrics.rolling_median_int@1.0.0` | `samples`: `array`, `window`: `int64` | `records` | `pure` |
| `metrics.rolling_ordinal_slope_int@1.0.0` | `samples`: `array`, `window`: `int64` | `records` | `pure` |
| `metrics.rolling_slo_burn_exact_int@1.0.0` | `allowed_den`: `int64`, `allowed_num`: `int64`, `evaluations`: `array`, `rows`: `records`, `width`: `int64` | `records` | `pure` |
| `metrics.rolling_sum@1.0.0` | `samples`: `array`, `size`: `int64` | `array` | `pure` |
| `metrics.rolling_weighted_top_categories_int@1.0.0` | `evaluations`: `array`, `k`: `int64`, `rows`: `records`, `width`: `int64` | `records` | `pure` |
| `metrics.rooted_tree_cluster_distance_int@1.0.0` | `left`: `object`, `right`: `object` | `object` | `pure` |
| `metrics.rosenbaum_matched_sign_sensitivity_int@1.0.0` | `differences`: `array`, `gamma_denominator`: `int64`, `gamma_numerator`: `int64` | `object` | `pure` |
| `metrics.sample_template_match_counts_int@1.0.0` | `samples`: `array`, `template_size`: `int64`, `tolerance`: `int64` | `object` | `pure` |
| `metrics.satterthwaite_effective_df_int@1.0.0` | `components`: `records` | `object` | `pure` |
| `metrics.scalar_kalman_rts_smoothing_int@1.0.0` | `initial_mean`: `int64`, `initial_variance`: `object`, `observation_variance`: `object`, `process_variance`: `object`, `samples`: `array`, `transition`: `object` | `records` | `pure` |
| `metrics.sharp_interval_sample_covariance_bounds_int@1.0.0` | `pairs`: `records` | `object` | `pure` |
| `metrics.sharp_interval_sample_variance_bounds_int@1.0.0` | `intervals`: `records` | `object` | `pure` |
| `metrics.shortest_rate_violation_int@1.0.0` | `failure_ceiling_basis_points`: `int64`, `minimum_rows`: `int64`, `rows`: `records` | `object` | `pure` |
| `metrics.siegel_repeated_median_regression_int@1.0.0` | `rows`: `records` | `object` | `pure` |
| `metrics.simple_linear_influence_int@1.0.0` | `rows`: `records` | `object` | `pure` |
| `metrics.simulate_priority_service_int@1.0.0` | `jobs`: `records` | `records` | `pure` |
| `metrics.spatial_binary_join_counts_int@1.0.0` | `edges`: `records`, `labels`: `array` | `object` | `pure` |
| `metrics.spatial_semivariogram_bins_int@1.0.0` | `points`: `records`, `upper_squared`: `array` | `object` | `pure` |
| `metrics.spearman_rank_squared_int@1.0.0` | `rows`: `records` | `object` | `pure` |
| `metrics.split_conformal_multiclass_set_int@1.0.0` | `alpha_denominator`: `int64`, `alpha_numerator`: `int64`, `calibration`: `records`, `probabilities`: `array`, `scale`: `int64` | `object` | `pure` |
| `metrics.split_conformal_symmetric_interval_int@1.0.0` | `alpha_denominator`: `int64`, `alpha_numerator`: `int64`, `calibration`: `records`, `prediction`: `int64` | `object` | `pure` |
| `metrics.squared_dissimilarity_silhouette_int@1.0.0` | `labels`: `array`, `points`: `array` | `object` | `pure` |
| `metrics.squared_error_skill_int@1.0.0` | `rows`: `records` | `object` | `pure` |
| `metrics.srs_difference_total_int@1.0.0` | `auxiliary_total`: `int64`, `coefficient_denominator`: `int64`, `coefficient_numerator`: `int64`, `population_size`: `int64`, `sample`: `records` | `object` | `pure` |
| `metrics.staggered_group_time_did_not_yet_controls_int@1.0.0` | `units`: `records` | `object` | `pure` |
| `metrics.standardized_mean_difference_squared_int@1.0.0` | `left`: `array`, `right`: `array` | `object` | `pure` |
| `metrics.step_integral_int@1.0.0` | `end`: `int64`, `samples`: `records`, `start`: `int64` | `int64` | `pure` |
| `metrics.step_resample_int@1.0.0` | `samples`: `records`, `times`: `array` | `records` | `pure` |
| `metrics.stratified_assignment_randomization_exact_int@1.0.0` | `rows`: `records` | `object` | `pure` |
| `metrics.stratified_finite_population_mean_int@1.0.0` | `strata`: `records` | `object` | `pure` |
| `metrics.stratified_pair_auc_exact_int@1.0.0` | `rows`: `records` | `object` | `pure` |
| `metrics.stratified_simulation_cdf_discrepancy_int@1.0.0` | `strata`: `records` | `object` | `pure` |
| `metrics.stuart_maxwell_marginal_homogeneity_int@1.0.0` | `counts`: `array` | `object` | `pure` |
| `metrics.summarize_weighted_misra_gries_int@1.0.0` | `capacity`: `int64`, `rows`: `records` | `object` | `pure` |
| `metrics.supplied_placebo_pre_post_squared_error_rank_int@1.0.0` | `target`: `int64`, `units`: `records` | `object` | `pure` |
| `metrics.supplied_propensity_overlap_balance_int@1.0.0` | `rows`: `records`, `scale`: `int64` | `object` | `pure` |
| `metrics.survival_ipcw_brier_int@1.0.0` | `horizon`: `int64`, `observations`: `records` | `object` | `pure` |
| `metrics.symmetric_absolute_percentage_error_int@1.0.0` | `rows`: `records` | `object` | `pure` |
| `metrics.theil_sen_slope_int@1.0.0` | `rows`: `records`, `x`: `string`, `y`: `string` | `object` | `pure` |
| `metrics.three_binary_tests_declared_latent_class_witness_int@1.0.0` | `counts`: `array`, `prevalence_denominator`: `int64`, `prevalence_numerator`: `int64` | `object` | `pure` |
| `metrics.three_cornered_hat_variance_int@1.0.0` | `series`: `array` | `object` | `pure` |
| `metrics.threshold_count@1.0.0` | `samples`: `array`, `threshold`: `int64` | `object` | `pure` |
| `metrics.tighten_saved_event_time_lag_bounds_int@1.0.0` | `constraints`: `records`, `events`: `records`, `queries`: `records` | `object` | `pure` |
| `metrics.time_weighted_quantiles_int@1.0.0` | `end`: `int64`, `max_age`: `int64`, `percentiles`: `array`, `samples`: `records`, `start`: `int64` | `object` | `pure` |
| `metrics.top_k_tie_exposure_bounds_int@1.0.0` | `k`: `int64`, `rows`: `records` | `object` | `pure` |
| `metrics.trailing_time_stats_int@1.0.0` | `samples`: `records`, `width`: `int64` | `records` | `pure` |
| `metrics.training_analog_successor_int@1.0.0` | `neighbors`: `int64`, `pattern`: `array`, `samples`: `array`, `split`: `int64` | `object` | `pure` |
| `metrics.training_continuous_hinge_holdout_int@1.0.0` | `breakpoints`: `array`, `samples`: `array`, `split`: `int64` | `object` | `pure` |
| `metrics.training_phase_median_holdout_int@1.0.0` | `period`: `int64`, `samples`: `array`, `split`: `int64` | `object` | `pure` |
| `metrics.transit_variation_int@1.0.0` | `rows`: `records` | `records` | `pure` |
| `metrics.transition_budget_held_presence_duration_bounds_int@1.0.0` | `budget`: `int64`, `end`: `int64`, `states`: `array`, `ticks`: `array` | `object` | `pure` |
| `metrics.trimmed_winsorized_mean_int@1.0.0` | `samples`: `array`, `trim`: `int64` | `object` | `pure` |
| `metrics.tukey_fences_int@1.0.0` | `multiplier`: `int64`, `samples`: `array`, `scale`: `int64` | `object` | `pure` |
| `metrics.tukey_one_degree_nonadditivity_int@1.0.0` | `table`: `array` | `object` | `pure` |
| `metrics.two_cause_cumulative_incidence_int@1.0.0` | `observations`: `records` | `records` | `pure` |
| `metrics.two_group_logrank_statistic_int@1.0.0` | `observations`: `records` | `object` | `pure` |
| `metrics.two_period_crossover_contrasts_int@1.0.0` | `rows`: `records` | `object` | `pure` |
| `metrics.uncertain_time_precedence_int@1.0.0` | `windows`: `records` | `records` | `pure` |
| `metrics.unrooted_tree_quartet_agreement_int@1.0.0` | `left`: `object`, `right`: `object` | `object` | `pure` |
| `metrics.unscaled_robust_pair_distance_scales_int@1.0.0` | `samples`: `array` | `object` | `pure` |
| `metrics.variance_inflation_factors_int@1.0.0` | `matrix`: `array` | `records` | `pure` |
| `metrics.violation_runs@1.0.0` | `samples`: `array`, `threshold`: `int64` | `records` | `pure` |
| `metrics.weighted_concurrency_duration_histogram_int@1.0.0` | `intervals`: `records` | `records` | `pure` |
| `metrics.weighted_moments_int@1.0.0` | `rows`: `records` | `object` | `pure` |
| `metrics.weighted_quantile_int@1.0.0` | `percentile`: `int64`, `samples`: `records` | `int64` | `pure` |
| `metrics.weighted_rank_int@1.0.0` | `queries`: `array`, `samples`: `records` | `records` | `pure` |
| `metrics.weighted_tail_mean_int@1.0.0` | `denominator`: `int64`, `numerator`: `int64`, `rows`: `records`, `upper`: `bool` | `object` | `pure` |
| `metrics.welch_one_way_anova_statistic_int@1.0.0` | `groups`: `array` | `object` | `pure` |
| `metrics.wilcoxon_signed_rank_exact_int@1.0.0` | `rows`: `records` | `object` | `pure` |
| `metrics.window_percentiles@1.0.0` | `percentile`: `int64`, `windows`: `records` | `records` | `pure` |
| `mining.canonical_pseudo_intent_basis_int@1.0.0` | `attribute_count`: `int64`, `objects`: `array` | `records` | `pure` |
| `mining.categorical_subgroup_wracc_int@1.0.0` | `limit`: `int64`, `maximum_terms`: `int64`, `minimum_support`: `int64`, `rows`: `records` | `records` | `pure` |
| `mining.dbscan_core_border_components_int@1.0.0` | `minimum_points`: `int64`, `points`: `array`, `radius_squared`: `int64` | `object` | `pure` |
| `mining.formal_concept_lattice_int@1.0.0` | `attribute_count`: `int64`, `objects`: `array` | `object` | `pure` |
| `mining.frequent_gapped_subsequences_int@1.0.0` | `alphabet_size`: `int64`, `maximum_gap`: `int64`, `maximum_length`: `int64`, `minimum_support`: `int64`, `sequences`: `array` | `records` | `pure` |
| `mining.induced_undirected_four_graphlet_census_int@1.0.0` | `edges`: `records`, `node_count`: `int64` | `records` | `pure` |
| `mining.local_outlier_factor_squared_dissimilarity_int@1.0.0` | `k`: `int64`, `points`: `array` | `records` | `pure` |
| `mining.maximal_equal_support_contiguous_motifs_int@1.0.0` | `alphabet_size`: `int64`, `maximum_length`: `int64`, `minimum_support`: `int64`, `sequences`: `array` | `records` | `pure` |
| `mining.minimal_absent_token_words_int@1.0.0` | `alphabet_size`: `int64`, `maximum_length`: `int64`, `sequences`: `array` | `records` | `pure` |
| `mining.minimal_empirical_distinguishing_sets_int@1.0.0` | `contrast`: `array`, `query`: `array` | `records` | `pure` |
| `mining.planar_closed_halfspace_depth_int@1.0.0` | `points`: `array`, `queries`: `array` | `records` | `pure` |
| `ml.bernoulli_naive_bayes_fit_predict_int@1.0.0` | `pseudocount`: `int64`, `queries`: `array`, `training`: `records` | `records` | `pure` |
| `ml.deterministic_lloyd_kmeans_int@1.0.0` | `iterations`: `int64`, `points`: `array`, `seeds`: `array` | `object` | `pure` |
| `ml.equal_prior_linear_discriminant_int@1.0.0` | `queries`: `array`, `training`: `records` | `records` | `pure` |
| `ml.exact_kmedoids_squared_int@1.0.0` | `k`: `int64`, `points`: `array` | `object` | `pure` |
| `ml.optimal_weighted_gini_stump_int@1.0.0` | `rows`: `records` | `object` | `pure` |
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
| `network.empirical_arrival_envelope_int@1.0.0` | `cumulative`: `array` | `object` | `pure` |
| `network.finite_curve_deviations_int@1.0.0` | `arrival`: `array`, `service`: `array` | `object` | `pure` |
| `network.finite_min_plus_convolution_int@1.0.0` | `left`: `array`, `right`: `array` | `object` | `pure` |
| `network.finite_min_plus_deconvolution_int@1.0.0` | `left`: `array`, `right`: `array` | `object` | `pure` |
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
| `openapi.audit_named_example_required_coverage@1.0.0` | `name`: `string`, `text`: `string` | `records` | `pure` |
| `openapi.audit_named_read_write_observation_direction@1.0.0` | `name`: `string`, `request`: `object`, `response`: `object`, `text`: `string` | `records` | `pure` |
| `openapi.audit_named_required_property_declarations@1.0.0` | `name`: `string`, `text`: `string` | `records` | `pure` |
| `openapi.audit_saved_discriminator_mapping@1.0.0` | `name`: `string`, `text`: `string` | `object` | `pure` |
| `openapi.audit_saved_operation_observations@1.0.0` | `rows`: `records`, `text`: `string` | `records` | `pure` |
| `openapi.audit_saved_response_media_profile@1.0.0` | `body_present`: `bool`, `content_type`: `array`, `method`: `string`, `path`: `string`, `status`: `int64`, `text`: `string` | `object` | `pure` |
| `openapi.audit_saved_scalar_response_header_inputs@1.0.0` | `method`: `string`, `observations`: `records`, `path`: `string`, `status_selector`: `string`, `text`: `string` | `object` | `pure` |
| `openapi.audit_saved_security_inventory_coverage@1.0.0` | `inventory`: `object`, `method`: `string`, `path`: `string`, `text`: `string` | `object` | `pure` |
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
| `openapi.project_named_additional_properties_profile@1.0.0` | `name`: `string`, `text`: `string` | `object` | `pure` |
| `openapi.project_named_array_constraints@1.0.0` | `name`: `string`, `text`: `string` | `object` | `pure` |
| `openapi.project_named_integer_constraints@1.0.0` | `name`: `string`, `text`: `string` | `object` | `pure` |
| `openapi.project_named_numeric_bound_presence@1.0.0` | `name`: `string`, `text`: `string` | `object` | `pure` |
| `openapi.project_named_object_cardinality@1.0.0` | `name`: `string`, `text`: `string` | `object` | `pure` |
| `openapi.project_named_pattern_property_shapes@1.0.0` | `name`: `string`, `text`: `string` | `records` | `pure` |
| `openapi.project_named_scalar_enum@1.0.0` | `name`: `string`, `text`: `string` | `object` | `pure` |
| `openapi.project_named_schema_read_write_fields@1.0.0` | `name`: `string`, `text`: `string` | `records` | `pure` |
| `openapi.project_named_string_constraints@1.0.0` | `name`: `string`, `text`: `string` | `object` | `pure` |
| `openapi.project_response_header_matrix@1.0.0` | `method`: `string`, `path`: `string`, `text`: `string` | `records` | `pure` |
| `openapi.project_response_status_intervals@1.0.0` | `method`: `string`, `path`: `string`, `text`: `string` | `records` | `pure` |
| `openapi.project_saved_array_parameter_profiles@1.0.0` | `method`: `string`, `path`: `string`, `text`: `string` | `records` | `pure` |
| `openapi.project_saved_dependent_required_edges@1.0.0` | `name`: `string`, `text`: `string` | `records` | `pure` |
| `openapi.project_saved_operation_callback_shapes@1.0.0` | `method`: `string`, `path`: `string`, `text`: `string` | `records` | `pure` |
| `openapi.project_saved_operation_tags@1.0.0` | `method`: `string`, `path`: `string`, `text`: `string` | `records` | `pure` |
| `openapi.project_saved_parameter_serialization@1.0.0` | `method`: `string`, `path`: `string`, `text`: `string` | `records` | `pure` |
| `openapi.project_saved_schema_composition@1.0.0` | `name`: `string`, `text`: `string` | `records` | `pure` |
| `openapi.project_saved_security_requirement_shape@1.0.0` | `method`: `string`, `path`: `string`, `text`: `string` | `object` | `pure` |
| `openapi.resolve_declared_status_selector@1.0.0` | `method`: `string`, `path`: `string`, `status`: `int64`, `text`: `string` | `object` | `pure` |
| `openapi.select_operation@1.0.0` | `method`: `string`, `path`: `string`, `text`: `string` | `object` | `pure` |
| `opml.subscriptions@1.0.0` | `text`: `string` | `records` | `pure` |
| `optimization.affine_parameter_lower_envelope_int@1.0.0` | `lines`: `records`, `lower`: `int64`, `upper`: `int64` | `object` | `pure` |
| `optimization.audit_banker_safe_completion_int@1.0.0` | `available`: `array`, `claims`: `records` | `object` | `pure` |
| `optimization.audit_bounded_linear_primal_dual_optimality_certificate_int@1.0.0` | `constraints`: `records`, `lower`: `array`, `lower_dual`: `array`, `objective`: `array`, `point`: `array`, `row_dual`: `array`, `upper`: `array`, `upper_dual`: `array` | `object` | `pure` |
| `optimization.audit_rational_farkas_infeasibility_certificate_int@1.0.0` | `constraints`: `records`, `multipliers`: `array` | `object` | `pure` |
| `optimization.balanced_partition_int@1.0.0` | `samples`: `array` | `object` | `pure` |
| `optimization.bottleneck_perfect_assignment_int@1.0.0` | `matrix`: `array` | `object` | `pure` |
| `optimization.bounded_integer_biobjective_nondominated_witnesses_int@1.0.0` | `constraints`: `records`, `lower`: `array`, `objectives`: `array`, `upper`: `array` | `object` | `pure` |
| `optimization.bounded_integer_linear_program_int@1.0.0` | `constraints`: `records`, `lower`: `array`, `objective`: `array`, `upper`: `array` | `object` | `pure` |
| `optimization.bounded_linear_program_int@1.0.0` | `constraints`: `records`, `lower`: `array`, `maximize`: `bool`, `objective`: `array`, `upper`: `array` | `object` | `pure` |
| `optimization.bounded_quadratic_allocation_int@1.0.0` | `rows`: `records`, `target`: `int64` | `object` | `pure` |
| `optimization.capped_integer_max_min_shares_int@1.0.0` | `budget`: `int64`, `demands`: `array` | `records` | `pure` |
| `optimization.certify_bounded_expression_box_range_sample_gaps_int@1.0.0` | `box`: `array`, `leaf_limit`: `int64`, `model`: `object` | `object` | `pure` |
| `optimization.cluster_1d_k_median_int@1.0.0` | `cluster_count`: `int64`, `samples`: `array` | `object` | `pure` |
| `optimization.count_cnf_satisfying_assignments@1.0.0` | `clauses`: `array`, `variable_count`: `int64` | `object` | `pure` |
| `optimization.count_dag_complete_orders@1.0.0` | `arcs`: `records`, `node_count`: `int64` | `object` | `pure` |
| `optimization.directed_capacity_bottleneck_route_int@1.0.0` | `arcs`: `records`, `node_count`: `int64`, `source`: `int64`, `target`: `int64` | `object` | `pure` |
| `optimization.directed_euler_edge_trail@1.0.0` | `arcs`: `records`, `node_count`: `int64` | `object` | `pure` |
| `optimization.discrete_candidate_p_center_int@1.0.0` | `count`: `int64`, `distances`: `array` | `object` | `pure` |
| `optimization.enumerate_minimal_integer_infeasible_constraint_subsets_int@1.0.0` | `constraints`: `records`, `lower`: `array`, `upper`: `array` | `object` | `pure` |
| `optimization.enumerate_resource_calendar_start_support_int@1.0.0` | `capacity`: `array`, `tasks`: `records` | `object` | `pure` |
| `optimization.filter_all_different_support_int@1.0.0` | `domains`: `array` | `object` | `pure` |
| `optimization.filter_extensional_table_support_int@1.0.0` | `domains`: `array`, `tuples`: `array` | `object` | `pure` |
| `optimization.find_deletion_minimal_calendar_task_conflict_int@1.0.0` | `capacity`: `array`, `tasks`: `records` | `object` | `pure` |
| `optimization.find_periodic_phase_collision_free_int@1.0.0` | `tasks`: `records` | `object` | `pure` |
| `optimization.finite_grid_coordinate_descent_trace_int@1.0.0` | `initial`: `array`, `levels`: `array`, `max_sweeps`: `int64`, `objective`: `array` | `object` | `pure` |
| `optimization.finite_horizon_controlled_reward_int@1.0.0` | `actions`: `records`, `horizon`: `int64`, `state_count`: `int64` | `records` | `pure` |
| `optimization.first_fit_two_resource_bins_int@1.0.0` | `capacity_a`: `int64`, `capacity_b`: `int64`, `items`: `records` | `records` | `pure` |
| `optimization.fixed_cycle_initial_stock_bounds_int@1.0.0` | `actions`: `records`, `capacity`: `int64` | `object` | `pure` |
| `optimization.huffman_code_lengths_int@1.0.0` | `weights`: `array` | `object` | `pure` |
| `optimization.isotonic_regression_int@1.0.0` | `rows`: `records` | `object` | `pure` |
| `optimization.knapsack_01_int@1.0.0` | `capacity`: `int64`, `rows`: `records` | `object` | `pure` |
| `optimization.layout_aligned_power_of_two_blocks_int@1.0.0` | `base`: `int64`, `sizes`: `array` | `object` | `pure` |
| `optimization.matroid_maximum_common_independent_set_int@1.0.0` | `ground_size`: `int64`, `left_bases`: `array`, `right_bases`: `array` | `object` | `pure` |
| `optimization.matroid_maximum_weight_basis_int@1.0.0` | `bases`: `array`, `ground_size`: `int64`, `weights`: `array` | `object` | `pure` |
| `optimization.maximum_bipartite_matching_int@1.0.0` | `edges`: `records`, `left_count`: `int64`, `right_count`: `int64` | `object` | `pure` |
| `optimization.maximum_bounded_subarray_int@1.0.0` | `max_length`: `int64`, `min_length`: `int64`, `samples`: `array` | `object` | `pure` |
| `optimization.maximum_dependency_reliable_project_selection_int@1.0.0` | `budget`: `int64`, `minimum_reliability_per_million`: `int64`, `projects`: `records` | `object` | `pure` |
| `optimization.maximum_disjoint_pairs_under_sum_int@1.0.0` | `limit`: `int64`, `values`: `array` | `records` | `pure` |
| `optimization.maximum_diverse_scenario_candidate_portfolio_int@1.0.0` | `candidates`: `records`, `count`: `int64`, `minimum_distance`: `int64` | `object` | `pure` |
| `optimization.maximum_fixed_cardinality_pair_dispersion_int@1.0.0` | `count`: `int64`, `distances`: `array` | `object` | `pure` |
| `optimization.maximum_fixed_cardinality_tree_pruning_int@1.0.0` | `count`: `int64`, `nodes`: `records` | `object` | `pure` |
| `optimization.maximum_fixed_count_service_coverage_int@1.0.0` | `count`: `int64`, `distances`: `array`, `radius`: `int64`, `weights`: `array` | `object` | `pure` |
| `optimization.maximum_interval_slot_matching_int@1.0.0` | `requests`: `records`, `slots`: `records` | `object` | `pure` |
| `optimization.maximum_label_distinct_dag_path_int@1.0.0` | `arcs`: `records`, `nodes`: `records` | `object` | `pure` |
| `optimization.maximum_release_deadline_reward_int@1.0.0` | `jobs`: `records`, `start_tick`: `int64` | `object` | `pure` |
| `optimization.maximum_series_reliability_budget_int@1.0.0` | `budget`: `int64`, `groups`: `records` | `object` | `pure` |
| `optimization.maximum_signed_grid_rectangle_int@1.0.0` | `grid`: `array` | `object` | `pure` |
| `optimization.maximum_true_grid_rectangle@1.0.0` | `grid`: `array` | `object` | `pure` |
| `optimization.maximum_violated_binary_knapsack_cover_cut_int@1.0.0` | `capacity`: `int64`, `point`: `array`, `weights`: `array` | `object` | `pure` |
| `optimization.maximum_weight_capacity_interval_subset_int@1.0.0` | `capacity`: `int64`, `intervals`: `records` | `object` | `pure` |
| `optimization.maximum_weight_clique_int@1.0.0` | `edges`: `records`, `weights`: `array` | `object` | `pure` |
| `optimization.maximum_weight_cnf_satisfaction_int@1.0.0` | `clauses`: `records`, `variable_count`: `int64` | `object` | `pure` |
| `optimization.maximum_weight_cut_int@1.0.0` | `edges`: `records`, `node_count`: `int64` | `object` | `pure` |
| `optimization.maximum_weight_degree_bounded_subgraph_int@1.0.0` | `degrees`: `array`, `edges`: `records` | `object` | `pure` |
| `optimization.maximum_weight_disjoint_set_packing_int@1.0.0` | `sets`: `array`, `weights`: `array` | `object` | `pure` |
| `optimization.maximum_weight_general_matching_int@1.0.0` | `edges`: `records`, `node_count`: `int64` | `object` | `pure` |
| `optimization.maximum_weight_independent_path_int@1.0.0` | `weights`: `array` | `object` | `pure` |
| `optimization.maximum_weight_noncrossing_matching_int@1.0.0` | `edges`: `records`, `node_count`: `int64` | `object` | `pure` |
| `optimization.maximum_weight_strict_coordinate_chain_int@1.0.0` | `points`: `records` | `object` | `pure` |
| `optimization.minimax_contiguous_partition_int@1.0.0` | `partition_count`: `int64`, `samples`: `array` | `object` | `pure` |
| `optimization.minimax_regret_choice_int@1.0.0` | `costs`: `array` | `object` | `pure` |
| `optimization.minimize_cyclic_aggregate_peak_int@1.0.0` | `base`: `array`, `shifted`: `array` | `object` | `pure` |
| `optimization.minimize_reachable_dfa@1.0.0` | `accepting`: `array`, `start`: `int64`, `transitions`: `array` | `object` | `pure` |
| `optimization.minimum_adjacent_merge_cost_int@1.0.0` | `weights`: `array` | `object` | `pure` |
| `optimization.minimum_age_replacement_cost_rate_int@1.0.0` | `ages`: `array`, `failure_cost`: `int64`, `lifetimes`: `records`, `preventive_cost`: `int64` | `object` | `pure` |
| `optimization.minimum_all_units_supplier_order_cost_int@1.0.0` | `quantity`: `int64`, `suppliers`: `records` | `object` | `pure` |
| `optimization.minimum_binary_probe_depth@1.0.0` | `signatures`: `array` | `object` | `pure` |
| `optimization.minimum_binary_tree_leaf_order_cost_int@1.0.0` | `costs`: `array`, `nodes`: `records` | `object` | `pure` |
| `optimization.minimum_blocking_flow_shop_permutation_makespan_int@1.0.0` | `durations`: `array` | `object` | `pure` |
| `optimization.minimum_budgeted_read_extents_int@1.0.0` | `extra_budget`: `int64`, `ranges`: `records` | `object` | `pure` |
| `optimization.minimum_budgeted_workload_index_cost_int@1.0.0` | `baseline`: `array`, `budget`: `int64`, `costs`: `array`, `sizes`: `array` | `object` | `pure` |
| `optimization.minimum_capacitated_facility_location_int@1.0.0` | `capacities`: `array`, `costs`: `array`, `demands`: `array`, `opening_costs`: `array` | `object` | `pure` |
| `optimization.minimum_capacitated_vehicle_routes_int@1.0.0` | `capacity`: `int64`, `costs`: `array`, `demands`: `array`, `vehicle_count`: `int64` | `object` | `pure` |
| `optimization.minimum_capacity_incompatible_batches_int@1.0.0` | `capacity`: `int64`, `incompatibilities`: `records`, `weights`: `array` | `object` | `pure` |
| `optimization.minimum_circular_interval_stabbing_int@1.0.0` | `arcs`: `records`, `period`: `int64` | `object` | `pure` |
| `optimization.minimum_coin_change_int@1.0.0` | `denominations`: `array`, `target`: `int64` | `object` | `pure` |
| `optimization.minimum_cost_assignment_int@1.0.0` | `costs`: `array` | `object` | `pure` |
| `optimization.minimum_cost_battery_dispatch_int@1.0.0` | `capacity`: `int64`, `demand`: `array`, `initial`: `int64`, `max_change`: `int64`, `prices`: `array`, `terminal`: `int64` | `object` | `pure` |
| `optimization.minimum_cost_bounded_dag_recomputation_int@1.0.0` | `memory`: `int64`, `nodes`: `records`, `outputs`: `array` | `object` | `pure` |
| `optimization.minimum_cost_bounded_depth_binary_decision_tree_int@1.0.0` | `classes`: `int64`, `features`: `int64`, `max_depth`: `int64`, `node_penalty`: `int64`, `rows`: `array` | `object` | `pure` |
| `optimization.minimum_cost_capacity_tree_partition_int@1.0.0` | `capacity`: `int64`, `cut_costs`: `array`, `demands`: `array`, `parents`: `array` | `object` | `pure` |
| `optimization.minimum_cost_exact_cover_int@1.0.0` | `options`: `records`, `universe_size`: `int64` | `object` | `pure` |
| `optimization.minimum_cost_finite_ensemble_winner_preserving_subset_int@1.0.0` | `costs`: `array`, `model`: `object` | `object` | `pure` |
| `optimization.minimum_cost_generalized_assignment_resource_capacities_int@1.0.0` | `capacities`: `array`, `choices`: `array` | `object` | `pure` |
| `optimization.minimum_cost_interval_cover_int@1.0.0` | `end`: `int64`, `rows`: `records`, `start`: `int64` | `object` | `pure` |
| `optimization.minimum_cost_inventory_plan_int@1.0.0` | `capacity`: `int64`, `initial_stock`: `int64`, `periods`: `records`, `terminal_stock`: `int64` | `object` | `pure` |
| `optimization.minimum_cost_lower_bounded_directed_circulation_int@1.0.0` | `arcs`: `records`, `balances`: `array` | `object` | `pure` |
| `optimization.minimum_cost_multicover_int@1.0.0` | `requirements`: `array`, `sets`: `records` | `object` | `pure` |
| `optimization.minimum_cost_ordered_finite_equality_decision_list_int@1.0.0` | `classes`: `int64`, `domains`: `array`, `max_rules`: `int64`, `rows`: `array`, `rules`: `array` | `object` | `pure` |
| `optimization.minimum_cost_register_assignment_copy_coalescing_int@1.0.0` | `copies`: `array`, `interference`: `array`, `registers`: `int64`, `variables`: `array` | `object` | `pure` |
| `optimization.minimum_cost_resource_interval_assignment_int@1.0.0` | `requests`: `array`, `resource_count`: `int64` | `object` | `pure` |
| `optimization.minimum_cost_rooted_tree_labels_int@1.0.0` | `parents`: `array`, `transitions`: `array`, `unary`: `array` | `object` | `pure` |
| `optimization.minimum_cost_sequence_labeling_int@1.0.0` | `emission_costs`: `array`, `initial_costs`: `array`, `terminal_costs`: `array`, `transition_costs`: `array` | `object` | `pure` |
| `optimization.minimum_cost_transport_int@1.0.0` | `costs`: `array`, `demand`: `array`, `supply`: `array` | `object` | `pure` |
| `optimization.minimum_cost_two_edge_connected_augmentation_int@1.0.0` | `base_edges`: `records`, `candidate_edges`: `records`, `node_count`: `int64` | `object` | `pure` |
| `optimization.minimum_cost_two_stage_finite_scenario_integer_recourse_int@1.0.0` | `plans`: `records`, `scenarios`: `records` | `object` | `pure` |
| `optimization.minimum_cost_worker_shift_roster_int@1.0.0` | `costs`: `array`, `max_shifts`: `array` | `object` | `pure` |
| `optimization.minimum_dag_live_output_peak_int@1.0.0` | `arcs`: `records`, `sizes`: `array` | `object` | `pure` |
| `optimization.minimum_dag_path_cover@1.0.0` | `edges`: `records`, `node_count`: `int64` | `object` | `pure` |
| `optimization.minimum_directional_changeover_order_int@1.0.0` | `costs`: `array` | `object` | `pure` |
| `optimization.minimum_disjoint_occupied_grid_rectangle_partition_int@1.0.0` | `grid`: `array` | `object` | `pure` |
| `optimization.minimum_empirical_newsvendor_cost_int@1.0.0` | `maximum_order`: `int64`, `overage`: `int64`, `scenarios`: `records`, `underage`: `int64` | `object` | `pure` |
| `optimization.minimum_exact_hop_walk_int@1.0.0` | `arcs`: `records`, `hops`: `int64`, `node_count`: `int64`, `source`: `int64`, `target`: `int64` | `object` | `pure` |
| `optimization.minimum_expected_multiclass_query_tree_int@1.0.0` | `costs`: `array`, `scenarios`: `records` | `object` | `pure` |
| `optimization.minimum_family_batch_changeover_completion_int@1.0.0` | `capacity`: `int64`, `initial_setup`: `array`, `jobs`: `records`, `setup`: `array` | `object` | `pure` |
| `optimization.minimum_feedback_vertex_set_int@1.0.0` | `edges`: `records`, `weights`: `array` | `object` | `pure` |
| `optimization.minimum_fixed_cardinality_undirected_cut_int@1.0.0` | `edges`: `records`, `left_count`: `int64`, `node_count`: `int64` | `object` | `pure` |
| `optimization.minimum_fixed_charge_transport_int@1.0.0` | `demand`: `array`, `lanes`: `array`, `supply`: `array` | `object` | `pure` |
| `optimization.minimum_fixed_lifetime_storage_layout_int@1.0.0` | `items`: `records` | `object` | `pure` |
| `optimization.minimum_graph_coloring_int@1.0.0` | `edges`: `records`, `node_count`: `int64` | `object` | `pure` |
| `optimization.minimum_graph_label_disagreement_int@1.0.0` | `edges`: `records`, `unary`: `array` | `object` | `pure` |
| `optimization.minimum_hamiltonian_path_cost_int@1.0.0` | `costs`: `array`, `end`: `int64`, `start`: `int64` | `object` | `pure` |
| `optimization.minimum_identical_machine_makespan_int@1.0.0` | `durations`: `array`, `machines`: `int64` | `object` | `pure` |
| `optimization.minimum_independent_demand_reorder_point_int@1.0.0` | `periods`: `array`, `service_denominator`: `int64`, `service_numerator`: `int64` | `object` | `pure` |
| `optimization.minimum_initial_stock_order_int@1.0.0` | `actions`: `records` | `object` | `pure` |
| `optimization.minimum_integral_strip_packing_height_int@1.0.0` | `height_limit`: `int64`, `rectangles`: `records`, `width`: `int64` | `object` | `pure` |
| `optimization.minimum_interval_stabbing_int@1.0.0` | `rows`: `records` | `object` | `pure` |
| `optimization.minimum_job_sequence_scenario_regret_int@1.0.0` | `durations`: `array`, `weights`: `array` | `object` | `pure` |
| `optimization.minimum_job_shop_makespan_int@1.0.0` | `jobs`: `array`, `machine_count`: `int64` | `object` | `pure` |
| `optimization.minimum_kemeny_disagreements_int@1.0.0` | `ballots`: `array`, `candidate_count`: `int64` | `object` | `pure` |
| `optimization.minimum_kerf_cutting_stock_bars_int@1.0.0` | `kerf`: `int64`, `pieces`: `array`, `stock_length`: `int64` | `object` | `pure` |
| `optimization.minimum_late_jobs_int@1.0.0` | `jobs`: `records` | `object` | `pure` |
| `optimization.minimum_length_limited_prefix_code_int@1.0.0` | `max_length`: `int64`, `weights`: `array` | `object` | `pure` |
| `optimization.minimum_matrix_chain_scalar_work_int@1.0.0` | `dimensions`: `array` | `object` | `pure` |
| `optimization.minimum_maximum_lateness_release_int@1.0.0` | `jobs`: `records` | `object` | `pure` |
| `optimization.minimum_mean_directed_cycle_int@1.0.0` | `edges`: `records`, `node_count`: `int64` | `object` | `pure` |
| `optimization.minimum_monotone_grid_path_int@1.0.0` | `grid`: `array` | `object` | `pure` |
| `optimization.minimum_no_wait_flow_shop_makespan_int@1.0.0` | `jobs`: `records` | `object` | `pure` |
| `optimization.minimum_node_cost_terminal_connector_int@1.0.0` | `edges`: `records`, `terminals`: `array`, `weights`: `array` | `object` | `pure` |
| `optimization.minimum_open_shop_makespan_int@1.0.0` | `durations`: `array` | `object` | `pure` |
| `optimization.minimum_pair_evidence_partition_int@1.0.0` | `evidence`: `records`, `node_count`: `int64` | `object` | `pure` |
| `optimization.minimum_parallel_batch_completion_int@1.0.0` | `capacity`: `int64`, `jobs`: `records` | `object` | `pure` |
| `optimization.minimum_parallel_dag_makespan_int@1.0.0` | `arcs`: `records`, `durations`: `array`, `workers`: `int64` | `object` | `pure` |
| `optimization.minimum_peak_live_dag_schedule_int@1.0.0` | `nodes`: `records`, `outputs`: `array` | `object` | `pure` |
| `optimization.minimum_peak_prefix_partition_imbalance_int@1.0.0` | `weights`: `array` | `object` | `pure` |
| `optimization.minimum_periodic_service_gap_int@1.0.0` | `k`: `int64`, `period`: `int64`, `ticks`: `array` | `object` | `pure` |
| `optimization.minimum_pickup_delivery_time_window_tour_int@1.0.0` | `capacity`: `int64`, `deadline`: `int64`, `requests`: `records`, `start`: `int64`, `travel`: `array` | `object` | `pure` |
| `optimization.minimum_precedence_weighted_completion_int@1.0.0` | `arcs`: `records`, `jobs`: `records` | `object` | `pure` |
| `optimization.minimum_preemptive_slot_restart_cost_int@1.0.0` | `jobs`: `records`, `slot_costs`: `array` | `object` | `pure` |
| `optimization.minimum_project_mode_cost_int@1.0.0` | `arcs`: `records`, `deadline`: `int64`, `tasks`: `records` | `object` | `pure` |
| `optimization.minimum_quadratic_facility_assignment_int@1.0.0` | `distances`: `array`, `flows`: `array` | `object` | `pure` |
| `optimization.minimum_refuel_stops_int@1.0.0` | `initial`: `int64`, `stations`: `records`, `target`: `int64` | `object` | `pure` |
| `optimization.minimum_release_weighted_completion_int@1.0.0` | `jobs`: `records`, `start_tick`: `int64` | `object` | `pure` |
| `optimization.minimum_replanning_start_deviation_int@1.0.0` | `baseline`: `array`, `capacity`: `array`, `frozen`: `array`, `tasks`: `records`, `weights`: `array` | `object` | `pure` |
| `optimization.minimum_resource_budgeted_dag_path_int@1.0.0` | `arcs`: `records`, `budget`: `int64`, `node_count`: `int64`, `source`: `int64`, `target`: `int64` | `object` | `pure` |
| `optimization.minimum_resource_calendar_overtime_cost_int@1.0.0` | `base`: `array`, `extra`: `array`, `rates`: `array`, `tasks`: `records` | `object` | `pure` |
| `optimization.minimum_resource_constrained_project_makespan_int@1.0.0` | `capacity`: `int64`, `horizon`: `int64`, `tasks`: `records` | `object` | `pure` |
| `optimization.minimum_rooted_arborescence_int@1.0.0` | `arcs`: `records`, `node_count`: `int64`, `root`: `int64` | `object` | `pure` |
| `optimization.minimum_run_limited_binary_penalty_int@1.0.0` | `costs`: `records`, `max_run`: `int64`, `min_run`: `int64` | `object` | `pure` |
| `optimization.minimum_set_cover_int@1.0.0` | `rows`: `records`, `universe_count`: `int64` | `object` | `pure` |
| `optimization.minimum_setup_weighted_completion_int@1.0.0` | `initial_setup`: `array`, `jobs`: `records`, `setup`: `array` | `object` | `pure` |
| `optimization.minimum_shared_macro_dictionary_parse_cost_int@1.0.0` | `macros`: `records`, `sequences`: `array` | `object` | `pure` |
| `optimization.minimum_shared_typed_construction_cost_int@1.0.0` | `signatures`: `records`, `sources`: `array`, `targets`: `array` | `object` | `pure` |
| `optimization.minimum_synchronized_two_token_grid_steps@1.0.0` | `goal_a`: `array`, `goal_b`: `array`, `grid`: `array`, `start_a`: `array`, `start_b`: `array` | `object` | `pure` |
| `optimization.minimum_terminal_vertex_separator_int@1.0.0` | `edges`: `records`, `left`: `array`, `right`: `array`, `weights`: `array` | `object` | `pure` |
| `optimization.minimum_token_dictionary_segmentation_int@1.0.0` | `dictionary`: `records`, `tokens`: `array` | `object` | `pure` |
| `optimization.minimum_tree_k_center_radius_hops@1.0.0` | `count`: `int64`, `parents`: `array` | `object` | `pure` |
| `optimization.minimum_turn_grid_route@1.0.0` | `goal`: `array`, `grid`: `array`, `start`: `array` | `object` | `pure` |
| `optimization.minimum_two_item_joint_replenishment_int@1.0.0` | `capacity`: `array`, `initial`: `array`, `periods`: `records`, `terminal`: `array` | `object` | `pure` |
| `optimization.minimum_typed_expression_tree_cost_int@1.0.0` | `max_nodes`: `int64`, `signatures`: `records`, `sources`: `array`, `target`: `string` | `object` | `pure` |
| `optimization.minimum_typed_source_addition_cost_int@1.0.0` | `candidates`: `records`, `signatures`: `records`, `sources`: `array`, `targets`: `array` | `object` | `pure` |
| `optimization.minimum_undirected_closed_edge_coverage_int@1.0.0` | `edges`: `records`, `node_count`: `int64` | `object` | `pure` |
| `optimization.minimum_undirected_global_cut_int@1.0.0` | `edges`: `records`, `node_count`: `int64` | `object` | `pure` |
| `optimization.minimum_undirected_graph_bandwidth@1.0.0` | `edges`: `records`, `node_count`: `int64` | `object` | `pure` |
| `optimization.minimum_unrelated_machine_makespan_int@1.0.0` | `durations`: `array` | `object` | `pure` |
| `optimization.minimum_unrelated_two_machine_weighted_completion_int@1.0.0` | `jobs`: `records` | `object` | `pure` |
| `optimization.minimum_unsplittable_commodity_route_cost_int@1.0.0` | `arcs`: `records`, `commodities`: `records`, `node_count`: `int64` | `object` | `pure` |
| `optimization.minimum_weight_bipartite_vertex_cover_int@1.0.0` | `edges`: `records`, `left_weights`: `array`, `right_weights`: `array` | `object` | `pure` |
| `optimization.minimum_weight_dominating_path_int@1.0.0` | `weights`: `array` | `object` | `pure` |
| `optimization.minimum_weight_vertex_cover_tree_int@1.0.0` | `edges`: `records`, `weights`: `array` | `object` | `pure` |
| `optimization.minimum_weighted_earliness_tardiness_calendar_int@1.0.0` | `horizon`: `int64`, `jobs`: `records` | `object` | `pure` |
| `optimization.minimum_weighted_feedback_arc_order_int@1.0.0` | `arcs`: `records`, `node_count`: `int64` | `object` | `pure` |
| `optimization.minimum_weighted_fractional_edge_cover_int@1.0.0` | `costs`: `array`, `edges`: `array` | `object` | `pure` |
| `optimization.minimum_weighted_graph_linear_arrangement_int@1.0.0` | `edges`: `records`, `node_count`: `int64` | `object` | `pure` |
| `optimization.minimum_weighted_l1_finite_decision_ensemble_target_points_int@1.0.0` | `model`: `object`, `point`: `array`, `target_class`: `int64`, `weights`: `array` | `object` | `pure` |
| `optimization.minimum_weighted_restart_work_int@1.0.0` | `checkpoints`: `int64`, `steps`: `records` | `object` | `pure` |
| `optimization.minimum_weighted_tardiness_int@1.0.0` | `jobs`: `records` | `object` | `pure` |
| `optimization.minimum_worker_continuity_switches_int@1.0.0` | `availability`: `array`, `demand`: `array` | `object` | `pure` |
| `optimization.minimum_worst_affine_parameter_regret_int@1.0.0` | `lines`: `records`, `lower`: `int64`, `upper`: `int64` | `object` | `pure` |
| `optimization.minimum_worst_scenario_assignment_int@1.0.0` | `scenarios`: `array` | `object` | `pure` |
| `optimization.multiple_choice_budget_int@1.0.0` | `budget`: `int64`, `groups`: `records` | `object` | `pure` |
| `optimization.optimal_declared_tree_cost_complexity_pruning_grid_int@1.0.0` | `alphas`: `array`, `nodes`: `array` | `object` | `pure` |
| `optimization.optimal_search_tree_int@1.0.0` | `frequencies`: `array` | `object` | `pure` |
| `optimization.permutation_minimum_swaps_int@1.0.0` | `order`: `array` | `records` | `pure` |
| `optimization.preemptive_deadline_feasibility_int@1.0.0` | `jobs`: `records` | `object` | `pure` |
| `optimization.propagate_binary_arc_consistency_int@1.0.0` | `constraints`: `records`, `domains`: `array` | `object` | `pure` |
| `optimization.replay_blocked_tandem_int@1.0.0` | `durations`: `array` | `records` | `pure` |
| `optimization.replay_dynamic_undirected_connectivity@1.0.0` | `events`: `records`, `node_count`: `int64` | `object` | `pure` |
| `optimization.schedule_calendar_preemptive_deadlines_int@1.0.0` | `availability`: `records`, `jobs`: `records` | `object` | `pure` |
| `optimization.segment_least_absolute_deviation_int@1.0.0` | `samples`: `array`, `segment_count`: `int64` | `object` | `pure` |
| `optimization.segment_least_squares_int@1.0.0` | `samples`: `array`, `segment_count`: `int64` | `object` | `pure` |
| `optimization.simplex_projection_int@1.0.0` | `samples`: `array`, `target`: `int64` | `object` | `pure` |
| `optimization.solve_difference_constraints_int@1.0.0` | `constraints`: `records`, `variable_count`: `int64` | `object` | `pure` |
| `optimization.stable_ordinal_preferences@1.0.0` | `left`: `array`, `right`: `array` | `records` | `pure` |
| `optimization.symbolic_minimum_degree_fill@1.0.0` | `edges`: `records`, `node_count`: `int64` | `object` | `pure` |
| `optimization.synthetic_control_grid_int@1.0.0` | `donors`: `array`, `grid_total`: `int64`, `pre_count`: `int64`, `targets`: `array` | `object` | `pure` |
| `optimization.true_grid_regions@1.0.0` | `grid`: `array` | `records` | `pure` |
| `optimization.two_stage_flow_shop_int@1.0.0` | `jobs`: `records` | `object` | `pure` |
| `optimization.weighted_completion_order_int@1.0.0` | `jobs`: `records` | `object` | `pure` |
| `optimization.weighted_interval_schedule_int@1.0.0` | `rows`: `records` | `object` | `pure` |
| `package.audit_saved_dependency_lock@1.0.0` | `lock`: `records`, `repository`: `records`, `roots`: `records` | `object` | `pure` |
| `package.audit_saved_file_ownership_conflicts@1.0.0` | `entries`: `records` | `object` | `pure` |
| `package.compare_saved_dependency_locks@1.0.0` | `after`: `records`, `before`: `records` | `object` | `pure` |
| `package.explain_locked_dependency_path@1.0.0` | `lock`: `records`, `repository`: `records`, `roots`: `records`, `target`: `string` | `object` | `pure` |
| `package.find_deletion_minimal_root_conflict@1.0.0` | `repository`: `records`, `roots`: `records` | `object` | `pure` |
| `package.minimum_churn_saved_dependency_resolution@1.0.0` | `prior`: `records`, `repository`: `records`, `roots`: `records` | `object` | `pure` |
| `package.plan_prune_unreachable_locked_packages@1.0.0` | `lock`: `records`, `repository`: `records`, `roots`: `records` | `object` | `pure` |
| `package.resolve_saved_single_version_dependencies@1.0.0` | `repository`: `records`, `roots`: `records` | `object` | `pure` |
| `package.select_saved_platform_artifact_variant@1.0.0` | `arch`: `string`, `features`: `array`, `os`: `string`, `variants`: `records` | `object` | `pure` |
| `parcel.billable_weight_g@1.0.0` | `actual_g`: `int64`, `increment_g`: `int64`, `minimum_g`: `int64`, `rounding`: `string`, `volumetric_g`: `int64` | `int64` | `pure` |
| `parcel.dimension_check_mm@1.0.0` | `height_mm`: `int64`, `length_mm`: `int64`, `max_height_mm`: `int64`, `max_length_mm`: `int64`, `max_length_plus_girth_mm`: `int64`, `max_width_mm`: `int64`, `width_mm`: `int64` | `object` | `pure` |
| `parcel.incremental_price@1.0.0` | `base_price`: `money`, `billable_g`: `int64`, `included_g`: `int64`, `increment_g`: `int64`, `increment_price`: `money` | `money` | `pure` |
| `parcel.volumetric_weight_g@1.0.0` | `divisor_cm3_per_kg`: `int64`, `height_mm`: `int64`, `length_mm`: `int64`, `width_mm`: `int64` | `int64` | `pure` |
| `parcel.weight_band_price@1.0.0` | `bands`: `records`, `billable_g`: `int64` | `money` | `pure` |
| `plist.decode_xml_dict@1.0.0` | `text`: `string` | `object` | `pure` |
| `policy.audit_decision_obligation_evidence@1.0.0` | `cases`: `records`, `obligations`: `records` | `object` | `pure` |
| `policy.audit_decision_shadow_certificates@1.0.0` | `cases`: `records`, `default`: `string`, `rules`: `records` | `object` | `pure` |
| `policy.audit_declared_delegation_attenuation_int@1.0.0` | `grants`: `records` | `object` | `pure` |
| `policy.audit_declared_role_capability_separation@1.0.0` | `conflicts`: `records`, `roles`: `records`, `subjects`: `records` | `object` | `pure` |
| `policy.audit_equal_priority_decision_ambiguity_int@1.0.0` | `cases`: `records`, `default`: `string`, `rules`: `records` | `object` | `pure` |
| `policy.audit_pinned_approval_time_revocation_int@1.0.0` | `approvals`: `records`, `requests`: `records`, `revocations`: `records` | `object` | `pure` |
| `policy.compare_declared_decision_lists@1.0.0` | `after`: `records`, `after_default`: `string`, `before`: `records`, `before_default`: `string`, `cases`: `records` | `object` | `pure` |
| `policy.maximum_independent_reviewer_slot_evidence@1.0.0` | `conflicts`: `records`, `evidence`: `array`, `slots`: `records` | `object` | `pure` |
| `policy.minimum_conservative_reject_overrides_int@1.0.0` | `cases`: `records`, `overrides`: `records` | `object` | `pure` |
| `policy.minimum_equivalent_decision_subsequence@1.0.0` | `cases`: `records`, `default`: `string`, `rules`: `records` | `object` | `pure` |
| `policy.replay_multidimensional_reservation_evidence_int@1.0.0` | `budget`: `array`, `events`: `records`, `horizon`: `int64` | `object` | `pure` |
| `privacy.audit_distinct_class_diversity_int@1.0.0` | `histograms`: `array`, `minimum_distinct`: `int64` | `object` | `pure` |
| `privacy.audit_equivalence_class_sizes_int@1.0.0` | `minimum_size`: `int64`, `sizes`: `array` | `object` | `pure` |
| `privacy.audit_ordered_class_closeness_int@1.0.0` | `histograms`: `array`, `maximum_distance`: `object`, `positions`: `array` | `object` | `pure` |
| `privacy.finite_channel_bayes_vulnerability_int@1.0.0` | `prior_weights`: `array`, `weights`: `array` | `object` | `pure` |
| `privacy.finite_channel_hockey_stick_delta_int@1.0.0` | `adjacency`: `records`, `multiplier`: `object`, `weights`: `array` | `object` | `pure` |
| `privacy.finite_channel_maximum_likelihood_ratio_int@1.0.0` | `adjacency`: `records`, `weights`: `array` | `object` | `pure` |
| `privacy.finite_two_row_ratio_distribution_int@1.0.0` | `left`: `array`, `right`: `array` | `object` | `pure` |
| `privacy.finite_vector_query_sensitivity_int@1.0.0` | `adjacency`: `records`, `outputs`: `array` | `object` | `pure` |
| `privacy.independent_product_channel_delta_int@1.0.0` | `adjacency`: `records`, `channels`: `array`, `multiplier`: `object` | `object` | `pure` |
| `privacy.minimum_cost_global_generalization_int@1.0.0` | `hierarchies`: `array`, `level_costs`: `array`, `minimum_size`: `int64`, `rows`: `array` | `object` | `pure` |
| `privacy.partition_numeric_minimum_group_int@1.0.0` | `minimum_size`: `int64`, `rows`: `array` | `object` | `pure` |
| `probability.alternating_renewal_availability_int@1.0.0` | `downtime`: `array`, `horizon`: `int64`, `uptime`: `array` | `object` | `pure` |
| `probability.bernoulli_conditional_success_marginals_int@1.0.0` | `successes`: `int64`, `trials`: `records` | `object` | `pure` |
| `probability.beta_binomial_pmf_int@1.0.0` | `alpha`: `int64`, `beta`: `int64`, `trials`: `int64` | `records` | `pure` |
| `probability.beta_posterior_interval_mass_int@1.0.0` | `alpha`: `int64`, `beta`: `int64`, `failures`: `int64`, `lower_denominator`: `int64`, `lower_numerator`: `int64`, `successes`: `int64`, `upper_denominator`: `int64`, `upper_numerator`: `int64` | `object` | `pure` |
| `probability.binary_bayesian_dag_query_int@1.0.0` | `arcs`: `records`, `evidence`: `records`, `intervention`: `records`, `node_count`: `int64`, `query`: `records`, `scale`: `int64`, `tables`: `array` | `object` | `pure` |
| `probability.categorical_bayes_update_int@1.0.0` | `rows`: `records` | `object` | `pure` |
| `probability.categorical_mixture_em_step_int@1.0.0` | `category_weights`: `array`, `component_weights`: `array`, `counts`: `array` | `object` | `pure` |
| `probability.common_cause_network_reliability_int@1.0.0` | `common_causes`: `records`, `edges`: `records`, `node_count`: `int64`, `scale`: `int64`, `source`: `int64`, `target`: `int64` | `object` | `pure` |
| `probability.dempster_shafer_combine_int@1.0.0` | `frame_size`: `int64`, `left`: `records`, `queries`: `array`, `right`: `records` | `object` | `pure` |
| `probability.dirichlet_multinomial_count_probability_int@1.0.0` | `rows`: `records` | `object` | `pure` |
| `probability.dirichlet_posterior_moments_int@1.0.0` | `counts`: `array`, `prior`: `array` | `object` | `pure` |
| `probability.discrete_renewal_count_pmf_int@1.0.0` | `horizon`: `int64`, `lifetimes`: `records` | `object` | `pure` |
| `probability.factor_loopy_belief_rounds_int@1.0.0` | `domains`: `array`, `evidence`: `records`, `factors`: `records`, `rounds`: `int64` | `object` | `pure` |
| `probability.factor_min_fill_schedule_int@1.0.0` | `domains`: `array`, `scopes`: `array` | `object` | `pure` |
| `probability.factor_partition_cell_gradient_int@1.0.0` | `domains`: `array`, `evidence`: `records`, `factors`: `records` | `object` | `pure` |
| `probability.factor_top_k_map_int@1.0.0` | `count`: `int64`, `domains`: `array`, `evidence`: `records`, `factors`: `records` | `object` | `pure` |
| `probability.factor_tree_sum_product_int@1.0.0` | `domains`: `array`, `evidence`: `records`, `factors`: `records` | `object` | `pure` |
| `probability.factor_variable_elimination_int@1.0.0` | `domains`: `array`, `eliminate`: `array`, `evidence`: `records`, `factors`: `records` | `object` | `pure` |
| `probability.finite_binary_play_winner_urn_distribution_int@1.0.0` | `initial`: `array`, `steps`: `int64`, `success_probabilities`: `array` | `object` | `pure` |
| `probability.finite_multiarm_staged_selection_mass_int@1.0.0` | `probabilities`: `array`, `stages`: `records` | `object` | `pure` |
| `probability.first_success_pmf_int@1.0.0` | `trials`: `records` | `object` | `pure` |
| `probability.fisher_noncentral_hypergeometric_pmf_int@1.0.0` | `draws`: `int64`, `odds_denominator`: `int64`, `odds_numerator`: `int64`, `population`: `int64`, `successes`: `int64` | `records` | `pure` |
| `probability.hidden_markov_forward_backward_int@1.0.0` | `emission_weights`: `array`, `initial_weights`: `array`, `observations`: `array`, `transition_weights`: `array` | `object` | `pure` |
| `probability.hidden_markov_viterbi_int@1.0.0` | `emission_weights`: `array`, `initial_weights`: `array`, `observations`: `array`, `transition_weights`: `array` | `object` | `pure` |
| `probability.hypergeometric_pmf_int@1.0.0` | `draws`: `int64`, `population`: `int64`, `successes`: `int64` | `records` | `pure` |
| `probability.independent_bernoulli_weighted_cnf_int@1.0.0` | `clauses`: `array`, `scale`: `int64`, `true_weights`: `array` | `object` | `pure` |
| `probability.independent_interval_prior_posterior_bounds_int@1.0.0` | `event`: `array`, `intervals`: `records`, `likelihood`: `array`, `scale`: `int64` | `object` | `pure` |
| `probability.independent_system_reliability_int@1.0.0` | `nodes`: `records` | `object` | `pure` |
| `probability.k_of_n_component_importance_int@1.0.0` | `components`: `records`, `required`: `int64` | `object` | `pure` |
| `probability.markov_expected_first_hit_int@1.0.0` | `targets`: `array`, `transition_weights`: `array` | `records` | `pure` |
| `probability.markov_finite_horizon_reward_int@1.0.0` | `initial_weights`: `array`, `rewards`: `array`, `steps`: `int64`, `transition_weights`: `array` | `object` | `pure` |
| `probability.markov_first_hit_cdf_int@1.0.0` | `initial_weights`: `array`, `steps`: `int64`, `targets`: `array`, `transition_weights`: `array` | `records` | `pure` |
| `probability.markov_occupation_count_pmf_int@1.0.0` | `initial_weights`: `array`, `steps`: `int64`, `target_state`: `int64`, `transition_weights`: `array` | `object` | `pure` |
| `probability.markov_stationary_irreducible_int@1.0.0` | `transition_weights`: `array` | `records` | `pure` |
| `probability.markov_steps_int@1.0.0` | `initial_weights`: `array`, `steps`: `int64`, `transition_weights`: `array` | `records` | `pure` |
| `probability.markov_strong_lumpability_int@1.0.0` | `groups`: `array`, `transition_weights`: `array` | `object` | `pure` |
| `probability.maximal_categorical_coupling_int@1.0.0` | `left`: `array`, `right`: `array` | `object` | `pure` |
| `probability.multinomial_count_probability_int@1.0.0` | `rows`: `records` | `object` | `pure` |
| `probability.negative_binomial_failure_pmf_int@1.0.0` | `failures`: `int64`, `p_denominator`: `int64`, `p_numerator`: `int64`, `successes`: `int64` | `object` | `pure` |
| `probability.ordered_cold_spare_mission_int@1.0.0` | `horizon`: `int64`, `lifetimes`: `array`, `scale`: `int64`, `switch_weights`: `array` | `object` | `pure` |
| `probability.poisson_binomial_pmf_int@1.0.0` | `trials`: `records` | `records` | `pure` |
| `probability.shared_repair_pool_count_distribution_int@1.0.0` | `components`: `int64`, `failure_weight`: `int64`, `initial_failed`: `int64`, `repair_weight`: `int64`, `repairers`: `int64`, `scale`: `int64`, `steps`: `int64` | `object` | `pure` |
| `probability.uniform_occupancy_pmf_int@1.0.0` | `boxes`: `int64`, `draws`: `int64` | `records` | `pure` |
| `probability.weighted_sum_distribution_int@1.0.0` | `left`: `records`, `right`: `records` | `records` | `pure` |
| `process.audit_bounded_workflow_net_soundness_evidence_int@1.0.0` | `model`: `object`, `state_limit`: `int64` | `object` | `pure` |
| `process.audit_reachable_petri_transition_independence_diamonds_int@1.0.0` | `model`: `object`, `state_limit`: `int64` | `object` | `pure` |
| `process.audit_saved_petri_escaping_enabled_transition_evidence_int@1.0.0` | `model`: `object`, `traces`: `records` | `object` | `pure` |
| `process.count_dfa_accepted_event_partial_order_linearizations_int@1.0.0` | `dfa`: `object`, `events`: `records` | `object` | `pure` |
| `process.discover_finite_alpha_candidate_place_pairs_int@1.0.0` | `alphabet`: `int64`, `traces`: `records` | `object` | `pure` |
| `process.discover_saved_weighted_directly_follows_profile_int@1.0.0` | `alphabet`: `int64`, `traces`: `records` | `object` | `pure` |
| `process.enumerate_finite_trace_shuffle_factorizations_int@1.0.0` | `alphabet`: `int64`, `traces`: `array` | `object` | `pure` |
| `process.finite_weighted_petri_observation_completion_mass_int@1.0.0` | `model`: `object`, `observed`: `array`, `state_limit`: `int64` | `object` | `pure` |
| `process.minimum_cost_bounded_petri_trace_alignment_int@1.0.0` | `log_cost`: `int64`, `model`: `object`, `model_costs`: `array`, `observed`: `array`, `state_limit`: `int64` | `object` | `pure` |
| `process.minimum_cost_global_activity_hide_for_dfa_conformance_int@1.0.0` | `costs`: `array`, `dfa`: `object`, `traces`: `array` | `object` | `pure` |
| `process.replay_declared_petri_token_deficits_int@1.0.0` | `model`: `object`, `transitions`: `array` | `object` | `pure` |
| `property.combine_house_registry@1.0.0` | `avito`: `object`, `avito_context`: `object`, `cian`: `object`, `cian_context`: `object` | `object` | `pure` |
| `property.prepare_house_polygon@1.0.0` | `capture`: `object`, `polygon`: `array`, `previous`: `object`, `source`: `string` | `object` | `pure` |
| `property.reconcile_house_capture@1.0.0` | `prepared`: `object` | `object` | `pure` |
| `property.reconcile_scan@1.0.0` | `previous`: `object`, `scan`: `object` | `object` | `pure` |
| `property.rows_from_cards@1.0.0` | `cards`: `records`, `currency`: `string`, `minor_digits`: `int64` | `records` | `pure` |
| `property.scan_from_rows@1.0.0` | `captured_at`: `int64`, `complete`: `bool`, `rows`: `records`, `scope`: `string`, `source`: `string` | `object` | `pure` |
| `quality.aggregate_complete_ohlc_intervals_int@1.0.0` | `end`: `int64`, `rows`: `records`, `start`: `int64`, `step`: `int64`, `width`: `int64` | `object` | `pure` |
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
| `quantum.basis_subset_marginals_int@1.0.0` | `state`: `object`, `subset`: `array` | `object` | `pure` |
| `quantum.clifford_basis_statevector_int@1.0.0` | `basis`: `int64`, `gates`: `records`, `qubits`: `int64` | `object` | `pure` |
| `quantum.clifford_conjugate_pauli_int@1.0.0` | `gates`: `records`, `pauli`: `string`, `sign`: `int64` | `object` | `pure` |
| `quantum.css_logical_distances_int@1.0.0` | `qubits`: `int64`, `x_checks`: `array`, `z_checks`: `array` | `object` | `pure` |
| `quantum.minimum_weight_pauli_syndrome_int@1.0.0` | `generators`: `records`, `qubits`: `int64`, `syndrome`: `array` | `object` | `pure` |
| `quantum.pauli_error_syndrome_int@1.0.0` | `error`: `string`, `generators`: `records`, `qubits`: `int64` | `object` | `pure` |
| `quantum.pauli_expectation_int@1.0.0` | `pauli`: `string`, `state`: `object` | `object` | `pure` |
| `quantum.pure_bipartition_schmidt_rank_int@1.0.0` | `state`: `object`, `subset`: `array` | `object` | `pure` |
| `quantum.pure_state_fidelity_int@1.0.0` | `left`: `object`, `right`: `object` | `object` | `pure` |
| `quantum.reduced_density_matrix_int@1.0.0` | `state`: `object`, `subset`: `array` | `object` | `pure` |
| `quantum.stabilizer_commutation_rank_int@1.0.0` | `generators`: `records`, `qubits`: `int64` | `object` | `pure` |
| `queue.birth_death_endpoint_absorption_int@1.0.0` | `birth_rates`: `array`, `death_rates`: `array` | `object` | `pure` |
| `queue.birth_death_stationary_int@1.0.0` | `birth_rates`: `array`, `death_rates`: `array` | `object` | `pure` |
| `queue.delivered_age_sawtooth_integral_int@1.0.0` | `deliveries`: `records`, `horizon`: `int64`, `initial_generation`: `int64` | `object` | `pure` |
| `queue.engset_finite_source_blocking_int@1.0.0` | `arrival_rate`: `int64`, `servers`: `int64`, `service_rate`: `int64`, `sources`: `int64` | `object` | `pure` |
| `queue.finite_batch_buffer_distribution_int@1.0.0` | `arrivals`: `array`, `capacity`: `int64`, `initial`: `int64`, `service`: `int64`, `steps`: `int64` | `object` | `pure` |
| `queue.mg1_pollaczek_khinchin_int@1.0.0` | `arrival_denominator`: `int64`, `arrival_numerator`: `int64`, `service`: `records` | `object` | `pure` |
| `queue.replay_bulk_service_timeout_int@1.0.0` | `arrivals`: `array`, `capacity`: `int64`, `horizon`: `int64`, `service`: `int64`, `timeout`: `int64` | `object` | `pure` |
| `queue.replay_deficit_round_robin_packets_int@1.0.0` | `quanta`: `array`, `queues`: `array` | `object` | `pure` |
| `queue.replay_fcfs_patience_int@1.0.0` | `jobs`: `records`, `servers`: `int64`, `waiting_capacity`: `int64` | `object` | `pure` |
| `queue.replay_fork_join_fifo_branches_int@1.0.0` | `branches`: `int64`, `jobs`: `records` | `object` | `pure` |
| `queue.replay_gated_cyclic_polling_int@1.0.0` | `horizon`: `int64`, `jobs`: `records`, `queues`: `int64`, `switch_ticks`: `int64` | `object` | `pure` |
| `queue.replay_hedged_fifo_cancel_int@1.0.0` | `horizon`: `int64`, `jobs`: `records` | `object` | `pure` |
| `queue.replay_multilevel_feedback_ticks_int@1.0.0` | `horizon`: `int64`, `jobs`: `records`, `quanta`: `array` | `object` | `pure` |
| `queue.replay_processor_sharing_int@1.0.0` | `jobs`: `records` | `object` | `pure` |
| `queue.replay_shortest_remaining_ticks_int@1.0.0` | `horizon`: `int64`, `jobs`: `records` | `object` | `pure` |
| `records.add_labeled_sparse_matrices_int@1.0.0` | `left`: `object`, `right`: `object` | `object` | `pure` |
| `records.admit_resource_tick_bundles_int@1.0.0` | `bundles`: `records`, `slots`: `records` | `records` | `pure` |
| `records.advance_sequence_frontier_int@1.0.0` | `seen`: `array`, `state`: `object` | `object` | `pure` |
| `records.aggregate_ranked_preference_elimination_int@1.0.0` | `candidates`: `array`, `rankings`: `records` | `object` | `pure` |
| `records.aggregate_ranked_preference_scores_int@1.0.0` | `candidates`: `array`, `rankings`: `records`, `scores`: `array` | `records` | `pure` |
| `records.aggregate_record_tree_subtotals_int@1.0.0` | `amount_field`: `string`, `rows`: `records` | `records` | `pure` |
| `records.align_channel_tick_grid_int@1.0.0` | `channels`: `array`, `rows`: `records`, `ticks`: `array` | `records` | `pure` |
| `records.align_left_by@1.0.0` | `key`: `string`, `lookup`: `records`, `lookup_field`: `string`, `row_field`: `string`, `rows`: `records` | `records` | `pure` |
| `records.align_nested_child_arrays@1.0.0` | `left_array`: `string`, `left_fields`: `array`, `right_array`: `string`, `right_fields`: `array`, `rows`: `records` | `records` | `pure` |
| `records.align_occurrences_by_key@1.0.0` | `left`: `records`, `right`: `records` | `records` | `pure` |
| `records.align_ranked_list_positions@1.0.0` | `after`: `array`, `before`: `array` | `records` | `pure` |
| `records.align_weighted_ordered_query_units_int@1.0.0` | `documents`: `records`, `max_span`: `int64`, `units`: `records` | `object` | `pure` |
| `records.allocate_integer_budget_int@1.0.0` | `total`: `int64`, `weights`: `array` | `records` | `pure` |
| `records.allocate_max_min_integer_fair_int@1.0.0` | `capacity`: `int64`, `requests`: `records` | `records` | `pure` |
| `records.allocate_poststratified_integer_weights_int@1.0.0` | `sample`: `records`, `target`: `records` | `records` | `pure` |
| `records.apply_checked_field_patches@1.0.0` | `base`: `records`, `key_field`: `string`, `patches`: `records` | `records` | `pure` |
| `records.apply_empirical_cdf_table_int@1.0.0` | `field`: `string`, `reference`: `object`, `rows`: `records` | `records` | `pure` |
| `records.apply_membership_deltas@1.0.0` | `base`: `records`, `deltas`: `records` | `records` | `pure` |
| `records.apply_signed_bag_multiplicity_delta_int@1.0.0` | `base`: `records`, `delta`: `records` | `object` | `pure` |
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
| `records.audit_committed_snapshot_isolation_int@1.0.0` | `transactions`: `records` | `object` | `pure` |
| `records.audit_conflict_serializability_int@1.0.0` | `observations`: `records` | `object` | `pure` |
| `records.audit_cross_configuration_quorum_intersections_int@1.0.0` | `new`: `object`, `node_count`: `int64`, `old`: `object` | `object` | `pure` |
| `records.audit_cross_partition_hamming_signatures_int@1.0.0` | `feature_names`: `array`, `max_distance`: `int64`, `partitions`: `array`, `rows`: `records` | `records` | `pure` |
| `records.audit_cross_partition_signature_overlap@1.0.0` | `feature_names`: `array`, `partitions`: `array`, `rows`: `records` | `records` | `pure` |
| `records.audit_cross_split_declared_source_lineage_int@1.0.0` | `exempt_sources`: `array`, `left`: `array`, `parents`: `array`, `right`: `array` | `object` | `pure` |
| `records.audit_cumulative_budget_int@1.0.0` | `initial`: `int64`, `maximum`: `int64`, `minimum`: `int64`, `movements`: `array` | `object` | `pure` |
| `records.audit_cursor_walk@1.0.0` | `pages`: `records` | `object` | `pure` |
| `records.audit_dag_completion_frontier@1.0.0` | `arcs`: `records`, `events`: `array`, `node_count`: `int64` | `object` | `pure` |
| `records.audit_declared_claim_evidence_family_coverage@1.0.0` | `claims`: `records`, `evidence`: `records` | `object` | `pure` |
| `records.audit_declared_relation_type_cardinality@1.0.0` | `entities`: `records`, `schema`: `records`, `triples`: `records` | `object` | `pure` |
| `records.audit_declared_subclass_disjoint_type_closure@1.0.0` | `disjoint`: `records`, `subclasses`: `records`, `types`: `records` | `object` | `pure` |
| `records.audit_event_watermarks_int@1.0.0` | `allowed_lateness`: `int64`, `ticks`: `array` | `records` | `pure` |
| `records.audit_fifo_queue@1.0.0` | `events`: `records`, `initial`: `array` | `object` | `pure` |
| `records.audit_group_cardinality@1.0.0` | `rows`: `records`, `rules`: `records` | `records` | `pure` |
| `records.audit_idempotent_batch@1.0.0` | `baseline`: `records`, `batch`: `records` | `object` | `pure` |
| `records.audit_join_dependency@1.0.0` | `components`: `array`, `fields`: `array`, `rows`: `records` | `object` | `pure` |
| `records.audit_labeled_blocking_pass_coverage@1.0.0` | `left_count`: `int64`, `passes`: `array`, `right_count`: `int64`, `truth`: `records` | `object` | `pure` |
| `records.audit_message_consistent_cut_int@1.0.0` | `cut`: `array`, `links`: `records`, `process_lengths`: `array` | `object` | `pure` |
| `records.audit_multiclass_selective_thresholds_int@1.0.0` | `cuts`: `array`, `rows`: `records`, `vocabulary`: `array` | `records` | `pure` |
| `records.audit_multilabel_exclusivity_constraints_int@1.0.0` | `constraints`: `records`, `rows`: `records`, `vocabulary`: `array` | `records` | `pure` |
| `records.audit_multivalued_dependency@1.0.0` | `dependent`: `array`, `determinant`: `array`, `fields`: `array`, `rows`: `records` | `object` | `pure` |
| `records.audit_ordered_manifest@1.0.0` | `expected`: `array`, `observed`: `array` | `object` | `pure` |
| `records.audit_paired_step_divergence_frontier_int@1.0.0` | `left`: `records`, `parents`: `array`, `right`: `records` | `object` | `pure` |
| `records.audit_parallel_stage_access_conflicts_int@1.0.0` | `operations`: `records` | `records` | `pure` |
| `records.audit_partition_commit_batches_int@1.0.0` | `batches`: `records`, `frontiers`: `records`, `transactions`: `records` | `object` | `pure` |
| `records.audit_partition_feature_support_gaps@1.0.0` | `feature_names`: `array`, `partitions`: `array`, `reference_partition`: `string`, `rows`: `records` | `records` | `pure` |
| `records.audit_reference_count_events_int@1.0.0` | `events`: `records` | `object` | `pure` |
| `records.audit_release_deadlines_int@1.0.0` | `cutoff`: `int64`, `expected`: `records`, `receipts`: `records` | `records` | `pure` |
| `records.audit_resolved_tuple_source_witnesses@1.0.0` | `keys`: `array`, `rows`: `records`, `rules`: `records` | `records` | `pure` |
| `records.audit_revision_forks_int@1.0.0` | `rows`: `records` | `records` | `pure` |
| `records.audit_rollforward_int@1.0.0` | `closing`: `records`, `movements`: `records`, `opening`: `records` | `records` | `pure` |
| `records.audit_sampled_state_max_gap_int@1.0.0` | `max_gap`: `int64`, `rows`: `records` | `records` | `pure` |
| `records.audit_saved_raft_log_invariants_int@1.0.0` | `servers`: `records` | `object` | `pure` |
| `records.audit_saved_token_citation_offsets@1.0.0` | `citations`: `records`, `documents`: `records` | `object` | `pure` |
| `records.audit_sequence_reconciliation@1.0.0` | `first`: `int64`, `last`: `int64`, `left`: `records`, `right`: `records`, `witness_limit`: `int64` | `object` | `pure` |
| `records.audit_session_read_guarantees_int@1.0.0` | `events`: `records` | `object` | `pure` |
| `records.audit_snapshot_revisions_int@1.0.0` | `after`: `records`, `before`: `records` | `records` | `pure` |
| `records.audit_source_agreement@1.0.0` | `key_field`: `string`, `kind`: `string`, `rows`: `records`, `source_field`: `string`, `sources`: `array`, `value_field`: `string` | `records` | `pure` |
| `records.audit_source_failure_policy_scenarios@1.0.0` | `keys`: `array`, `rows`: `records`, `rules`: `records`, `scenarios`: `records` | `records` | `pure` |
| `records.audit_source_value_reversals_int@1.0.0` | `rows`: `records` | `records` | `pure` |
| `records.audit_state_chain_int@1.0.0` | `rows`: `records` | `records` | `pure` |
| `records.audit_temporal_exclusive_relation_fact_conflicts_int@1.0.0` | `exclusive_predicates`: `array`, `facts`: `records` | `object` | `pure` |
| `records.audit_transaction_recovery_properties_int@1.0.0` | `events`: `records`, `transaction_count`: `int64` | `object` | `pure` |
| `records.audit_tuple_inclusion@1.0.0` | `left`: `records`, `left_fields`: `array`, `right`: `records`, `right_fields`: `array` | `records` | `pure` |
| `records.audit_two_phase_commit_observations@1.0.0` | `events`: `records`, `participants`: `int64` | `object` | `pure` |
| `records.audit_view_serializability_int@1.0.0` | `observations`: `records`, `transaction_count`: `int64` | `object` | `pure` |
| `records.build_checked_field_patches@1.0.0` | `after`: `records`, `before`: `records`, `key_field`: `string` | `records` | `pure` |
| `records.build_group_cross_moment_states_int@1.0.0` | `rows`: `records` | `records` | `pure` |
| `records.build_group_histogram_states_int@1.0.0` | `edges`: `array`, `rows`: `records` | `object` | `pure` |
| `records.build_group_moment_states_int@1.0.0` | `rows`: `records` | `records` | `pure` |
| `records.build_itemset_inclusion_edges@1.0.0` | `sets`: `records` | `records` | `pure` |
| `records.build_keyed_validity_int@1.0.0` | `end`: `int64`, `events`: `records` | `records` | `pure` |
| `records.build_labeled_sparse_matrix_int@1.0.0` | `columns`: `array`, `entries`: `records`, `rows`: `array` | `object` | `pure` |
| `records.build_nested_record_forest@1.0.0` | `rows`: `records` | `records` | `pure` |
| `records.build_observed_presence_cohorts_int@1.0.0` | `keys`: `array`, `rows`: `records`, `ticks`: `array` | `records` | `pure` |
| `records.build_pairwise_preference_counts_int@1.0.0` | `candidates`: `array`, `rankings`: `records` | `records` | `pure` |
| `records.build_positional_token_index@1.0.0` | `documents`: `records` | `object` | `pure` |
| `records.build_poststratification_weights_int@1.0.0` | `sample`: `records`, `target`: `records` | `records` | `pure` |
| `records.build_resource_tick_slack_int@1.0.0` | `slots`: `records`, `uses`: `records` | `records` | `pure` |
| `records.build_scalar_postings@1.0.0` | `field`: `string`, `rows`: `records` | `records` | `pure` |
| `records.build_sequence_prefix_trie@1.0.0` | `sequences`: `records` | `records` | `pure` |
| `records.cartesian_dimensions@1.0.0` | `dimensions`: `records` | `records` | `pure` |
| `records.case_regret_vectors_int@1.0.0` | `cases`: `array`, `higher_is_better`: `bool`, `rows`: `records`, `variants`: `array` | `records` | `pure` |
| `records.certain_possible_conjunctive_answers_maximal_fd_repairs_int@1.0.0` | `constraints`: `records`, `model`: `object`, `present`: `array`, `query`: `object` | `object` | `pure` |
| `records.check_finite_history_linearizability_int@1.0.0` | `initial`: `array`, `model`: `string`, `operations`: `records` | `object` | `pure` |
| `records.classify_integer_rules@1.0.0` | `rows`: `records`, `rules`: `records` | `records` | `pure` |
| `records.classify_interval_pairs_int@1.0.0` | `pairs`: `records` | `records` | `pure` |
| `records.classify_interval_thresholds_int@1.0.0` | `rows`: `records`, `thresholds`: `array` | `records` | `pure` |
| `records.cluster_document_shingles_complete_link_int@1.0.0` | `documents`: `records`, `shingle_size`: `int64`, `threshold_den`: `int64`, `threshold_num`: `int64` | `object` | `pure` |
| `records.coalesce_fields@1.0.0` | `fields`: `array`, `output`: `string`, `rows`: `records`, `source`: `string` | `records` | `pure` |
| `records.coarsen_group_histogram_states_int@1.0.0` | `edges`: `array`, `table`: `object` | `object` | `pure` |
| `records.collect_pointer_objects@1.0.0` | `pointer`: `string`, `rows`: `records`, `skip_null`: `bool` | `records` | `pure` |
| `records.collect_pointer_strings@1.0.0` | `pointer`: `string`, `rows`: `records` | `array` | `pure` |
| `records.compare_document_shingle_jaccard_int@1.0.0` | `documents`: `records`, `shingle_size`: `int64` | `records` | `pure` |
| `records.compare_entity_partitions@1.0.0` | `after`: `records`, `before`: `records` | `records` | `pure` |
| `records.compare_experiment_win_matrix_int@1.0.0` | `cases`: `array`, `higher_is_better`: `bool`, `rows`: `records`, `variants`: `array` | `records` | `pure` |
| `records.compare_itemset_support_int@1.0.0` | `left`: `records`, `queries`: `array`, `right`: `records` | `records` | `pure` |
| `records.compare_keyed_linear_curves_int@1.0.0` | `left`: `records`, `right`: `records`, `windows`: `records` | `records` | `pure` |
| `records.compare_keyed_rectangle_coverage_int@1.0.0` | `left`: `records`, `right`: `records` | `records` | `pure` |
| `records.compare_multilabel_prediction_rows_int@1.0.0` | `rows`: `records`, `vocabulary`: `array` | `records` | `pure` |
| `records.compare_trace_service_overlap_int@1.0.0` | `spans`: `records` | `records` | `pure` |
| `records.compare_unordered_labeled_subtree_inventory_int@1.0.0` | `first`: `records`, `second`: `records` | `records` | `pure` |
| `records.compare_version_vector_pairs_int@1.0.0` | `pairs`: `records` | `records` | `pure` |
| `records.compare_weighted_category_balance_int@1.0.0` | `left`: `records`, `right`: `records` | `records` | `pure` |
| `records.compose_ordinal_lineage@1.0.0` | `first`: `records`, `middle_count`: `int64`, `second`: `records`, `source_count`: `int64`, `target_count`: `int64` | `records` | `pure` |
| `records.compress_equal_runs@1.0.0` | `rows`: `records` | `records` | `pure` |
| `records.compute_attribute_closure@1.0.0` | `fields`: `array`, `rules`: `records`, `seed`: `array` | `array` | `pure` |
| `records.compute_itemset_closures@1.0.0` | `queries`: `array`, `transactions`: `records` | `records` | `pure` |
| `records.compute_preference_majority_components_int@1.0.0` | `candidates`: `array`, `rankings`: `records` | `records` | `pure` |
| `records.compute_preference_strong_paths_int@1.0.0` | `candidates`: `array`, `rankings`: `records` | `records` | `pure` |
| `records.compute_ranked_preference_pairwise_agreement_int@1.0.0` | `candidates`: `array`, `pairs`: `records` | `records` | `pure` |
| `records.compute_weighted_effective_sample_size_int@1.0.0` | `rows`: `records` | `records` | `pure` |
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
| `records.decompose_binary_relation@1.0.0` | `left_fields`: `array`, `right_fields`: `array`, `rows`: `records` | `object` | `pure` |
| `records.decompose_stratum_group_mean_gap_int@1.0.0` | `left`: `records`, `right`: `records` | `object` | `pure` |
| `records.dense_rank_by@1.0.0` | `order`: `records`, `rows`: `records` | `records` | `pure` |
| `records.derive_declared_binary_relation_closure@1.0.0` | `rules`: `records`, `triples`: `records` | `object` | `pure` |
| `records.diff_membership_sets@1.0.0` | `after`: `records`, `before`: `records` | `records` | `pure` |
| `records.difference_by@1.0.0` | `exclude`: `records`, `key`: `string`, `rows`: `records` | `records` | `pure` |
| `records.discover_group_ngrams@1.0.0` | `sequences`: `records`, `width`: `int64` | `records` | `pure` |
| `records.discover_group_precedence_pairs@1.0.0` | `max_distance`: `int64`, `sequences`: `records` | `records` | `pure` |
| `records.discover_minimal_determinants@1.0.0` | `fields`: `array`, `rows`: `records`, `target`: `string` | `records` | `pure` |
| `records.discover_minimal_keys@1.0.0` | `fields`: `array`, `rows`: `records` | `records` | `pure` |
| `records.divide_interval_bounds_int@1.0.0` | `pairs`: `records` | `records` | `pure` |
| `records.drop_columns@1.0.0` | `columns`: `array`, `missing`: `string`, `rows`: `records` | `records` | `pure` |
| `records.encode_categories@1.0.0` | `categories`: `array`, `field`: `string`, `rows`: `records` | `records` | `pure` |
| `records.encode_compound_keys@1.0.0` | `fields`: `array`, `kinds`: `array`, `rows`: `records` | `array` | `pure` |
| `records.encode_grouped_integer_deltas_int@1.0.0` | `rows`: `records` | `records` | `pure` |
| `records.enumerate_frequent_itemsets_int@1.0.0` | `max_size`: `int64`, `min_support`: `int64`, `transactions`: `records` | `records` | `pure` |
| `records.enumerate_group_windows@1.0.0` | `group_field`: `string`, `rows`: `records`, `stride`: `int64`, `width`: `int64` | `records` | `pure` |
| `records.enumerate_minimal_positive_join_provenance_int@1.0.0` | `projected`: `array`, `relations`: `array` | `object` | `pure` |
| `records.enumerate_minimal_relation_fact_supports@1.0.0` | `rules`: `records`, `target`: `object`, `triples`: `records` | `object` | `pure` |
| `records.enumerate_row_windows@1.0.0` | `rows`: `records`, `stride`: `int64`, `width`: `int64` | `records` | `pure` |
| `records.evaluate_declared_provenance_polynomial_int@1.0.0` | `nodes`: `records`, `variables`: `int64` | `object` | `pure` |
| `records.evaluate_itemset_association_rules_int@1.0.0` | `rules`: `records`, `transactions`: `records` | `records` | `pure` |
| `records.evaluate_keyed_linear_curves_int@1.0.0` | `knots`: `records`, `queries`: `records` | `records` | `pure` |
| `records.evaluate_partial_boolean_term_query@1.0.0` | `documents`: `records`, `query`: `object` | `object` | `pure` |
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
| `records.find_conjunctive_pattern_homomorphism@1.0.0` | `source`: `records`, `target`: `records` | `object` | `pure` |
| `records.find_deletion_minimal_relation_inconsistency_core@1.0.0` | `forbidden`: `records`, `rules`: `records`, `triples`: `records` | `object` | `pure` |
| `records.find_document_shared_contiguous_passage_int@1.0.0` | `documents`: `records` | `records` | `pure` |
| `records.find_joint_resource_tick_windows_int@1.0.0` | `needs`: `records`, `slots`: `records` | `records` | `pure` |
| `records.find_shortest_corpus_unique_token_anchors@1.0.0` | `documents`: `records`, `max_length`: `int64` | `object` | `pure` |
| `records.find_trace_sibling_overlaps_int@1.0.0` | `spans`: `records` | `records` | `pure` |
| `records.find_version_vector_delivery_gaps_int@1.0.0` | `events`: `records`, `frontier`: `object` | `records` | `pure` |
| `records.fingerprint_selected_fields@1.0.0` | `fields`: `array`, `rows`: `records` | `records` | `pure` |
| `records.finite_positive_query_tuple_contingency_int@1.0.0` | `answer`: `array`, `model`: `object`, `present`: `array`, `query`: `object`, `target_tuple`: `int64` | `object` | `pure` |
| `records.fit_empirical_cdf_table_int@1.0.0` | `field`: `string`, `rows`: `records` | `object` | `pure` |
| `records.flatten_nested_record_forest@1.0.0` | `forest`: `records` | `records` | `pure` |
| `records.flatten_rectangular_tensor_field_int@1.0.0` | `field`: `string`, `rows`: `records`, `shape`: `array` | `records` | `pure` |
| `records.fold_grouped_state_machine@1.0.0` | `initial`: `string`, `rows`: `records`, `transitions`: `records` | `records` | `pure` |
| `records.forward_fill_grouped@1.0.0` | `field`: `string`, `group`: `string`, `rows`: `records` | `records` | `pure` |
| `records.from_sparse_columns@1.0.0` | `table`: `object` | `records` | `pure` |
| `records.full_join_keyed_interval_timelines_int@1.0.0` | `left`: `records`, `right`: `records` | `records` | `pure` |
| `records.fuse_partial_reciprocal_ranks_int@1.0.0` | `rank_constant`: `int64`, `rankings`: `records` | `records` | `pure` |
| `records.gather_ordinal_plan@1.0.0` | `ordinals`: `array`, `rows`: `records` | `records` | `pure` |
| `records.generate_compound_block_candidates@1.0.0` | `left`: `records`, `passes`: `records`, `right`: `records` | `records` | `pure` |
| `records.group_array_category_counts@1.0.0` | `array_field`: `string`, `group_field`: `string`, `rows`: `records` | `records` | `pure` |
| `records.group_coalesce_intervals_int@1.0.0` | `intervals`: `records` | `records` | `pure` |
| `records.group_count@1.0.0` | `key`: `string`, `rows`: `records` | `object` | `pure` |
| `records.group_count_compound@1.0.0` | `keys`: `array`, `rows`: `records` | `records` | `pure` |
| `records.group_cumulative_shares_int@1.0.0` | `rows`: `records` | `records` | `pure` |
| `records.group_declared_reproducibility_run_receipts@1.0.0` | `receipts`: `records` | `object` | `pure` |
| `records.group_distinct_count@1.0.0` | `field`: `string`, `group`: `string`, `rows`: `records` | `records` | `pure` |
| `records.group_field_presence_patterns@1.0.0` | `fields`: `array`, `group_field`: `string`, `rows`: `records` | `records` | `pure` |
| `records.group_first_last_change_int@1.0.0` | `rows`: `records` | `records` | `pure` |
| `records.group_frequency_table@1.0.0` | `category_field`: `string`, `group_field`: `string`, `rows`: `records` | `records` | `pure` |
| `records.group_hysteresis_int@1.0.0` | `group_field`: `string`, `high`: `int64`, `initial`: `bool`, `low`: `int64`, `rows`: `records`, `value_field`: `string` | `records` | `pure` |
| `records.group_interval_dominance_pairs_int@1.0.0` | `rows`: `records` | `records` | `pure` |
| `records.group_interval_integral_int@1.0.0` | `rows`: `records` | `records` | `pure` |
| `records.group_interval_rank_bounds_int@1.0.0` | `rows`: `records` | `records` | `pure` |
| `records.group_lag@1.0.0` | `field`: `string`, `key`: `string`, `offset`: `int64`, `output`: `string`, `rows`: `records` | `records` | `pure` |
| `records.group_materialize_value_runs@1.0.0` | `group_field`: `string`, `rows`: `records`, `value_field`: `string` | `records` | `pure` |
| `records.group_multiclass_class_calibration_int@1.0.0` | `cuts`: `array`, `rows`: `records`, `vocabulary`: `array` | `records` | `pure` |
| `records.group_multiclass_pairwise_probability_margins_int@1.0.0` | `rows`: `records`, `vocabulary`: `array` | `records` | `pure` |
| `records.group_multiclass_top_confidence_calibration_int@1.0.0` | `cuts`: `array`, `rows`: `records`, `vocabulary`: `array` | `records` | `pure` |
| `records.group_multilabel_cardinality_profiles_int@1.0.0` | `rows`: `records`, `vocabulary`: `array` | `records` | `pure` |
| `records.group_multilabel_confusion_counts_int@1.0.0` | `rows`: `records`, `vocabulary`: `array` | `records` | `pure` |
| `records.group_multilabel_error_patterns_int@1.0.0` | `rows`: `records`, `vocabulary`: `array` | `records` | `pure` |
| `records.group_multilabel_pair_cooccurrence_int@1.0.0` | `rows`: `records`, `vocabulary`: `array` | `records` | `pure` |
| `records.group_pairwise_deltas_int@1.0.0` | `rows`: `records` | `records` | `pure` |
| `records.group_percentile_int@1.0.0` | `field`: `string`, `key`: `string`, `percentile`: `int64`, `rows`: `records` | `records` | `pure` |
| `records.group_rank_intervals_int@1.0.0` | `rows`: `records` | `records` | `pure` |
| `records.group_ratio_of_sums_int@1.0.0` | `rows`: `records` | `records` | `pure` |
| `records.group_rectangle_depth_area_int@1.0.0` | `rectangles`: `records` | `records` | `pure` |
| `records.group_rolling_change_count@1.0.0` | `group_field`: `string`, `rows`: `records`, `value_field`: `string`, `width`: `int64` | `records` | `pure` |
| `records.group_rolling_distinct_count@1.0.0` | `group_field`: `string`, `rows`: `records`, `value_field`: `string`, `width`: `int64` | `records` | `pure` |
| `records.group_rolling_extrema_int@1.0.0` | `group_field`: `string`, `rows`: `records`, `value_field`: `string`, `width`: `int64` | `records` | `pure` |
| `records.group_rolling_sum_int@1.0.0` | `key`: `string`, `output`: `string`, `rows`: `records`, `value`: `string`, `window`: `int64` | `records` | `pure` |
| `records.group_rows@1.0.0` | `field`: `string`, `rows`: `records` | `object` | `pure` |
| `records.group_running_distinct@1.0.0` | `rows`: `records` | `records` | `pure` |
| `records.group_running_sum_int@1.0.0` | `key`: `string`, `output`: `string`, `rows`: `records`, `value`: `string` | `records` | `pure` |
| `records.group_sampled_state_observation_coverage_int@1.0.0` | `rows`: `records`, `windows`: `records` | `records` | `pure` |
| `records.group_sampled_state_pair_gap_bounds_int@1.0.0` | `rows`: `records` | `records` | `pure` |
| `records.group_source_field_admissibility_counts_int@1.0.0` | `keys`: `array`, `rows`: `records`, `rules`: `records` | `records` | `pure` |
| `records.group_source_freshness_int@1.0.0` | `cutoff`: `int64`, `keys`: `array`, `max_age`: `int64`, `rows`: `records`, `sources`: `array` | `records` | `pure` |
| `records.group_source_pair_capture_agreement_int@1.0.0` | `rows`: `records` | `records` | `pure` |
| `records.group_stats_int@1.0.0` | `field`: `string`, `key`: `string`, `rows`: `records` | `records` | `pure` |
| `records.group_temporal_value_exposures_int@1.0.0` | `end`: `int64`, `max_age`: `int64`, `rows`: `records` | `records` | `pure` |
| `records.group_time_weighted_categories_int@1.0.0` | `intervals`: `records` | `records` | `pure` |
| `records.group_trace_operation_profiles_int@1.0.0` | `spans`: `records` | `records` | `pure` |
| `records.group_trace_service_edge_profiles_int@1.0.0` | `spans`: `records` | `records` | `pure` |
| `records.group_trace_service_occupancy_int@1.0.0` | `spans`: `records` | `records` | `pure` |
| `records.group_transition_matrix@1.0.0` | `group_field`: `string`, `rows`: `records`, `value_field`: `string` | `records` | `pure` |
| `records.group_value_shares_int@1.0.0` | `rows`: `records` | `records` | `pure` |
| `records.group_value_transition_pairs@1.0.0` | `group_field`: `string`, `rows`: `records`, `value_field`: `string` | `records` | `pure` |
| `records.group_weighted_mean_int@1.0.0` | `key`: `string`, `rows`: `records`, `value`: `string`, `weight`: `string` | `records` | `pure` |
| `records.histogram_int@1.0.0` | `edges`: `array`, `field`: `string`, `rows`: `records` | `object` | `pure` |
| `records.incremental_bag_group_extrema_delta_int@1.0.0` | `base`: `records`, `delta`: `records`, `group_field`: `string`, `value_field`: `string` | `object` | `pure` |
| `records.incremental_bag_inner_join_delta_int@1.0.0` | `left`: `records`, `left_delta`: `records`, `left_key`: `string`, `right`: `records`, `right_delta`: `records`, `right_key`: `string` | `object` | `pure` |
| `records.incremental_bag_left_outer_join_delta_int@1.0.0` | `left`: `records`, `left_delta`: `records`, `left_key`: `string`, `right`: `records`, `right_delta`: `records`, `right_key`: `string` | `object` | `pure` |
| `records.incremental_bag_top_k_membership_int@1.0.0` | `base`: `records`, `delta`: `records`, `k`: `int64`, `score_field`: `string` | `object` | `pure` |
| `records.incremental_distinct_projection_support_int@1.0.0` | `base`: `records`, `delta`: `records`, `fields`: `array` | `object` | `pure` |
| `records.index_record_tree_preorder@1.0.0` | `rows`: `records` | `records` | `pure` |
| `records.integrate_keyed_linear_curves_int@1.0.0` | `knots`: `records`, `windows`: `records` | `records` | `pure` |
| `records.interleave_batches@1.0.0` | `batches`: `records` | `records` | `pure` |
| `records.interpolate_missing_group_values_int@1.0.0` | `rows`: `records` | `records` | `pure` |
| `records.intersect_keyed_rectangles_int@1.0.0` | `left`: `records`, `right`: `records` | `records` | `pure` |
| `records.invert_checked_field_patches@1.0.0` | `key_field`: `string`, `patches`: `records` | `records` | `pure` |
| `records.invert_monotone_keyed_linear_curves_int@1.0.0` | `knots`: `records`, `queries`: `records` | `records` | `pure` |
| `records.join@1.0.0` | `key`: `string`, `right`: `records`, `rows`: `records` | `records` | `pure` |
| `records.join_anti@1.0.0` | `left`: `records`, `left_keys`: `array`, `right`: `records`, `right_keys`: `array` | `records` | `pure` |
| `records.join_asof@1.0.0` | `left`: `records`, `left_time`: `string`, `right`: `records`, `right_time`: `string`, `tolerance`: `int64` | `records` | `pure` |
| `records.join_asof_keyed@1.0.0` | `left`: `records`, `left_key`: `string`, `left_tick`: `string`, `max_age`: `int64`, `right`: `records`, `right_key`: `string`, `right_tick`: `string` | `records` | `pure` |
| `records.join_conjunctive_relation_patterns@1.0.0` | `patterns`: `records`, `triples`: `records` | `object` | `pure` |
| `records.join_full@1.0.0` | `left`: `records`, `left_keys`: `array`, `right`: `records`, `right_keys`: `array` | `records` | `pure` |
| `records.join_inner@1.0.0` | `left`: `records`, `left_keys`: `array`, `right`: `records`, `right_keys`: `array` | `records` | `pure` |
| `records.join_known_asof_keyed@1.0.0` | `left`: `records`, `left_decision`: `string`, `left_key`: `string`, `max_age`: `int64`, `right`: `records`, `right_available`: `string`, `right_key`: `string`, `right_observed`: `string` | `records` | `pure` |
| `records.join_left@1.0.0` | `left`: `records`, `left_keys`: `array`, `right`: `records`, `right_keys`: `array` | `records` | `pure` |
| `records.join_nearest_keyed_int@1.0.0` | `left`: `records`, `right`: `records`, `tolerance`: `int64` | `records` | `pure` |
| `records.join_ordered_labeled_relation_paths@1.0.0` | `path`: `records`, `starts`: `array`, `triples`: `records` | `object` | `pure` |
| `records.join_semi@1.0.0` | `left`: `records`, `left_keys`: `array`, `right`: `records`, `right_keys`: `array` | `records` | `pure` |
| `records.keyed_linear_curve_slopes_int@1.0.0` | `knots`: `records` | `records` | `pure` |
| `records.keyed_linear_curve_window_extrema_int@1.0.0` | `knots`: `records`, `windows`: `records` | `records` | `pure` |
| `records.keyed_numeric_change_vectors_int@1.0.0` | `after`: `records`, `before`: `records`, `fields`: `array`, `key_field`: `string` | `records` | `pure` |
| `records.keyed_observation_value_ages_int@1.0.0` | `rows`: `records` | `records` | `pure` |
| `records.latest_by@1.0.0` | `key`: `string`, `revision`: `string`, `rows`: `records` | `records` | `pure` |
| `records.locate_disjoint_group_patterns@1.0.0` | `pattern`: `array`, `sequences`: `records` | `records` | `pure` |
| `records.map_value_aliases@1.0.0` | `aliases`: `records`, `field`: `string`, `missing`: `string`, `output`: `string`, `rows`: `records` | `records` | `pure` |
| `records.match_compound_reference_ordinals@1.0.0` | `child_fields`: `array`, `children`: `records`, `parent_fields`: `array`, `parents`: `records` | `records` | `pure` |
| `records.match_grouped_scalar_patterns@1.0.0` | `group_field`: `string`, `pattern`: `array`, `rows`: `records`, `value_field`: `string` | `records` | `pure` |
| `records.match_keyed_interval_containment_int@1.0.0` | `children`: `records`, `parents`: `records` | `records` | `pure` |
| `records.match_keyed_interval_overlaps_int@1.0.0` | `left`: `records`, `right`: `records` | `records` | `pure` |
| `records.match_keyed_rectangle_points_int@1.0.0` | `points`: `records`, `rectangles`: `records` | `records` | `pure` |
| `records.match_keyed_timed_event_patterns_int@1.0.0` | `max_gap`: `int64`, `max_span`: `int64`, `pattern`: `array`, `rows`: `records` | `records` | `pure` |
| `records.match_keyed_validity_int@1.0.0` | `events`: `records`, `intervals`: `records`, `key_kinds`: `array` | `records` | `pure` |
| `records.match_lifecycle_ids_int@1.0.0` | `ends`: `records`, `starts`: `records` | `records` | `pure` |
| `records.match_mutual_best_pairs_int@1.0.0` | `pairs`: `records` | `records` | `pure` |
| `records.match_ordered_quantities_int@1.0.0` | `demand`: `records`, `supply`: `records` | `object` | `pure` |
| `records.match_scalar_templates@1.0.0` | `rows`: `records`, `templates`: `records` | `records` | `pure` |
| `records.match_sequence_prefix_trie@1.0.0` | `queries`: `array`, `trie`: `records` | `records` | `pure` |
| `records.match_tag_sets@1.0.0` | `denominator`: `int64`, `left`: `records`, `numerator`: `int64`, `right`: `records` | `records` | `pure` |
| `records.match_weighted_field_evidence@1.0.0` | `fields`: `records`, `left`: `records`, `min_weight`: `int64`, `right`: `records` | `records` | `pure` |
| `records.match_weighted_numeric_neighbors_int@1.0.0` | `fields`: `records`, `left`: `records`, `limit`: `int64`, `right`: `records` | `records` | `pure` |
| `records.materialize_entity_field_evidence@1.0.0` | `entities`: `records`, `fields`: `array`, `id_field`: `string`, `rows`: `records` | `records` | `pure` |
| `records.materialize_experiment_grid_int@1.0.0` | `cases`: `array`, `rows`: `records`, `variants`: `array` | `records` | `pure` |
| `records.materialize_group_fold_split@1.0.0` | `assignments`: `records`, `group_field`: `string`, `holdout_fold`: `int64`, `rows`: `records` | `object` | `pure` |
| `records.materialize_keyed_rectangle_cells_int@1.0.0` | `rectangles`: `records` | `records` | `pure` |
| `records.materialize_labeled_sparse_matrix_int@1.0.0` | `matrix`: `object` | `object` | `pure` |
| `records.materialize_ordinal_alignment@1.0.0` | `left`: `records`, `pairs`: `records`, `right`: `records` | `records` | `pure` |
| `records.materialize_pairwise_complete_samples_int@1.0.0` | `pairs`: `records`, `rows`: `records` | `records` | `pure` |
| `records.materialize_record_tree_paths@1.0.0` | `rows`: `records` | `records` | `pure` |
| `records.materialize_sequence_grid_int@1.0.0` | `first`: `int64`, `last`: `int64`, `rows`: `records` | `records` | `pure` |
| `records.materialize_snapshot_presence_int@1.0.0` | `keys`: `array`, `observed`: `records`, `snapshots`: `records` | `records` | `pure` |
| `records.materialize_sparse_indicator_features@1.0.0` | `features`: `records`, `rows`: `records` | `object` | `pure` |
| `records.materialize_trace_leaf_paths_int@1.0.0` | `spans`: `records` | `records` | `pure` |
| `records.max_int@1.0.0` | `field`: `string`, `rows`: `records` | `int64` | `pure` |
| `records.maximal_common_revision_ancestors_int@1.0.0` | `heads`: `array`, `parents`: `array` | `object` | `pure` |
| `records.maximum_budgeted_source_family_evidence_coverage_int@1.0.0` | `budget`: `int64`, `candidates`: `records`, `requirements`: `records` | `object` | `pure` |
| `records.maximum_weight_multisource_identity_partition_int@1.0.0` | `cannot_link`: `records`, `pairs`: `records`, `sources`: `array` | `object` | `pure` |
| `records.mean_int@1.0.0` | `field`: `string`, `rows`: `records` | `int64` | `pure` |
| `records.median_int@1.0.0` | `field`: `string`, `rows`: `records` | `int64` | `pure` |
| `records.merge_group_distinct_states@1.0.0` | `states`: `records` | `records` | `pure` |
| `records.merge_group_frequency_tables_int@1.0.0` | `rows`: `records` | `records` | `pure` |
| `records.merge_group_histogram_states_int@1.0.0` | `tables`: `array` | `object` | `pure` |
| `records.merge_group_moment_states_int@1.0.0` | `states`: `records` | `records` | `pure` |
| `records.merge_labeled_sparse_matrix_tiles_int@1.0.0` | `columns`: `array`, `rows`: `array`, `tiles`: `array` | `object` | `pure` |
| `records.merge_observed_remove_set_states_int@1.0.0` | `states`: `records` | `object` | `pure` |
| `records.merge_pn_counter_states_int@1.0.0` | `states`: `records` | `object` | `pure` |
| `records.merge_sorted_runs_int@1.0.0` | `field`: `string`, `runs`: `array` | `records` | `pure` |
| `records.merge_sparse_column_tables@1.0.0` | `tables`: `array` | `object` | `pure` |
| `records.merge_sparse_fragments@1.0.0` | `rows`: `records` | `records` | `pure` |
| `records.merge_three_way@1.0.0` | `base`: `records`, `key`: `string`, `left`: `records`, `right`: `records` | `object` | `pure` |
| `records.merge_version_vectors_int@1.0.0` | `vectors`: `array` | `object` | `pure` |
| `records.migrate_stable_field_id_rows@1.0.0` | `reader`: `records`, `rows`: `records`, `writer`: `records` | `object` | `pure` |
| `records.min_int@1.0.0` | `field`: `string`, `rows`: `records` | `int64` | `pure` |
| `records.minimal_missing_conjunctive_answer_tuple_supports_int@1.0.0` | `answer`: `array`, `model`: `object`, `present`: `array`, `query`: `object` | `object` | `pure` |
| `records.minimize_functional_dependency_cover@1.0.0` | `fields`: `array`, `rules`: `records` | `records` | `pure` |
| `records.minimum_cost_fd_inclusion_tuple_repair_int@1.0.0` | `constraints`: `records`, `costs`: `array`, `model`: `object`, `present`: `array` | `object` | `pure` |
| `records.minimum_cost_temporal_track_cover_int@1.0.0` | `links`: `records`, `nodes`: `records` | `object` | `pure` |
| `records.minimum_relation_fact_deletion_repair@1.0.0` | `forbidden`: `records`, `rules`: `records`, `triples`: `records` | `object` | `pure` |
| `records.minimum_weight_identity_constraint_deletion_int@1.0.0` | `evidence`: `records`, `node_count`: `int64` | `object` | `pure` |
| `records.model_retained_block_copy_on_write@1.0.0` | `slot_count`: `int64`, `versions`: `records` | `object` | `pure` |
| `records.multiply_interval_bounds_int@1.0.0` | `pairs`: `records` | `records` | `pure` |
| `records.multiply_labeled_sparse_matrices_int@1.0.0` | `left`: `object`, `right`: `object` | `object` | `pure` |
| `records.multiset_diff@1.0.0` | `after`: `records`, `before`: `records` | `records` | `pure` |
| `records.nest_children_by_key@1.0.0` | `child_key`: `string`, `children`: `records`, `parent_key`: `string`, `parents`: `records` | `object` | `pure` |
| `records.observation_history@1.0.0` | `reports`: `records`, `subjects`: `records` | `records` | `pure` |
| `records.observation_revision_history_int@1.0.0` | `cutoff`: `int64`, `rows`: `records` | `records` | `pure` |
| `records.optimal_weighted_bipartite_link_support_int@1.0.0` | `edges`: `records`, `left_count`: `int64`, `right_count`: `int64` | `object` | `pure` |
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
| `records.plan_causal_delivery_batches_int@1.0.0` | `events`: `records`, `frontier`: `object` | `object` | `pure` |
| `records.plan_consistent_ring_reassignment_int@1.0.0` | `modulus`: `int64`, `new`: `records`, `old`: `records`, `replicas`: `int64` | `object` | `pure` |
| `records.plan_divisible_resource_tick_work_int@1.0.0` | `requests`: `records`, `slots`: `records` | `records` | `pure` |
| `records.plan_keyed_rank_reorder@1.0.0` | `after`: `array`, `before`: `array` | `object` | `pure` |
| `records.plan_ordered_resource_tick_requests_int@1.0.0` | `requests`: `records`, `slots`: `records` | `records` | `pure` |
| `records.pointer_presence@1.0.0` | `columns`: `object`, `rows`: `records` | `records` | `pure` |
| `records.profile_functional_dependencies@1.0.0` | `dependents`: `array`, `determinants`: `array`, `rows`: `records` | `records` | `pure` |
| `records.profile_group_context_continuations@1.0.0` | `pattern`: `array`, `sequences`: `records` | `object` | `pure` |
| `records.project@1.0.0` | `columns`: `array`, `rows`: `records` | `records` | `pure` |
| `records.project_mapping@1.0.0` | `columns`: `object`, `rows`: `records` | `records` | `pure` |
| `records.project_multiclass_actual_rank_bounds_int@1.0.0` | `rows`: `records`, `vocabulary`: `array` | `records` | `pure` |
| `records.project_multiclass_probability_decisions_int@1.0.0` | `rows`: `records`, `vocabulary`: `array` | `records` | `pure` |
| `records.project_partition_nearest_label_evidence_int@1.0.0` | `feature_names`: `array`, `partitions`: `array`, `reference_partition`: `string`, `rows`: `records` | `records` | `pure` |
| `records.project_pointers@1.0.0` | `columns`: `object`, `missing`: `string`, `rows`: `records` | `records` | `pure` |
| `records.project_sampled_state_at_cutoff_int@1.0.0` | `queries`: `records`, `rows`: `records` | `records` | `pure` |
| `records.project_sampled_state_run_bounds_int@1.0.0` | `rows`: `records` | `records` | `pure` |
| `records.project_sampled_state_transition_brackets_int@1.0.0` | `rows`: `records` | `records` | `pure` |
| `records.project_source_conflict_capture_runs_int@1.0.0` | `rows`: `records` | `records` | `pure` |
| `records.project_source_field_fallback_paths@1.0.0` | `keys`: `array`, `rows`: `records`, `rules`: `records` | `records` | `pure` |
| `records.project_source_transition_pair_overlaps_int@1.0.0` | `rows`: `records` | `records` | `pure` |
| `records.propagate_declared_lineage_mass_int@1.0.0` | `edges`: `records`, `nodes`: `array`, `sources`: `records` | `object` | `pure` |
| `records.propagate_lineage_labels@1.0.0` | `labels`: `array`, `links`: `records`, `target_count`: `int64` | `records` | `pure` |
| `records.prorate_interval_amount_int@1.0.0` | `amount`: `int64`, `boundaries`: `array`, `end`: `int64`, `start`: `int64` | `records` | `pure` |
| `records.purge_overlapping_windows_int@1.0.0` | `candidates`: `records`, `holdout`: `records` | `object` | `pure` |
| `records.query_exact_phrase_positions@1.0.0` | `index`: `object`, `query`: `array` | `records` | `pure` |
| `records.query_ordered_slop_phrase_alignments_int@1.0.0` | `documents`: `records`, `max_slop`: `int64`, `query`: `array` | `object` | `pure` |
| `records.query_ordered_token_minimum_windows@1.0.0` | `index`: `object`, `query`: `array` | `records` | `pure` |
| `records.query_posting_quorum@1.0.0` | `postings`: `array`, `quorum`: `int64`, `universe_count`: `int64` | `records` | `pure` |
| `records.query_unordered_token_minimum_windows@1.0.0` | `index`: `object`, `query`: `array` | `records` | `pure` |
| `records.range_join_int@1.0.0` | `points`: `records`, `ranges`: `records` | `records` | `pure` |
| `records.rank_bm25_explicit_idf_int@1.0.0` | `b_den`: `int64`, `b_num`: `int64`, `index`: `object`, `k1_den`: `int64`, `k1_num`: `int64`, `weights`: `records` | `records` | `pure` |
| `records.rank_bm25f_explicit_field_idf_int@1.0.0` | `documents`: `records`, `fields`: `records`, `k1_den`: `int64`, `k1_num`: `int64`, `weights`: `records` | `object` | `pure` |
| `records.rank_dirichlet_query_likelihood_int@1.0.0` | `documents`: `records`, `mu`: `int64`, `query`: `array` | `object` | `pure` |
| `records.rank_tag_overlap@1.0.0` | `limit`: `int64`, `query`: `array`, `rows`: `records` | `records` | `pure` |
| `records.reassemble_interval_pieces_int@1.0.0` | `pieces`: `records` | `records` | `pure` |
| `records.reassemble_parallel_arrays@1.0.0` | `fields`: `array`, `row_count`: `int64`, `rows`: `records` | `records` | `pure` |
| `records.rebase_group_values_int@1.0.0` | `baselines`: `records`, `rows`: `records` | `records` | `pure` |
| `records.reconcile_group_totals_int@1.0.0` | `left`: `records`, `right`: `records` | `records` | `pure` |
| `records.reconcile_numeric_bounds_by_key_int@1.0.0` | `rows`: `records` | `records` | `pure` |
| `records.reduce_acyclic_join_tree_semijoins_int@1.0.0` | `parents`: `array`, `relations`: `array` | `object` | `pure` |
| `records.rename_field@1.0.0` | `from`: `string`, `rows`: `records`, `to`: `string` | `records` | `pure` |
| `records.rename_fields_simultaneous@1.0.0` | `mappings`: `records`, `rows`: `records` | `records` | `pure` |
| `records.replay_event_time_session_merges_int@1.0.0` | `allowed_lateness`: `int64`, `events`: `records`, `gap`: `int64` | `object` | `pure` |
| `records.replay_event_time_tumbling_windows_int@1.0.0` | `allowed_lateness`: `int64`, `events`: `records`, `origin`: `int64`, `width`: `int64` | `object` | `pure` |
| `records.replay_fefo_expiring_stock_int@1.0.0` | `demands`: `records`, `horizon`: `int64`, `lots`: `records` | `object` | `pure` |
| `records.replay_vector_clock_events_int@1.0.0` | `events`: `records` | `records` | `pure` |
| `records.replay_versioned_before_image_transactions_int@1.0.0` | `base`: `records`, `transactions`: `records` | `object` | `pure` |
| `records.rerank_maximal_marginal_relevance_int@1.0.0` | `count`: `int64`, `documents`: `records`, `lambda_den`: `int64`, `lambda_num`: `int64`, `relevance`: `records` | `object` | `pure` |
| `records.resolve_alias_chains@1.0.0` | `aliases`: `records` | `records` | `pure` |
| `records.resolve_constrained_entity_links@1.0.0` | `cannot_link`: `records`, `edges`: `records`, `nodes`: `records` | `object` | `pure` |
| `records.resolve_fields_by_source@1.0.0` | `rows`: `records`, `rules`: `records` | `records` | `pure` |
| `records.resolve_weighted_scalar_votes@1.0.0` | `min_weight`: `int64`, `rows`: `records`, `weights`: `records` | `records` | `pure` |
| `records.restore_nested_object_columns@1.0.0` | `data`: `object` | `records` | `pure` |
| `records.rewrite_declared_entity_equivalence_triples@1.0.0` | `different`: `records`, `equal`: `records`, `triples`: `records` | `object` | `pure` |
| `records.rollup_grouping_sets_int@1.0.0` | `groupings`: `array`, `rows`: `records`, `value_field`: `string` | `records` | `pure` |
| `records.scatter_by_ordinal@1.0.0` | `rows`: `records`, `size`: `int64` | `records` | `pure` |
| `records.scoped_presence@1.0.0` | `before`: `records`, `coverage`: `records`, `key_field`: `string`, `observed`: `records`, `scope_field`: `string` | `records` | `pure` |
| `records.score_candidate_field_evidence_int@1.0.0` | `left`: `records`, `pairs`: `records`, `right`: `records`, `rules`: `records` | `records` | `pure` |
| `records.score_explicit_linear_models_int@1.0.0` | `models`: `records`, `rows`: `records` | `records` | `pure` |
| `records.select_causally_maximal_versions_int@1.0.0` | `rows`: `records` | `records` | `pure` |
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
| `records.standardize_stratum_group_means_int@1.0.0` | `rows`: `records`, `target`: `records` | `records` | `pure` |
| `records.subtract_keyed_intervals_int@1.0.0` | `blockers`: `records`, `candidates`: `records` | `records` | `pure` |
| `records.subtract_keyed_rectangles_int@1.0.0` | `cutters`: `records`, `subjects`: `records` | `records` | `pure` |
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
| `research.combinatorial_purged_group_fold_plan_int@1.0.0` | `embargo`: `int64`, `groups`: `int64`, `rows`: `records`, `test_groups`: `int64` | `object` | `pure` |
| `review.mr_policy_decide@1.0.0` | `current`: `object`, `event`: `object`, `prior`: `object`, `rule`: `object` | `object` | `pure` |
| `review.mr_reference@1.0.0` | `links`: `array`, `origin`: `string` | `object` | `pure` |
| `rss.decode@1.0.0` | `source`: `string`, `text`: `string` | `records` | `pure` |
| `schema.audit_fd_dependency_preservation@1.0.0` | `components`: `array`, `fields`: `array`, `rules`: `records` | `object` | `pure` |
| `schema.audit_lossless_fd_decomposition@1.0.0` | `components`: `array`, `fields`: `array`, `rules`: `records` | `object` | `pure` |
| `schema.audit_normal_forms_fd@1.0.0` | `fields`: `array`, `rules`: `records` | `object` | `pure` |
| `schema.audit_stable_field_id_compatibility@1.0.0` | `new`: `records`, `old`: `records` | `object` | `pure` |
| `schema.bounded_restricted_inclusion_fd_chase_int@1.0.0` | `arities`: `array`, `constraints`: `records`, `facts`: `records`, `max_steps`: `int64` | `object` | `pure` |
| `schema.compare_finite_version_migration_path_outputs_int@1.0.0` | `edges`: `records`, `sizes`: `array`, `source`: `int64`, `target`: `int64` | `object` | `pure` |
| `schema.decompose_bcnf_fd@1.0.0` | `fields`: `array`, `rules`: `records` | `object` | `pure` |
| `schema.enumerate_candidate_keys_fd@1.0.0` | `fields`: `array`, `rules`: `records` | `object` | `pure` |
| `schema.minimum_finite_dependency_implication_counterexample_int@1.0.0` | `conclusion`: `object`, `model`: `object`, `premises`: `records` | `object` | `pure` |
| `schema.project_fd_minimal_determinants@1.0.0` | `fields`: `array`, `rules`: `records`, `selected`: `array` | `records` | `pure` |
| `schema.reduce_gyo_hypergraph_acyclicity@1.0.0` | `edges`: `array` | `object` | `pure` |
| `schema.synthesize_3nf_fd@1.0.0` | `fields`: `array`, `rules`: `records` | `object` | `pure` |
| `science.assemble_nonuniform_cell_centered_diffusion_balance_int@1.0.0` | `boundaries`: `array`, `diffusivity`: `array`, `left`: `array`, `right`: `array`, `source`: `array` | `object` | `pure` |
| `science.assemble_planar_p1_scalar_element_matrices_int@1.0.0` | `diffusivity`: `array`, `mesh`: `object`, `source`: `array` | `object` | `pure` |
| `science.audit_bilinear_quadrilateral_jacobian_orientation_int@1.0.0` | `vertices`: `array` | `object` | `pure` |
| `science.audit_p1_interior_normal_flux_jump_energy_int@1.0.0` | `diffusivity`: `array`, `mesh`: `object`, `values`: `array` | `object` | `pure` |
| `science.audit_stoichiometric_extent_replay_int@1.0.0` | `changes`: `array`, `conservation_vectors`: `array`, `events`: `records`, `initial`: `array` | `records` | `pure` |
| `science.condense_declared_affine_dof_constraints_int@1.0.0` | `equalities`: `array`, `fixed`: `array`, `matrix`: `array`, `rhs`: `array` | `object` | `pure` |
| `science.conservative_graph_diffusion_steps_int@1.0.0` | `capacities`: `array`, `edges`: `records`, `initial`: `array`, `scale`: `int64`, `steps`: `int64` | `records` | `pure` |
| `science.conservative_piecewise_constant_triangle_mesh_remap_int@1.0.0` | `source_mesh`: `object`, `source_values`: `array`, `target_mesh`: `object` | `object` | `pure` |
| `science.construct_nested_planar_p1_prolongation_weights_int@1.0.0` | `coarse_mesh`: `object`, `points`: `array` | `object` | `pure` |
| `science.crank_nicolson_heat_steps_int@1.0.0` | `initial`: `array`, `ratio`: `object`, `steps`: `int64` | `records` | `pure` |
| `science.density_consumer_resource_steps_int@1.0.0` | `capacity`: `int64`, `consumer`: `int64`, `conversion`: `object`, `encounter`: `object`, `growth`: `object`, `mortality`: `object`, `resource`: `int64`, `steps`: `int64` | `records` | `pure` |
| `science.elementary_cellular_ring_steps_int@1.0.0` | `initial`: `array`, `rule`: `int64`, `steps`: `int64` | `object` | `pure` |
| `science.enumerate_finite_reciprocal_lattice_metric_shells_int@1.0.0` | `basis`: `array`, `radius`: `int64` | `object` | `pure` |
| `science.extract_planar_p1_level_set_complex_int@1.0.0` | `level`: `int64`, `mesh`: `object`, `values`: `array` | `object` | `pure` |
| `science.galton_watson_population_pmf_int@1.0.0` | `generations`: `int64`, `initial`: `int64`, `offspring_weights`: `array` | `records` | `pure` |
| `science.harmonic_verlet_steps_int@1.0.0` | `momentum`: `int64`, `position`: `int64`, `step_size`: `object`, `steps`: `int64`, `stiffness`: `object` | `records` | `pure` |
| `science.leslie_age_projection_int@1.0.0` | `fecundity`: `array`, `initial`: `array`, `scale`: `int64`, `steps`: `int64`, `survival`: `array`, `terminal_retains`: `bool` | `records` | `pure` |
| `science.minimum_quadratic_energy_balanced_edge_flux_int@1.0.0` | `balances`: `array`, `edges`: `array` | `object` | `pure` |
| `science.neutral_wright_fisher_mutation_pmf_int@1.0.0` | `generations`: `int64`, `initial_count`: `int64`, `mutation_backward`: `int64`, `mutation_forward`: `int64`, `population`: `int64`, `scale`: `int64` | `records` | `pure` |
| `science.periodic_upwind_transport_steps_int@1.0.0` | `courant`: `object`, `initial`: `array`, `steps`: `int64` | `records` | `pure` |
| `science.recover_p1_patch_gradient_error_indicator_int@1.0.0` | `mesh`: `object`, `values`: `array` | `object` | `pure` |
| `science.refine_marked_planar_triangle_edges_conforming_int@1.0.0` | `marked_edges`: `array`, `mesh`: `object` | `object` | `pure` |
| `science.sir_mass_conserving_steps_int@1.0.0` | `contact`: `object`, `infectious`: `int64`, `removal`: `object`, `removed`: `int64`, `steps`: `int64`, `susceptible`: `int64` | `records` | `pure` |
| `sequence.count_distinct_shared_subsequences_int@1.0.0` | `first`: `array`, `length`: `int64`, `second`: `array` | `object` | `pure` |
| `sequence.global_alignment_int@1.0.0` | `delete_cost`: `int64`, `insert_cost`: `int64`, `left`: `array`, `right`: `array`, `substitute_cost`: `int64` | `object` | `pure` |
| `sequence.local_affine_gap_alignment_int@1.0.0` | `first`: `array`, `gap_extend`: `int64`, `gap_open`: `int64`, `match`: `int64`, `mismatch_penalty`: `int64`, `second`: `array` | `object` | `pure` |
| `sequence.longest_common_subsequence_int@1.0.0` | `left`: `array`, `right`: `array` | `object` | `pure` |
| `sequence.longest_increasing_subsequence_int@1.0.0` | `samples`: `array` | `object` | `pure` |
| `sequence.longest_repeated_nonoverlap_block_int@1.0.0` | `tokens`: `array` | `object` | `pure` |
| `sequence.longest_well_nested_event_block_int@1.0.0` | `events`: `records` | `object` | `pure` |
| `sequence.minimum_cyclic_rotation_int@1.0.0` | `samples`: `array` | `object` | `pure` |
| `sequence.shortest_contiguous_token_superstring_int@1.0.0` | `strings`: `array` | `object` | `pure` |
| `sequence.shortest_three_way_supersequence_int@1.0.0` | `first`: `array`, `second`: `array`, `third`: `array` | `object` | `pure` |
| `signal.error_feedback_scalar_quantization_int@1.0.0` | `initial_error`: `int64`, `maximum`: `int64`, `minimum`: `int64`, `samples`: `array`, `step`: `int64` | `object` | `pure` |
| `signal.finite_convolution_deconvolution_int@1.0.0` | `kernel`: `array`, `observed`: `array` | `object` | `pure` |
| `signal.fir_group_delay_cosine_int@1.0.0` | `coefficients`: `array`, `cosine_denominator`: `int64`, `cosine_numerator`: `int64` | `object` | `pure` |
| `signal.fir_magnitude_squared_cosine_int@1.0.0` | `coefficients`: `array`, `cosine_denominator`: `int64`, `cosine_numerator`: `int64`, `scale`: `int64` | `object` | `pure` |
| `signal.fir_stream_chunk_int@1.0.0` | `coefficients`: `array`, `input_history`: `array`, `samples`: `array`, `scale`: `int64` | `object` | `pure` |
| `signal.forward_backward_fir_reflection_int@1.0.0` | `coefficients`: `array`, `samples`: `array`, `scale`: `int64` | `object` | `pure` |
| `signal.iir_stream_chunk_exact_int@1.0.0` | `denominator`: `array`, `input_history`: `array`, `numerator`: `array`, `output_history`: `array`, `samples`: `array` | `object` | `pure` |
| `signal.lagged_overlap_correlation_squared_int@1.0.0` | `left`: `array`, `max_lag`: `int64`, `right`: `array` | `object` | `pure` |
| `signal.polyphase_rational_resample_int@1.0.0` | `coefficients`: `array`, `down`: `int64`, `phase`: `int64`, `samples`: `array`, `scale`: `int64`, `up`: `int64` | `object` | `pure` |
| `signal.reversible_multilevel_cdf53_lifting_int@1.0.0` | `inverse`: `bool`, `levels`: `int64`, `values`: `array` | `object` | `pure` |
| `signal.wiener_hopf_finite_filter_int@1.0.0` | `autocorrelation`: `array`, `crosscorrelation`: `array`, `target_variance`: `int64` | `object` | `pure` |
| `sitemap.audit_saved_topology@1.0.0` | `documents`: `records`, `root`: `string` | `object` | `pure` |
| `sitemap.compare_observed_lastmod@1.0.0` | `after`: `records`, `before`: `records` | `object` | `pure` |
| `sitemap.decode@1.0.0` | `origin`: `string`, `text`: `string` | `object` | `pure` |
| `source.inventory@1.0.0` | `evidence`: `records`, `manifest`: `string`, `manifest_sha256`: `string`, `policy`: `string` | `object` | `pure` |
| `sql.audit_declared_composite_index_prefix@1.0.0` | `index_fields`: `array`, `predicates`: `records`, `projected`: `array` | `object` | `pure` |
| `sql.compare_null_aware_anti_join_predicates_int@1.0.0` | `left`: `array`, `right`: `array` | `object` | `pure` |
| `sql.evaluate_saved_three_valued_predicate@1.0.0` | `predicate`: `object`, `rows`: `records` | `object` | `pure` |
| `sql.finite_view_determinacy_counterexample_int@1.0.0` | `constraints`: `records`, `model`: `object`, `target`: `object`, `views`: `array` | `object` | `pure` |
| `sql.minimum_bounded_bag_conjunctive_counterexample_int@1.0.0` | `constraints`: `records`, `left`: `object`, `model`: `object`, `multiplicity_cap`: `int64`, `right`: `object` | `object` | `pure` |
| `sql.minimum_finite_conjunctive_view_update_int@1.0.0` | `constraints`: `records`, `costs`: `array`, `desired`: `array`, `model`: `object`, `present`: `array`, `query`: `object` | `object` | `pure` |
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
| `storage.bloom_build_int@1.0.0` | `hash_count`: `int64`, `keys`: `array`, `salt`: `int64`, `width`: `int64` | `object` | `pure` |
| `storage.bloom_query_int@1.0.0` | `filter`: `object`, `keys`: `array` | `object` | `pure` |
| `storage.bplus_balanced_bulk_index_int@1.0.0` | `fanout`: `int64`, `keys`: `array`, `leaf_capacity`: `int64` | `object` | `pure` |
| `storage.bplus_checked_range_seek_int@1.0.0` | `lower`: `int64`, `tree`: `object`, `upper`: `int64` | `object` | `pure` |
| `storage.estimate_exact_equijoin_frequency_cardinality_int@1.0.0` | `left`: `records`, `right`: `records` | `object` | `pure` |
| `storage.external_merge_pass_plan_int@1.0.0` | `fan_in`: `int64`, `run_pages`: `array` | `object` | `pure` |
| `storage.leveled_overlap_closure_int@1.0.0` | `files`: `records`, `maximum_bytes`: `int64`, `start_ordinal`: `int64` | `object` | `pure` |
| `storage.linear_hash_split_replay_int@1.0.0` | `keys`: `array`, `target_load`: `int64` | `object` | `pure` |
| `storage.lsm_retain_pinned_versions_int@1.0.0` | `runs`: `array`, `snapshots`: `array` | `object` | `pure` |
| `storage.lsm_snapshot_visibility_int@1.0.0` | `cutoff`: `int64`, `runs`: `array` | `object` | `pure` |
| `storage.minimal_source_loss_reconstruction_cut_sets_int@1.0.0` | `recipes`: `array`, `sources`: `array`, `target`: `int64` | `object` | `pure` |
| `storage.minimum_bushy_join_work_int@1.0.0` | `relation_count`: `int64`, `subset_cardinalities`: `array` | `object` | `pure` |
| `storage.minimum_cost_fault_domain_replica_repair_int@1.0.0` | `contents`: `records`, `existing`: `records`, `stores`: `records` | `object` | `pure` |
| `storage.model_hash_partition_join_spill_int@1.0.0` | `memory_rows`: `int64`, `partitions`: `records` | `object` | `pure` |
| `storage.model_merge_join_duplicate_buffer_cost_int@1.0.0` | `left`: `records`, `memory_rows`: `int64`, `right`: `records` | `object` | `pure` |
| `storage.robin_hood_table_replay_int@1.0.0` | `operations`: `records`, `slots`: `int64` | `object` | `pure` |
| `storage.union_artifact_dependency_retention_windows_int@1.0.0` | `digests`: `array`, `parents`: `array`, `roots`: `records` | `object` | `pure` |
| `table.align_headers@1.0.0` | `columns`: `records`, `headers`: `array` | `object` | `pure` |
| `tensor.audit_signed_strided_view_int@1.0.0` | `offset`: `int64`, `shape`: `array`, `storage_count`: `int64`, `strides`: `array` | `object` | `pure` |
| `tensor.coalesce_sparse_coordinates_int@1.0.0` | `entries`: `array`, `shape`: `array` | `object` | `pure` |
| `tensor.contract_labeled_dense_int@1.0.0` | `left`: `object`, `output_labels`: `array`, `right`: `object` | `object` | `pure` |
| `tensor.contract_labeled_sparse_int@1.0.0` | `left`: `object`, `output_labels`: `array`, `right`: `object` | `object` | `pure` |
| `tensor.materialize_signed_strided_view_int@1.0.0` | `offset`: `int64`, `shape`: `array`, `storage`: `array`, `strides`: `array` | `object` | `pure` |
| `tensor.plan_rectangular_chunks_with_halo_int@1.0.0` | `chunk_shape`: `array`, `halo`: `array`, `shape`: `array` | `object` | `pure` |
| `tensor.query_summed_rectangles_int@1.0.0` | `queries`: `array`, `shape`: `array`, `values`: `array` | `object` | `pure` |
| `tensor.reduce_ragged_offset_segments_int@1.0.0` | `offsets`: `array`, `reducer`: `string`, `values`: `array` | `object` | `pure` |
| `tensor.scan_axis_exact_int@1.0.0` | `axis`: `int64`, `shape`: `array`, `values`: `array` | `object` | `pure` |
| `tensor.scatter_coordinate_reduce_int@1.0.0` | `entries`: `array`, `reducer`: `string`, `shape`: `array` | `object` | `pure` |
| `tensor.stitch_rectangular_chunk_cores_int@1.0.0` | `chunks`: `array`, `shape`: `array` | `object` | `pure` |
| `test.audit_go_test_json@1.0.0` | `text`: `string` | `object` | `pure` |
| `test.audit_junit_summary@1.0.0` | `text`: `string` | `object` | `pure` |
| `test.audit_saved_tap@1.0.0` | `text`: `string` | `object` | `pure` |
| `test.decode_saved_ctest_progress@1.0.0` | `text`: `string` | `records` | `pure` |
| `test.decode_saved_libtest_rows@1.0.0` | `text`: `string` | `records` | `pure` |
| `test.decode_saved_pytest_counts@1.0.0` | `text`: `string` | `object` | `pure` |
| `test.decode_saved_unittest_summary@1.0.0` | `text`: `string` | `object` | `pure` |
| `text.analyze_ll1_grammar@1.0.0` | `nonterminals`: `array`, `productions`: `records`, `start`: `string`, `terminals`: `array` | `object` | `pure` |
| `text.audit_all_optimal_token_lcs_alignment_support@1.0.0` | `left`: `array`, `right`: `array` | `object` | `pure` |
| `text.audit_saved_conflict_markers@1.0.0` | `text`: `string` | `object` | `pure` |
| `text.build_unicode_suffix_array@1.0.0` | `text`: `string` | `object` | `pure` |
| `text.collapse_space@1.0.0` | `text`: `string` | `string` | `pure` |
| `text.concat@1.0.0` | `left`: `string`, `right`: `string` | `string` | `pure` |
| `text.contains@1.0.0` | `part`: `string`, `text`: `string` | `bool` | `pure` |
| `text.count_cnf_grammar_parses@1.0.0` | `nonterminals`: `array`, `productions`: `records`, `start`: `string`, `terminals`: `array`, `tokens`: `array` | `object` | `pure` |
| `text.cut_before@1.0.0` | `separator`: `string`, `text`: `string` | `string` | `pure` |
| `text.cyclic_burrows_wheeler_transform@1.0.0` | `text`: `string` | `object` | `pure` |
| `text.edit_distance@1.0.0` | `left`: `string`, `right`: `string` | `int64` | `pure` |
| `text.find_bounded_levenshtein_spans@1.0.0` | `max_distance`: `int64`, `pattern`: `string`, `text`: `string` | `object` | `pure` |
| `text.find_literal_spans@1.0.0` | `needle`: `string`, `text`: `string` | `records` | `pure` |
| `text.find_overlapping_multi_literal_spans@1.0.0` | `patterns`: `array`, `text`: `string` | `object` | `pure` |
| `text.find_pairwise_maximal_exact_spans@1.0.0` | `left`: `string`, `minimum_length`: `int64`, `right`: `string` | `object` | `pure` |
| `text.inverse_cyclic_burrows_wheeler_transform@1.0.0` | `last`: `string`, `primary`: `int64` | `object` | `pure` |
| `text.join@1.0.0` | `parts`: `array`, `separator`: `string` | `string` | `pure` |
| `text.line_byte_spans@1.0.0` | `text`: `string` | `records` | `pure` |
| `text.line_diff@1.0.0` | `after`: `string`, `before`: `string` | `records` | `pure` |
| `text.line_metrics@1.0.0` | `text`: `string` | `object` | `pure` |
| `text.line_records_exact@1.0.0` | `text`: `string` | `records` | `pure` |
| `text.lines@1.0.0` | `text`: `string` | `array` | `pure` |
| `text.lower@1.0.0` | `text`: `string` | `string` | `pure` |
| `text.match@1.0.0` | `pattern`: `string`, `text`: `string` | `bool` | `pure` |
| `text.merge_base_relative_rune_edits@1.0.0` | `base`: `string`, `left`: `records`, `right`: `records` | `object` | `pure` |
| `text.minimum_palindromic_partition@1.0.0` | `text`: `string` | `object` | `pure` |
| `text.normalize_newlines@1.0.0` | `text`: `string` | `string` | `pure` |
| `text.ordered_labeled_tree_edit_distance_int@1.0.0` | `left`: `object`, `right`: `object` | `object` | `pure` |
| `text.redact_spans@1.0.0` | `marker`: `string`, `spans`: `records`, `text`: `string` | `string` | `pure` |
| `text.regex_capture@1.0.0` | `group`: `int64`, `pattern`: `string`, `text`: `string` | `string` | `pure` |
| `text.regex_match@1.0.0` | `pattern`: `string`, `text`: `string` | `bool` | `pure` |
| `text.regex_replace_literal@1.0.0` | `pattern`: `string`, `replacement`: `string`, `text`: `string` | `string` | `pure` |
| `text.replace@1.0.0` | `new`: `string`, `old`: `string`, `text`: `string` | `string` | `pure` |
| `text.rune_count@1.0.0` | `text`: `string` | `int64` | `pure` |
| `text.rune_slice@1.0.0` | `end`: `int64`, `start`: `int64`, `text`: `string` | `string` | `pure` |
| `text.shortest_unique_starting_spans@1.0.0` | `text`: `string` | `object` | `pure` |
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
| `time.match_event_ticks_minimum_total_lag_int@1.0.0` | `expected`: `array`, `max_lag`: `int64`, `observed`: `array` | `object` | `pure` |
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
| `trace.audit_declared_immediate_child_span_contract@1.0.0` | `rules`: `records`, `spans`: `records` | `object` | `pure` |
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
| `version.filter_saved_semver_constraints@1.0.0` | `constraint`: `object`, `versions`: `array` | `object` | `pure` |
| `version.order_saved_semver@1.0.0` | `versions`: `array` | `records` | `pure` |
| `vtt.decode@1.0.0` | `text`: `string` | `records` | `pure` |
| `vtt.encode@1.0.0` | `rows`: `records` | `string` | `pure` |
| `wordml.direct_body_paragraphs@1.0.0` | `text`: `string` | `records` | `pure` |
| `wordml.direct_body_table_cells@1.0.0` | `text`: `string` | `records` | `pure` |
| `wordml.encode_docx_text@1.0.0` | `paragraphs`: `array` | `string` | `pure` |
| `workflow.audit_idempotency_attempt_evidence@1.0.0` | `attempts`: `records` | `object` | `pure` |
| `workflow.audit_recorded_quorum_join_int@1.0.0` | `branches`: `array`, `events`: `records`, `quorum`: `int64` | `object` | `pure` |
| `workflow.audit_recorded_retry_lifecycle_int@1.0.0` | `attempts`: `records`, `backoff`: `records`, `deadline`: `int64`, `earliest`: `int64` | `object` | `pure` |
| `workflow.compare_dependency_projected_traces@1.0.0` | `alphabet`: `array`, `dependent`: `records`, `left`: `array`, `right`: `array` | `object` | `pure` |
| `workflow.enumerate_constrained_branch_presence_int@1.0.0` | `choices`: `records`, `costs`: `array`, `required`: `array`, `requirements`: `records` | `object` | `pure` |
| `workflow.explore_ordered_resource_acquisition_int@1.0.0` | `capacity`: `array`, `requests`: `array` | `object` | `pure` |
| `workflow.finite_independent_outcome_work_distribution_int@1.0.0` | `expression`: `object`, `scale`: `int64` | `object` | `pure` |
| `workflow.minimum_checkpoint_replay_closure_int@1.0.0` | `arcs`: `records`, `checkpoints`: `records`, `costs`: `array`, `nonrepeatable`: `array`, `targets`: `array` | `object` | `pure` |
| `workflow.minimum_dag_trace_edit_alignment_int@1.0.0` | `arcs`: `records`, `extra_cost`: `int64`, `labels`: `array`, `missing_cost`: `int64`, `observed`: `array`, `substitute_cost`: `int64` | `object` | `pure` |
| `workflow.reverse_compensation_closure_int@1.0.0` | `arcs`: `records`, `compensatable`: `array`, `completed`: `array`, `node_count`: `int64` | `object` | `pure` |
| `workflow.structured_virtual_workflow_bounds_int@1.0.0` | `expression`: `object` | `object` | `pure` |
| `worksheet.audit_a1_formula_dependencies@1.0.0` | `cells`: `records` | `object` | `pure` |
| `worksheet.audit_merged_cell_regions@1.0.0` | `merges`: `array`, `occupied`: `array` | `object` | `pure` |
| `worksheet.audit_transitive_a1_formula_input_leaves@1.0.0` | `cells`: `records`, `targets`: `array` | `object` | `pure` |
| `worksheet.decode_dbf_records@1.0.0` | `data`: `string` | `records` | `pure` |
| `worksheet.decode_exported_cells@1.0.0` | `shared_strings`: `array`, `text`: `string` | `records` | `pure` |
| `worksheet.decode_ods_cells@1.0.0` | `column_limit`: `int64`, `row_limit`: `int64`, `sheet`: `string`, `text`: `string` | `records` | `pure` |
| `worksheet.decode_shared_strings@1.0.0` | `text`: `string` | `array` | `pure` |
| `worksheet.decode_sparse@1.0.0` | `text`: `string` | `records` | `pure` |
| `worksheet.decode_sylk_cells@1.0.0` | `text`: `string` | `records` | `pure` |
| `worksheet.discover_relative_a1_formula_families@1.0.0` | `cells`: `records` | `object` | `pure` |
| `worksheet.discover_sparse_occupied_cell_regions@1.0.0` | `occupied`: `array` | `object` | `pure` |
| `worksheet.encode_dbf_records@1.0.0` | `fields`: `records`, `records`: `records`, `updated_date`: `string` | `string` | `pure` |
| `worksheet.encode_sylk_cells@1.0.0` | `records`: `records` | `string` | `pure` |
| `worksheet.encode_xlsx_text@1.0.0` | `columns`: `array`, `rows`: `records`, `sheet`: `string` | `string` | `pure` |
| `worksheet.encode_xlsx_typed@1.0.0` | `columns`: `records`, `rows`: `records`, `sheet`: `string` | `string` | `pure` |
| `worksheet.evaluate_exact_a1_workbook@1.0.0` | `cells`: `records` | `object` | `pure` |
| `worksheet.inspect_dbf_schema@1.0.0` | `data`: `string` | `object` | `pure` |
| `worksheet.materialize_multilevel_merged_header_paths@1.0.0` | `cells`: `records`, `columns`: `int64`, `merges`: `array`, `rows`: `int64` | `object` | `pure` |
| `worksheet.plan_incremental_a1_recalculation@1.0.0` | `cells`: `records`, `changed`: `array` | `object` | `pure` |
| `worksheet.plan_vertical_row_block_pagination_int@1.0.0` | `header_rows`: `int64`, `heights`: `array`, `keep_together`: `records`, `page_height`: `int64` | `object` | `pure` |
| `worksheet.resolve_member@1.0.0` | `relationships`: `string`, `sheet`: `string`, `workbook`: `string` | `string` | `pure` |
| `worksheet.rewrite_a1_formula_axis_edit@1.0.0` | `axis`: `string`, `count`: `int64`, `formula`: `string`, `index`: `int64`, `kind`: `string` | `object` | `pure` |
| `worksheet.translate_a1_formula_copy@1.0.0` | `formula`: `string`, `source`: `string`, `target`: `string` | `object` | `pure` |
| `xml.attribute_rows@1.0.0` | `columns`: `records`, `path`: `records`, `text`: `string` | `records` | `pure` |
| `xml.audit_direct_child_cardinality@1.0.0` | `child`: `object`, `max`: `int64`, `min`: `int64`, `parent`: `object`, `text`: `string` | `object` | `pure` |
| `xml.audit_expanded_namespace_usage@1.0.0` | `allowed_namespaces`: `array`, `text`: `string` | `object` | `pure` |
| `xml.audit_selected_child_attribute_uniqueness@1.0.0` | `attribute`: `object`, `child`: `object`, `parent`: `object`, `text`: `string` | `records` | `pure` |
| `xml.audit_selected_child_order@1.0.0` | `expected`: `records`, `parent`: `object`, `text`: `string` | `records` | `pure` |
| `xml.audit_selected_leaf_text_uniqueness@1.0.0` | `name`: `object`, `text`: `string` | `records` | `pure` |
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
| `xml.project_leaf_whitespace_profiles@1.0.0` | `text`: `string` | `records` | `pure` |
| `xml.project_linked_attribute_reference_edges@1.0.0` | `element`: `object`, `id`: `object`, `refs`: `object`, `text`: `string` | `object` | `pure` |
| `xml.project_named_leaf_values@1.0.0` | `target`: `object`, `text`: `string` | `records` | `pure` |
| `xml.project_namespace_declaration_scopes@1.0.0` | `text`: `string` | `records` | `pure` |
| `xml.project_qualified_attribute_tokens@1.0.0` | `attribute`: `object`, `element`: `object`, `text`: `string` | `records` | `pure` |
| `xml.project_qualified_path_attribute_presence@1.0.0` | `columns`: `records`, `path`: `array`, `text`: `string` | `records` | `pure` |
| `xml.project_relative_leaf_paths@1.0.0` | `columns`: `records`, `parent`: `object`, `text`: `string` | `records` | `pure` |
| `xml.project_repeated_child_values@1.0.0` | `child`: `object`, `parent`: `object`, `text`: `string` | `records` | `pure` |
| `xml.project_scalar_content_runs@1.0.0` | `target`: `object`, `text`: `string` | `records` | `pure` |
| `xml.project_schema_location_declarations@1.0.0` | `text`: `string` | `records` | `pure` |
| `xml.project_selected_leaf_booleans@1.0.0` | `name`: `object`, `text`: `string` | `records` | `pure` |
| `xml.project_selected_leaf_civil_dates@1.0.0` | `name`: `object`, `text`: `string` | `records` | `pure` |
| `xml.project_selected_leaf_decimal_parts@1.0.0` | `name`: `object`, `text`: `string` | `records` | `pure` |
| `xml.project_selected_leaf_int64@1.0.0` | `name`: `object`, `text`: `string` | `records` | `pure` |
| `xml.project_selected_leaf_qname_shapes@1.0.0` | `name`: `object`, `text`: `string` | `records` | `pure` |
| `xml.project_xlink_declaration_shapes@1.0.0` | `text`: `string` | `records` | `pure` |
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
saved inventory evidence example ([local checker](../examples/local-inventory-evidence/check.py))
for one typed match and a path segment with reserved characters.

| Operation | Contract and example |
| --- | --- |
| `logic.choose_object@1.0.0` | Takes a boolean `condition` and objects `yes` and `no`. Returns the selected object. Both inputs have already been evaluated. Use a control operator to skip execution of a branch. |
| `records.contains_fields@1.0.0` | Tests whether a single row of `rows` contains all key/value pairs in the nonempty object `fields`. Values use structural equality. A missing field differs from null, and number 7 differs from string "7". Up to 16,384 rows and 128 fields. |
| `url.encode_path_segment@1.0.0` | Encodes one raw `segment` as a URI path component. For example, `a/b` becomes `a%2Fb`. A literal percent sign is escaped again. Empty, dot, dot-dot and control characters are invalid. Limit 4,096 input bytes. Validate the complete destination separately. |

For data revisions with separate observation and availability times, see the
[release-aware keyed join](known-asof.md) and its
[editable monitoring formula](../examples/release-aware-monitoring/flow.loom).

For a local saved UTF-8 multipart email, the [mail inventory](mail-multipart-inventory.md)
reports only declared part types, dispositions and encoded body sizes.

For gradual deviation in ordered signed integer samples, see the
[first cumulative drift signal](metrics-cusum.md), checked with independent
synthetic cases and not a statistical calibration.

Use [literal tag-overlap ranking](record-tag-overlap.md) for a local shortlist
with exact shared and union counts, not an automatic choice or a search fetch.

For confirmation before changing a monitoring state, see
[hysteresis over timestamped readings](metrics-hysteresis.md).
