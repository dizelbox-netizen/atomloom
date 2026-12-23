package std_test

import (
	"archive/tar"
	"bytes"
	"context"
	"encoding/base64"
	"image"
	"image/jpeg"
	"math"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/std"
	"github.com/dizelbox-netizen/atomloom/webdata"
)

// Exercise every operation through the exported surface, including all overloads.
func TestCatalog(t *testing.T) {
	r := std.Registry()
	if err := webdata.Register(r); err != nil {
		t.Fatal(err)
	}
	c := al.Compiler{Atoms: r.Snapshot()}
	values := map[al.Kind]any{al.String: "id", al.Int: int64(1), al.Bool: true, al.Money: al.Inputs{"currency": "USD", "minor": int64(100)}, al.Array: []any{"id"}, al.Object: al.Inputs{"id": "a"}, al.Records: []any{al.Inputs{"id": "a", "n": int64(1), "at": int64(1), "received": int64(1)}}, al.Null: nil}
	for _, spec := range c.Atoms.Catalog() {
		t.Run(spec.Name, func(t *testing.T) {
			in := al.Inputs{}
			for name, k := range spec.Inputs {
				in[name] = values[k]
			}
			if strings.HasPrefix(spec.Name, "object.get_") {
				in["object"] = al.Inputs{"id": values[spec.Output]}
			}
			if strings.HasPrefix(spec.Name, "civil.") {
				for _, field := range []string{"date", "start", "end"} {
					if _, ok := in[field]; ok {
						in[field] = "2024-03-29"
					}
				}
				if _, ok := in["holidays"]; ok {
					in["holidays"] = []any{}
				}
			}
			switch spec.Name {
			case "optimization.count_dag_complete_orders":
				in["node_count"] = int64(5)
				in["arcs"] = []any{al.Inputs{"from": int64(0), "to": int64(3)}, al.Inputs{"from": int64(1), "to": int64(3)}, al.Inputs{"from": int64(2), "to": int64(4)}, al.Inputs{"from": int64(3), "to": int64(4)}}
			case "metrics.offline_penalty_optimal_cache_int":
				in["penalties"] = []any{int64(8), int64(2), int64(3)}
				in["requests"] = []any{int64(0), int64(1), int64(2), int64(1), int64(0), int64(2)}
				in["capacity"] = int64(2)
			case "optimization.maximum_signed_grid_rectangle_int":
				in["grid"] = []any{[]any{int64(-8), int64(3), int64(2)}, []any{int64(1), int64(-1), int64(5)}, []any{int64(-4), int64(2), int64(-3)}}
			case "metrics.nearest_rank_delete_one_sensitivity_int":
				in["values"] = []any{int64(-4), int64(6), int64(6), int64(18), int64(2)}
				in["numerator"] = int64(3)
				in["denominator"] = int64(4)
			case "optimization.minimum_dag_live_output_peak_int":
				in["sizes"] = []any{int64(5), int64(5), int64(8), int64(9), int64(1)}
				in["arcs"] = []any{al.Inputs{"from": int64(0), "to": int64(3)}, al.Inputs{"from": int64(1), "to": int64(3)}, al.Inputs{"from": int64(2), "to": int64(4)}, al.Inputs{"from": int64(3), "to": int64(4)}}
			case "metrics.count_weighted_quorum_pivotal_coalitions_int":
				in["weights"] = []any{int64(3), int64(2), int64(2), int64(0)}
				in["threshold"] = int64(4)
			case "records.encode_grouped_integer_deltas_int", "records.decode_grouped_integer_deltas_int":
				in["rows"] = []any{}
			case "records.pack_integer_reference_blocks_int":
				in["values"], in["block_size"] = []any{int64(1)}, int64(1)
			case "records.unpack_integer_reference_blocks_int":
				in["blocks"] = []any{}
			case "records.classify_interval_pairs_int":
				in["pairs"] = []any{}
			case "records.partition_integer_field_constraints":
				in["rows"], in["rules"] = []any{}, []any{al.Inputs{"left": "x", "right": "y", "op": "le"}}
			case "image.decode_pam_raw_samples":
				in["bytes_base64"] = "UDcKV0lEVEggMQpIRUlHSFQgMQpERVBUSCAxCk1BWFZBTCAyNTUKVFVQTFRZUEUgR1JBWVNDQUxFCkVOREhEUgoB"
			case "image.encode_pam_raw_samples":
				in["image"] = al.Inputs{"width": int64(1), "height": int64(1), "channels": int64(1), "max_sample": int64(255), "tuple_type": "GRAYSCALE", "samples": []any{int64(1)}}
			case "image.decode_xbm_bitmap":
				in["text"] = "#define x_width 1\n#define x_height 1\nstatic unsigned char x_bits[] = {0x01};\n"
			case "image.encode_xbm_bitmap":
				in["image"] = al.Inputs{"name": "x", "width": int64(1), "height": int64(1), "bits": []any{int64(1)}}
			case "image.decode_sgi_raw_samples":
				in["bytes_base64"] = "AdoAAQACAAEAAQABAAAAAAAAAP8AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAB"
			case "image.encode_sgi_raw_samples":
				in["image"] = al.Inputs{"width": int64(1), "height": int64(1), "channels": int64(1), "bytes_per_channel": int64(1), "min_sample": int64(0), "max_sample": int64(255), "samples": []any{int64(1)}}
			case "math.number_theoretic_transform_int":
				in["values"], in["prime"], in["root"], in["inverse"] = []any{int64(1), int64(2), int64(3), int64(4)}, int64(17), int64(4), false
			case "math.binomial_transform_int":
				in["values"], in["inverse"] = []any{int64(1), int64(2), int64(3)}, false
			case "math.set_partition_block_counts_int":
				in["elements"] = int64(5)
			case "probability.dirichlet_multinomial_count_probability_int":
				in["rows"] = []any{al.Inputs{"alpha": int64(2), "count": int64(1)}, al.Inputs{"alpha": int64(1), "count": int64(2)}}
			case "metrics.nelson_aalen_hazard_int":
				in["observations"] = []any{al.Inputs{"time": int64(1), "event": true}, al.Inputs{"time": int64(2), "event": false}}
			case "metrics.harrell_survival_concordance_int":
				in["observations"] = []any{al.Inputs{"time": int64(1), "event": true, "score": int64(2)}, al.Inputs{"time": int64(2), "event": false, "score": int64(1)}}
			case "api.audit_saved_graphql_batch_shape":
				in["text"] = "[{\"data\":{\"ok\":true}},{\"data\":null,\"errors\":[{\"message\":\"synthetic only\"}]},{\"errors\":[{\"message\":\"also synthetic\"}],\"extensions\":{}}]"
				in["expected_count"] = int64(4)
			case "http.project_saved_alt_svc_metadata":
				in["values"] = []any{"h3=\":443\";ma=42;persist=1","h2=\"example.invalid:8443\""}
			case "html.project_authored_iframe_sandbox_profile":
				in["html"] = "<iframe sandbox=\"ALLOW-FORMS allow-scripts\" src=\"/synthetic\"></iframe><iframe srcdoc=\"private-fixture\"></iframe><iframe sandbox></iframe>"
			case "xml.project_base_declaration_trails":
				in["text"] = "<r xml:base=\"https://example.invalid/demo/\"><a><b xml:base=\"../v2/\"><c xml:base=\"\"/></b></a><d xml:base=\"//other.example.invalid/file\"/></r>"
			case "openapi.audit_saved_discriminator_mapping":
				in["text"] = "{\"openapi\":\"3.1.0\",\"components\":{\"schemas\":{\"Event\":{\"discriminator\":{\"propertyName\":\"type\",\"mapping\":{\"a\":\"#/components/schemas/Reading\",\"b\":\"Missing\",\"c\":\"Event\"}}},\"Reading\":{\"type\":\"object\"}}}}"
				in["name"] = "Event"
			case "http.audit_saved_etag_variants":
				in["observations"] = []any{al.Inputs{"variant":"a","etag":"\"x\""},al.Inputs{"variant":"b","etag":"W/\"x\""},al.Inputs{"variant":"a","etag":"\"y\""},al.Inputs{"variant":"b","etag":"\"x\""},al.Inputs{"variant":"a","etag":"\"x\""}}
			case "optimization.minimum_matrix_chain_scalar_work_int":
				in["dimensions"] = []any{int64(10), int64(30), int64(5), int64(60)}
			case "optimization.directed_capacity_bottleneck_route_int":
				in["node_count"] = int64(4)
				in["arcs"] = []any{al.Inputs{"from": int64(0), "to": int64(3), "capacity": int64(3)}, al.Inputs{"from": int64(0), "to": int64(2), "capacity": int64(9)}, al.Inputs{"from": int64(2), "to": int64(3), "capacity": int64(7)}, al.Inputs{"from": int64(0), "to": int64(1), "capacity": int64(7)}, al.Inputs{"from": int64(1), "to": int64(3), "capacity": int64(7)}, al.Inputs{"from": int64(3), "to": int64(0), "capacity": int64(9)}}
				in["source"] = int64(0)
				in["target"] = int64(3)
			case "optimization.minimum_rooted_arborescence_int":
				in["node_count"] = int64(4)
				in["arcs"] = []any{al.Inputs{"from": int64(1), "to": int64(2), "cost": int64(-4)}, al.Inputs{"from": int64(2), "to": int64(1), "cost": int64(-4)}, al.Inputs{"from": int64(0), "to": int64(1), "cost": int64(2)}, al.Inputs{"from": int64(0), "to": int64(2), "cost": int64(5)}, al.Inputs{"from": int64(1), "to": int64(3), "cost": int64(1)}, al.Inputs{"from": int64(2), "to": int64(3), "cost": int64(2)}}
				in["root"] = int64(0)
			case "metrics.uncertain_time_precedence_int":
				in["windows"] = []any{al.Inputs{"earliest": int64(1), "latest": int64(3)}, al.Inputs{"earliest": int64(3), "latest": int64(5)}, al.Inputs{"earliest": int64(2), "latest": int64(2)}}
			case "optimization.minimum_kemeny_disagreements_int":
				in["candidate_count"] = int64(3)
				in["ballots"] = []any{[]any{int64(0), int64(1), int64(2)}, []any{int64(1), int64(2), int64(0)}, []any{int64(2), int64(0), int64(1)}, []any{int64(0), int64(2), int64(1)}}
			case "optimization.minimum_directional_changeover_order_int":
				in["costs"] = []any{[]any{nil, int64(1), int64(5)}, []any{int64(6), nil, int64(2)}, []any{nil, int64(3), nil}}
			case "records.rollup_grouping_sets_int":
				in["rows"] = []any{}
				in["groupings"] = []any{[]any{}}
				in["value_field"] = "x"
			case "records.group_ratio_of_sums_int":
				in["rows"] = []any{}
			case "records.merge_group_distinct_states":
				in["states"] = []any{}
			case "records.build_group_histogram_states_int":
				in["rows"] = []any{}
				in["edges"] = []any{}
			case "records.merge_group_histogram_states_int":
				in["tables"] = []any{al.Inputs{"edges": []any{}, "states": []any{}}}
			case "records.coarsen_group_histogram_states_int":
				in["table"] = al.Inputs{"edges": []any{}, "states": []any{}}
				in["edges"] = []any{}
			case "encoding.deflate_raw_decode_bytes":
				in["bytes_base64"] = "cwQA"
				in["expected_size"] = int64(1)
			case "encoding.deflate_raw_encode_bytes":
				in["bytes_base64"] = "QQ=="
				in["level"] = int64(0)
			case "encoding.lzw_raw_decode_bytes":
				in["bytes_base64"] = "AIMEBA=="
				in["expected_size"] = int64(1)
				in["bit_order"] = "lsb"
				in["literal_width"] = int64(8)
			case "encoding.lzw_raw_encode_bytes":
				in["bytes_base64"] = "QQ=="
				in["bit_order"] = "lsb"
				in["literal_width"] = int64(8)
			case "encoding.openpgp_armor_decode_bytes":
				in["text"] = "-----BEGIN PGP MESSAGE-----\n\nQQ==\n=/ob6\n-----END PGP MESSAGE-----\n"
			case "encoding.openpgp_armor_encode_bytes":
				in["document"] = al.Inputs{"label": "PGP MESSAGE", "headers": []any{}, "body_base64": "QQ=="}
			case "math.finite_difference_derivative_weights_int":
				in["nodes"], in["at"], in["order"] = []any{int64(-1),int64(0),int64(1)},int64(0),int64(1)
			case "math.polynomial_series_reciprocal_int":
				in["coefficients"],in["terms"] = []any{int64(2),int64(1)},int64(4)
			case "math.polynomial_series_reversion_int":
				in["coefficients"],in["terms"] = []any{int64(0),int64(1),int64(1)},int64(4)
			case "metrics.cochran_q_statistic_int", "metrics.friedman_rank_statistic_int":
				in["blocks"] = []any{[]any{int64(0),int64(1),int64(0)},[]any{int64(0),int64(1),int64(1)}}
			case "metrics.cmh_score_statistic_int":
				in["strata"] = []any{al.Inputs{"a":int64(1),"b":int64(2),"c":int64(3),"d":int64(4)}}
			case "api.audit_saved_jsonapi_relationships":
				in["text"] = "{\"data\":{\"type\":\"book\",\"id\":\"fixture-book\",\"relationships\":{\"author\":{\"data\":{\"type\":\"person\",\"id\":\"fixture-author\"}},\"unknown\":{\"data\":[{\"type\":\"person\",\"id\":\"fixture-outside\"}]},\"related\":{\"links\":{}}}},\"included\":[{\"type\":\"person\",\"id\":\"fixture-author\"}]}"
			case "http.compare_saved_early_hint_preloads":
				in["hints"] = []any{al.Inputs{"target":"/style?v=demo","relation":"preload","as":"style"},al.Inputs{"target":"/module","relation":"modulepreload","as":""}}
				in["final"] = []any{al.Inputs{"target":"/extra","relation":"preload","as":"font"},al.Inputs{"target":"/style?v=demo","relation":"preload","as":"style"}}
			case "openapi.project_saved_dependent_required_edges":
				in["text"] = "{\"openapi\":\"3.1.0\",\"components\":{\"schemas\":{\"Reading\":{\"type\":\"object\",\"dependentRequired\":{\"label\":[\"unit\",\"reading\"],\"country\":[\"region\"],\"empty\":[]}}}}}"
				in["name"] = "Reading"
			case "html.project_control_form_owners":
				in["html"] = "<form id=f><input><button form=q>go</button></form><select form=f></select><div id=q></div><output form=missing></output>"
			case "html.project_authored_shadow_slot_inventory":
				in["html"] = "<div id=host><template shadowrootmode=open><slot name=badge>Fallback</slot><slot></slot></template><span slot=badge>badge</span><p>main</p><span slot=missing>unmatched</span></div>"
				in["host_id"] = "host"
			case "xml.audit_xsi_nil_content":
				in["text"] = "<r xmlns:i=\"http://www.w3.org/2001/XMLSchema-instance\"><a i:nil=\"true\"/><b i:nil=\"1\"> </b><c i:nil=\"0\"><d/></c><e nil=\"true\"/></r>"
			case "optimization.minimum_weighted_restart_work_int":
				in["steps"] = []any{al.Inputs{"cost": int64(3), "failure_weight": int64(0)}, al.Inputs{"cost": int64(4), "failure_weight": int64(2)}, al.Inputs{"cost": int64(1), "failure_weight": int64(1)}, al.Inputs{"cost": int64(6), "failure_weight": int64(1)}}
				in["checkpoints"] = int64(1)
			case "optimization.minimum_binary_probe_depth":
				in["signatures"] = []any{[]any{false, false, false}, []any{false, true, false}, []any{true, false, false}, []any{true, false, true}}
			case "metrics.discrete_convexity_witness_int":
				in["points"] = []any{al.Inputs{"tick": int64(-5), "value": int64(-2)}, al.Inputs{"tick": int64(-1), "value": int64(0)}, al.Inputs{"tick": int64(1), "value": int64(2)}, al.Inputs{"tick": int64(5), "value": int64(3)}}
			case "optimization.minimum_tree_k_center_radius_hops":
				in["parents"] = []any{int64(-1), int64(0), int64(1), int64(2), int64(2), int64(3)}
				in["count"] = int64(2)
			case "records.audit_parallel_stage_access_conflicts_int":
				in["operations"] = []any{al.Inputs{"stage": int64(0), "reads": []any{int64(1), int64(2)}, "writes": []any{int64(2), int64(4)}}, al.Inputs{"stage": int64(0), "reads": []any{int64(4)}, "writes": []any{int64(1), int64(2)}}, al.Inputs{"stage": int64(1), "reads": []any{int64(4)}, "writes": []any{int64(2)}}, al.Inputs{"stage": int64(0), "reads": []any{int64(5)}, "writes": []any{}}}
			case "optimization.minimum_initial_stock_order_int":
				in["actions"] = []any{al.Inputs{"consume": int64(8), "produce": int64(3)}, al.Inputs{"consume": int64(5), "produce": int64(7)}, al.Inputs{"consume": int64(2), "produce": int64(5)}, al.Inputs{"consume": int64(7), "produce": int64(1)}}
			case "records.build_labeled_sparse_matrix_int":
				in["rows"] = []any{}
				in["columns"] = []any{}
				in["entries"] = []any{}
			case "records.materialize_labeled_sparse_matrix_int":
				in["matrix"] = al.Inputs{"rows": []any{}, "columns": []any{}, "cells": []any{}}
			case "records.add_labeled_sparse_matrices_int", "records.multiply_labeled_sparse_matrices_int":
				in["left"] = al.Inputs{"rows": []any{}, "columns": []any{}, "cells": []any{}}
				in["right"] = al.Inputs{"rows": []any{}, "columns": []any{}, "cells": []any{}}
			case "records.slice_labeled_sparse_matrix_int":
				in["matrix"] = al.Inputs{"rows": []any{}, "columns": []any{}, "cells": []any{}}
				in["rows"] = []any{}
				in["columns"] = []any{}
			case "records.merge_labeled_sparse_matrix_tiles_int":
				in["tiles"] = []any{}
				in["rows"] = []any{}
				in["columns"] = []any{}
			case "encoding.snappy_block_decode_bytes":
				in["bytes_base64"] = "AQBB"
			case "encoding.snappy_block_encode_bytes":
				in["bytes_base64"] = "QQ=="
			case "encoding.packbits_decode_bytes":
				in["bytes_base64"] = "AEE="
				in["expected_size"] = int64(1)
			case "encoding.packbits_encode_bytes":
				in["bytes_base64"] = "QQ=="
			case "file.decode_id3v1_tag":
				in["bytes_base64"] = "VEFHZml4dHVyZQAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAP8="
			case "file.encode_id3v1_tag":
				in["tag"] = al.Inputs{"title": "fixture", "artist": "", "album": "", "year": "", "comment": "", "track": nil, "genre": int64(255)}
			case "metrics.difference_in_differences_int":
				in["rows"] = []any{al.Inputs{"group": int64(0), "post": int64(0), "outcome": int64(1)}, al.Inputs{"group": int64(0), "post": int64(1), "outcome": int64(2)}, al.Inputs{"group": int64(1), "post": int64(0), "outcome": int64(1)}, al.Inputs{"group": int64(1), "post": int64(1), "outcome": int64(3)}}
			case "metrics.standardized_mean_difference_squared_int":
				in["left"], in["right"] = []any{int64(0), int64(2)}, []any{int64(2), int64(4)}
			case "metrics.inverse_probability_weighted_effect_int":
				in["rows"] = []any{al.Inputs{"treated": false, "outcome": int64(1), "propensity_numerator": int64(1), "propensity_denominator": int64(2)}, al.Inputs{"treated": true, "outcome": int64(3), "propensity_numerator": int64(1), "propensity_denominator": int64(2)}}
			case "optimization.synthetic_control_grid_int":
				in["targets"], in["donors"] = []any{int64(1)}, []any{[]any{int64(0), int64(2)}}
				in["pre_count"], in["grid_total"] = int64(1), int64(2)
			case "metrics.regression_discontinuity_local_linear_int":
				in["rows"] = []any{al.Inputs{"running": int64(-2), "outcome": int64(0)}, al.Inputs{"running": int64(-1), "outcome": int64(1)}, al.Inputs{"running": int64(0), "outcome": int64(4)}, al.Inputs{"running": int64(1), "outcome": int64(5)}}
				in["threshold"], in["bandwidth"] = int64(0), int64(2)
			case "metrics.cluster_robust_mean_variance_int":
				in["rows"] = []any{al.Inputs{"cluster": int64(0), "outcome": int64(1)}, al.Inputs{"cluster": int64(1), "outcome": int64(3)}}
			case "api.audit_saved_offset_pages":
				in["pages"] = []any{al.Inputs{"offset":int64(6),"observed_count":int64(2)},al.Inputs{"offset":int64(0),"observed_count":int64(3)},al.Inputs{"offset":int64(2),"observed_count":int64(2)},al.Inputs{"offset":int64(9),"observed_count":int64(0)}}
				in["total"] = int64(10)
			case "http.audit_saved_content_decode_stages":
				in["codings"] = []any{"gzip","br"}
				in["stages"] = []any{al.Inputs{"coding":"BR","input_bytes":int64(30),"output_bytes":int64(20)},al.Inputs{"coding":"br","input_bytes":int64(19),"output_bytes":int64(100)}}
				in["wire_bytes"] = int64(30)
				in["body_bytes"] = int64(101)
			case "html.project_authored_popover_bindings":
				in["html"] = "<button popovertarget=\"details\" popovertargetaction=\"SHOW\">Open</button><div id=\"details\" popover=\"manual\"></div><input popovertarget=\"unknown\">"
			case "html.project_table_column_group_ranges":
				in["html"] = "<table><colgroup span=2></colgroup><colgroup><col><col span=3></colgroup><tr><td>x</td></tr></table>"
				in["index"] = int64(0)
			case "html.project_authored_direction_scopes":
				in["html"] = "<main dir=RTL><p>text</p><span dir=auto><b>words</b></span></main>"
			case "openapi.project_saved_security_requirement_shape":
				in["text"] = "{\"openapi\":\"3.1.0\",\"security\":[{\"outer\":[\"tag\"]}],\"paths\":{\"/records\":{\"get\":{\"security\":[{\"one\":[\"x\",\"y\"],\"two\":[]},{}]}}}}"
				in["method"] = "GET"
				in["path"] = "/records"
			case "optimization.replay_blocked_tandem_int":
				in["durations"] = []any{[]any{int64(1), int64(5), int64(1)}, []any{int64(1), int64(1), int64(2)}, []any{int64(2), int64(1), int64(1)}}
			case "optimization.true_grid_regions":
				in["grid"] = []any{[]any{true, true, true, false}, []any{true, false, true, false}, []any{true, true, true, false}, []any{false, false, false, true}}
			case "metrics.audit_weighted_service_prefix_int":
				in["weights"] = []any{int64(2), int64(1), int64(1)}
				in["work"] = []any{al.Inputs{"owner": int64(2), "units": int64(3)}, al.Inputs{"owner": int64(0), "units": int64(4)}, al.Inputs{"owner": int64(1), "units": int64(1)}}
			case "optimization.layout_aligned_power_of_two_blocks_int":
				in["sizes"] = []any{int64(2), int64(8), int64(4), int64(2)}
				in["base"] = int64(3)
			case "optimization.minimize_cyclic_aggregate_peak_int":
				in["base"] = []any{int64(1), int64(8), int64(-1)}
				in["shifted"] = []any{int64(7), int64(-3), int64(2)}
			case "optimization.maximum_disjoint_pairs_under_sum_int":
				in["values"] = []any{int64(6), int64(-2), int64(2), int64(7), int64(1), int64(3)}
				in["limit"] = int64(5)
			case "records.enumerate_frequent_itemsets_int":
				in["transactions"] = []any{}
				in["max_size"] = int64(1)
				in["min_support"] = int64(1)
			case "records.evaluate_itemset_association_rules_int":
				in["transactions"] = []any{al.Inputs{"items": []any{}}}
				in["rules"] = []any{}
			case "records.build_itemset_inclusion_edges":
				in["sets"] = []any{}
			case "records.select_diverse_itemset_coverage_int":
				in["rows"] = []any{}
				in["weights"] = []any{}
				in["limit"] = int64(1)
			case "records.compute_itemset_closures":
				in["transactions"] = []any{}
				in["queries"] = []any{}
			case "records.compare_itemset_support_int":
				in["left"] = []any{al.Inputs{"items": []any{}}}
				in["right"] = []any{al.Inputs{"items": []any{}}}
				in["queries"] = []any{}
			case "archive.decode_ar_members":
				in["bytes_base64"] = "ITxhcmNoPgp4LyAgICAgICAgICAgICAgMCAgICAgICAgICAgMCAgICAgMCAgICAgNjQ0ICAgICAxICAgICAgICAgYApBCg=="
			case "archive.encode_ar_members":
				in["records"] = []any{al.Inputs{"name": "x", "mtime": int64(0), "uid": int64(0), "gid": int64(0), "mode": int64(420), "data_base64": "QQ=="}}
			case "image.decode_psd_raw_samples":
				in["bytes_base64"] = "OEJQUwABAAAAAAAAAAEAAAABAAAAAQAIAAEAAAAAAAAAAAAAAAAAAEE="
			case "image.encode_psd_raw_samples":
				in["image"] = al.Inputs{"width": int64(1), "height": int64(1), "channels": int64(1), "samples_base64": "QQ=="}
			case "encoding.lz4_block_decode_bytes":
				in["bytes_base64"] = "EEE="
				in["expected_size"] = int64(1)
			case "encoding.lz4_block_encode_bytes":
				in["bytes_base64"] = "QQ=="
			case "metrics.multiclass_matthews_squared_int":
				in["rows"], in["class_count"] = []any{al.Inputs{"actual": int64(0), "predicted": int64(0)}, al.Inputs{"actual": int64(1), "predicted": int64(1)}}, int64(2)
			case "metrics.quadratic_weighted_kappa_int":
				in["rows"], in["class_count"] = []any{al.Inputs{"left": int64(0), "right": int64(0)}, al.Inputs{"left": int64(2), "right": int64(1)}}, int64(3)
			case "metrics.intraclass_absolute_agreement_int":
				in["ratings"] = []any{[]any{int64(1), int64(1)}, []any{int64(3), int64(3)}}
			case "metrics.interval_krippendorff_alpha_int":
				in["units"] = []any{al.Inputs{"ratings": []any{int64(0), int64(2)}}}
			case "metrics.two_group_logrank_statistic_int":
				in["observations"] = []any{al.Inputs{"time": int64(1), "group": int64(1), "event": true}, al.Inputs{"time": int64(2), "group": int64(0), "event": true}}
			case "metrics.competing_risk_incidence_int":
				in["cause_count"], in["observations"] = int64(2), []any{al.Inputs{"time": int64(1), "cause": int64(1)}, al.Inputs{"time": int64(2), "cause": int64(2)}}
			case "html.project_authored_autocomplete_sections":
				in["html"] = "<input autocomplete=\"SECTION-Box shipping postal-code\"><input autocomplete=\"section-box work email\"><select autocomplete=off></select>"
			case "html.audit_authored_aria_ownership":
				in["html"] = "<div id=a aria-owns=\"b missing\"></div><div id=b aria-owns=a></div>"
			case "http.audit_saved_preflight_methods_headers":
				in["method"] = "PUT"
				in["requested_headers"] = []any{"X-Count","X-Note"}
				in["allowed_methods"] = []any{"GET","PUT"}
				in["allowed_headers"] = []any{"x-count"}
			case "api.project_saved_json_patch_footprint":
				in["text"] = "[{\"op\":\"move\",\"from\":\"/a~1b/x\",\"path\":\"/a~1b/y\"},{\"op\":\"test\",\"path\":\"\",\"value\":null},{\"op\":\"copy\",\"from\":\"/x\",\"path\":\"/z/v\"}]"
			case "openapi.project_saved_schema_composition":
				in["text"] = "{\"openapi\":\"3.1.0\",\"components\":{\"schemas\":{\"Item\":{\"oneOf\":[true,{\"not\":{\"$ref\":\"#/components/schemas/Other\"}}],\"allOf\":[{\"type\":\"object\"}]}}}}"
				in["name"] = "Item"
			case "xml.project_effective_space_policy":
				in["text"] = "<r xml:space=\"preserve\"><a/><b xml:space=\"default\"><c/></b><d space=\"default\"/></r>"
			case "optimization.minimum_cost_multicover_int":
				in["requirements"] = []any{int64(2), int64(1)}
				in["sets"] = []any{al.Inputs{"cost": int64(2), "targets": []any{int64(0)}}, al.Inputs{"cost": int64(3), "targets": []any{int64(0), int64(1)}}, al.Inputs{"cost": int64(1), "targets": []any{int64(1)}}}
			case "optimization.stable_ordinal_preferences":
				in["left"] = []any{[]any{int64(0), int64(1)}, []any{int64(0), int64(1)}, []any{int64(1)}}
				in["right"] = []any{[]any{int64(1), int64(0)}, []any{int64(0), int64(2), int64(1)}}
			case "optimization.minimum_refuel_stops_int":
				in["target"] = int64(18)
				in["initial"] = int64(6)
				in["stations"] = []any{al.Inputs{"tick": int64(2), "fuel": int64(4)}, al.Inputs{"tick": int64(5), "fuel": int64(7)}, al.Inputs{"tick": int64(12), "fuel": int64(6)}}
			case "metrics.nested_trace_exclusive_ticks_int":
				in["events"] = []any{al.Inputs{"kind": "enter", "tick": int64(-2)}, al.Inputs{"kind": "enter", "tick": int64(0)}, al.Inputs{"kind": "exit", "tick": int64(3)}, al.Inputs{"kind": "exit", "tick": int64(5)}}
			case "optimization.bottleneck_perfect_assignment_int":
				in["matrix"] = []any{[]any{int64(1), int64(6)}, []any{int64(6), int64(9)}}
			case "optimization.maximum_fixed_cardinality_tree_pruning_int":
				in["nodes"] = []any{al.Inputs{"parent": int64(-1), "weight": int64(-2)}, al.Inputs{"parent": int64(0), "weight": int64(-3)}, al.Inputs{"parent": int64(0), "weight": int64(2)}, al.Inputs{"parent": int64(1), "weight": int64(10)}}
				in["count"] = int64(3)
			case "records.extract_nested_object_columns":
				in["rows"] = []any{}
				in["columns"] = []any{al.Inputs{"name": "x", "path": []any{"a", "b"}}}
			case "records.restore_nested_object_columns":
				in["data"] = al.Inputs{"columns": []any{al.Inputs{"name": "x", "path": []any{"a", "b"}}}, "rows": []any{}}
			case "records.partition_scalar_collections":
				in["rows"] = []any{}
				in["field"] = "x"
				in["needles"] = []any{}
				in["mode"] = "all"
			case "records.group_array_category_counts":
				in["rows"] = []any{}
				in["group_field"] = "g"
				in["array_field"] = "a"
			case "records.align_nested_child_arrays":
				in["rows"] = []any{}
				in["left_array"] = "a"
				in["right_array"] = "b"
				in["left_fields"] = []any{"id"}
				in["right_fields"] = []any{"id"}
			case "records.flatten_rectangular_tensor_field_int":
				in["rows"] = []any{}
				in["field"] = "x"
				in["shape"] = []any{int64(1)}
			case "file.decode_ogg_packets":
				in["bytes_base64"] = "T2dnUwAGAAAAAAAAAAABAAAAAAAAADRFFWABAUE="
			case "file.encode_ogg_packets":
				in["stream"] = al.Inputs{"serial": int64(1), "packets": []any{al.Inputs{"data_base64": "QQ==", "granule_position": "0"}}}
			case "file.decode_pcap_packet_payloads":
				in["bytes_base64"] = "1MOyoQIABAAAAAAAAAAAAEAAAAABAAAAAQAAAAIAAAABAAAAAQAAAEE="
			case "file.encode_pcap_packet_payloads":
				in["capture"] = al.Inputs{"endian": "little", "resolution": "microseconds", "snaplen": int64(64), "link_type": int64(1), "packets": []any{al.Inputs{"seconds": int64(1), "fraction": int64(2), "original_length": int64(1), "data_base64": "QQ=="}}}
			case "image.decode_ico_rgba32":
				in["bytes_base64"] = "AAABAAEAAQEAAAEAIAAwAAAAFgAAACgAAAABAAAAAgAAAAEAIAAAAAAABAAAAAAAAAAAAAAAAAAAAAAAAAADAgH/AAAAAA=="
			case "image.encode_ico_rgba32":
				in["image"] = al.Inputs{"width": int64(1), "height": int64(1), "rgba_base64": "AQID/w==", "and_mask_base64": "AAAAAA=="}
			case "math.subset_zeta_transform_int", "math.divisor_zeta_transform_int":
				in["values"], in["inverse"] = []any{int64(1), int64(2)}, false
			case "math.polynomial_chebyshev_coefficients_int":
				in["coefficients"] = []any{int64(0), int64(0), int64(1)}
			case "math.matrix_smith_invariants_int":
				in["matrix"] = []any{[]any{int64(2), int64(0)}, []any{int64(0), int64(4)}}
			case "math.modular_linear_system_prime_int":
				in["matrix"], in["rhs"], in["prime"] = []any{[]any{int64(2)}}, []any{int64(1)}, int64(5)
			case "math.finite_difference_table_int":
				in["samples"] = []any{int64(1), int64(4), int64(9)}
			case "html.project_authored_datalist_bindings":
				in["html"] = "<input list=x><datalist id=x><option value=hidden><option></datalist><input list=y><input list=z><p id=z></p>"
			case "html.project_fieldset_legends":
				in["html"] = "<fieldset disabled=false><legend>Outer <b>fields</b></legend><input><fieldset><select></select></fieldset></fieldset>"
			case "html.project_output_dependency_edges":
				in["html"] = "<input id=a><output for=\"missing a\"></output>"
			case "html.project_table_caption_records":
				in["html"] = "<table><caption>Daily <b>summary</b></caption><tr><td><table><tr><td>nested</td></tr></table></td></tr><tr><td>row2</td></tr></table>"
			case "http.audit_saved_trailer_declarations":
				in["declared"] = []any{"x-summary, X-Count","x-footer"}
				in["observed"] = []any{"X-Footer","x-summary","x-summary","x-orphan"}
			case "openapi.project_saved_operation_tags":
				in["text"] = "{\"openapi\":\"3.1.0\",\"tags\":[{\"name\":\"global\"},{\"name\":\"selected\"}],\"paths\":{\"/a\":{\"get\":{\"tags\":[\"selected\",\"local\"]}}}}"
				in["method"] = "GET"
				in["path"] = "/a"
			case "optimization.minimum_weighted_tardiness_int":
				in["jobs"] = []any{al.Inputs{"duration":int64(3),"due":int64(3),"weight":int64(1)},al.Inputs{"duration":int64(1),"due":int64(1),"weight":int64(3)},al.Inputs{"duration":int64(2),"due":int64(4),"weight":int64(2)}}
			case "optimization.preemptive_deadline_feasibility_int":
				in["jobs"] = []any{al.Inputs{"release":int64(-2),"deadline":int64(4),"duration":int64(4)},al.Inputs{"release":int64(0),"deadline":int64(1),"duration":int64(1)}}
			case "optimization.permutation_minimum_swaps_int":
				in["order"] = []any{int64(2),int64(0),int64(3),int64(1)}
			case "metrics.reference_reuse_distance_int":
				in["references"] = []any{int64(1),int64(-1),int64(1),int64(1),int64(2),int64(-1)}
			case "optimization.capped_integer_max_min_shares_int":
				in["demands"] = []any{int64(1),int64(9),int64(9),int64(0)}
				in["budget"] = int64(8)
			case "optimization.minimum_adjacent_merge_cost_int":
				in["weights"] = []any{int64(3),int64(1),int64(5),int64(2)}
			case "records.sweep_keyed_interval_memberships_int", "records.overlay_keyed_interval_priorities_int", "records.group_time_weighted_categories_int":
				in["intervals"] = []any{}
			case "records.full_join_keyed_interval_timelines_int":
				in["left"] = []any{}
				in["right"] = []any{}
			case "records.match_keyed_timed_event_patterns_int":
				in["rows"] = []any{}
				in["pattern"] = []any{"x"}
				in["max_gap"] = int64(0)
				in["max_span"] = int64(0)
			case "records.fold_grouped_state_machine":
				in["rows"] = []any{}
				in["transitions"] = []any{}
				in["initial"] = "start"
			case "file.decode_fits_integer_image":
				in["bytes_base64"] = base64.StdEncoding.EncodeToString([]byte("SIMPLE  =                    T                                                  BITPIX  =                    8                                                  NAXIS   =                    1                                                  NAXIS1  =                    1                                                  END                                                                             " + strings.Repeat(" ", 2480) + "\x01" + strings.Repeat("\x00", 2879)))
			case "file.encode_fits_integer_image":
				in["image"] = al.Inputs{"bitpix": int64(8), "shape": []any{int64(1)}, "values": []any{int64(1)}}
			case "file.decode_netcdf_classic_integer_variable":
				in["bytes_base64"] = "Q0RGAQAAAAAAAAAAAAAAAAAAAAAAAAAAAAAACwAAAAEAAAABeAAAAAAAAAAAAAAAAAAAAAAAAAEAAAAEAAAAQAEAAAA="
			case "file.encode_netcdf_classic_integer_variable":
				in["variable"] = al.Inputs{"name": "x", "dimensions": []any{}, "kind": "int8", "values": []any{int64(1)}}
			case "image.decode_sun_raster_rgb24":
				in["bytes_base64"] = "WaZqlQAAAAEAAAABAAAAGAAAAAQAAAADAAAAAAAAAAABAgMA"
			case "image.encode_sun_raster_rgb24":
				in["image"] = al.Inputs{"width": int64(1), "height": int64(1), "order": "rgb", "rgb_base64": "AQID"}
			case "probability.uniform_occupancy_pmf_int":
				in["boxes"], in["draws"] = int64(2), int64(2)
			case "probability.first_success_pmf_int":
				in["trials"] = []any{al.Inputs{"numerator": int64(1), "denominator": int64(2)}}
			case "probability.independent_system_reliability_int":
				in["nodes"] = []any{al.Inputs{"kind": "leaf", "numerator": int64(1), "denominator": int64(2)}}
			case "optimization.maximum_series_reliability_budget_int":
				in["groups"], in["budget"] = []any{al.Inputs{"options": []any{al.Inputs{"cost": int64(1), "numerator": int64(1), "denominator": int64(2)}}}}, int64(1)
			case "metrics.lagged_state_transition_matrix_int":
				in["samples"], in["state_count"], in["lag"] = []any{int64(0), int64(1)}, int64(2), int64(1)
			case "metrics.cross_event_lag_histogram_int":
				in["left"], in["right"], in["boundaries"] = []any{int64(0)}, []any{int64(1)}, []any{int64(0), int64(2)}
			case "html.project_form_label_associations":
				in["html"] = "<label for=\"amount\">Amount</label><form id=\"f\"><input id=\"amount\" value=\"not emitted\"><input id=\"unlabelled\"><label for=\"amount\">Amount again</label></form>"
				in["form_id"] = "f"
			case "html.project_table_row_groups":
				in["html"] = "<table><thead><tr><th>title</th></tr></thead><tbody><tr><td>row</td></tr><tr><td>row</td></tr></tbody><tfoot></tfoot></table>"
				in["index"] = int64(0)
			case "http.audit_saved_exchange_correlation":
				in["requests"] = []any{"one","two","last"}
				in["responses"] = []any{al.Inputs{"key":"two","status":int64(103)},al.Inputs{"key":"one","status":int64(201)},al.Inputs{"key":"two","status":int64(200)},al.Inputs{"key":"orphan","status":int64(404)}}
			case "http.decode_saved_proxy_status_shape":
				in["values"] = []any{"\"fixture, internal\";error=connection_timeout;received-status=502;details=\"not emitted\", second;received-status=200"}
			case "openapi.compile_saved_scalar_query_rule":
				in["text"] = "{\"openapi\":\"3.1.0\",\"paths\":{\"/a\":{\"parameters\":[{\"in\":\"query\",\"name\":\"flag\",\"required\":true,\"schema\":{\"type\":\"boolean\"}}],\"get\":{\"parameters\":[{\"in\":\"query\",\"name\":\"flag\",\"schema\":{\"type\":\"boolean\"}},{\"in\":\"query\",\"name\":\"n\",\"required\":true,\"schema\":{\"type\":\"integer\",\"format\":\"int64\"}}]}}}}"
				in["method"] = "GET"
				in["path"] = "/a"
			case "html.project_selected_boolean_attributes":
				in["html"] = "<button disabled=\"false\">Authored attribute</button><button hidden>Second</button>"
				in["selector"] = "button"
				in["attributes"] = []any{"disabled","hidden"}
			case "optimization.maximum_true_grid_rectangle":
				in["grid"] = []any{}
			case "optimization.minimum_dag_path_cover":
				in["node_count"], in["edges"] = int64(0), []any{}
			case "optimization.first_fit_two_resource_bins_int":
				in["items"], in["capacity_a"], in["capacity_b"] = []any{}, int64(1), int64(1)
			case "optimization.maximum_interval_slot_matching_int":
				in["requests"], in["slots"] = []any{}, []any{}
			case "optimization.solve_difference_constraints_int":
				in["variable_count"], in["constraints"] = int64(0), []any{}
			case "metrics.audit_replica_failure_scenarios_int":
				in["node_count"], in["required"], in["placements"], in["scenarios"] = int64(0), []any{}, []any{}, []any{}
			case "records.generate_compound_block_candidates":
				in["left"] = []any{}
				in["right"] = []any{}
				in["passes"] = []any{al.Inputs{"name": "p", "left_fields": []any{"x"}, "right_fields": []any{"x"}}}
			case "records.score_candidate_field_evidence_int":
				in["left"] = []any{}
				in["right"] = []any{}
				in["pairs"] = []any{}
				in["rules"] = []any{al.Inputs{"left_field": "x", "right_field": "x", "match_weight": int64(1), "mismatch_weight": int64(-1)}}
			case "records.resolve_constrained_entity_links":
				in["nodes"] = []any{}
				in["edges"] = []any{}
				in["cannot_link"] = []any{}
			case "records.compare_entity_partitions":
				in["before"] = []any{}
				in["after"] = []any{}
			case "records.assign_entity_continuity_labels":
				in["before"] = []any{}
				in["after"] = []any{}
				in["min_overlap"] = int64(1)
			case "records.materialize_entity_field_evidence":
				in["rows"] = []any{}
				in["entities"] = []any{}
				in["id_field"] = "id"
				in["fields"] = []any{"x"}
			case "image.decode_pcx_rgb24":
				in["bytes_base64"] = "CgUBCAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAADAgAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAABAAIAAwA="
			case "image.encode_pcx_rgb24":
				in["image"] = al.Inputs{"width": int64(1), "height": int64(1), "rgb_base64": "AQID"}
			case "image.decode_tiff_uncompressed_samples":
				in["bytes_base64"] = "SUkqAAgAAAAKAAABBAABAAAAAQAAAAEBBAABAAAAAQAAAAIBAwABAAAACAAAAAMBAwABAAAAAQAAAAYBAwABAAAAAQAAABEBBAABAAAAhgAAABUBAwABAAAAAQAAABYBBAABAAAAAQAAABcBBAABAAAAAQAAABwBAwABAAAAAQAAAAAAAAAB"
			case "image.encode_tiff_uncompressed_samples":
				in["image"] = al.Inputs{"width": int64(1), "height": int64(1), "channels": int64(1), "endian": "little", "samples_base64": "AQ=="}
			case "file.decode_caf_pcm16_samples":
				in["bytes_base64"] = "Y2FmZgABAABkZXNjAAAAAAAAACBAv0AAAAAAAGxwY20AAAAAAAAAAgAAAAEAAAABAAAAEGRhdGEAAAAAAAAABgAAAAD//w=="
			case "file.encode_caf_pcm16_samples":
				in["audio"] = al.Inputs{"endian": "big", "channels": int64(1), "frames": int64(1), "sample_rate": int64(8000), "samples": []any{int64(-1)}}
			case "math.matrix_permanent_int", "math.matrix_symmetric_inertia_int", "math.matrix_column_orthogonal_basis_int":
				in["matrix"] = []any{[]any{int64(2), int64(1)}, []any{int64(1), int64(2)}}
			case "metrics.mahalanobis_squared_int":
				in["samples"], in["query"] = []any{[]any{int64(0)}, []any{int64(2)}}, []any{int64(3)}
			case "math.matrix_ridge_regression_int":
				in["matrix"], in["rhs"] = []any{[]any{int64(1)}, []any{int64(1)}}, []any{int64(1), int64(3)}
				in["lambda_numerator"], in["lambda_denominator"] = int64(2), int64(1)
			case "math.matrix_sylvester_solve_int":
				in["left"], in["right"], in["rhs"] = []any{[]any{int64(1)}}, []any{[]any{int64(2)}}, []any{[]any{int64(3)}}
			case "http.project_saved_har_timings":
				in["text"] = "{\"log\":{\"version\":\"1.2\",\"entries\":[{\"time\":14,\"timings\":{\"blocked\":-1,\"dns\":1,\"connect\":5,\"send\":1,\"wait\":7,\"receive\":1,\"ssl\":3},\"request\":{\"url\":\"https://fixture.invalid/private-marker\"}}]}}"
			case "http.group_saved_content_type_observations":
				in["rows"] = []any{al.Inputs{"values":[]any{"TEXT/plain;charset=UTF-8"}},al.Inputs{"values":[]any{}},al.Inputs{"values":[]any{"image/png"}},al.Inputs{"values":[]any{"text/plain"}}}
			case "openapi.audit_saved_operation_observations":
				in["text"] = "{\"openapi\":\"3.1.0\",\"paths\":{\"/a\":{\"get\":{\"responses\":{\"204\":{},\"2XX\":{}}}}}}"
				in["rows"] = []any{al.Inputs{"method":"GET","path":"/a","status":int64(204)},al.Inputs{"method":"GET","path":"/a","status":int64(299)},al.Inputs{"method":"GET","path":"/a","status":int64(400)},al.Inputs{"method":"POST","path":"/a","status":int64(200)}}
			case "api.audit_saved_replay_outcomes":
				in["expected"] = []any{al.Inputs{"case":"one","status":int64(200),"min_bytes":int64(0),"max_bytes":int64(0)},al.Inputs{"case":"two","status":int64(201),"min_bytes":int64(2),"max_bytes":int64(3)},al.Inputs{"case":"three","status":int64(204),"min_bytes":int64(0),"max_bytes":int64(0)}}
				in["observed"] = []any{al.Inputs{"case":"two","status":int64(201),"body_bytes":int64(0)},al.Inputs{"case":"one","status":int64(200),"body_bytes":int64(0)},al.Inputs{"case":"extra","status":int64(200),"body_bytes":int64(1)}}
			case "html.project_saved_text_blocks":
				in["html"] = "<h1>Title</h1><blockquote><p>Quote</p></blockquote><template><p>Ignore</p></template><p>Last</p>"
			case "xml.project_qualified_path_attribute_presence":
				in["text"] = "<r><a flag=\"\"/><a/><a flag=\"private-marker\"/><b><a flag=\"ignored\"/></b></r>"
				in["path"] = []any{al.Inputs{"local":"r","namespace":""},al.Inputs{"local":"a","namespace":""}}
				in["columns"] = []any{al.Inputs{"attribute":al.Inputs{"local":"flag","namespace":""},"output":"marker"}}
			case "optimization.minimum_late_jobs_int", "optimization.weighted_completion_order_int":
				in["jobs"] = []any{}
			case "metrics.audit_directed_flow_balance_int":
				in["expected_net_out"], in["edges"] = []any{}, []any{}
			case "metrics.audit_directed_latency_triangles_int":
				in["latencies"] = []any{}
			case "metrics.audit_binary_rule_coverage_int":
				in["feature_count"], in["rules"] = int64(0), []any{}
			case "metrics.audit_assignment_pair_swaps_int":
				in["costs"], in["assignment"] = []any{}, []any{}
			case "records.materialize_snapshot_presence_int":
				in["keys"] = []any{"a"}
				in["snapshots"] = []any{al.Inputs{"at": int64(0), "complete": true}}
				in["observed"] = []any{}
			case "records.extract_presence_spell_windows_int":
				in["keys"] = []any{"a"}
				in["ticks"] = []any{int64(0)}
				in["rows"] = []any{al.Inputs{"key": "a", "at": int64(0), "status": "present"}}
				in["end"] = int64(1)
			case "records.count_snapshot_presence_transitions_int", "records.build_observed_presence_cohorts_int":
				in["keys"] = []any{"a"}
				in["ticks"] = []any{int64(0)}
				in["rows"] = []any{al.Inputs{"key": "a", "at": int64(0), "status": "present"}}
			case "records.align_ranked_list_positions", "records.plan_keyed_rank_reorder":
				in["before"] = []any{}
				in["after"] = []any{}
			case "file.decode_iso_bmff_boxes":
				in["bytes_base64"] = "AAAACGZyZWU="
			case "file.encode_iso_bmff_boxes":
				in["records"] = []any{al.Inputs{"type": "free", "size_mode": "32", "data_base64": ""}}
			case "file.decode_ebml_elements":
				in["bytes_base64"] = "gYFB"
			case "file.encode_ebml_elements":
				in["records"] = []any{al.Inputs{"id_hex": "81", "size_bytes": int64(1), "data_base64": "QQ=="}}
			case "file.decode_pcapng_enhanced_packets":
				in["bytes_base64"] = "Cg0NChwAAABNPCsaAQAAAP//////////HAAAAA=="
			case "file.encode_pcapng_enhanced_packets":
				in["capture"] = al.Inputs{"endian": "little", "interfaces": []any{}, "packets": []any{}}
			case "math.pade_approximant_int":
				in["coefficients"], in["numerator_degree"], in["denominator_degree"] = []any{int64(1), int64(1), int64(1)}, int64(1), int64(1)
			case "math.polynomial_bernstein_bounds_int":
				in["coefficients"] = []any{int64(1), int64(2)}
			case "math.polynomial_root_bisection_int":
				in["coefficients"], in["iterations"] = []any{int64(-2), int64(0), int64(1)}, int64(4)
				in["lower"], in["upper"] = al.Inputs{"numerator": int64(1), "denominator": int64(1)}, al.Inputs{"numerator": int64(2), "denominator": int64(1)}
			case "math.romberg_integral_samples_int":
				in["samples"] = []any{int64(0), int64(1), int64(4)}
				in["start"], in["end"] = al.Inputs{"numerator": int64(0), "denominator": int64(1)}, al.Inputs{"numerator": int64(2), "denominator": int64(1)}
			case "optimization.bounded_linear_program_int":
				in["objective"], in["lower"], in["upper"] = []any{int64(1)}, []any{int64(0)}, []any{int64(2)}
				in["constraints"], in["maximize"] = []any{al.Inputs{"coefficients": []any{int64(2)}, "bound": int64(3)}}, true
			case "math.matrix_adjugate_int":
				in["matrix"] = []any{[]any{int64(1), int64(2)}, []any{int64(3), int64(4)}}
			case "openapi.audit_saved_scalar_response_header_inputs":
				in["text"] = "{\"openapi\":\"3.1.0\",\"paths\":{\"/a\":{\"get\":{\"responses\":{\"200\":{\"headers\":{\"X-Count\":{\"required\":true,\"schema\":{\"type\":\"integer\",\"format\":\"int64\"}},\"X-Other\":{\"required\":true,\"schema\":{\"type\":\"boolean\"}}}}}}}}}"
				in["method"] = "GET"
				in["path"] = "/a"
				in["status_selector"] = "200"
				in["observations"] = []any{al.Inputs{"name":"X-COUNT","value":"9223372036854775807"},al.Inputs{"name":"x-extra","value":"private-marker"}}
			case "http.decode_saved_cache_status":
				in["values"] = []any{"\"private cache\";hit;ttl=2;detail=\"not returned\", edge;fwd=miss;stored=?1;collapsed=?0"}
			case "xml.project_namespace_declaration_scopes":
				in["text"] = "<r xmlns=\"urn:a\" xmlns:p=\"urn:p\"><p:x xmlns=\"\"/><y xmlns:p=\"urn:q\"/></r>"
			case "html.project_resource_declarations":
				in["html"] = "<head><script src=\"/app.js\" defer></script><link rel=\"stylesheet\" href=\"/app.css\" media=\"screen\"></head><script>ignored</script>"
			case "html.project_image_map_regions":
				in["html"] = "<map name=\"demo\"><area shape=\"rect\" coords=\"0, 0, 10, 20\" alt=\"Box\"><area shape=\"circle\" coords=\"-1,0,3\"><area shape=\"default\"></map>"
				in["name"] = "demo"
			case "http.compare_saved_header_occurrence_profiles":
				in["before"] = "X-A: 1\r\nX-A: 2\r\nX-B: 3\r\n\r\n"
				in["after"] = "X-C: 4\r\nx-a: changed\r\n\r\n"
			case "metrics.audit_finite_queue_area_int":
				in["windows"] = []any{}
			case "metrics.aligned_batch_padding_int":
				in["batches"], in["alignment"] = []any{}, int64(1)
			case "metrics.marginal_union_intersection_bounds_int":
				in["marginal_basis_points"] = []any{int64(5000)}
			case "metrics.interval_linear_objective_bounds_int":
				in["terms"] = []any{}
			case "metrics.top_k_tie_exposure_bounds_int":
				in["rows"], in["k"] = []any{}, int64(0)
			case "metrics.two_period_crossover_contrasts_int":
				in["rows"] = []any{al.Inputs{"sequence": "AB", "period_1": int64(0), "period_2": int64(1)}, al.Inputs{"sequence": "BA", "period_1": int64(1), "period_2": int64(0)}}
			case "records.score_explicit_linear_models_int":
				in["rows"] = []any{}
				in["models"] = []any{al.Inputs{"name": "m", "intercept": int64(0), "terms": []any{al.Inputs{"field": "x", "coefficient": int64(1)}}}}
			case "records.match_weighted_numeric_neighbors_int":
				in["left"] = []any{}
				in["right"] = []any{}
				in["fields"] = []any{al.Inputs{"field": "x", "weight": int64(1)}}
				in["limit"] = int64(1)
			case "records.fit_empirical_cdf_table_int":
				in["rows"] = []any{al.Inputs{"x": int64(0)}}
				in["field"] = "x"
			case "records.apply_empirical_cdf_table_int":
				in["rows"] = []any{}
				in["field"] = "x"
				in["reference"] = al.Inputs{"total": int64(1), "bins": []any{al.Inputs{"value": int64(0), "count": int64(1)}}}
			case "records.materialize_pairwise_complete_samples_int":
				in["rows"] = []any{}
				in["pairs"] = []any{al.Inputs{"left_field": "x", "right_field": "y"}}
			case "records.build_group_cross_moment_states_int":
				in["rows"] = []any{}
			case "file.encode_obj_mesh", "file.encode_ply_ascii_mesh", "file.encode_vtk_legacy_mesh":
				in["mesh"] = al.Inputs{"vertices": []any{}, "faces": []any{}}
			case "image.encode_pfm_samples":
				in["image"] = al.Inputs{"width": int64(1), "height": int64(1), "channels": int64(1), "endian": "little", "scale": al.Inputs{"numerator": "1", "denominator": "1"}, "samples": []any{al.Inputs{"bits_hex": "3f800000", "numerator": "1", "denominator": "1"}}}
			case "file.encode_nmea_sentences":
				in["records"] = []any{al.Inputs{"ordinal": int64(0), "talker": "GP", "sentence": "TXT", "fields": []any{"fixture"}}}
			case "file.encode_intel_hex_segments":
				in["document"] = al.Inputs{"segments": []any{al.Inputs{"address": int64(1), "bytes": int64(1), "data_base64": "QQ=="}}, "entry": nil}
			case "math.polynomial_real_root_count_int":
				in["coefficients"], in["lower"], in["upper"] = []any{int64(-1), int64(0), int64(1)}, int64(-2), int64(2)
			case "math.polynomial_integral_rational_int":
				in["coefficients"] = []any{int64(0), int64(1)}
				in["start"], in["end"] = al.Inputs{"numerator": int64(0), "denominator": int64(1)}, al.Inputs{"numerator": int64(1), "denominator": int64(1)}
			case "math.matrix_characteristic_polynomial_int", "math.matrix_nullspace_basis_int", "math.matrix_ldlt_positive_definite_int":
				in["matrix"] = []any{[]any{int64(2), int64(1)}, []any{int64(1), int64(2)}}
			case "math.matrix_least_squares_full_rank_int":
				in["matrix"], in["rhs"] = []any{[]any{int64(1)}, []any{int64(1)}}, []any{int64(1), int64(3)}
			case "http.decode_saved_priority_metadata":
				in["values"] = []any{"u=0","i=?0"}
			case "http.compare_saved_vary_dimensions":
				in["dimensions"], in["before"], in["after"] = []any{"X-One"}, al.Inputs{"X-One":[]any{"v"}}, al.Inputs{"x-one":[]any{"v"}}
			case "html.project_form_scalar_constraints":
				in["html"], in["form_id"] = `<form id="demo"><input type="number" min="-10" max="20" step="2"></form>`, "demo"
			case "html.project_authored_labelledby_text":
				in["html"], in["id"] = `<span id="one">First</span><div id="target" aria-labelledby="one"></div>`, "target"
			case "xml.project_inherited_language_records":
				in["text"], in["target"] = `<r xml:lang="en"><v/></r>`, al.Inputs{"namespace":"","local":"v"}
			case "openapi.audit_saved_response_media_profile":
				in["text"], in["method"], in["path"], in["status"], in["content_type"], in["body_present"] = `{"openapi":"3.1.0","paths":{"/a":{"get":{"responses":{"200":{"content":{"application/json":{}}}}}}}}`, "GET", "/a", int64(200), []any{"application/json"}, true
			case "optimization.two_stage_flow_shop_int":
				in["jobs"] = []any{}
			case "metrics.parallel_scaling_profile_int":
				in["serial_ticks"], in["rows"] = int64(1), []any{}
			case "metrics.ensemble_rank_tie_histogram_int":
				in["cases"] = []any{al.Inputs{"ensemble": []any{int64(0)}, "actual": int64(0)}}
			case "metrics.audit_quantile_crossings_int":
				in["levels_basis_points"], in["rows"] = []any{int64(1000), int64(9000)}, []any{}
			case "metrics.audit_binary_design_aliases_int", "metrics.audit_latin_square_balance_int":
				if spec.Name == "metrics.audit_binary_design_aliases_int" {
					in["runs"] = []any{[]any{int64(0)}}
				} else {
					in["schedule"] = []any{[]any{int64(0)}}
				}
			case "records.partition_by_field_contract":
				in["rows"] = []any{}
				in["rules"] = []any{}
				in["allow_extra"] = true
			case "records.parse_canonical_scalar_columns", "records.convert_affine_integer_fields":
				in["rows"] = []any{}
				in["rules"] = []any{}
			case "records.materialize_sparse_indicator_features":
				in["rows"] = []any{}
				in["features"] = []any{al.Inputs{"name": "f", "field": "x", "value": nil}}
			case "records.expand_sparse_indicator_features":
				in["data"] = al.Inputs{"features": []any{"f"}, "rows": []any{}}
			case "records.match_compound_reference_ordinals":
				in["parents"] = []any{}
				in["children"] = []any{}
				in["parent_fields"] = []any{"id"}
				in["child_fields"] = []any{"parent"}
			case "file.encode_safetensors_integer_tensor":
				in["tensor"] = al.Inputs{"name": "x", "dtype": "I16", "shape": []any{int64(1)}, "values": []any{int64(-1)}}
			case "file.encode_mat_v4_integer_matrix":
				in["matrix"] = al.Inputs{"name": "x", "kind": "int16", "endian": "little", "rows": int64(1), "columns": int64(1), "values": []any{int64(-1)}}
			case "image.encode_netpbm_raw_samples":
				in["image"] = al.Inputs{"width": int64(1), "height": int64(1), "channels": int64(1), "max_sample": int64(255), "samples": []any{int64(1)}}
			case "image.encode_pbm_bitmap":
				in["image"] = al.Inputs{"width": int64(1), "height": int64(1), "bits": []any{int64(1)}}
			case "file.encode_au_pcm16_samples":
				in["audio"] = al.Inputs{"rate_hz": int64(8000), "channels": int64(1), "frames": []any{[]any{int64(-1)}}}
			case "file.encode_stl_binary_triangles":
				in["mesh"] = al.Inputs{"triangles": []any{}}
			case "math.weighted_spanning_tree_sum_int", "math.network_effective_resistance_int", "optimization.maximum_weight_cut_int":
				in["node_count"], in["edges"] = int64(2), []any{al.Inputs{"a": int64(0), "b": int64(1), "weight": int64(2)}}
				if spec.Name == "math.network_effective_resistance_int" {
					in["source"], in["target"] = int64(0), int64(1)
				}
			case "optimization.minimum_graph_coloring_int":
				in["node_count"], in["edges"] = int64(2), []any{al.Inputs{"a": int64(0), "b": int64(1)}}
			case "optimization.maximum_weight_clique_int":
				in["weights"], in["edges"] = []any{int64(1), int64(2)}, []any{al.Inputs{"a": int64(0), "b": int64(1)}}
			case "optimization.minimum_feedback_vertex_set_int":
				in["weights"], in["edges"] = []any{int64(1), int64(2)}, []any{al.Inputs{"from": int64(0), "to": int64(1)}, al.Inputs{"from": int64(1), "to": int64(0)}}
			case "html.project_jsonld_offer_price_records":
				in["html"] = `<script type="application/ld+json">{"@type":"Offer","price":"001.250","priceCurrency":"USD"}</script>`
			case "html.project_scoped_microdata_properties":
				in["html"], in["id"], in["properties"] = `<div id="demo" itemscope><span itemprop="title">Outer</span></div>`, "demo", []any{"title"}
			case "xml.project_schema_location_declarations":
				in["text"] = `<r xmlns:i="http://www.w3.org/2001/XMLSchema-instance" i:schemaLocation="urn:a a.xsd"/>`
			case "http.reconcile_saved_rate_limit_observations":
				in["rows"] = []any{al.Inputs{"observed":int64(1),"reset":int64(9),"limit":int64(100),"remaining":int64(99)}}
			case "http.compare_saved_content_language_sets":
				in["before"], in["after"] = []any{"EN, fr"}, []any{"fr, en"}
			case "openapi.compare_declared_request_media_profiles":
				in["before"], in["after"], in["method"], in["path"] = `{"openapi":"3.1.0","paths":{"/items":{"post":{"requestBody":{"required":true,"content":{"application/json":{}}}}}}}`, `{"openapi":"3.1.0","paths":{"/items":{"post":{"requestBody":{"required":false,"content":{"application/json":{}}}}}}}`, "POST", "/items"
			case "metrics.leave_one_group_weighted_mean_int":
				in["groups"] = []any{al.Inputs{"value": int64(0), "weight": int64(1)}}
			case "metrics.decompose_replicate_sse_int":
				in["groups"] = []any{al.Inputs{"samples": []any{int64(0)}}}
			case "metrics.missing_stratum_standardized_rate_bounds_int":
				in["strata"] = []any{al.Inputs{"target_weight": int64(1), "total": nil, "success": nil}}
			case "metrics.audit_sparse_contingency_margins_int":
				in["cells"], in["row_totals"], in["column_totals"] = []any{}, []any{int64(0)}, []any{int64(0)}
			case "metrics.paired_interval_median_bounds_int":
				in["pairs"] = []any{al.Inputs{"left_lower": int64(0), "left_upper": int64(1), "right_lower": int64(0), "right_upper": int64(1)}}
			case "metrics.leave_one_source_consensus_int":
				in["votes"] = []any{}
			case "records.build_nested_record_forest", "records.materialize_record_tree_paths", "records.index_record_tree_preorder":
				in["rows"] = []any{}
			case "records.flatten_nested_record_forest":
				in["forest"] = []any{}
			case "records.aggregate_record_tree_subtotals_int":
				in["rows"] = []any{}
				in["amount_field"] = "amount"
			case "records.extract_record_tree_subforest":
				in["rows"] = []any{}
				in["roots"] = []any{}
			case "file.encode_edifact_segments":
				in["document"] = al.Inputs{"component": ":", "element": "+", "decimal": ".", "release": "?", "terminator": "'", "segments": []any{al.Inputs{"tag": "UNH", "elements": []any{[]any{"1"}}}}}
			case "file.encode_x12_interchange":
				in["document"] = al.Inputs{"element": "*", "repetition": "^", "component": ":", "terminator": "~", "segments": []any{al.Inputs{"tag": "ISA", "elements": []any{"00", "          ", "00", "          ", "ZZ", "SENDER         ", "ZZ", "RECEIVER       ", "260101", "1200", "^", "00501", "000000001", "0", "P", ":"}}, al.Inputs{"tag": "IEA", "elements": []any{"0", "000000001"}}}}
			case "file.encode_qif_bank_records":
				in["records"] = []any{al.Inputs{"ordinal": int64(0), "date": "2026-01-01", "amount_minor": int64(1)}}
			case "file.encode_ldif_records":
				in["records"] = []any{al.Inputs{"dn": "cn=fixture", "attributes": []any{al.Inputs{"name": "cn", "value": "fixture"}}}}
			case "file.encode_fasta_records":
				in["records"] = []any{al.Inputs{"id": "fixture", "description": "", "sequence": "ACGT"}}
			case "file.encode_fastq_records":
				in["records"] = []any{al.Inputs{"id": "fixture", "description": "", "sequence": "ACGT", "quality": "!!!!"}}
			case "math.integer_partition_count_int":
				in["n"], in["max_part"], in["distinct"] = int64(5), int64(5), false
			case "math.multiset_permutation_rank_int":
				in["sequence"] = []any{int64(2), int64(1), int64(1)}
			case "math.multiset_permutation_unrank_int":
				in["multiset"], in["rank"] = []any{int64(1), int64(2), int64(1)}, "2"
			case "math.linear_congruence_int":
				in["a"], in["b"], in["modulus"] = int64(4), int64(2), int64(6)
			case "optimization.minimum_weight_vertex_cover_tree_int":
				in["weights"], in["edges"] = []any{int64(1), int64(2)}, []any{al.Inputs{"a": int64(0), "b": int64(1)}}
			case "optimization.multiple_choice_budget_int":
				in["budget"], in["groups"] = int64(1), []any{al.Inputs{"options": []any{al.Inputs{"cost": int64(1), "value": int64(2)}}}}
			case "html.project_jsonld_breadcrumb_paths":
				in["html"] = `<script type="application/ld+json">{"@type":"BreadcrumbList","itemListElement":[{"@type":"ListItem","position":1,"name":"First","item":"/first"}]}</script>`
			case "html.project_abbreviation_records":
				in["html"] = `<p><abbr title="Portable Network Graphics">PNG</abbr></p>`
			case "xml.project_linked_attribute_reference_edges":
				in["text"], in["element"], in["id"], in["refs"] = `<r><node id="0001" refs="0002"/><node id="0002"/></r>`, al.Inputs{"local":"node","namespace":""}, al.Inputs{"local":"id","namespace":""}, al.Inputs{"local":"refs","namespace":""}
			case "openapi.compile_saved_response_header_rules":
				in["text"], in["method"], in["path"], in["status_selector"] = `{"openapi":"3.1.0","paths":{"/a":{"get":{"responses":{"200":{"headers":{"X-Count":{"required":true,"schema":{"type":"integer","format":"int64"}}}}}}}}}`, "GET", "/a", "200"
			case "http.audit_saved_response_status_sequence":
				in["statuses"] = []any{int64(100),int64(103),int64(204)}
			case "http.project_saved_forwarded_shape":
				in["values"] = []any{"for=fictional;proto=https"}
			case "metrics.empirical_service_envelope_int":
				in["service"] = []any{}
			case "metrics.replay_reflected_queue_int":
				in["rows"], in["initial"] = []any{}, int64(0)
			case "metrics.interval_mean_identification_bounds_int":
				in["rows"] = []any{al.Inputs{"lower": int64(0), "upper": nil}}
			case "metrics.transit_variation_int":
				in["rows"] = []any{}
			case "metrics.lorenz_concentration_curve_int":
				in["loads"] = []any{int64(1)}
			case "metrics.two_cause_cumulative_incidence_int":
				in["observations"] = []any{}
			case "records.build_group_moment_states_int", "records.merge_group_frequency_tables_int":
				in["rows"] = []any{}
			case "records.merge_group_moment_states_int", "records.finalize_group_moment_states_int":
				in["states"] = []any{}
			case "records.assign_cost_balanced_group_shards_int":
				in["rows"] = []any{}
				in["shard_count"] = int64(1)
			case "records.plan_atomic_group_batches_int":
				in["rows"] = []any{}
				in["capacity"] = int64(1)
			case "file.decode_mboxrd_messages":
				in["bytes_base64"] = "RnJvbSBmaXh0dXJlIGRhdGUKU3ViamVjdDogZml4dHVyZQoKYm9keQo="
			case "file.encode_mboxrd_messages":
				in["records"] = []any{al.Inputs{"envelope": "From fixture date", "message_base64": "eAo="}}
			case "file.decode_aiff_pcm16_samples":
				in["bytes_base64"] = "Rk9STQAAADBBSUZGQ09NTQAAABIAAQAAAAEAEEAL+gAAAAAAAABTU05EAAAACgAAAAAAAAAAAAE="
			case "file.encode_aiff_pcm16_samples":
				in["audio"] = al.Inputs{"channels": int64(1), "frames": int64(1), "sample_rate": int64(8000), "samples": []any{int64(1)}}
			case "file.decode_netstring_sequence":
				in["bytes_base64"] = "MTpBLA=="
			case "file.encode_netstring_sequence":
				in["items"] = []any{"QQ=="}
			case "math.planar_polygon_lattice_counts_int":
				in["points"] = []any{al.Inputs{"x": int64(0), "y": int64(0)}, al.Inputs{"x": int64(2), "y": int64(0)}, al.Inputs{"x": int64(0), "y": int64(2)}}
			case "math.planar_clip_segment_rectangle_int":
				in["a"], in["b"] = al.Inputs{"x": int64(-1), "y": int64(1)}, al.Inputs{"x": int64(3), "y": int64(1)}
				in["rectangle"] = al.Inputs{"x1": int64(0), "y1": int64(0), "x2": int64(2), "y2": int64(2)}
			case "math.planar_convex_intersection_area_int":
				in["left"] = []any{al.Inputs{"x": int64(0), "y": int64(0)}, al.Inputs{"x": int64(2), "y": int64(0)}, al.Inputs{"x": int64(0), "y": int64(2)}}
				in["right"] = in["left"]
			case "math.bezier_evaluate_rational_int":
				in["points"] = []any{al.Inputs{"x": int64(0), "y": int64(0)}, al.Inputs{"x": int64(2), "y": int64(2)}}
				in["numerator"], in["denominator"] = int64(1), int64(2)
			case "optimization.huffman_code_lengths_int":
				in["weights"] = []any{int64(1), int64(2), int64(3)}
			case "optimization.maximum_bounded_subarray_int":
				in["samples"], in["min_length"], in["max_length"] = []any{int64(-1), int64(3), int64(2)}, int64(1), int64(2)
			case "http.project_saved_problem_metadata":
				in["text"], in["observed_status"] = `{"title":"Synthetic","status":409}`, int64(409)
			case "openapi.bind_saved_json_response_body":
				in["text"], in["method"], in["path"], in["status"], in["body"] = `{"openapi":"3.1.0","paths":{"/demo":{"get":{"responses":{"200":{"content":{"application/json":{"schema":{"type":"object","additionalProperties":false,"properties":{"n":{"type":"integer","format":"int64"}},"required":["n"]}}}}}}}}}`, "GET", "/demo", int64(200), `{"n":1}`
			case "html.project_authored_meter_progress":
				in["html"] = `<meter min="-5" max="9" value="0"></meter><progress max="10"></progress>`
			case "xml.group_leaf_values_by_parent_name":
				in["text"], in["target"] = `<r><a><v>001</v></a></r>`, al.Inputs{"local":"v","namespace":""}
			case "http.decode_saved_structured_boolean_dictionary":
				in["values"] = []any{"ready, active=?0"}
			case "html.project_authored_quotation_sources":
				in["html"] = `<blockquote cite="/demo"><q>Inner</q></blockquote>`
			case "metrics.circular_transport_cost_int":
				in["rows"], in["period"] = []any{al.Inputs{"position": int64(0), "left": int64(1), "right": int64(1)}}, int64(1)
			case "metrics.importance_weight_support_exact":
				in["weights"] = []any{int64(1)}
			case "metrics.paired_binary_contrast_bounds":
				in["pairs"] = []any{al.Inputs{"left": nil, "right": true}}
			case "metrics.minimal_failure_witness_sets":
				in["sets"] = []any{}
			case "metrics.bounded_single_wrap_counter_delta":
				in["width"], in["rows"], in["max_increment"] = int64(8), []any{}, "255"
			case "metrics.audit_two_anchor_clock_residuals_int":
				in["anchors"], in["samples"] = []any{al.Inputs{"local": int64(0), "reference": int64(0)}, al.Inputs{"local": int64(1), "reference": int64(1)}}, []any{}
			case "records.select_keyset_page":
				in["rows"] = []any{}
				in["key_fields"] = []any{"id"}
				in["key_kinds"] = []any{"string"}
				in["cursor"] = []any{}
				in["limit"] = int64(1)
			case "records.build_scalar_postings":
				in["rows"] = []any{}
				in["field"] = "x"
			case "records.query_posting_quorum":
				in["postings"] = []any{[]any{}}
				in["universe_count"] = int64(0)
				in["quorum"] = int64(1)
			case "records.match_grouped_scalar_patterns":
				in["rows"] = []any{}
				in["group_field"] = "g"
				in["value_field"] = "v"
				in["pattern"] = []any{nil}
			case "records.enumerate_group_windows":
				in["rows"] = []any{}
				in["group_field"] = "g"
				in["width"] = int64(1)
				in["stride"] = int64(1)
			case "records.group_transition_matrix":
				in["rows"] = []any{}
				in["group_field"] = "g"
				in["value_field"] = "v"
			case "file.decode_ntriples_records":
				in["text"] = "<urn:s> <urn:p> \"a\" .\n"
			case "file.encode_ntriples_records":
				in["records"] = []any{al.Inputs{"subject": al.Inputs{"kind": "iri", "value": "urn:s"}, "predicate": al.Inputs{"kind": "iri", "value": "urn:p"}, "object": al.Inputs{"kind": "literal", "value": "a"}}}
			case "file.decode_extended_m3u_playlist":
				in["text"] = "#EXTM3U\n#EXTINF:1,Sample\nliteral:fixture\n"
			case "file.encode_extended_m3u_playlist":
				in["records"] = []any{al.Inputs{"duration_seconds": int64(1), "title": "Sample", "location": "literal:fixture"}}
			case "file.decode_woff1_tables":
				in["bytes_base64"] = "d09GRgABAAAAAABEAAEAAAAAACAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAB0ZXN0AAAAQAAAAAEAAAABQQAAAEEAAAA="
			case "file.encode_woff1_tables":
				in["font"] = al.Inputs{"flavor": int64(65536), "major": int64(0), "minor": int64(0), "tables": []any{al.Inputs{"tag": "test", "data_base64": "QQ=="}}}
			case "math.walsh_hadamard_transform_int", "metrics.haar_multiscale_energy_int":
				in["samples"] = []any{int64(1), int64(2)}
			case "metrics.overlapping_allan_variance_int":
				in["samples"], in["block_size"] = []any{int64(1), int64(2)}, int64(1)
			case "metrics.sample_template_match_counts_int":
				in["samples"], in["template_size"], in["tolerance"] = []any{int64(1), int64(1), int64(2)}, int64(1), int64(0)
			case "metrics.ordinal_pattern_distribution_int":
				in["samples"], in["window"] = []any{int64(1), int64(2), int64(1)}, int64(2)
			case "optimization.segment_least_absolute_deviation_int":
				in["samples"], in["segment_count"] = []any{int64(1), int64(2), int64(5)}, int64(2)
			case "html.project_heading_link_sections":
				in["html"] = `<h2>First</h2><p><a href="#id">Label A</a></p>`
			case "xml.compare_keyed_attribute_observations":
				in["before"], in["after"], in["element"], in["key"], in["attribute"] = `<r><i id="1"/></r>`, `<r><i id="1" v=""/></r>`, al.Inputs{"local":"i","namespace":""}, al.Inputs{"local":"id","namespace":""}, al.Inputs{"local":"v","namespace":""}
			case "openapi.compare_scalar_query_contracts":
				in["before"], in["after"] = []any{al.Inputs{"name":"id","kind":"int64","required":true}}, []any{al.Inputs{"name":"id","kind":"int64","required":false}}
			case "http.decode_saved_origin_request_line":
				in["line"] = "GET /p%2Fq?x=hello+world HTTP/1.1"
			case "http.decode_saved_header_occurrences":
				in["text"] = "X-Test: value\r\nOther: a:b\r\n\r\n"
			case "openapi.project_response_header_matrix":
				in["text"], in["method"], in["path"] = `{"openapi":"3.1.0","paths":{"/a":{"get":{"responses":{"200":{"headers":{"X-Trace":{}}}}}}}}`, "GET", "/a"
			case "metrics.replay_lru_cache", "metrics.offline_optimal_cache_misses":
				in["accesses"], in["capacity"] = []any{}, int64(1)
			case "metrics.replay_capacity_leases_int":
				in["events"], in["capacity"] = []any{}, int64(1)
			case "metrics.decompose_rate_shift_share_int":
				in["strata"] = []any{al.Inputs{"before_total": int64(1), "before_success": int64(0), "after_total": int64(1), "after_success": int64(1)}}
			case "metrics.best_mean_split_sse_int":
				in["samples"], in["minimum_side"] = []any{int64(0), int64(1)}, int64(1)
			case "metrics.bracket_equal_error_threshold_int":
				in["points"], in["positives"], in["negatives"] = []any{al.Inputs{"threshold": int64(0), "false_positive": int64(1), "false_negative": int64(0)}}, int64(1), int64(1)
			case "records.pack_dictionary_field":
				in["rows"] = []any{}
				in["field"] = "x"
			case "records.unpack_dictionary_field":
				in["data"] = al.Inputs{"field": "x", "dictionary": []any{}, "codes": []any{}, "rows": []any{}}
			case "records.align_channel_tick_grid_int":
				in["rows"] = []any{}
				in["channels"] = []any{"a"}
				in["ticks"] = []any{int64(0)}
			case "records.group_source_freshness_int":
				in["rows"] = []any{}
				in["keys"] = []any{"k"}
				in["sources"] = []any{"s"}
				in["cutoff"] = int64(0)
				in["max_age"] = int64(0)
			case "records.keyed_observation_value_ages_int":
				in["rows"] = []any{}
			case "records.group_temporal_value_exposures_int":
				in["rows"] = []any{}
				in["end"] = int64(1)
				in["max_age"] = int64(1)
			case "file.decode_binary_plist_value":
				in["bytes_base64"] = "YnBsaXN0MDBReAgAAAAAAAABAQAAAAAAAAABAAAAAAAAAAAAAAAAAAAACg=="
			case "file.encode_binary_plist_value":
				in["value"] = al.Inputs{"kind": "string", "value": "x"}
			case "file.decode_bibtex_entries":
				in["text"] = "@book{x,title={Test}}"
			case "file.decode_dxf_pairs":
				in["text"] = "0\nSECTION\n2\nHEADER\n0\nENDSEC\n0\nEOF\n"
			case "file.decode_touchstone_s2p":
				in["text"] = "# GHz S RI R 50\n1 0 0 1 0 1 0 0 0\n"
			case "file.decode_sdp_session":
				in["text"] = "v=0\no=- 1 1 IN IP4 127.0.0.1\ns=fixture\nt=0 0\n"
			case "probability.multinomial_count_probability_int":
				in["rows"] = []any{al.Inputs{"weight": int64(1), "count": int64(1)}, al.Inputs{"weight": int64(1), "count": int64(1)}}
			case "probability.beta_binomial_pmf_int":
				in["alpha"], in["beta"], in["trials"] = int64(1), int64(1), int64(2)
			case "probability.markov_expected_first_hit_int", "probability.markov_stationary_irreducible_int":
				in["transition_weights"] = []any{[]any{int64(1), int64(1)}, []any{int64(1), int64(1)}}
				if spec.Name == "probability.markov_expected_first_hit_int" {
					in["targets"] = []any{int64(1)}
				}
			case "optimization.maximum_bipartite_matching_int":
				in["left_count"], in["right_count"], in["edges"] = int64(1), int64(1), []any{al.Inputs{"left": int64(0), "right": int64(0)}}
			case "optimization.minimum_weight_dominating_path_int":
				in["weights"] = []any{int64(1), int64(2), int64(1)}
			case "openapi.prepare_local_request_record":
				in["text"], in["method"], in["template"], in["path_values"], in["query_values"] = `{"openapi":"3.1.0","paths":{"/items/{id}":{"post":{"parameters":[{"name":"id","in":"path","required":true,"schema":{"type":"integer","format":"int64"}}]}}}}`, "POST", "/items/{id}", al.Inputs{"id":int64(1)}, al.Inputs{}
			case "openapi.bind_saved_json_request_body":
				in["text"], in["method"], in["path"], in["body"] = `{"openapi":"3.1.0","paths":{"/items":{"post":{"requestBody":{"content":{"application/json":{"schema":{"type":"object","additionalProperties":false,"properties":{"count":{"type":"integer","format":"int64"}},"required":["count"]}}}}}}}}`, "POST", "/items", `{"count":1}`
			case "html.project_svg_viewbox_records":
				in["html"] = `<svg viewBox="-1 0 24 48" aria-label="Synthetic"><path/></svg>`
			case "html.project_media_track_records":
				in["html"] = `<video><track kind="captions" src="/demo.vtt" srclang="en" default></video>`
			case "xml.project_repeated_child_values":
				in["text"], in["parent"], in["child"] = `<r><p><c>007</c><c/></p></r>`, al.Inputs{"local":"p","namespace":""}, al.Inputs{"local":"c","namespace":""}
			case "http.project_saved_robots_directives":
				in["values"] = []any{"none, NoArchive"}
			case "metrics.censored_latency_slo_bounds_int":
				in["rows"], in["limit"] = []any{al.Inputs{"elapsed": int64(1), "completed": true}}, int64(2)
			case "metrics.simulate_priority_service_int":
				in["jobs"] = []any{}
			case "metrics.shortest_rate_violation_int":
				in["rows"], in["failure_ceiling_basis_points"], in["minimum_rows"] = []any{}, int64(1), int64(1)
			case "metrics.cohort_activity_bounds_int":
				in["cohort"], in["max_age"] = []any{}, int64(0)
			case "metrics.capacity_normalized_jain_exact":
				in["workers"] = []any{al.Inputs{"work": int64(1), "capacity": int64(2)}}
			case "metrics.audit_histogram_refinement_int":
				in["coarse"], in["fine"] = []any{}, []any{}
			case "records.compose_ordinal_lineage":
				in["first"] = []any{}
				in["second"] = []any{}
				in["source_count"] = int64(0)
				in["middle_count"] = int64(0)
				in["target_count"] = int64(0)
			case "records.propagate_lineage_labels":
				in["labels"] = []any{}
				in["links"] = []any{}
				in["target_count"] = int64(0)
			case "records.partition_json_byte_batches":
				in["rows"] = []any{}
				in["max_bytes"] = int64(2)
			case "records.fingerprint_selected_fields", "records.find_compound_key_collisions":
				in["rows"] = []any{}
				in["fields"] = []any{"x"}
			case "records.profile_functional_dependencies":
				in["rows"] = []any{}
				in["determinants"] = []any{"x"}
				in["dependents"] = []any{"y"}
			case "file.decode_matrix_market_integer_coordinates":
				in["text"] = "%%MatrixMarket matrix coordinate integer general\n2 2 1\n1 2 -3\n"
			case "file.encode_matrix_market_integer_coordinates":
				in["matrix"] = al.Inputs{"rows": int64(2), "columns": int64(2), "entries": []any{al.Inputs{"row": int64(1), "column": int64(2), "value": int64(-3)}}}
			case "file.decode_gnu_mo_catalog":
				in["bytes_base64"] = "3hIElQAAAAAAAAAAHAAAABwAAAAAAAAAAAAAAA=="
			case "file.encode_gnu_mo_catalog":
				in["catalog"] = al.Inputs{"endian": "little", "entries": []any{al.Inputs{"id": "hello", "translation": "world"}}}
			case "file.decode_warc_records":
				in["bytes_base64"] = "V0FSQy8xLjANCldBUkMtVHlwZTogcmVzb3VyY2UNCldBUkMtUmVjb3JkLUlEOiA8dXJuOnV1aWQ6Zml4dHVyZT4NCldBUkMtRGF0ZTogMjAyNi0wMS0wMVQwMDowMDowMFoNCkNvbnRlbnQtTGVuZ3RoOiAwDQoNCg0KDQo="
			case "file.encode_warc_records":
				in["records"] = []any{al.Inputs{"version": "WARC/1.0", "headers": []any{al.Inputs{"name": "WARC-Type", "value": "resource"}, al.Inputs{"name": "WARC-Record-ID", "value": "<urn:uuid:fixture>"}, al.Inputs{"name": "WARC-Date", "value": "2026-01-01T00:00:00Z"}, al.Inputs{"name": "Content-Length", "value": "0"}}, "body_base64": ""}}
			case "metrics.pearson_permutation_exact_int", "metrics.leave_one_out_linear_prediction_int":
				in["rows"] = []any{al.Inputs{"x": int64(0), "y": int64(1)}, al.Inputs{"x": int64(1), "y": int64(3)}, al.Inputs{"x": int64(2), "y": int64(5)}}
			case "metrics.partial_pearson_squared_int":
				in["rows"] = []any{al.Inputs{"x": int64(0), "y": int64(1), "control": int64(0)}, al.Inputs{"x": int64(1), "y": int64(3), "control": int64(1)}, al.Inputs{"x": int64(2), "y": int64(5), "control": int64(0)}}
			case "metrics.kendall_concordance_int":
				in["ratings"] = []any{[]any{int64(1), int64(2)}, []any{int64(1), int64(2)}}
			case "optimization.minimum_cost_sequence_labeling_int":
				in["emission_costs"], in["transition_costs"] = []any{[]any{int64(1), int64(0)}}, []any{[]any{int64(0), int64(0)}, []any{int64(0), int64(0)}}
				in["initial_costs"], in["terminal_costs"] = []any{int64(0), int64(0)}, []any{int64(0), int64(0)}
			case "optimization.minimax_regret_choice_int":
				in["costs"] = []any{[]any{int64(0), int64(2)}, []any{int64(3), int64(0)}}
			case "html.project_open_graph_images":
				in["html"] = `<head><meta property="og:image" content="/first"><meta property="og:image:width" content="320"></head>`
			case "html.project_head_icon_candidates":
				in["html"] = `<head><link rel="icon" href="/one" sizes="32x16" type="image/png"></head>`
			case "html.project_authored_refresh_metadata":
				in["html"] = `<head><meta http-equiv="refresh" content="5;URL=/target"></head>`
			case "http.decode_saved_hsts_directives":
				in["values"] = []any{"max-age=1; includeSubDomains"}
			case "xml.join_leaf_text_by_sibling_key":
				in["text"], in["parent"], in["key"], in["value"] = `<r><i><id>0001</id><value>A</value></i></r>`, al.Inputs{"local":"i","namespace":""}, al.Inputs{"local":"id","namespace":""}, al.Inputs{"local":"value","namespace":""}
			case "openapi.audit_declared_required_response_headers":
				in["text"], in["method"], in["path"], in["status_selector"], in["observed_names"] = `{"openapi":"3.1.0","paths":{"/a":{"get":{"responses":{"200":{"headers":{"X-One":{"required":true}}}}}}}}`, "GET", "/a", "200", []any{"X-ONE"}
			case "metrics.cumulative_histogram_delta_int", "metrics.audit_queue_conservation_int":
				in["rows"] = []any{}
			case "metrics.histogram_threshold_bounds_int":
				in["buckets"], in["threshold"] = []any{}, int64(0)
			case "metrics.audit_token_bucket_schedule_int":
				in["rows"], in["capacity"], in["initial"], in["start"], in["refill_per_tick"] = []any{}, int64(1), int64(0), int64(0), int64(0)
			case "metrics.reconcile_partitioned_sli_int":
				in["rows"], in["reported_total"], in["reported_failed"] = []any{}, int64(0), int64(0)
			case "metrics.decompose_latency_stages_int":
				in["ticks"] = []any{int64(0), int64(1)}
			case "records.materialize_experiment_grid_int":
				in["rows"] = []any{}
				in["cases"] = []any{"c"}
				in["variants"] = []any{"a"}
			case "records.pair_experiment_scores_int":
				in["rows"] = []any{al.Inputs{"case": "c", "variant": "a", "score": int64(0)}, al.Inputs{"case": "c", "variant": "b", "score": int64(1)}}
				in["cases"] = []any{"c"}
				in["left"] = "a"
				in["right"] = "b"
			case "records.compare_experiment_win_matrix_int", "records.case_regret_vectors_int":
				in["rows"] = []any{}
				in["cases"] = []any{"c"}
				in["variants"] = []any{"a", "b"}
				in["higher_is_better"] = true
			case "records.materialize_group_fold_split":
				in["rows"] = []any{}
				in["assignments"] = []any{}
				in["group_field"] = "g"
				in["holdout_fold"] = int64(0)
			case "records.select_stratified_quota_sample":
				in["rows"] = []any{}
				in["quotas"] = []any{}
				in["id_field"] = "id"
				in["stratum_field"] = "s"
				in["namespace"] = "fixture"
			case "file.encode_ris_records":
				in["records"] = []any{al.Inputs{"type": "BOOK", "fields": []any{al.Inputs{"tag": "TI", "value": "sample"}}}}
			case "file.encode_libsvm_sparse_rows":
				in["rows"] = []any{al.Inputs{"label": "1", "features": []any{al.Inputs{"index": int64(1), "value": "2"}}}}
			case "file.encode_arff_dense_records":
				in["dataset"] = al.Inputs{"relation": "r", "attributes": []any{al.Inputs{"name": "x", "kind": "numeric", "values": []any{}}}, "rows": []any{al.Inputs{"x": "1"}}}
			case "file.encode_gettext_singular_catalog":
				in["records"] = []any{al.Inputs{"context": "", "id": "x", "translation": "y"}}
			case "file.encode_marc21_records":
				in["records"] = []any{al.Inputs{"leader": "00000nam a2200000   4500", "fields": []any{al.Inputs{"tag": "001", "data_base64": "QQ=="}}}}
			case "file.encode_pls_playlist":
				in["records"] = []any{al.Inputs{"index": int64(1), "file": "fixture"}}
			case "design.greedy_pairwise_cover_int":
				in["level_counts"] = []any{int64(2), int64(2)}
			case "design.audit_pairwise_coverage_int":
				in["level_counts"], in["rows"] = []any{int64(2), int64(2)}, []any{al.Inputs{"levels": []any{int64(0), int64(1)}}}
			case "design.d_optimal_subset_int":
				in["candidates"], in["count"] = []any{[]any{int64(1), int64(0)}, []any{int64(1), int64(1)}}, int64(2)
			case "metrics.quantile_forecast_consistency_int":
				in["quantiles"], in["scale"], in["rows"] = []any{int64(1), int64(2)}, int64(3), []any{al.Inputs{"predictions": []any{int64(2), int64(1)}}}
			case "probability.weighted_sum_distribution_int":
				in["left"], in["right"] = []any{al.Inputs{"value": int64(1), "weight": int64(2)}}, []any{al.Inputs{"value": int64(2), "weight": int64(1)}}
			case "optimization.minimum_cost_inventory_plan_int":
				in["periods"] = []any{al.Inputs{"demand": int64(1), "purchase_limit": int64(1), "purchase_cost": int64(1), "holding_cost": int64(0)}}
				in["capacity"], in["initial_stock"], in["terminal_stock"] = int64(1), int64(0), int64(0)
			case "openapi.bind_saved_form_scalar_inputs":
				in["text"], in["method"], in["path"], in["body"] = `{"openapi":"3.1.0","paths":{"/load":{"post":{"requestBody":{"content":{"application/x-www-form-urlencoded":{"schema":{"type":"object","additionalProperties":false,"properties":{"id":{"type":"string"}},"required":["id"]}}}}}}}}`, "POST", "/load", "id=0001"
			case "http.decode_saved_server_timing":
				in["values"] = []any{"db;dur=1.125"}
			case "http.normalize_saved_date_window":
				in["date"], in["expires"], in["last_modified"] = []any{"Thu, 01 Jan 1970 00:00:02 GMT"}, []any{"Thu, 01 Jan 1970 00:00:01 GMT"}, []any{"Thu, 01 Jan 1970 00:00:00 GMT"}
			case "html.project_selected_link_records":
				in["html"], in["selector"] = `<nav><a href="/a">Item A</a></nav>`, "nav > a"
			case "html.project_form_button_labels":
				in["html"], in["form_id"] = `<form id="s"><button type="submit">Send</button></form>`, "s"
			case "xml.group_leaf_text_by_qualified_attribute":
				in["text"], in["element"], in["attribute"] = `<r xmlns:q="urn:q"><a q:group="0001">A</a></r>`, al.Inputs{"local":"a","namespace":""}, al.Inputs{"local":"group","namespace":"urn:q"}
			case "metrics.request_error_budget_exact":
				in["total"], in["failed"], in["target_basis_points"] = int64(10), int64(1), int64(9000)
			case "metrics.apdex_exact_int":
				in["samples"], in["satisfied_max"], in["tolerated_max"] = []any{int64(1)}, int64(1), int64(2)
			case "metrics.rank_bucket_bounds_int":
				in["buckets"], in["rank"] = []any{al.Inputs{"lower": int64(0), "upper": int64(2), "count": int64(1)}}, int64(1)
			case "metrics.weighted_concurrency_duration_histogram_int":
				in["intervals"] = []any{}
			case "metrics.retry_amplification_exact":
				in["attempts"] = []any{int64(1)}
			case "metrics.audit_deadline_outcomes_int":
				in["rows"], in["as_of"] = []any{}, int64(0)
			case "records.resolve_weighted_scalar_votes":
				in["rows"] = []any{}
				in["weights"] = []any{al.Inputs{"source": "a", "weight": int64(1)}}
				in["min_weight"] = int64(1)
			case "records.source_overlap_matrix":
				in["rows"] = []any{}
				in["sources"] = []any{"a", "b"}
			case "records.match_weighted_field_evidence":
				in["left"] = []any{}
				in["right"] = []any{}
				in["fields"] = []any{al.Inputs{"field": "x", "weight": int64(1)}}
				in["min_weight"] = int64(1)
			case "records.match_mutual_best_pairs_int":
				in["pairs"] = []any{}
			case "records.group_field_presence_patterns":
				in["rows"] = []any{}
				in["group_field"] = "g"
				in["fields"] = []any{"x"}
			case "records.keyed_numeric_change_vectors_int":
				in["before"] = []any{}
				in["after"] = []any{}
				in["key_field"] = "id"
				in["fields"] = []any{"x"}
			case "file.decode_ris_records":
				in["text"] = "TY  - JOUR\nTI  - sample\nER  - \n"
			case "file.decode_libsvm_sparse_rows":
				in["text"] = "+1 1:2.5 3:-4e-1\n"
			case "file.decode_arff_dense_records":
				in["text"] = "@relation r\n@attribute x numeric\n@data\n1\n"
			case "file.decode_gettext_singular_catalog":
				in["text"] = "msgid \"x\"\nmsgstr \"y\"\n"
			case "file.decode_marc21_directory":
				in["bytes_base64"] = "MDAwNDNuYW0gYTIyMDAwMzcgICA0NTAwMDAxMDAwNTAwMDAwHmFiY2QeHQ=="
			case "file.decode_pls_playlist":
				in["text"] = "[playlist]\nFile1=fixture\nNumberOfEntries=1\nVersion=2\n"
			case "metrics.factorial_two_level_effects_int":
				in["rows"] = []any{al.Inputs{"levels": []any{int64(-1)}, "response": int64(1)}, al.Inputs{"levels": []any{int64(1)}, "response": int64(3)}}
			case "metrics.blocked_treatment_effect_int":
				in["rows"] = []any{al.Inputs{"block": int64(0), "treatment": int64(0), "response": int64(1)}, al.Inputs{"block": int64(0), "treatment": int64(1), "response": int64(3)}}
			case "metrics.jackknife_ratio_of_sums_int":
				in["rows"] = []any{al.Inputs{"numerator": int64(1), "denominator": int64(1)}, al.Inputs{"numerator": int64(3), "denominator": int64(1)}}
			case "metrics.grouped_residual_decomposition_int":
				in["rows"] = []any{al.Inputs{"group": int64(1), "actual": int64(0), "predicted": int64(1)}}
			case "optimization.minimum_cost_transport_int":
				in["supply"], in["demand"], in["costs"] = []any{int64(1)}, []any{int64(1)}, []any{[]any{int64(2)}}
			case "optimization.minimum_identical_machine_makespan_int":
				in["durations"], in["machines"] = []any{int64(2), int64(3)}, int64(2)
			case "openapi.prepare_saved_scalar_query":
				in["text"], in["method"], in["path"], in["values"] = `{"openapi":"3.1.0","paths":{"/demo":{"post":{"parameters":[{"name":"count","in":"query","required":true,"schema":{"type":"integer","format":"int64"}}]}}}}`, "POST", "/demo", al.Inputs{"count": int64(1)}
			case "openapi.audit_declared_request_media":
				in["text"], in["method"], in["path"], in["content_type"], in["body_present"] = `{"openapi":"3.1.0","paths":{"/demo":{"post":{"requestBody":{"required":true,"content":{"application/json":{}}}}}}}`, "POST", "/demo", []any{"application/json"}, true
			case "http.decode_saved_sse_events":
				in["text"] = "event: update\ndata: A\n\n"
			case "http.decode_saved_chunked_body":
				in["wire_base64"] = "Mg0KAEENCjMNCkINCg0KMA0KDQo="
			case "http.choose_saved_language_offer":
				in["values"], in["offers"] = []any{"en;q=0.5,fr;q=0.750"}, []any{"en-GB", "fr-CA"}
			case "html.project_table_header_associations":
				in["html"], in["index"] = `<table><tr><th id="region">Region</th></tr><tr><td headers="region">7</td></tr></table>`, int64(0)
			case "test.decode_saved_ctest_progress", "test.decode_saved_libtest_rows", "build.decode_saved_eslint_compact", "build.decode_saved_lcov_lines", "logs.decode_saved_docker_json_metadata":
				in["text"] = ""
			case "build.decode_saved_mypy_summary":
				in["text"] = "Success: no issues found in 2 source files"
			case "records.match_keyed_interval_overlaps_int":
				in["left"] = []any{}
				in["right"] = []any{}
			case "records.subtract_keyed_intervals_int":
				in["candidates"] = []any{}
				in["blockers"] = []any{}
			case "records.assign_interval_lanes_int":
				in["intervals"] = []any{}
			case "records.group_hysteresis_int":
				in["rows"] = []any{}
				in["group_field"] = "g"
				in["value_field"] = "v"
				in["low"] = int64(0)
				in["high"] = int64(1)
				in["initial"] = false
			case "records.group_value_transition_pairs", "records.group_materialize_value_runs":
				in["rows"] = []any{}
				in["group_field"] = "g"
				in["value_field"] = "v"
			case "file.decode_edifact_segments":
				in["text"] = "UNH+1+ABC:D'UNT+2+1'"
			case "file.decode_x12_interchange":
				in["text"] = "ISA*00*          *00*          *ZZ*SENDER         *ZZ*RECEIVER       *260101*1200*^*00501*000000001*0*P*:~IEA*0*000000001~"
			case "file.decode_qif_bank_records":
				in["text"] = "!Type:Bank\nD2026-01-01\nT-1.25\n^\n"
			case "file.decode_ldif_records":
				in["text"] = "dn: cn=a\ncn: a\n"
			case "file.decode_fasta_records":
				in["text"] = ">sample\nACGT\n"
			case "file.decode_fastq_records":
				in["text"] = "@sample\nACGT\n+\n!!!!\n"
			case "metrics.mann_whitney_exact_int", "metrics.ks_two_sample_exact_int", "metrics.permutation_mean_difference_int":
				in["left"], in["right"] = []any{int64(0), int64(1)}, []any{int64(1), int64(2)}
			case "metrics.binary_runs_test_exact_int":
				in["samples"] = []any{int64(0), int64(1), int64(0), int64(1)}
			case "optimization.minimum_cost_assignment_int":
				in["costs"] = []any{[]any{int64(2), int64(1)}, []any{int64(1), int64(2)}}
			case "optimization.maximum_weight_independent_path_int":
				in["weights"] = []any{int64(3), int64(6), int64(3)}
			case "html.project_select_option_labels":
				in["html"], in["id"] = `<select id="s"><option>First</option></select>`, "s"
			case "html.project_details_disclosures":
				in["html"] = `<details open><summary>Outer</summary></details>`
			case "html.project_landmark_paths":
				in["html"] = `<main><nav aria-label="Top"></nav></main>`
			case "html.audit_local_fragment_targets":
				in["html"] = `<a href="#x">A</a><p id="x"></p>`
			case "html.compare_form_control_shapes":
				in["before"], in["after"], in["form_id"] = `<form id="f"><input name="a"></form>`, `<form id="f"><input name="b"></form>`, "f"
			case "html.project_navigation_link_groups":
				in["html"] = `<nav><a href="#about">About</a></nav>`
			case "linux.decode_saved_proc_limits":
				in["text"] = "Limit Soft Limit Hard Limit Units"
			case "linux.decode_saved_smaps_rollup":
				in["text"] = "1000-2000 ---p 00000000 00:00 0 [rollup]\nRss: 3 kB\nPss: 2 kB"
			case "linux.decode_saved_schedstat", "linux.decode_saved_file_nr":
				in["text"] = "1 2 3"
			case "linux.decode_saved_df_posix_kib":
				in["text"] = "Filesystem 1024-blocks Used Available Capacity Mounted on"
			case "linux.decode_saved_cgroup_pids":
				in["current"], in["maximum"], in["events"] = "2", "max", "max 0"
			case "records.diff_membership_sets":
				in["before"] = []any{}
				in["after"] = []any{}
			case "records.apply_membership_deltas":
				in["base"] = []any{}
				in["deltas"] = []any{}
			case "records.cross_tabulate_scalars":
				in["rows"] = []any{}
				in["row_field"] = "r"
				in["column_field"] = "c"
			case "records.group_rolling_extrema_int", "records.group_rolling_change_count":
				in["rows"] = []any{}
				in["group_field"] = "g"
				in["value_field"] = "v"
				in["width"] = int64(1)
			case "records.group_coalesce_intervals_int":
				in["intervals"] = []any{}
			case "file.encode_xdr_record":
				in = al.Inputs{"schema": []any{al.Inputs{"field": "n", "kind": "int32"}}, "values": al.Inputs{"n": int64(7)}}
			case "file.encode_avro_primitive_record":
				in = al.Inputs{"schema": []any{al.Inputs{"field": "n", "kind": "int"}}, "values": al.Inputs{"n": int64(7)}}
			case "file.encode_resp2_value":
				in["document"] = al.Inputs{"value": int64(7)}
			case "file.encode_sqlite_record_payload":
				in["fields"] = []any{al.Inputs{"serial": int64(8), "kind": "integer", "value": int64(0)}}
			case "file.decode_postgresql_copy_binary":
				in = al.Inputs{"columns": int64(1), "data": "UEdDT1BZCv8NCgAAAAAAAAAAAP//"}
			case "file.encode_postgresql_copy_binary":
				in = al.Inputs{"columns": int64(1), "rows": []any{}}
			case "probability.poisson_binomial_pmf_int":
				in["trials"] = []any{al.Inputs{"numerator": int64(1), "denominator": int64(2)}}
			case "probability.hypergeometric_pmf_int":
				in["population"], in["successes"], in["draws"] = int64(4), int64(2), int64(2)
			case "probability.markov_steps_int", "probability.markov_first_hit_cdf_int":
				in["initial_weights"], in["transition_weights"], in["steps"] = []any{int64(1), int64(0)}, []any{[]any{int64(1), int64(1)}, []any{int64(0), int64(1)}}, int64(2)
				if spec.Name == "probability.markov_first_hit_cdf_int" {
					in["targets"] = []any{int64(1)}
				}
			case "metrics.rolling_beta_int":
				in["rows"], in["window"] = []any{al.Inputs{"x": int64(0), "y": int64(1)}, al.Inputs{"x": int64(2), "y": int64(5)}}, int64(2)
			case "metrics.drawdown_episodes_int":
				in["samples"] = []any{int64(3), int64(1), int64(3)}
			case "html.project_jsonld_named_properties":
				in["html"], in["type"], in["fields"] = `<script type="application/ld+json">{"@type":"Article","name":"Example"}</script>`, "Article", []any{"name"}
			case "html.project_authored_download_links":
				in["html"] = `<a href="/sample" download="">File</a>`
			case "http.compare_saved_media_parameters":
				in["before"], in["after"] = []any{"text/plain;charset=UTF-8"}, []any{"text/plain"}
			case "http.audit_saved_method_status_body":
				in["method"], in["status"], in["body_bytes"] = "CONNECT", int64(200), int64(4)
			case "openapi.project_declared_operation_links":
				in["text"], in["method"], in["path"], in["status_selector"] = `{"openapi":"3.1.0","paths":{"/a":{"get":{"responses":{"200":{"links":{"metadata":{"operationId":"describe"}}}}}},"/b":{"get":{"operationId":"describe"}}}}`, "GET", "/a", "200"
			case "feed.normalize_enclosure_declarations":
				in["rows"] = []any{al.Inputs{"id": "0007", "length": "0009", "media": "IMAGE/PNG"}}
			case "linux.decode_saved_statm_pages":
				in["text"] = "1 2 3 4 0 5 0"
			case "linux.decode_saved_uptime_ticks":
				in["text"] = "1.00 2.00"
			case "linux.decode_saved_net_dev":
				in["text"] = "Inter-| Receive | Transmit\n face | bytes packets errs drop fifo frame compressed multicast | bytes packets errs drop fifo colls carrier compressed"
			case "linux.decode_saved_diskstats":
				in["text"] = ""
			case "linux.decode_saved_cpu_stat":
				in["text"] = "usage_usec 2\nuser_usec 1\nsystem_usec 1"
			case "linux.decode_saved_memory_stat_bytes":
				in["text"] = "anon 1\nfile 2"
			case "records.build_checked_field_patches":
				in["before"] = []any{}
				in["after"] = []any{}
				in["key_field"] = "id"
			case "records.invert_checked_field_patches":
				in["patches"] = []any{}
				in["key_field"] = "id"
			case "records.expand_match_pairs":
				in["left"] = []any{}
				in["right"] = []any{}
				in["pairs"] = []any{}
			case "records.factor_representative_rows":
				in["rows"] = []any{}
			case "records.expand_representative_rows":
				in["representatives"] = []any{}
				in["mapping"] = []any{}
			case "records.group_rolling_distinct_count":
				in["rows"] = []any{}
				in["group_field"] = "g"
				in["value_field"] = "v"
				in["width"] = int64(1)
			case "file.decode_bson_document":
				in["data"] = "BQAAAAA="
			case "file.decode_sqlite_record_payload":
				in["data"] = "Agg="
			case "file.decode_resp2_value":
				in["data"] = "OjcNCg=="
			case "file.encode_bson_document":
				in["document"] = al.Inputs{"document": []any{}}
			case "file.decode_xdr_record":
				in = al.Inputs{"data": "AAAABw==", "schema": []any{al.Inputs{"field": "n", "kind": "int32"}}}
			case "file.decode_avro_primitive_record":
				in = al.Inputs{"data": "Dg==", "schema": []any{al.Inputs{"field": "n", "kind": "int"}}}
			case "math.polynomial_compose_int":
				in["outer"], in["inner"] = []any{int64(1), int64(2)}, []any{int64(1), int64(1)}
			case "math.polynomial_resultant_int":
				in["left"], in["right"] = []any{int64(-2), int64(1)}, []any{int64(-3), int64(1)}
			case "math.polynomial_deflate_int":
				in["coefficients"], in["root"] = []any{int64(4), int64(-4), int64(1)}, int64(2)
			case "math.integer_nth_root_int":
				in["value"], in["degree"] = int64(10), int64(2)
			case "math.rational_continued_fraction_int":
				in["numerator"], in["denominator"] = int64(-7), int64(3)
			case "math.bounded_diophantine_count_int":
				in["a"], in["b"], in["c"] = int64(2), int64(3), int64(6)
				in["x_min"], in["x_max"], in["y_min"], in["y_max"] = int64(0), int64(6), int64(0), int64(6)
			case "html.project_selected_data_records":
				in["html"], in["selector"], in["columns"] = `<article data-id="007"></article>`, "article", []any{al.Inputs{"attribute": "data-id", "output": "id"}}
			case "xml.project_named_leaf_values":
				in["text"], in["target"] = `<root><item>007</item></root>`, al.Inputs{"namespace": "", "local": "item"}
			case "http.normalize_saved_deprecation_window":
				in["deprecation"], in["sunset"], in["as_of"] = []any{"@-1"}, []any{"Thu, 01 Jan 1970 00:00:00 GMT"}, int64(-1)
			case "http.audit_saved_partial_content_window":
				in["content_range"], in["complete_length"], in["start"], in["end_exclusive"], in["body_bytes"] = []any{"bytes 10-19/100"}, int64(100), int64(10), int64(20), int64(9)
			case "openapi.bind_saved_scalar_path_inputs":
				in["text"], in["method"], in["template"], in["saved_path"] = `{"openapi":"3.1.0","paths":{"/items/{id}":{"get":{"parameters":[{"in":"path","name":"id","required":true,"schema":{"type":"integer","format":"int64"}}]}}}}`, "GET", "/items/{id}", "/items/1"
			case "openapi.project_declared_server_template_variables":
				in["text"] = `{"openapi":"3.1.0","paths":{},"servers":[{"url":"https://{region}.example.invalid","variables":{"region":{"default":"eu"}}}]}`
			case "math.planar_polygon_centroid_int", "math.planar_minimum_area_rectangle_int":
				in["points"] = []any{al.Inputs{"x": int64(0), "y": int64(0)}, al.Inputs{"x": int64(2), "y": int64(0)}, al.Inputs{"x": int64(0), "y": int64(2)}}
			case "math.planar_rectangle_iou_int":
				in["left"], in["right"] = al.Inputs{"x1": int64(0), "y1": int64(0), "x2": int64(2), "y2": int64(2)}, al.Inputs{"x1": int64(1), "y1": int64(1), "x2": int64(3), "y2": int64(3)}
			case "math.planar_triangle_barycentric_int":
				in["point"], in["a"], in["b"], in["c"] = al.Inputs{"x": int64(1), "y": int64(1)}, al.Inputs{"x": int64(0), "y": int64(0)}, al.Inputs{"x": int64(2), "y": int64(0)}, al.Inputs{"x": int64(0), "y": int64(2)}
			case "math.planar_affine_map_int":
				in["correspondences"] = []any{al.Inputs{"source": al.Inputs{"x": int64(0), "y": int64(0)}, "target": al.Inputs{"x": int64(0), "y": int64(0)}}, al.Inputs{"source": al.Inputs{"x": int64(1), "y": int64(0)}, "target": al.Inputs{"x": int64(1), "y": int64(0)}}, al.Inputs{"source": al.Inputs{"x": int64(0), "y": int64(1)}, "target": al.Inputs{"x": int64(0), "y": int64(1)}}}
				in["queries"] = []any{al.Inputs{"x": int64(1), "y": int64(1)}}
			case "math.planar_segment_distance_int":
				in["a"], in["b"], in["c"], in["d"] = al.Inputs{"x": int64(0), "y": int64(0)}, al.Inputs{"x": int64(2), "y": int64(0)}, al.Inputs{"x": int64(0), "y": int64(2)}, al.Inputs{"x": int64(2), "y": int64(2)}
			case "build.decode_saved_go_benchmark", "build.decode_saved_du_kib":
				in["text"] = ""
			case "build.decode_saved_ninja_stats":
				in["text"] = "metric count avg (us) total (ms)"
			case "build.decode_saved_posix_time":
				in["text"] = "real 0\nuser 0\nsys 0"
			case "test.decode_saved_pytest_counts":
				in["text"] = "no tests ran in 0.00s"
			case "linux.decode_saved_vmstat_rows":
				in["text"] = "procs -----------memory---------- ---swap-- -----io---- -system-- -------cpu-------\nr b swpd free buff cache si so bi bo in cs us sy id wa st"
			case "records.range_join_int":
				in["points"], in["ranges"] = []any{al.Inputs{"key": "x", "at": int64(0)}}, []any{al.Inputs{"key": "x", "start": int64(0), "end": int64(1)}}
			case "records.join_nearest_keyed_int":
				in["left"], in["right"], in["tolerance"] = []any{al.Inputs{"key": "x", "at": int64(0)}}, []any{al.Inputs{"key": "x", "at": int64(1)}}, int64(1)
			case "records.match_scalar_templates":
				in["rows"], in["templates"] = []any{al.Inputs{"x": nil}}, []any{al.Inputs{"x": nil}}
			case "records.classify_integer_rules":
				in["rows"], in["rules"] = []any{al.Inputs{"x": int64(0)}}, []any{al.Inputs{"name": "A", "conditions": []any{al.Inputs{"field": "x", "min": int64(0), "max": int64(1)}}}}
			case "records.match_tag_sets":
				in["left"], in["right"], in["numerator"], in["denominator"] = []any{al.Inputs{"tags": []any{"a"}}}, []any{al.Inputs{"tags": []any{"a"}}}, int64(1), int64(1)
			case "records.apply_checked_field_patches":
				in["base"], in["key_field"], in["patches"] = []any{al.Inputs{"id": "x"}}, "id", []any{al.Inputs{"key": "x", "field": "v", "before": al.Inputs{"present": false, "value": nil}, "after": al.Inputs{"present": true, "value": nil}}}
			case "image.decode_pbm_bitmap":
				in["data"] = "UDQKMSAxCoA="
			case "image.decode_pfm_samples":
				in["data"] = "UGYKMSAxCi0xLjAKAAAAPw=="
			case "file.decode_au_pcm16_samples":
				in["data"] = "LnNuZAAAABgAAAACAAAAAwAAH0AAAAAB//8="
			case "file.decode_intel_hex_segments":
				in["text"] = ":00000001FF\n"
			case "file.decode_motorola_srec_segments":
				in["text"] = "S104000001FA\nS9030000FC\n"
			case "file.decode_nmea_sentences":
				in["text"] = "$GPGLL,1*4D\n"
			case "html.project_figure_records":
				in["html"] = `<figure><img src="img.png" alt=""><figcaption>A figure</figcaption></figure>`
			case "html.extract_marked_code_blocks":
				in["html"], in["class"] = `<pre><code class="go">a &lt; b</code></pre>`, "go"
			case "xml.project_qualified_attribute_tokens":
				in["text"], in["element"], in["attribute"] = `<r xmlns:q="urn:q"><a q:tags="one two"/></r>`, al.Inputs{"local": "a", "namespace": ""}, al.Inputs{"local": "tags", "namespace": "urn:q"}
			case "http.choose_saved_representation_variant":
				in["accept"], in["accept_encoding"], in["variants"] = []any{"text/html"}, []any{"gzip"}, []any{al.Inputs{"media": "text/html", "coding": "gzip"}}
			case "http.decode_cors_metadata_shape":
				in["allow_origin"], in["allow_credentials"] = []any{"*"}, []any{"true"}
			case "openapi.project_declared_form_fields":
				in["text"], in["method"], in["path"] = `{"openapi":"3.1.0","paths":{"/demo":{"post":{"requestBody":{"content":{"application/x-www-form-urlencoded":{"schema":{"type":"object","additionalProperties":false,"properties":{"n":{"type":"integer","format":"int64"}},"required":["n"]}}}}}}}}`, "POST", "/demo"
			case "math.planar_convex_hull_int", "math.planar_closest_pair_int", "math.planar_simplify_polyline_int":
				in["points"] = []any{al.Inputs{"x": int64(0), "y": int64(0)}, al.Inputs{"x": int64(1), "y": int64(1)}}
				if spec.Name == "math.planar_simplify_polyline_int" {
					in["tolerance_squared"] = int64(0)
				}
			case "math.planar_segment_intersection_int":
				in["a"], in["b"], in["c"], in["d"] = al.Inputs{"x": int64(0), "y": int64(0)}, al.Inputs{"x": int64(2), "y": int64(2)}, al.Inputs{"x": int64(0), "y": int64(2)}, al.Inputs{"x": int64(2), "y": int64(0)}
			case "math.planar_point_segment_distance_int":
				in["point"], in["a"], in["b"] = al.Inputs{"x": int64(1), "y": int64(1)}, al.Inputs{"x": int64(0), "y": int64(0)}, al.Inputs{"x": int64(2), "y": int64(0)}
			case "math.planar_rectangle_union_area_int":
				in["rectangles"] = []any{al.Inputs{"x1": int64(0), "y1": int64(0), "x2": int64(1), "y2": int64(1)}}
			case "linux.decode_saved_meminfo_bytes":
				in["text"] = "MemTotal: 2 kB"
			case "linux.decode_saved_loadavg":
				in["text"] = "0.10 0.20 0.30 1/2 3"
			case "linux.decode_saved_pressure":
				in["text"] = "some avg10=0.00 avg60=0.00 avg300=0.00 total=1"
			case "linux.decode_saved_cpu_max":
				in["text"] = "max 100000"
			case "linux.decode_saved_memory_events":
				in["text"] = "low 0\nhigh 0\nmax 0\noom 0\noom_kill 0"
			case "linux.decode_saved_io_stat":
				in["text"] = ""
			case "records.reassemble_parallel_arrays":
				in["rows"], in["row_count"], in["fields"] = []any{al.Inputs{"row_ordinal": int64(0), "element_ordinal": int64(0), "values": al.Inputs{"x": int64(1)}}}, int64(1), []any{"x"}
			case "records.reassemble_interval_pieces_int":
				in["pieces"] = []any{al.Inputs{"interval_ordinal": int64(0), "piece": int64(0), "start": int64(0), "end": int64(1)}}
			case "records.unfactor_common_fields":
				in["data"] = al.Inputs{"shared": al.Inputs{"x": int64(1)}, "residual": []any{al.Inputs{}}}
			case "records.merge_sparse_column_tables":
				in["tables"] = []any{al.Inputs{"row_count": int64(1), "columns": []any{al.Inputs{"field": "x", "ordinals": []any{int64(0)}, "values": []any{int64(1)}}}}}
			case "records.pivot_sum_int":
				in["rows"], in["columns"] = []any{al.Inputs{"key": "x", "column": "A", "value": int64(1)}}, []any{"A"}
			case "records.select_rows_in_windows_int":
				in["rows"], in["field"], in["windows"] = []any{al.Inputs{"at": int64(0)}}, "at", []any{al.Inputs{"start": int64(0), "end": int64(1)}}
			case "file.decode_safetensors_integer_tensor":
				in = al.Inputs{"name": "x", "data": "NQAAAAAAAAB7IngiOnsiZHR5cGUiOiJVOCIsInNoYXBlIjpbMV0sImRhdGFfb2Zmc2V0cyI6WzAsMV19ff8="}
			case "file.decode_mat_v4_integer_matrix":
				in["data"] = "MgAAAAEAAAABAAAAAAAAAAIAAAB4AP8="
			case "file.encode_idx_integer_tensor":
				in = al.Inputs{"kind": "uint8", "shape": []any{int64(1)}, "values": []any{int64(7)}}
			case "image.encode_farbfeld_rgba16":
				in = al.Inputs{"width": int64(1), "height": int64(1), "rgba16": []any{int64(0), int64(1), int64(2), int64(65535)}}
			case "image.encode_xpm2_rgba":
				in = al.Inputs{"width": int64(1), "height": int64(1), "rgba_base64": "AQID/w=="}
			case "image.decode_netpbm_raw_samples":
				in["data"] = "UDUKMSAxCjI1NQr/"
			case "html.project_selected_text_fields":
				in["html"], in["fields"] = "<p>x</p>", []any{al.Inputs{"name": "x", "selector": "p", "required": true}}
			case "html.project_named_meta_fields":
				in["html"], in["names"] = "<head><meta name=x content=y></head>", []any{"x"}
			case "html.extract_hreflang_alternates":
				in["html"] = `<head><link rel=alternate hreflang=en href="/en"></head>`
			case "xml.project_scalar_content_runs":
				in["text"], in["target"] = "<p>x<a/>y</p>", al.Inputs{"local": "p", "namespace": ""}
			case "openapi.bind_saved_scalar_query_inputs":
				in["text"], in["method"], in["path"], in["query"] = `{"openapi":"3.1.0","paths":{"/":{"get":{"parameters":[{"name":"n","in":"query","required":true,"schema":{"type":"integer","format":"int64"}}]}}}}`, "GET", "/", "n=1"
			case "http.audit_saved_if_range_response":
				in["condition"], in["current_etag"], in["last_modified"], in["status"] = []any{`"x"`}, []any{`"x"`}, al.Inputs{"unix": nil, "strong": false}, int64(206)
			case "optimization.simplex_projection_int":
				in["samples"], in["target"] = []any{int64(1), int64(2)}, int64(1)
			case "optimization.bounded_quadratic_allocation_int":
				in["rows"], in["target"] = []any{al.Inputs{"desired": int64(1), "capacity": int64(2)}}, int64(1)
			case "optimization.isotonic_regression_int":
				in["rows"] = []any{al.Inputs{"value": int64(1), "weight": int64(1)}}
			case "optimization.cluster_1d_k_median_int":
				in["samples"], in["cluster_count"] = []any{int64(1), int64(2)}, int64(1)
			case "optimization.optimal_search_tree_int":
				in["frequencies"] = []any{int64(1), int64(2)}
			case "math.matrix_power_int":
				in["matrix"], in["exponent"] = []any{[]any{int64(2)}}, int64(2)
			case "build.decode_saved_ninja_log":
				in["text"] = "# ninja log v5\n0\t1\t0\tx\ta"
			case "config.audit_saved_hosts_table":
				in["text"] = "127.0.0.1 demo"
			case "config.audit_saved_fstab":
				in["text"] = "disk /demo ext4 rw 0 0"
			case "build.audit_saved_c_preprocessor_definitions":
				in["text"] = "#define X 1"
			case "git.decode_saved_shortstat":
				in["text"] = "1 file changed, 2 insertions(+)"
			case "test.decode_saved_unittest_summary":
				in["text"] = "Ran 1 test in 0.1s\n\nOK"
			case "records.assign_stratified_folds":
				in["rows"], in["fold_count"] = []any{al.Inputs{"stratum": "A"}}, int64(2)
			case "records.prorate_interval_amount_int":
				in["start"], in["end"], in["amount"], in["boundaries"] = int64(0), int64(2), int64(3), []any{int64(1)}
			case "records.group_rank_intervals_int", "records.group_pairwise_deltas_int", "records.group_cumulative_shares_int":
				in["rows"] = []any{al.Inputs{"key": "A", "value": int64(1)}}
			case "records.interpolate_missing_group_values_int":
				in["rows"] = []any{al.Inputs{"key": "A", "at": int64(0), "value": nil}}
			case "encoding.base32_encode_bytes", "encoding.base58btc_encode_bytes", "encoding.windows1252_decode":
				in["data"] = "AAE="
			case "encoding.base32_decode_bytes":
				in["text"] = "AAAQ===="
			case "encoding.base58btc_decode_bytes":
				in["text"] = "12"
			case "encoding.windows1252_encode":
				in["text"] = "€"
			case "html.extract_heading_sections":
				in["html"] = "<h1>X</h1><p>Y</p>"
			case "html.evaluate_selector_contract":
				in["html"], in["rules"] = "<p>x</p>", []any{al.Inputs{"name": "p", "selector": "p", "min": int64(1), "max": int64(1)}}
			case "xml.project_expanded_ancestor_paths":
				in["text"], in["target"] = "<p><x/></p>", al.Inputs{"local": "x", "namespace": ""}
			case "openapi.project_response_status_intervals":
				in["text"], in["method"], in["path"] = `{"openapi":"3.1.0","paths":{"/":{"get":{"responses":{"201":{}}}}}}`, "GET", "/"
			case "http.project_cache_control_budget":
				in["values"], in["scope"] = []any{"max-age=10"}, "shared"
			case "http.project_link_relation_targets":
				in["value"], in["relation"] = "</a>; rel=next", "next"
			case "metrics.durbin_watson_int":
				in["samples"] = []any{int64(1), int64(2)}
			case "metrics.mean_absolute_scaled_error_int":
				in["rows"], in["training"], in["lag"] = []any{al.Inputs{"actual": int64(1), "prediction": int64(0)}}, []any{int64(0), int64(1)}, int64(1)
			case "metrics.symmetric_absolute_percentage_error_int":
				in["rows"] = []any{al.Inputs{"actual": int64(1), "prediction": int64(0)}}
			case "metrics.rolling_median_int":
				in["samples"], in["window"] = []any{int64(1), int64(2)}, int64(2)
			case "metrics.ljung_box_statistic_int":
				in["samples"], in["max_lag"] = []any{int64(1), int64(2)}, int64(1)
			case "metrics.tukey_fences_int":
				in["samples"], in["multiplier"], in["scale"] = []any{int64(1), int64(2)}, int64(3), int64(2)
			case "encoding.utf32_encode":
				in["text"], in["endian"] = "Demo", "little"
			case "encoding.windows1251_encode", "encoding.hex_decode_bytes":
				in["text"] = ""
			case "encoding.ascii85_encode_bytes", "encoding.hex_encode_bytes":
				in["data"] = ""
			case "records.group_frequency_table":
				in["rows"], in["group_field"], in["category_field"] = []any{al.Inputs{"g": "x", "c": "a"}}, "g", "c"
			case "records.group_first_last_change_int":
				in["rows"] = []any{al.Inputs{"key": "x", "at": int64(0), "value": int64(1)}}
			case "records.group_running_distinct":
				in["rows"] = []any{al.Inputs{"key": "x", "item": "a"}}
			case "records.assign_group_sessions_int":
				in["rows"], in["max_gap"] = []any{al.Inputs{"key": "x", "at": int64(0)}}, int64(1)
			case "records.group_interval_integral_int":
				in["rows"] = []any{al.Inputs{"key": "x", "start": int64(0), "end": int64(1), "value": int64(1)}}
			case "records.group_value_shares_int":
				in["rows"] = []any{al.Inputs{"key": "x", "value": int64(1)}}
			case "file.encode_protobuf_wire":
				in["fields"] = []any{al.Inputs{"field": int64(1), "kind": "varint", "value": "1"}}
			case "file.encode_wkb_geometry":
				zero := al.Inputs{"bits_hex": "0000000000000000", "numerator": "0", "denominator": "1"}
				in["geometry"] = al.Inputs{"type": "Point", "coordinates": []any{zero, zero}}
			case "file.encode_nrrd_integer_tensor":
				in = al.Inputs{"kind": "uint8", "shape": []any{int64(1)}, "values": []any{int64(7)}, "endian": "none"}
			case "image.decode_xpm2_rgba":
				in["text"] = "! XPM2\n1 1 1 1\na c #010203\na\n"
			case "image.decode_farbfeld_rgba16":
				in["data"] = "ZmFyYmZlbGQAAAABAAAAAQAAAAEAAv//"
			case "file.decode_vtk_legacy_mesh":
				in["text"] = "# vtk DataFile Version 3.0\nfixture\nASCII\nDATASET POLYDATA\nPOINTS 0 float\nPOLYGONS 0 0\n"
			case "openapi.compile_closed_scalar_body_rule":
				in["text"], in["method"], in["path"], in["body"] = `{"openapi":"3.1.0","paths":{"/demo":{"post":{"requestBody":{"content":{"application/json":{"schema":{"type":"object","additionalProperties":false,"properties":{"n":{"type":"integer","format":"int64"}},"required":["n"]}}}}}}}}`, "POST", "/demo", "request"
			case "html.extract_ordered_list_tree":
				in["html"] = "<ol><li>x</li></ol>"
			case "html.project_picture_source_sets":
				in["html"] = `<picture><source srcset="x.png 1x"><img src="x.png"></picture>`
			case "xml.project_relative_leaf_paths":
				in["text"], in["parent"], in["columns"] = "<p><a>x</a></p>", al.Inputs{"local": "p", "namespace": ""}, []any{al.Inputs{"path": []any{al.Inputs{"local": "a", "namespace": ""}}, "output": "x"}}
			case "http.resolve_saved_byte_range_request":
				in["values"], in["complete_length"] = []any{"bytes=0-1"}, int64(2)
			case "http.reconcile_saved_cache_age":
				in["clock"] = al.Inputs{"sent": int64(0), "received": int64(1), "as_of": int64(2), "date": nil, "age": int64(0)}
			case "math.subset_sum_count_int":
				in["samples"], in["target"] = []any{int64(1), int64(2)}, int64(2)
			case "math.bounded_composition_count_int":
				in["capacities"], in["target"] = []any{int64(1), int64(2)}, int64(2)
			case "math.combination_rank_int":
				in["population"], in["selected"] = int64(3), []any{int64(1)}
			case "math.combination_unrank_int":
				in["population"], in["choose"], in["rank"] = int64(3), int64(1), "1"
			case "optimization.minimum_interval_stabbing_int":
				in["rows"] = []any{al.Inputs{"start": int64(0), "end": int64(1)}}
			case "optimization.minimum_cost_interval_cover_int":
				in["rows"], in["start"], in["end"] = []any{al.Inputs{"start": int64(0), "end": int64(1), "cost": int64(1)}}, int64(0), int64(1)
			case "binary.apply_saved_byte_splices":
				in["data"], in["edits"] = "", []any{}
			case "binary.slice_saved_byte_ranges":
				in["data"], in["ranges"] = "", []any{}
			case "binary.encode_fixed_integer_words":
				in["values"], in["width"], in["signed"], in["endian"] = []any{}, int64(2), true, "little"
			case "binary.encode_uvarint_stream":
				in["values"] = []any{}
			case "binary.pack_set_bit_ordinals":
				in["byte_count"], in["positions"] = int64(0), []any{}
			case "binary.unpack_set_bit_ordinals":
				in["data"] = ""
			case "records.allocate_integer_budget_int":
				in["weights"], in["total"] = []any{int64(1), int64(2)}, int64(4)
			case "records.assign_threshold_bins_int":
				in["rows"], in["field"], in["edges"] = []any{al.Inputs{"x": int64(1)}}, "x", []any{int64(0)}
			case "records.encode_categories":
				in["rows"], in["field"], in["categories"] = []any{al.Inputs{"x": "a"}}, "x", []any{"a"}
			case "records.decode_categories":
				in["codes"], in["field"], in["categories"] = []any{al.Inputs{"ordinal": int64(0), "state": "value", "code": int64(0)}}, "x", []any{"a"}
			case "records.rebase_group_values_int":
				in["rows"], in["baselines"] = []any{al.Inputs{"key": "x", "value": int64(1)}}, []any{al.Inputs{"key": "x", "value": int64(2)}}
			case "records.exact_lag_features_int":
				in["rows"], in["lags"] = []any{al.Inputs{"key": "x", "at": int64(0), "value": int64(1)}}, []any{int64(1)}
			case "file.decode_protobuf_wire":
				in["data"] = "CAE="
			case "file.decode_wkb_geometry":
				in["data"] = "AQEAAAAAAAAAAADwPwAAAAAAAABA"
			case "file.decode_nrrd_integer_tensor":
				in["data"] = "TlJSRDAwMDUKdHlwZTogdWludDgKZGltZW5zaW9uOiAxCnNpemVzOiAxCmVuY29kaW5nOiByYXcKCv8="
			case "encoding.quoted_printable_encode_bytes":
				in["data"] = "/w=="
			case "encoding.uu_encode_bytes":
				in["data"] = "YWJj"
			case "file.decode_rtf_plain":
				in["text"] = "{\\rtf1\\ansi sample}"
			case "openapi.resolve_declared_status_selector":
				in["text"], in["method"], in["path"], in["status"] = `{"openapi":"3.1.0","paths":{"/a":{"get":{"responses":{"201":{}}}}}}`, "GET", "/a", int64(201)
			case "openapi.bind_declared_path_segments":
				in["template"], in["parameters"] = "/{x}", al.Inputs{"x": "0007"}
			case "openapi.match_saved_path_segments":
				in["template"], in["path"] = "/{x}", "/0007"
			case "html.project_table_body_records":
				in["html"], in["index"], in["skip_rows"], in["columns"] = "<table><tr><th>X</th></tr><tr><td>1</td></tr></table>", int64(0), int64(1), []any{"x"}
			case "xml.project_expanded_tree_index":
				in["text"] = "<p><x/></p>"
			case "http.choose_offered_content_coding":
				in["values"], in["offers"] = []any{"gzip"}, []any{"gzip"}
			case "math.linear_recurrence_mod_int":
				in["initial"], in["coefficients"], in["index"], in["modulus"] = []any{int64(1)}, []any{int64(2)}, int64(3), int64(7)
			case "math.polynomial_gcd_int":
				in["left"], in["right"] = []any{int64(1), int64(1)}, []any{int64(1)}
			case "sequence.longest_increasing_subsequence_int", "optimization.balanced_partition_int", "sequence.minimum_cyclic_rotation_int":
				in["samples"] = []any{int64(1), int64(2)}
			case "sequence.global_alignment_int":
				in["left"], in["right"] = []any{int64(1)}, []any{int64(2)}
				in["insert_cost"], in["delete_cost"], in["substitute_cost"] = int64(1), int64(1), int64(1)
			case "build.decode_saved_berkeley_size":
				in["text"] = "text data bss dec hex filename"
			case "build.decode_saved_stack_usage", "build.decode_saved_posix_nm", "git.decode_saved_numstat", "git.decode_saved_name_status", "git.decode_saved_ls_tree":
				in["text"] = ""
			case "records.rename_fields_simultaneous":
				in["rows"], in["mappings"] = []any{al.Inputs{"a": int64(1)}}, []any{al.Inputs{"from": "a", "to": "b"}}
			case "records.pack_extra_fields":
				in["rows"], in["fields"], in["extras_field"] = []any{al.Inputs{"a": int64(1), "b": nil}}, []any{"a"}, "extras"
			case "records.unpack_extra_fields":
				in["rows"], in["extras_field"] = []any{al.Inputs{"a": int64(1), "extras": al.Inputs{"b": nil}}}, "extras"
			case "records.enumerate_row_windows":
				in["rows"], in["width"], in["stride"] = []any{al.Inputs{"x": int64(1)}}, int64(1), int64(1)
			case "records.encode_compound_keys":
				in["rows"], in["fields"], in["kinds"] = []any{al.Inputs{"x": int64(1)}}, []any{"x"}, []any{"int64"}
			case "records.decode_compound_keys":
				in["keys"], in["fields"], in["kinds"] = []any{"[1]"}, []any{"x"}, []any{"int64"}
			case "image.encode_bmp_rgb24":
				in = al.Inputs{"width": int64(1), "height": int64(1), "rgb_base64": "AQID"}
			case "image.encode_tga_rgba":
				in = al.Inputs{"width": int64(1), "height": int64(1), "rgba_base64": "AQIDBA=="}
			case "file.encode_bencode_value", "file.encode_messagepack_value":
				in["document"] = al.Inputs{"value": int64(7)}
			case "file.decode_obj_mesh":
				in["text"] = "v 0 0 0\n"
			case "file.decode_ply_ascii_mesh":
				in["text"] = "ply\nformat ascii 1.0\nelement vertex 0\nproperty float x\nproperty float y\nproperty float z\nelement face 0\nproperty list uchar int vertex_indices\nend_header\n"
			case "html.extract_definition_list_groups":
				in["html"], in["index"] = "<dl><dt>X</dt><dd>Y</dd></dl>", int64(0)
			case "html.build_heading_hierarchy":
				in["html"] = "<h1>X</h1><h2>Y</h2>"
			case "http.decode_accept_language_ranges":
				in["values"] = []any{"en-US"}
			case "http.evaluate_saved_retry_window":
				in["values"], in["reference_unix"], in["earliest"], in["deadline"] = []any{"5"}, int64(100), int64(100), int64(105)
			case "openapi.project_declared_response_headers":
				in["text"], in["method"], in["path"], in["status_selector"] = `{"openapi":"3.1.0","paths":{"/demo":{"get":{"responses":{"200":{"headers":{"X-A":{"required":true}}}}}}}}`, "GET", "/demo", "200"
			case "xml.project_expanded_child_sequence":
				in["text"], in["parent"] = "<p><x/></p>", al.Inputs{"local": "p", "namespace": ""}
			case "math.convolve_int":
				in["left"], in["right"] = []any{int64(1), int64(2)}, []any{int64(1)}
			case "math.polynomial_divmod_int":
				in["dividend"], in["divisor"] = []any{int64(0), int64(1)}, []any{int64(1)}
			case "math.matrix_inverse_int":
				in["matrix"] = []any{[]any{int64(2)}}
			case "math.extended_gcd_int":
				in["left"], in["right"] = int64(12), int64(8)
			case "optimization.minimum_coin_change_int":
				in["denominations"], in["target"] = []any{int64(1), int64(3)}, int64(4)
			case "optimization.minimax_contiguous_partition_int":
				in["samples"], in["partition_count"] = []any{int64(1), int64(2)}, int64(1)
			case "git.audit_saved_ignore_rules":
				in["text"] = "!demo"
			case "build.audit_saved_dockerfile_stages":
				in["text"] = "FROM scratch AS demo"
			case "config.audit_saved_cron_table":
				in["text"] = "* * * * * demo"
			case "config.audit_saved_java_properties":
				in["text"] = "demo=value"
			case "build.audit_saved_tsc_diagnostics":
				in["text"] = "error TS1234: synthetic"
			case "config.audit_saved_systemd_unit":
				in["text"], in["singleton_keys"] = "[Service]\nType=oneshot", []any{"Type"}
			case "records.gather_ordinal_plan":
				in["rows"], in["ordinals"] = []any{al.Inputs{"x": int64(1)}}, []any{int64(0)}
			case "records.partition_ordinal_mask":
				in["rows"], in["mask"] = []any{al.Inputs{"x": int64(1)}}, []any{true}
			case "records.compress_equal_runs":
				in["rows"] = []any{al.Inputs{"x": int64(1)}}
			case "records.expand_equal_runs":
				in["runs"] = []any{al.Inputs{"count": int64(1), "row": al.Inputs{"x": int64(1)}}}
			case "records.partition_by_time_boundaries_int":
				in["rows"], in["field"], in["boundaries"] = []any{al.Inputs{"at": int64(1)}}, "at", []any{int64(0)}
			case "records.to_sparse_columns":
				in["rows"], in["fields"] = []any{al.Inputs{"x": int64(1)}}, []any{"x"}
			case "records.from_sparse_columns":
				in["table"] = al.Inputs{"row_count": int64(1), "columns": []any{al.Inputs{"field": "x", "ordinals": []any{int64(0)}, "values": []any{int64(1)}}}}
			case "image.decode_tga_rgba":
				in["data"] = "AAACAAAAAAAAAAAAAQABABggAAAA"
			case "file.inspect_safetensors_manifest":
				in["data"] = "AgAAAAAAAAB7fQ=="
			case "file.decode_stl_binary_triangles":
				in["data"] = "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA"
			case "image.encode_qoi_rgba":
				in = al.Inputs{"width": int64(1), "height": int64(1), "rgba_base64": "AAAA/w=="}
			case "file.encode_npy_integer_tensor":
				in = al.Inputs{"descr": "|u1", "shape": []any{int64(1)}, "values": []any{int64(7)}}
			case "file.encode_cbor_value":
				in = al.Inputs{"document": al.Inputs{"value": int64(7)}}
			case "openapi.project_declared_request_media":
				in["text"], in["method"], in["path"] = `{"openapi":"3.1.0","paths":{"/p":{"post":{"requestBody":{"required":true,"content":{"application/json":{}}},"responses":{"201":{}}}}}}`, "POST", "/p"
			case "openapi.project_declared_response_media":
				in["text"], in["method"], in["path"], in["status_selector"] = `{"openapi":"3.1.0","paths":{"/p":{"post":{"responses":{"201":{"content":{"application/json":{}}}}}}}}`, "POST", "/p", "201"
			case "xml.project_direct_child_attributes":
				in["text"], in["parent"], in["child"], in["columns"] = "<p><i x=\"a\"/></p>", al.Inputs{"local": "p", "namespace": ""}, al.Inputs{"local": "i", "namespace": ""}, []any{al.Inputs{"name": al.Inputs{"local": "x", "namespace": ""}, "output": "x"}}
			case "html.project_table_header_keys":
				in["html"], in["index"], in["header_rows"] = "<table><tr><th>X</th></tr></table>", int64(0), int64(1)
			case "http.decode_cross_origin_isolation_metadata":
				in["coop"], in["coep"] = []any{"same-origin"}, []any{"credentialless"}
			case "http.decode_referrer_policy_tokens":
				in["values"] = []any{"no-referrer"}
			case "math.matrix_determinant_int", "math.matrix_rank_int":
				in["matrix"] = []any{[]any{int64(1)}}
			case "math.solve_linear_system_int":
				in["matrix"], in["rhs"] = []any{[]any{int64(1)}}, []any{int64(2)}
			case "math.matrix_multiply_int":
				in["left"], in["right"] = []any{[]any{int64(2)}}, []any{[]any{int64(3)}}
			case "math.chinese_remainder_int":
				in["rows"] = []any{al.Inputs{"remainder": int64(1), "modulus": int64(2)}}
			case "math.interpolate_polynomial_int":
				in["points"], in["queries"] = []any{al.Inputs{"x": int64(0), "y": int64(1)}}, []any{int64(0), int64(1)}
			case "binary.diff_changed_byte_ranges":
				in["before"], in["after"] = "AA==", "AQ=="
			case "binary.decode_fixed_integer_words":
				in["data"], in["width"], in["endian"], in["signed"] = "AQI=", int64(2), "big", false
			case "binary.find_zero_byte_runs":
				in["data"], in["minimum"] = "AAAB", int64(2)
			case "binary.audit_crc32_frames":
				in["data"], in["endian"], in["frames"] = "AAAAAA==", "little", []any{al.Inputs{"start": int64(0), "payload_bytes": int64(0)}}
			case "text.audit_saved_conflict_markers":
				in["text"] = "<<<<<<< left\n=======\n>>>>>>> right"
			case "binary.inspect_unicode_bom":
				in["data"] = "77u/"
			case "records.materialize_ordinal_alignment":
				in["left"], in["right"], in["pairs"] = []any{al.Inputs{"x": int64(1)}}, []any{}, []any{al.Inputs{"left_ordinal": int64(0), "right_ordinal": nil}}
			case "records.factor_common_fields":
				in["rows"] = []any{al.Inputs{"x": int64(1)}}
			case "records.top_per_group_int":
				in["rows"], in["group_field"], in["score_field"], in["limit"] = []any{al.Inputs{"g": "a", "s": int64(1)}}, "g", "s", int64(1)
			case "records.interleave_batches":
				in["batches"] = []any{al.Inputs{"source": "a", "rows": []any{al.Inputs{"x": int64(1)}}}}
			case "records.merge_sorted_runs_int":
				in["runs"], in["field"] = []any{[]any{al.Inputs{"x": int64(1)}}}, "x"
			case "records.nest_children_by_key":
				in["parents"], in["children"], in["parent_key"], in["child_key"] = []any{al.Inputs{"key": "x"}}, []any{al.Inputs{"key": "x"}}, "key", "key"
			case "file.decode_npy_integer_tensor":
				in["data"] = "k05VTVBZAQBGAHsnZGVzY3InOiAnfHUxJywgJ2ZvcnRyYW5fb3JkZXInOiBGYWxzZSwgJ3NoYXBlJzogKDEsKSwgfSAgICAgICAgICAgIAr/"
			case "image.decode_qoi_rgba":
				in["data"] = "cW9pZgAAAAEAAAABBAD/AQIDBAAAAAAAAAAB"
			case "image.decode_bmp_rgb24":
				in["data"] = "Qk06AAAAAAAAADYAAAAoAAAAAQAAAAEAAAABABgAAAAAAAQAAAAAAAAAAAAAAAAAAAAAAAAAAwIBAA=="
			case "file.decode_bencode_value":
				in["data"] = "aTdl"
			case "file.decode_messagepack_value":
				in["data"] = "Bw=="
			case "file.decode_cbor_value":
				in["data"] = "Bw=="
			case "html.project_attribute_tokens":
				in["html"], in["selector"], in["attribute"] = "<i class=x></i>", "i", "class"
			case "html.extract_embedded_json_object":
				in["html"], in["id"] = `<script id=data type=application/json>{"x":1}</script>`, "data"
			case "http.decode_content_languages":
				in["values"] = []any{"en-US"}
			case "http.decode_common_preferences":
				in["values"] = []any{"respond-async"}
			case "openapi.project_declared_response_statuses", "openapi.project_declared_parameter_requirements":
				in["text"], in["method"], in["path"] = `{"openapi":"3.1.0","paths":{"/x":{"get":{"responses":{"200":{}}}}}}`, "GET", "/x"
			case "optimization.weighted_interval_schedule_int":
				in["rows"] = []any{al.Inputs{"start": int64(0), "end": int64(1), "value": int64(1)}}
			case "optimization.minimum_set_cover_int":
				in["rows"], in["universe_count"] = []any{al.Inputs{"members": []any{int64(0)}, "cost": int64(1)}}, int64(1)
			case "graph.shortest_weighted_path_int", "graph.maximum_flow_int":
				in["node_count"], in["source"], in["target"] = int64(2), int64(0), int64(1)
				field := "cost"
				if spec.Name == "graph.maximum_flow_int" {
					field = "capacity"
				}
				in["edges"] = []any{al.Inputs{"from": int64(0), "to": int64(1), field: int64(1)}}
			case "graph.minimum_spanning_forest_int":
				in["node_count"], in["edges"] = int64(2), []any{al.Inputs{"from": int64(0), "to": int64(1), "weight": int64(1)}}
			case "sequence.longest_common_subsequence_int":
				in["left"], in["right"] = []any{int64(0)}, []any{int64(0)}
			case "optimization.segment_least_squares_int":
				in["samples"], in["segment_count"] = []any{int64(0), int64(1)}, int64(1)
			case "version.order_saved_semver":
				in["versions"] = []any{"1.0.1", "1.0.0"}
			case "units.parse_byte_quantity":
				in["text"] = "1.5 KiB"
			case "text.utf16_offsets_to_utf8":
				in["text"], in["offsets"] = "a😀", []any{int64(3)}
			case "text.line_byte_spans":
				in["text"] = "a\r\nb"
			case "binary.decode_uvarint_stream":
				in["data"] = "AA=="
			case "binary.extract_bit_fields_u64":
				in["value"], in["fields"] = "7", []any{al.Inputs{"offset": int64(0), "width": int64(3), "signed": true}}
			case "records.cartesian_dimensions":
				in["dimensions"] = []any{al.Inputs{"name": "x", "values": []any{int64(1)}}}
			case "records.merge_sparse_fragments":
				in["rows"] = []any{al.Inputs{"key": "x", "fields": al.Inputs{"v": int64(1)}}}
			case "records.materialize_sequence_grid_int":
				in["first"], in["last"], in["rows"] = int64(0), int64(2), []any{al.Inputs{"sequence": int64(1), "payload": nil}}
			case "records.explode_parallel_arrays":
				in["rows"], in["fields"] = []any{al.Inputs{"a": []any{int64(1)}, "b": []any{"x"}}}, []any{"a", "b"}
			case "records.scatter_by_ordinal":
				in["rows"], in["size"] = []any{al.Inputs{"ordinal": int64(0), "value": nil}}, int64(2)
			case "records.split_intervals_by_boundaries_int":
				in["intervals"], in["boundaries"] = []any{al.Inputs{"start": int64(0), "end": int64(2)}}, []any{int64(1)}
			case "worksheet.decode_dbf_records":
				in["data"] = "AwAAAAAAAAAhAAEAAAAAAAAAAAAAAAAAAAAAAAAAAAAN"
			case "audio.wav_pcm16_decode_samples":
				in["data"] = "UklGRiQAAABXQVZFZm10IBAAAAABAAEAQB8AAIA+AAACABAAZGF0YQAAAAA="
			case "file.decode_idx_integer_tensor":
				in["data"] = "AAAIAQAAAAH/"
			case "file.decode_midi_note_events":
				in["data"] = "TVRoZAAAAAYAAAABAGBNVHJrAAAABAD/LwA="
			case "encoding.quoted_printable_decode_bytes":
				in["text"] = "=FF"
			case "encoding.uu_decode_bytes":
				in["text"] = "begin 644 sample\n`\nend\n"
			case "http.decode_accept_ranges":
				in["values"] = []any{"text/plain"}
			case "http.choose_offered_media_type":
				in["values"], in["offers"] = []any{"text/plain"}, []any{"text/plain"}
			case "http.normalize_rate_limit_counters":
				in["limit"], in["remaining"], in["reset"], in["reference_unix"], in["reset_kind"] = int64(5), int64(4), int64(1), int64(0), "delay_seconds"
			case "html.extract_time_values":
				in["html"] = `<time datetime="2024-02-29"></time>`
			case "html.extract_schema_type_records":
				in["html"] = `<div itemscope itemtype="https://schema.org/Thing"></div>`
			case "xml.project_direct_child_text":
				in["text"], in["parent"], in["columns"] = "<p><x>a</x></p>", al.Inputs{"local": "p", "namespace": ""}, []any{al.Inputs{"name": al.Inputs{"local": "x", "namespace": ""}, "output": "x"}}
			case "metrics.binary_brier_decomposition_int":
				in["rows"], in["scale"] = []any{al.Inputs{"score": int64(1), "actual": true}}, int64(2)
			case "metrics.paired_swap_test_int", "metrics.wilcoxon_signed_rank_exact_int":
				in["rows"] = []any{al.Inputs{"left": int64(0), "right": int64(1)}}
			case "metrics.fisher_exact_2x2":
				in["table"] = al.Inputs{"a": int64(1), "b": int64(2), "c": int64(3), "d": int64(4)}
			case "metrics.mantel_haenszel_odds_ratio_int":
				in["strata"] = []any{al.Inputs{"a": int64(1), "b": int64(2), "c": int64(3), "d": int64(4)}}
			case "metrics.rank_prefix_overlap":
				in["left"], in["right"], in["depth"], in["persistence"], in["scale"] = []any{"x"}, []any{"x"}, int64(1), int64(1), int64(2)
			case "metrics.nominal_alpha_int":
				in["units"], in["class_count"] = []any{al.Inputs{"ratings": []any{int64(0), int64(1)}}}, int64(2)
			case "git.audit_saved_unified_hunks":
				in["text"] = "@@ -1 +1 @@\n-old\n+new"
			case "build.audit_saved_pip_freeze":
				in["text"] = "demo==1.2.3"
			case "build.audit_saved_ldd_lines":
				in["text"] = "libdemo.so => not found"
			case "api.audit_saved_graphql_envelope":
				in["text"] = `{"data":{"synthetic":true}}`
			case "build.audit_saved_oci_index":
				in["text"] = `{"schemaVersion":2,"manifests":[]}`
			case "logs.audit_saved_statsd":
				in["text"] = "synthetic:2|c|@0.5"
			case "records.build_keyed_validity_int":
				in["events"], in["end"] = []any{al.Inputs{"key": "x", "at": int64(0)}}, int64(1)
			case "records.match_keyed_interval_containment_int":
				in["children"], in["parents"] = []any{al.Inputs{"key": "x", "start": int64(0), "end": int64(1)}}, []any{al.Inputs{"key": "x", "start": int64(0), "end": int64(2)}}
			case "records.align_occurrences_by_key":
				in["left"], in["right"] = []any{al.Inputs{"key": "x"}}, []any{al.Inputs{"key": "x"}}
			case "records.audit_snapshot_revisions_int":
				in["before"], in["after"] = []any{}, []any{al.Inputs{"key": "x", "version": int64(0), "payload": nil}}
			case "records.audit_bitemporal_cutoff_int":
				in["rows"] = []any{al.Inputs{"observed": int64(0), "available": int64(1), "decision": int64(2)}}
			case "records.trace_revision_ancestry_int":
				in["rows"], in["key"], in["head"] = []any{al.Inputs{"key": "x", "version": int64(0), "previous": nil}}, "x", int64(0)
			case "audio.inspect_flac_metadata":
				in["data"] = "ZkxhQ4AAACIAEAAQAAAAAAAACsRA8AAAAAAAAAAAAAAAAAAAAAAAAAAA"
			case "audio.inspect_id3v2_frames":
				in["data"] = "SUQzAwAAAAAAAA=="
			case "image.inspect_tiff_ifds":
				in["data"] = "SUkqAAgAAAAAAAAAAAA="
			case "file.inspect_midi_tracks":
				in["data"] = "TVRoZAAAAAYAAAABAGBNVHJrAAAABAD/LwA="
			case "image.inspect_psd_sections":
				in["data"] = "OEJQUwABAAAAAAAAAAEAAAABAAAAAQAIAAEAAAAAAAAAAAAAAAAAAA=="
			case "archive.inspect_7z_start_header":
				in["data"] = "N3q8ryccAASNm9UPAAAAAAAAAAAAAAAAAAAAAAAAAAA="
			case "openapi.compare_declared_operations":
				in["before"], in["after"] = `{"openapi":"3.1.0","paths":{"/x":{"get":{}}}}`, `{"openapi":"3.1.0","paths":{"/x":{"get":{}}}}`
			case "html.audit_canonical_targets":
				in["html"], in["expected"] = `<head><link rel="canonical" href="/x"></head>`, "/x"
			case "html.audit_label_bindings":
				in["html"] = "<label for=x></label><input id=x>"
			case "html.audit_image_alt_coverage":
				in["html"] = "<img alt=x>"
			case "xml.audit_direct_child_cardinality":
				in["text"], in["parent"], in["child"], in["min"], in["max"] = "<p><c/></p>", al.Inputs{"local": "p", "namespace": ""}, al.Inputs{"local": "c", "namespace": ""}, int64(1), int64(1)
			case "url.compare_query_multisets":
				in["before"], in["after"] = "x=a", "x=a"
			case "metrics.binary_average_precision_int":
				in["rows"] = []any{al.Inputs{"score": int64(1), "actual": true}}
			case "metrics.ensemble_crps_int":
				in["rows"] = []any{al.Inputs{"actual": int64(1), "ensemble": []any{int64(0), int64(2)}}}
			case "metrics.energy_distance_squared_int", "metrics.hodges_lehmann_shift_int":
				in["left"], in["right"] = []any{int64(0)}, []any{int64(1)}
			case "metrics.concordance_correlation_int":
				in["rows"] = []any{al.Inputs{"x": int64(0), "y": int64(1)}, al.Inputs{"x": int64(1), "y": int64(2)}}
			case "metrics.squared_error_skill_int":
				in["rows"] = []any{al.Inputs{"actual": int64(0), "prediction": int64(1), "baseline": int64(2)}}
			case "metrics.cohen_kappa_int":
				in["rows"], in["class_count"] = []any{al.Inputs{"left": int64(0), "right": int64(1)}}, int64(2)
			case "build.audit_saved_go_sum":
				in["text"] = "example.invalid/pkg v1.2.3 h1:" + base64.StdEncoding.EncodeToString(make([]byte, 32))
			case "build.audit_saved_compile_commands":
				in["text"] = `[{"directory":"demo","file":"a.c","arguments":["cc","a.c"]}]`
			case "api.audit_saved_grpc_status":
				in["rows"] = []any{al.Inputs{"values": []any{"0"}}}
			case "test.audit_saved_tap":
				in["text"] = "TAP version 13\n1..1\nok 1"
			case "config.audit_saved_editorconfig":
				in["text"] = "root=true\n[*.txt]\ncharset=utf-8"
			case "logs.audit_saved_segment_offsets_int":
				in["length"] = int64(4)
				in["rows"] = []any{al.Inputs{"offset": int64(0), "size": int64(4)}}
			case "records.audit_ordered_manifest":
				in["expected"], in["observed"] = []any{"a"}, []any{"a"}
			case "records.audit_causal_links_int":
				in["events"], in["links"] = []any{al.Inputs{"id": "a", "at": int64(0)}, al.Inputs{"id": "b", "at": int64(1)}}, []any{al.Inputs{"from": "a", "to": "b", "min": int64(0), "max": int64(2)}}
			case "time.quorum_availability_int":
				in["period"], in["intervals"], in["quorum"] = al.Inputs{"start": int64(0), "end": int64(2)}, []any{al.Inputs{"source": "A", "start": int64(0), "end": int64(1)}}, int64(1)
			case "records.audit_fifo_queue":
				in["initial"], in["events"] = []any{"a"}, []any{al.Inputs{"id": "a", "op": "dequeue"}}
			case "records.plan_capacity_batches_int":
				in["costs"], in["max_count"], in["capacity"] = []any{int64(1)}, int64(1), int64(1)
			case "records.audit_cumulative_budget_int":
				in["initial"], in["minimum"], in["maximum"], in["movements"] = int64(0), int64(0), int64(2), []any{int64(1)}
			case "image.inspect_gif_frames":
				in["data"] = "R0lGODlhAQABAIAAAAAAAP///ywAAAAAAQABAAACAkQBADs="
			case "image.inspect_ico_directory":
				in["data"] = "AAABAAEAAQEAAAEAIAAIAAAAFgAAAIlQTkcNChoK"
			case "file.inspect_ogg_pages":
				in["data"] = "T2dnUwAGAAAAAAAAAAAAAAAAAAAAAFMuLL4A"
			case "file.inspect_pcap_records":
				in["data"] = "1MOyoQIABAAAAAAAAAAAAP//AAABAAAA"
			case "archive.cpio_newc_content_manifest":
				in["data"] = "MDcwNzAxMDAwMDAwMDAwMDAwMDAwMDAwMDAwMDAwMDAwMDAwMDAwMDAwMDAwMTAwMDAwMDAwMDAwMDAwMDAwMDAwMDAwMDAwMDAwMDAwMDAwMDAwMDAwMDAwMDAwMDAwMDAwMDBiMDAwMDAwMDBUUkFJTEVSISEhAAAAAA=="
			case "encoding.ascii85_decode_bytes":
				in["text"] = "<~z~>"
			case "http.audit_saved_vary_coverage":
				in["vary"], in["observed_names"] = []any{"Accept"}, []any{"accept"}
			case "http.audit_saved_header_shape":
				in["names"], in["rules"] = []any{"x"}, []any{al.Inputs{"name": "x", "min": int64(1), "max": int64(1)}}
			case "http.compare_content_coding_chains":
				in["before"], in["after"] = []any{"gzip"}, []any{"gzip"}
			case "html.compare_selector_coverage":
				in["before"], in["after"], in["selector"], in["min_matches"], in["max_matches"] = "<p>x</p>", "<p>y</p>", "p", int64(1), int64(1)
			case "xml.audit_expanded_namespace_usage":
				in["text"], in["allowed_namespaces"] = "<x/>", []any{""}
			case "url.audit_query_key_shape":
				in["query"], in["rules"] = "x=1", []any{al.Inputs{"name": "x", "min": int64(1), "max": int64(1)}}
			case "metrics.weighted_moments_int":
				in["rows"] = []any{al.Inputs{"value": int64(1), "weight": int64(1)}}
			case "metrics.trimmed_winsorized_mean_int":
				in["samples"], in["trim"] = []any{int64(0), int64(1), int64(2)}, int64(1)
			case "metrics.gini_mean_difference_int":
				in["samples"] = []any{int64(0), int64(1)}
			case "metrics.contingency_association_int":
				in["cells"] = []any{al.Inputs{"row": int64(0), "column": int64(0), "count": int64(1)}, al.Inputs{"row": int64(1), "column": int64(1), "count": int64(1)}}
				in["row_count"], in["column_count"] = int64(2), int64(2)
			case "metrics.rolling_ordinal_slope_int":
				in["samples"], in["window"] = []any{int64(0), int64(1)}, int64(2)
			case "metrics.mean_reciprocal_rank":
				in["ranks"] = []any{int64(1), nil}
			case "metrics.restricted_mean_survival_int":
				in["observations"], in["horizon"] = []any{al.Inputs{"id": "a", "tick": int64(1), "event": true}}, int64(1)
			case "config.audit_dotenv_keys":
				in["text"] = "DEMO=synthetic"
			case "test.audit_junit_summary":
				in["text"] = `<testsuite tests="1"><testcase name="synthetic"/></testsuite>`
			case "build.audit_make_depfile":
				in["text"] = "demo.o: demo.c"
			case "api.audit_saved_jsonrpc":
				in["rows"] = []any{al.Inputs{"kind": "request", "id": int64(1)}}
			case "git.audit_saved_submodule_status":
				in["text"] = "+" + strings.Repeat("a", 40) + " synthetic"
			case "quality.audit_saved_sarif_results":
				in["text"] = `{"version":"2.1.0","runs":[{"results":[{"level":"note"}]}]}`
			case "records.audit_event_watermarks_int":
				in["ticks"], in["allowed_lateness"] = []any{int64(1), int64(0)}, int64(0)
			case "records.match_lifecycle_ids_int":
				in["starts"], in["ends"] = []any{al.Inputs{"id": "x", "at": int64(0)}}, []any{al.Inputs{"id": "x", "at": int64(1)}}
			case "time.source_coverage_histogram_int":
				in["period"], in["intervals"] = al.Inputs{"start": int64(0), "end": int64(2)}, []any{al.Inputs{"source": "A", "start": int64(0), "end": int64(1)}}
			case "records.audit_group_cardinality":
				in["rows"], in["rules"] = []any{al.Inputs{"key": "x"}}, []any{al.Inputs{"key": "x", "min": int64(0), "max": int64(1)}}
			case "records.reconcile_group_totals_int":
				in["left"], in["right"] = []any{al.Inputs{"key": "x", "value": int64(0)}}, []any{al.Inputs{"key": "x", "value": int64(1)}}
			case "records.audit_state_chain_int":
				in["rows"] = []any{al.Inputs{"key": "x", "at": int64(0), "before": "a", "after": "b"}}
			case "archive.tar_content_manifest":
				in["data"] = base64.StdEncoding.EncodeToString(make([]byte, 1024))
			case "archive.zlib_decode_bytes":
				in["data"] = "eJxLTEoGAAJNASc="
			case "image.inspect_png_chunks":
				in["data"] = "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAAAAAA6fptVAAAACklEQVR4nGNgAAAAAgABSK+kcQAAAABJRU5ErkJggg=="
			case "file.inspect_sqlite_header":
				in["data"] = "U1FMaXRlIGZvcm1hdCAzAAIAAQEAQCAgAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA="
			case "file.inspect_riff_chunks":
				in["data"] = "UklGRgQAAABXQVZF"
			case "file.inspect_sfnt_tables":
				in["data"] = "T1RUTwABABAAAAAAbmFtZQAAAAAAAAAcAAAABAAAAAA="
			case "sitemap.audit_saved_topology":
				in["root"], in["documents"] = "a", []any{al.Inputs{"document": "a", "children": []any{}}}
			case "sitemap.compare_observed_lastmod":
				in["before"], in["after"] = []any{al.Inputs{"location": "a", "lastmod": nil}}, []any{}
			case "feed.audit_page_overlap":
				in["before"], in["after"] = []any{"a"}, []any{"a"}
			case "feed.audit_guid_link_bindings":
				in["rows"] = []any{al.Inputs{"guid": "a", "link": "b"}}
			case "feed.audit_enclosure_metadata":
				in["rows"] = []any{al.Inputs{"declared_bytes": int64(1), "observed_bytes": int64(1), "declared_media": "text/plain", "observed_media": "text/plain"}}
			case "feed.audit_timestamp_order":
				in["rows"], in["earliest"], in["latest"] = []any{al.Inputs{"timestamp": "1970-01-01T00:00:00Z"}}, int64(0), int64(1)
			case "metrics.quantile_loss_int":
				in["rows"] = []any{al.Inputs{"actual": int64(1), "prediction": int64(0)}}
				in["quantile"], in["scale"] = int64(1), int64(2)
			case "metrics.interval_forecast_score_int":
				in["rows"] = []any{al.Inputs{"actual": int64(1), "lower": int64(0), "upper": int64(2)}}
				in["alpha"], in["scale"] = int64(1), int64(2)
			case "metrics.pearson_r_squared_int", "metrics.spearman_rank_squared_int":
				in["rows"] = []any{al.Inputs{"x": int64(0), "y": int64(1)}, al.Inputs{"x": int64(1), "y": int64(2)}}
			case "metrics.autocovariance_int":
				in["samples"], in["lags"] = []any{int64(1), int64(2)}, []any{int64(0), int64(1)}
			case "metrics.classification_class_scores":
				in["rows"], in["class_count"] = []any{al.Inputs{"actual": int64(0), "predicted": int64(1)}}, int64(2)
			case "metrics.multiclass_brier_int":
				in["rows"], in["class_count"], in["scale"] = []any{al.Inputs{"actual": int64(0), "scores": []any{int64(1), int64(1)}}}, int64(2), int64(2)
			case "build.audit_go_coverprofile":
				in["text"] = "mode: set\nfixture.go:1.1,1.2 1 1\n"
			case "test.audit_go_test_json":
				in["text"] = `{"Action":"start","Package":"fixture"}` + "\n" + `{"Action":"pass","Package":"fixture"}`
			case "trace.audit_parent_relationships":
				in["rows"] = []any{al.Inputs{"id": "a", "parent": nil, "start": int64(0), "end": int64(1)}}
			case "logs.audit_failure_episodes_int":
				in["rows"] = []any{al.Inputs{"stream": "a", "at": int64(0), "failed": true}}
			case "git.audit_unmerged_stages":
				in["rows"] = []any{al.Inputs{"path": "demo.txt", "stage": int64(2), "mode": "100644"}}
			case "http.audit_saved_retry_attempts_int":
				in["rows"] = []any{al.Inputs{"request": "a", "at": int64(0), "attempt": int64(1), "retryable": false}}
			case "records.audit_arrival_order_int":
				in["ticks"] = []any{int64(1), int64(0)}
			case "records.audit_append_prefix":
				in["before"], in["after"] = []any{}, []any{al.Inputs{"x": int64(1)}}
			case "time.interval_depth_histogram_int":
				in["period"], in["intervals"] = al.Inputs{"start": int64(0), "end": int64(2)}, []any{al.Inputs{"start": int64(0), "end": int64(1)}}
			case "records.audit_idempotent_batch":
				in["baseline"], in["batch"] = []any{}, []any{al.Inputs{"id": "x", "payload": nil}}
			case "records.audit_revision_forks_int":
				in["rows"] = []any{al.Inputs{"key": "x", "version": int64(1), "previous": nil}}
			case "records.partition_value_runs":
				in["rows"], in["field"], in["kind"] = []any{al.Inputs{"x": int64(1)}}, "x", "int64"
			case "archive.ar_member_manifest":
				in["data"] = base64.StdEncoding.EncodeToString([]byte("!<arch>\n"))
			case "archive.group_identical_content":
				in["manifest"] = []any{}
			case "encoding.utf32_decode":
				in["data"] = base64.StdEncoding.EncodeToString([]byte{255, 254, 0, 0, 65, 0, 0, 0})
			case "encoding.inspect_text_bytes":
				in["data"] = base64.StdEncoding.EncodeToString([]byte("a\r\nb"))
			case "worksheet.inspect_dbf_schema":
				b := make([]byte, 33)
				b[0] = 3
				b[8] = 33
				b[10] = 1
				b[32] = 13
				in["data"] = base64.StdEncoding.EncodeToString(b)
			case "worksheet.decode_sylk_cells":
				in["text"] = "ID;P\nC;X1;Y1;K7\nE\n"
			case "http.audit_saved_content_length":
				in["values"], in["body_bytes"] = []any{"1"}, int64(1)
			case "http.audit_saved_age_budget":
				in["values"], in["elapsed_seconds"], in["budget_seconds"] = []any{"0"}, int64(0), int64(1)
			case "http.audit_saved_media_type":
				in["before"], in["after"] = []any{"text/plain"}, []any{"text/plain"}
			case "http.inventory_allow_methods":
				in["values"] = []any{"GET"}
			case "html.audit_document_ids", "html.audit_id_references":
				in["html"] = "<p id=\"a\">x</p>"
			case "records.advance_sequence_frontier_int":
				in["state"] = al.Inputs{"first": int64(0), "last": int64(3), "next": int64(0), "pending": []any{}}
				in["seen"] = []any{int64(0)}
			case "records.match_keyed_validity_int":
				in["events"] = []any{al.Inputs{"key": []any{"x"}, "at": int64(1)}}
				in["intervals"] = []any{al.Inputs{"key": []any{"x"}, "start": int64(0), "end": int64(2)}}
				in["key_kinds"] = []any{"string"}
			case "records.resolve_fields_by_source":
				in["rows"] = []any{al.Inputs{"key": "x", "source": "A", "values": al.Inputs{"value": int64(1)}}}
				in["rules"] = []any{al.Inputs{"field": "value", "kind": "int64", "sources": []any{"A"}, "null_policy": "skip"}}
			case "metrics.paired_resample_effect_int":
				in["rows"] = []any{al.Inputs{"left": int64(0), "right": int64(1)}}
				in["draws"] = []any{[]any{int64(0)}}
			case "metrics.adjust_p_values":
				in["rows"] = []any{al.Inputs{"numerator": "1", "denominator": "2"}}
			case "metrics.compare_empirical_int":
				in["left"], in["right"] = []any{int64(0)}, []any{int64(1)}
			case "quality.audit_session_buckets_int":
				in["origin"], in["start"], in["end"], in["step"], in["width"] = int64(0), int64(0), int64(1), int64(1), int64(1)
				in["session_start"], in["session_end"], in["session"] = int64(0), int64(1), "main"
				in["calendar_date"], in["trade_date"] = "2025-01-27", "2025-01-27"
				in["rows"] = []any{al.Inputs{"time": int64(0), "session": "main", "calendar_date": "2025-01-27", "trade_date": "2025-01-27"}}
			case "epub.spine_members":
				in["container"], in["package"] = `<container xmlns="urn:oasis:names:tc:opendocument:xmlns:container" version="1.0"><rootfiles><rootfile full-path="Content/Package/book.opf" media-type="application/oebps-package+xml"/></rootfiles></container>`, `<package xmlns="http://www.idpf.org/2007/opf" version="3.0"><metadata/><manifest><item id="aside" href="extras.xhtml" media-type="application/xhtml+xml"/><item id="begin" href="text/01.xhtml" media-type="application/xhtml+xml"/></manifest><spine><itemref idref="begin"/><itemref idref="aside" linear="no"/></spine></package>`
			case "odf.direct_text_paragraphs":
				in["text"] = `<o:document-content o:version="1.3" xmlns:o="urn:oasis:names:tc:opendocument:xmlns:office:1.0" xmlns:t="urn:oasis:names:tc:opendocument:xmlns:text:1.0"><o:body><o:text><t:p>Review</t:p></o:text></o:body></o:document-content>`
			case "geo.classify_areas_e6":
				in["areas"] = []any{al.Inputs{"id": "sample", "outer": []any{al.Inputs{"lon_e6": int64(0), "lat_e6": int64(0)}, al.Inputs{"lon_e6": int64(5), "lat_e6": int64(0)}, al.Inputs{"lon_e6": int64(0), "lat_e6": int64(5)}}, "holes": []any{}}}
				in["rows"] = []any{al.Inputs{"lon_e6": int64(1), "lat_e6": int64(1)}}
			case "audio.wav_pcm16_quiet_runs":
				in["data"], in["threshold_abs"], in["min_frames"] = "UklGRiYAAABXQVZFZm10IBAAAAABAAEAQB8AAIA+AAACABAAZGF0YQIAAAAAAA==", int64(0), int64(1)
			case "audio.wav_pcm16_stereo_balance_windows":
				in["data"], in["window_frames"] = "UklGRigAAABXQVZFZm10IBAAAAABAAIAgLsAAADuAgAEABAAZGF0YQQAAAAAAAAA", int64(1)
			case "audio.wav_pcm16_window_levels":
				in["data"], in["window_frames"] = "UklGRiYAAABXQVZFZm10IBAAAAABAAEAQB8AAIA+AAACABAAZGF0YQIAAAAAAA==", int64(1)
			case "audio.wav_pcm16_info", "audio.wav_pcm16_clip", "audio.wav_pcm16_mono_summary":
				in["data"] = "UklGRiYAAABXQVZFZm10IBAAAAABAAEAQB8AAIA+AAACABAAZGF0YQIAAAAAAA=="
				if spec.Name == "audio.wav_pcm16_clip" {
					in["start_frame"], in["end_frame"] = int64(0), int64(1)
				}
			case "worksheet.encode_xlsx_typed":
				in["sheet"], in["columns"] = "Audit", []any{al.Inputs{"name": "quantity", "kind": "int64"}}
				in["rows"] = []any{al.Inputs{"quantity": int64(0)}}
			case "worksheet.encode_xlsx_text":
				in["sheet"], in["columns"] = "Audit", []any{"id"}
				in["rows"] = []any{al.Inputs{"id": "0007"}}
			case "wordml.encode_docx_text":
				in["paragraphs"] = []any{"Review", ""}
			case "chart.svg_points_int":
				in["rows"] = []any{al.Inputs{"at": int64(5), "n": int64(-2)}, al.Inputs{"at": int64(20), "n": int64(7)}}
				in["time"], in["value"] = "at", "n"
				in["time_label"], in["value_label"] = "Capture tick", "Reading"
				in["width"], in["height"], in["title"] = int64(640), int64(240), "Observed readings"
			case "chart.svg_bar_int", "chart.bar_layout_int":
				in["label"], in["value"], in["title"] = "label", "n", "Sample"
				in["width"], in["height"] = int64(640), int64(180)
				in["rows"] = []any{al.Inputs{"label": "row", "n": int64(-8)}}
			case "wordml.direct_body_table_cells":
				in["text"] = `<w:document xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main"><w:body><w:tbl><w:tr><w:tc><w:p/></w:tc></w:tr></w:tbl></w:body></w:document>`
			case "wordml.direct_body_paragraphs":
				in["text"] = `<w:document xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main"><w:body><w:p><w:r><w:t>Review</w:t></w:r></w:p></w:body></w:document>`
			case "plist.decode_xml_dict":
				in["text"] = `<plist version="1.0"><dict><key>ready</key><false/></dict></plist>`
			case "ini.decode_literal":
				in["text"] = "[display]\nlabel=Дом\n"
			case "ini.encode_literal":
				in["entries"] = []any{al.Inputs{"section": "display", "key": "label", "value": "Дом"}}
			case "sql.sqlite_index_projection":
				in["indexes"] = []any{al.Inputs{"table": "t", "name": "ix", "seq": int64(0), "unique": int64(0), "origin": "c", "partial": int64(0), "column_count": int64(1)}}
				in["columns"] = []any{al.Inputs{"table": "t", "index": "ix", "seqno": int64(0), "cid": int64(0), "name": "label", "desc": int64(0), "coll": "BINARY", "key": int64(1)}}
			case "sql.sqlite_foreign_key_projection":
				in["rows"] = []any{al.Inputs{"child": "example_child", "id": int64(0), "seq": int64(0), "parent": "example_parent", "from": "owner", "to": "id", "on_update": "NO ACTION", "on_delete": "NO ACTION", "match": "NONE"}}
			case "sql.sqlite_query_plan_projection":
				in["rows"] = []any{al.Inputs{"id": int64(1), "parent": int64(0), "notused": int64(0), "detail": "SCAN example"}}
			case "sql.sqlite_schema_projection":
				in["rows"] = []any{al.Inputs{"table": "demo", "cid": int64(0), "name": "id", "type": "INTEGER", "notnull": int64(0), "dflt_value": nil, "pk": int64(1), "hidden": int64(0)}}
			case "sql.sqlite_guarded_update_plan":
				in["table"], in["key"] = "order", al.Inputs{"id": int64(5)}
				in["expected"], in["replace"] = al.Inputs{"ready": false}, al.Inputs{"ready": true}
			case "sql.sqlite_select_plan":
				in["where"], in["order"] = []any{}, []any{}
				in["offset"] = int64(0)
			case "sql.sqlite_insert_plan":
				in["rows"] = []any{al.Inputs{"id": int64(1)}}
			case "image.diff_png_rgba8", "image.diff_mask_png_rgba8":
				in["before"] = "iVBORw0KGgoAAAANSUhEUgAAAAIAAAABCAYAAAD0In+KAAAAC0lEQVR4nGNggAIAAAkAAftSuKkAAAAASUVORK5CYII="
				in["after"] = in["before"]
			case "image.netpbm_to_png":
				in["data"] = "UDUKMSAxCjI1NQoK"
			case "image.png_alpha_bounds", "image.pad_png_transparent":
				in["data"] = "iVBORw0KGgoAAAANSUhEUgAAAAMAAAACCAAAAAC4HznGAAAAEElEQVR4nGMQVDJmcAlNAwAEJgFmfKHNVQAAAABJRU5ErkJggg=="
				if spec.Name == "image.png_alpha_bounds" {
					in["min_alpha_u16"] = int64(1)
				} else {
					in["left"], in["top"], in["right"], in["bottom"] = int64(1), int64(2), int64(0), int64(0)
				}
			case "image.crop_png":
				in["data"] = "iVBORw0KGgoAAAANSUhEUgAAAAMAAAACCAAAAAC4HznGAAAAEElEQVR4nGMQVDJmcAlNAwAEJgFmfKHNVQAAAABJRU5ErkJggg=="
				in["x"], in["y"], in["width"], in["height"] = int64(1), int64(0), int64(2), int64(2)
			case "image.tile_png":
				in["columns"] = int64(1)
				in["tiles"] = []any{"iVBORw0KGgoAAAANSUhEUgAAAAMAAAACCAAAAAC4HznGAAAAEElEQVR4nGMQVDJmcAlNAwAEJgFmfKHNVQAAAABJRU5ErkJggg=="}
			case "image.rotate_png":
				in["clockwise_degrees"] = int64(90)
				in["data"] = "iVBORw0KGgoAAAANSUhEUgAAAAMAAAACCAAAAAC4HznGAAAAEElEQVR4nGMQVDJmcAlNAwAEJgFmfKHNVQAAAABJRU5ErkJggg=="
			case "image.jpeg_orientation", "image.jpeg_thumbnail_png", "image.jpeg_oriented_png":
				var jpegBytes bytes.Buffer
				if err := jpeg.Encode(&jpegBytes, image.NewRGBA(image.Rect(0, 0, 7, 3)), nil); err != nil {
					t.Fatal(err)
				}
				in["data"] = base64.StdEncoding.EncodeToString(jpegBytes.Bytes())
				if spec.Name == "image.jpeg_thumbnail_png" {
					in["box_width"], in["box_height"] = int64(16), int64(16)
				}
			case "git.decode_numstat_z":
				in["data"] = "MQkyCWZpbGUudHh0AA=="
			case "git.decode_status_v1_z":
				in["data"] = "Pz8gZm9vAA=="
			case "image.raster_header", "image.resize_png_contain":
				in["data"] = "iVBORw0KGgoAAAANSUhEUgAAAAMAAAACCAAAAAC4HznGAAAAEElEQVR4nGMQVDJmcAlNAwAEJgFmfKHNVQAAAABJRU5ErkJggg=="
			case "quality.declared_field_changes":
				in["before"], in["after"] = al.Inputs{}, al.Inputs{"new": al.Inputs{"kind": "int64", "required": true}}
			case "quality.column_text_profile":
				in["columns"] = []any{"id"}
			case "metrics.trailing_time_stats_int":
				in["samples"] = []any{al.Inputs{"at": int64(1), "value": int64(2)}}
			case "time.event_gaps", "time.session_windows":
				in["ticks"] = []any{int64(0), int64(1), int64(3)}
			case "time.match_event_ticks_int":
				in["expected"], in["observed"] = []any{int64(0), int64(10)}, []any{int64(1), int64(11)}
				in["early"], in["late"] = int64(0), int64(1)
			case "records.where_bool":
				in["field"] = "ready"
				in["rows"] = []any{al.Inputs{"ready": true}}
			case "records.pareto_frontier_int":
				in["objectives"] = al.Inputs{"n": "min"}
			case "civil.resolve_wall_minutes":
				in["dates"], in["minute_of_day"] = []any{"1970-01-01"}, int64(0)
				in["utc_offsets"] = []any{al.Inputs{"start_utc_minute": int64(-1440), "end_utc_minute": int64(1441), "offset_minutes": int64(0)}}
			case "civil.recurrence_dates":
				in["dtstart"], in["window_start"], in["window_end"] = "2024-02-29", "2024-02-29", "2024-03-02"
				in["schedule"] = al.Inputs{"frequency": "DAILY", "interval": int64(1), "count": int64(2)}
				in["exclude"] = []any{}
			case "civil.work_calendar_add":
				in["date"], in["days"] = "2024-04-01", int64(1)
				in["workweek"] = []any{int64(1), int64(2)}
				in["overrides"] = []any{}
			case "civil.work_calendar_count", "civil.work_calendar_profile":
				in["start"], in["end"] = "2024-04-01", "2024-04-03"
				in["workweek"] = []any{int64(1), int64(2)}
				in["overrides"] = []any{al.Inputs{"date": "2024-04-01", "working": false}}
			case "civil.from_iso_week":
				in["year"], in["week"], in["weekday"] = int64(2020), int64(53), int64(5)
			case "civil.from_ordinal_day":
				in["year"], in["day"] = int64(2024), int64(366)
			case "civil.date_range":
				in["start"], in["end"], in["step"] = "2024-02-28", "2024-03-02", int64(1)
			case "graph.bipartite_match_min_cost":
				in["left"], in["right"] = []any{"job"}, []any{"slot"}
				in["edges"] = []any{al.Inputs{"left": "job", "right": "slot", "cost": int64(1)}}
			case "graph.bipartite_match":
				in["left"], in["right"] = []any{"job"}, []any{"slot"}
				in["edges"] = []any{al.Inputs{"left": "job", "right": "slot"}}
			case "graph.ready_after":
				in["nodes"] = []any{al.Inputs{"id": "a", "duration": int64(1)}}
				in["edges"], in["completed"] = []any{}, []any{}
			case "graph.check_schedule_int":
				in["nodes"] = []any{al.Inputs{"id": "a", "duration": int64(1)}}
				in["edges"] = []any{}
				in["slots"] = int64(1)
				in["intervals"] = []any{al.Inputs{"id": "a", "slot": int64(1), "start": int64(0), "end": int64(1)}}
			case "graph.list_schedule_int":
				in["nodes"] = []any{al.Inputs{"id": "a", "duration": int64(2)}, al.Inputs{"id": "b", "duration": int64(1)}}
				in["edges"] = []any{al.Inputs{"from": "a", "to": "b"}}
				in["slots"] = int64(2)
			case "graph.dag_path_summary_hops", "graph.required_path_nodes", "graph.shortest_path_hops":
				in["nodes"] = []any{al.Inputs{"id": "a", "duration": int64(0)}, al.Inputs{"id": "b", "duration": int64(0)}}
				in["edges"] = []any{al.Inputs{"from": "a", "to": "b"}}
				in["start"], in["target"] = "a", "b"
			case "graph.ready_batches", "graph.critical_path_int", "graph.reachable", "graph.strong_components", "graph.cycle_impact", "graph.critical_slack_int", "graph.transitive_redundancies":
				in["nodes"] = []any{al.Inputs{"id": "a", "duration": int64(1)}, al.Inputs{"id": "b", "duration": int64(2)}}
				in["edges"] = []any{al.Inputs{"from": "a", "to": "b"}}
				if _, ok := in["start"]; ok {
					in["start"] = "a"
				}
			case "array.matrix_shape", "array.matrix_transpose", "array.matrix_columns":
				in["rows"] = []any{[]any{int64(7), nil}, []any{int64(8), true}}
				if _, ok := in["columns"]; ok {
					in["columns"] = []any{int64(1), int64(0)}
				}
			case "array.splice_apply", "array.splice_invert":
				const emptyArrayPin = "4f53cda18c2baa0c0354bb5f9a3ecbe5ed12ab4d8e11ba873c2f11161202b945"
				in["patch"] = al.Inputs{"index": int64(0), "remove": []any{}, "insert": []any{}, "before_sha256": emptyArrayPin, "after_sha256": emptyArrayPin}
				if _, ok := in["base"]; ok {
					in["base"] = []any{}
				}
			case "records.where_pointer_regex", "records.collect_pointer_strings":
				in["rows"], in["pointer"] = []any{al.Inputs{"href": "test"}}, "/href"
				if _, ok := in["pattern"]; ok {
					in["pattern"] = "^test$"
				}
			case "array.last_string_or":
				in["items"] = []any{"last"}
			case "records.align_left_by":
				in["rows"], in["lookup"] = []any{al.Inputs{"id": "a"}}, []any{al.Inputs{"id": "a"}}
				in["key"], in["row_field"], in["lookup_field"] = "id", "one", "two"
			case "records.where_fields_differ":
				in["rows"] = []any{al.Inputs{"one": nil, "two": "x"}}
				in["first"], in["second"] = "one", "two"
			case "geo.decode_points_geojson_e6":
				in["text"] = `{"type":"FeatureCollection","features":[]}`
			case "geo.encode_points_geojson_e6":
				in["rows"] = []any{al.Inputs{"id": "sample", "lon_e6": int64(1), "lat_e6": int64(2), "properties": nil}}
			case "geo.decode_polygon_geojson_e6":
				in["text"] = `{"type":"Polygon","coordinates":[[[0,0],[1,0],[0,1],[0,0]]]}`
			case "geo.encode_polygon_geojson_e6":
				in["polygon"] = []any{al.Inputs{"lon_e6": int64(0), "lat_e6": int64(0)}, al.Inputs{"lon_e6": int64(1), "lat_e6": int64(0)}, al.Inputs{"lon_e6": int64(0), "lat_e6": int64(1)}}
			case "geo.great_circle_m_e6":
				in["first"] = al.Inputs{"lon_e6": int64(0), "lat_e6": int64(0)}
				in["second"] = al.Inputs{"lon_e6": int64(1000000), "lat_e6": int64(0)}
			case "geo.cross_source_pairs_e6":
				in["rows"] = []any{}
			case "records.audit_source_agreement":
				in["key_field"], in["source_field"], in["value_field"], in["kind"] = "id", "source", "amount", "int64"
				in["sources"] = []any{"left", "right"}
				in["rows"] = []any{
					al.Inputs{"id": "example", "source": "left", "amount": int64(1)},
					al.Inputs{"id": "example", "source": "right", "amount": int64(2)},
				}
			case "records.scoped_presence":
				in["scope_field"], in["key_field"] = "source", "id"
				in["before"] = []any{al.Inputs{"source": "demo", "id": "1"}}
				in["observed"] = []any{}
				in["coverage"] = []any{al.Inputs{"scope": "demo", "complete": true}}
			case "archive.zip_create_bytes":
				in["entries"] = []any{al.Inputs{"name": "report.bin", "data": "AP8="}}
			case "archive.zip_create_text":
				in["entries"] = []any{al.Inputs{"name": "demo.txt", "text": "demo"}}
			case "trace.span_wall_time_int":
				in["spans"] = []any{al.Inputs{"trace_id": "sample", "span_id": "root", "parent_id": nil, "start": int64(0), "end": int64(1)}}
			case "trace.decode_tracestate":
				in["value"] = "gateway=ready,1@worker=opaque"
			case "trace.decode_traceparent":
				in["value"] = "00-01000000000000000000000000000042-0100000000000043-01"
			case "sse.encode":
				in["rows"] = []any{al.Inputs{"event": "inventory", "data": "ready", "last_event_id": "local-1"}}
			case "sse.decode":
				in["text"] = "event: stocktake\ndata: exact\n\n"
			case "logs.decode_syslog":
				in["text"] = "<134>1 2028-02-29T23:59:00Z node.invalid bench - READY - complete"
			case "metrics.prometheus_text_samples":
				in["text"] = "room_temperature_celsius{site=\"demo\"} 21.50\n"
			case "metrics.paired_order_agreement_int", "metrics.paired_sign_test_int":
				in["rows"] = []any{al.Inputs{"left": int64(1), "right": int64(4)}, al.Inputs{"left": int64(2), "right": int64(5)}}
			case "metrics.compare_aligned_lags_int":
				in["left"] = []any{al.Inputs{"at": int64(4), "value": int64(-3)}}
				in["right"] = []any{al.Inputs{"at": int64(5), "value": int64(2)}}
				in["lags"] = []any{int64(1), int64(0)}
			case "metrics.counter_intervals_int":
				in["samples"] = []any{
					al.Inputs{"series": "meter", "at": int64(0), "generation": int64(0), "value": int64(7)},
					al.Inputs{"series": "meter", "at": int64(1), "generation": int64(0), "value": int64(9)},
				}
				in["max_gap"] = int64(1)
			case "metrics.hysteresis_events_int":
				in["samples"] = []any{al.Inputs{"at": int64(0), "value": int64(10)}}
				in["enter_threshold"], in["exit_threshold"] = int64(10), int64(4)
				in["enter_count"], in["exit_count"], in["max_interval"] = int64(1), int64(1), int64(2)
			case "metrics.cusum_first_signal_int":
				in["samples"] = []any{al.Inputs{"at": int64(1), "value": int64(11)}}
				in["target"], in["allowance"], in["threshold"] = int64(10), int64(0), int64(1)
			case "metrics.weighted_rank_int":
				in["samples"], in["queries"] = []any{al.Inputs{"value": int64(6), "weight": int64(2)}}, []any{int64(6)}
			case "metrics.bucket_regular_int", "metrics.bucket_regular_edges_int":
				in["start"], in["end"], in["step"], in["width"] = int64(0), int64(2), int64(1), int64(2)
				in["samples"] = []any{al.Inputs{"time": int64(0), "value": int64(5)}}
			case "xml.import_records":
				in["root"], in["row"], in["columns"], in["schema"], in["text"] = "items", "item", []any{"id"}, al.Inputs{"id": "int64"}, "<items><item><id>1</id></item></items>"
			case "xml.export_records":
				in["root"], in["row"], in["columns"], in["schema"], in["rows"] = "items", "item", []any{"id"}, al.Inputs{"id": "int64"}, []any{al.Inputs{"id": int64(1)}}
			case "contact.encode_vcard":
				in["contacts"] = []any{al.Inputs{"uid": "synthetic", "formatted_name": "Fixture Card", "name": nil, "emails": []any{}, "phones": []any{}}}
			case "contact.decode_vcard":
				in["text"] = "BEGIN:VCARD\nVERSION:4.0\nUID;VALUE=text:synthetic\nFN:Fixture Card\nEND:VCARD\n"
			case "calendar.encode_ics":
				in["events"], in["dtstamp"] = []any{}, "2028-01-01T00:00:00Z"
			case "calendar.decode_ics_freebusy":
				in["text"] = "BEGIN:VCALENDAR\nVERSION:2.0\nPRODID:Local Example\nBEGIN:VFREEBUSY\nUID:busy-example\nDTSTAMP:20260101T000000Z\nFREEBUSY:20260101T100000Z/20260101T110000Z\nEND:VFREEBUSY\nEND:VCALENDAR"
			case "calendar.decode_ics":
				in["text"] = "BEGIN:VCALENDAR\nVERSION:2.0\nPRODID:-//AtomLoom//Demo//EN\nEND:VCALENDAR\n"
			case "encoding.utf16_encode":
				in["text"], in["endian"], in["bom"] = "A", "little", "emit"
			case "encoding.windows1251_decode":
				in["data"] = "qLg=" // Ёё
			case "encoding.utf16_decode":
				in["data"], in["endian"], in["bom"] = "//5BAA==", "little", "require"
			case "records.observation_history":
				in["subjects"] = []any{al.Inputs{"scope": "demo", "id": "a"}}
				in["reports"] = []any{al.Inputs{"scope": "demo", "at": int64(1), "complete": false, "seen": []any{"a"}}}
			case "records.snapshot_field_changes":
				in["changes"], in["fields"] = []any{al.Inputs{"id": "sample", "before": al.Inputs{"price": int64(1)}, "after": al.Inputs{"price": int64(2)}}}, []any{"price"}
			case "records.snapshot_field_summary":
				in["changes"], in["fields"] = []any{al.Inputs{"id": "k", "before": nil, "after": al.Inputs{"id": "k"}}}, []any{"note"}
			case "records.snapshot_diff":
				in["before"] = []any{}
				in["after"] = []any{al.Inputs{"id": "a"}}
			case "records.audit_sequence_reconciliation":
				in["left"] = []any{al.Inputs{"sequence": int64(0), "payload": "old"}}
				in["right"] = []any{al.Inputs{"sequence": int64(0), "payload": "new"}}
				in["first"], in["last"], in["witness_limit"] = int64(0), int64(1), int64(1)
			case "records.audit_rollforward_int":
				in["opening"] = []any{al.Inputs{"key": "sensor", "balance": int64(1)}}
				in["movements"] = []any{al.Inputs{"id": "change", "key": "sensor", "delta": int64(2)}}
				in["closing"] = []any{al.Inputs{"key": "sensor", "balance": int64(3)}}
			case "records.join_asof":
				in["left"] = []any{al.Inputs{"t": int64(8)}}
				in["right"] = []any{al.Inputs{"observed": int64(7), "name": "sample"}}
				in["left_time"], in["right_time"], in["tolerance"] = "t", "observed", int64(1)
			case "optimization.knapsack_01_int":
				in["capacity"] = int64(5)
				in["rows"] = []any{al.Inputs{"id": "sample", "cost": int64(3), "value": int64(7)}}
			case "metrics.binary_probability_calibration_int":
				in["scale"], in["bins"] = int64(10), int64(4)
				in["rows"] = []any{al.Inputs{"score": int64(3), "actual": false}, al.Inputs{"score": int64(7), "actual": true}}
			case "metrics.binary_score_curve_int", "metrics.binary_score_auc_int":
				in["rows"] = []any{al.Inputs{"score": int64(3), "actual": true}, al.Inputs{"score": int64(1), "actual": false}}
			case "metrics.classification_confusion":
				in["classes"], in["rows"] = []any{"pass", "review"}, []any{al.Inputs{"actual": "pass", "predicted": "review"}}
			case "metrics.paired_classification_transitions":
				in["classes"], in["rows"], in["witness_limit"] = []any{"pass", "review"}, []any{al.Inputs{"id": "sample", "actual": "pass", "baseline": "review", "candidate": "pass"}}, int64(1)
			case "metrics.kaplan_meier_int":
				in["observations"] = []any{al.Inputs{"id": "sample", "tick": int64(1), "event": true}}
			case "metrics.paired_error_int":
				in["rows"] = []any{al.Inputs{"actual": int64(8), "wanted": int64(7)}}
				in["actual"], in["expected"], in["tolerance"] = "actual", "wanted", int64(1)
			case "text.line_diff":
				in["before"], in["after"] = "old\n", "new\n"
			case "mail.encode_plain_report_eml":
				in["subject"], in["body"] = "Review", "Summary\n"
			case "mail.multipart_inventory":
				in["message"] = "Content-Type: multipart/mixed; boundary=sample\n\n--sample\nContent-Type: text/plain\n\nhello\n--sample--\n"
			case "mail.decode_plain_text_body":
				in["message"] = "Content-Type: text/plain; charset=UTF-8\n\nlocal plain fixture"
			case "mail.header_values", "mail.declared_media_type":
				in["message"] = "Subject: synthetic\nContent-Type: text/plain\n\nignored body"
				if _, ok := in["names"]; ok {
					in["names"] = []any{"subject"}
				}
			case "json.compare_structure_contracts":
				empty := al.Inputs{"type": "object", "fields": al.Inputs{}, "required": []any{}, "allow_extra": false}
				in = al.Inputs{"before": empty, "after": empty}
			case "jsonl.audit_record_structure":
				in["text"], in["schema"] = "{}", al.Inputs{"type": "object", "fields": al.Inputs{}, "required": []any{}, "allow_extra": false}
			case "json.validate_structure":
				in["text"] = "17"
				in["schema"] = al.Inputs{"type": "int64"}
			case "json.apply_checked_changes":
				in["changes"] = []any{}
			case "records.sequence_dedup", "records.sequence_gaps":
				in["rows"] = []any{al.Inputs{"seq": int64(1)}}
				in["field"], in["first"], in["last"] = "seq", int64(0), int64(3)
			case "state.compare_segments":
				in["actual"] = []any{al.Inputs{"start": int64(0), "end": int64(1), "state": "run"}}
				in["expected"] = []any{al.Inputs{"start": int64(0), "end": int64(1), "state": "idle"}}
			case "state.segments", "state.dwell_durations", "state.transition_violations":
				in["start"], in["end"], in["initial"] = int64(0), int64(10), "idle"
				in["events"] = []any{al.Inputs{"time": int64(2), "state": "run"}}
				if _, ok := in["allowed"]; ok {
					in["allowed"] = []any{al.Inputs{"from": "idle", "to": "run"}}
				}
			case "metrics.freshness_profile_int", "metrics.freshness_summary":
				in["start"], in["end"], in["max_age"] = int64(0), int64(12), int64(3)
				in["samples"] = []any{al.Inputs{"time": int64(2), "value": int64(666)}}
			case "time.scheduled_capacity_profile", "time.scheduled_capacity_totals":
				in["window"] = al.Inputs{"start": int64(0), "end": int64(10)}
				in["demands"] = []any{al.Inputs{"start": int64(0), "end": int64(3), "units": int64(2)}}
				in["overrides"] = []any{al.Inputs{"start": int64(1), "end": int64(2), "capacity": int64(3)}}
			case "time.weighted_overlap_profile", "time.capacity_violations":
				in["window"] = al.Inputs{"start": int64(0), "end": int64(10)}
				in["demands"] = []any{al.Inputs{"start": int64(-3), "end": int64(3), "units": int64(2)}}
			case "parcel.billable_weight_g":
				in["rounding"] = "up"
			case "parcel.weight_band_price":
				in["bands"] = []any{al.Inputs{"up_to_g": int64(500), "price": values[al.Money]}}
			case "units.convert_exact":
				in["value"], in["from"], in["to"] = int64(2), "s", "ms"
			case "metrics.covariance_int", "metrics.linear_fit_int", "metrics.theil_sen_slope_int":
				in["rows"] = []any{al.Inputs{"frequency": int64(1), "amplitude": int64(2)}, al.Inputs{"frequency": int64(3), "amplitude": int64(5)}}
				in["x"], in["y"] = "frequency", "amplitude"
				if _, ok := in["mode"]; ok {
					in["mode"] = "sample"
				}
			case "metrics.robust_spread_int":
				in["samples"] = []any{int64(1), int64(2), int64(3)}
			case "metrics.weighted_quantile_int":
				in["samples"], in["percentile"] = []any{al.Inputs{"value": int64(1), "weight": int64(2)}}, int64(50)
			case "metrics.fresh_value_band_runs_int":
				in["samples"] = []any{al.Inputs{"time": int64(0), "value": int64(1)}}
				in["start"], in["end"], in["max_age"] = int64(0), int64(1), int64(1)
				in["low"], in["high"] = int64(0), int64(2)
			case "metrics.time_weighted_quantiles_int":
				in["samples"] = []any{al.Inputs{"time": int64(0), "value": int64(1)}}
				in["start"], in["end"], in["max_age"] = int64(0), int64(1), int64(1)
				in["percentiles"] = []any{int64(50)}
			case "metrics.linear_resample_rational_int", "metrics.linear_integral_rational_int":
				in["samples"] = []any{al.Inputs{"at": int64(0), "value": int64(-2)}, al.Inputs{"at": int64(3), "value": int64(1)}}
				in["max_gap"] = int64(3)
				if _, ok := in["times"]; ok {
					in["times"] = []any{int64(1)}
				} else {
					in["start"], in["end"] = int64(0), int64(1)
				}
			case "metrics.step_resample_int", "metrics.step_integral_int":
				in["samples"] = []any{al.Inputs{"time": int64(1), "value": int64(7)}}
				if _, ok := in["times"]; ok {
					in["times"] = []any{int64(2)}
				} else {
					in["start"], in["end"] = int64(1), int64(2)
				}
			case "metrics.bucket_stats_int", "metrics.bucket_last_int":
				in["samples"] = []any{al.Inputs{"time": int64(-1), "value": int64(7)}}
				in["origin"], in["width"], in["through"] = int64(2), int64(5), int64(7)
			case "time.bucket_bounds":
				in["time"], in["origin"], in["width"] = int64(-1), int64(2), int64(5)
			case "time.overlap_profile", "time.interval_coverage", "time.earliest_free_slot":
				in["period"] = al.Inputs{"start": int64(0), "end": int64(10)}
				in["intervals"] = []any{al.Inputs{"start": int64(-5), "end": int64(3)}, al.Inputs{"start": int64(2), "end": int64(7)}}
			case "time.internal_interval_gaps":
				in["shorter_than"] = int64(3)
				in["intervals"] = []any{al.Inputs{"start": int64(0), "end": int64(2)}, al.Inputs{"start": int64(4), "end": int64(6)}}
			case "time.coalesce_labeled_intervals":
				in["rows"] = []any{al.Inputs{"group": "fixture", "id": "first", "start": int64(-2), "end": int64(1)}}
				in["join_touching"] = false
			case "time.interval_union", "time.interval_intersection", "time.interval_subtract":
				for _, field := range []string{"intervals", "left", "right", "base", "remove"} {
					if _, ok := in[field]; ok {
						in[field] = []any{al.Inputs{"start": int64(-7), "end": int64(5)}}
					}
				}
			case "records.pivot_sparse", "records.unpivot_sparse":
				in["keys"], in["column_field"], in["value_field"] = []any{"row"}, "column", "value"
				in["columns"] = []any{al.Inputs{"from": int64(1), "name": "label", "kind": "string", "nullable": false}}
				if spec.Name == "records.pivot_sparse" {
					in["rows"] = []any{al.Inputs{"row": int64(1), "column": int64(1), "value": "sample"}}
				} else {
					in["rows"] = []any{al.Inputs{"row": int64(1), "label": "sample"}}
				}
			case "records.unpivot_fields", "records.pivot_fields":
				in["keys"], in["fields"] = []any{"id"}, []any{"units"}
				if spec.Name == "records.unpivot_fields" {
					in["rows"] = []any{al.Inputs{"id": int64(7), "units": int64(9)}}
				} else {
					in["rows"] = []any{al.Inputs{"key": []any{int64(7)}, "field": "units", "value": int64(9)}}
				}
			case "records.order_by", "records.dense_rank_by":
				in["order"] = []any{al.Inputs{"field": "n", "kind": "int64", "direction": "desc", "nulls": "last"}}
			case "records.partition_by":
				in["keys"] = []any{al.Inputs{"field": "n", "kind": "int64"}}
			case "records.project_mapping":
				in["columns"] = al.Inputs{"record_id": "id"}
			case "records.drop_columns":
				in["columns"], in["missing"] = []any{"id"}, "error"
			case "json.read_scalar_text":
				in["text"], in["pointer"], in["kind"] = `{"value":58.2}`, "/value", "number_or_string"
			case "json.read_string_array":
				in["text"], in["pointer"] = `{"value":["one"]}`, "/value"
			case "records.where_json_string_equals":
				in["rows"], in["raw_field"], in["pointer"], in["equals"] = []any{al.Inputs{"raw": `{"name":"yes"}`}}, "raw", "/name", "yes"
			case "url.filter_https_paths":
				in["host"], in["path_prefix"], in["max_bytes"], in["items"] = "example.test", "/a/", int64(128), []any{"https://example.test/a/b"}
			case "history.seed_int_points", "history.append_int_changes":
				in["history"], in["rows"], in["key"], in["value"], in["point_value"], in["at"], in["capacity"] = al.Inputs{}, []any{al.Inputs{"id": "a", "value": int64(7)}}, "id", "value", "point", int64(10), int64(24)
			case "array.string_records":
				in["field"], in["items"] = "value", []any{"u"}
			case "text.cut_before":
				in["separator"] = ","
			case "text.regex_capture":
				in["text"], in["pattern"], in["group"] = "abc", "(b)", int64(1)
			case "integer.parse_scaled_decimal":
				in["text"], in["point"], in["group"], in["scale"] = "1 234,50", ",", " ", int64(2)
			case "integer.parse_decimal":
				in["text"] = "9223372036854775807"
			case "number.round_scaled":
				in["text"], in["scale"], in["max_abs"] = "58.725705", int64(1000000), int64(90)
			case "records.collect_pointer_objects":
				in["pointer"], in["skip_null"] = "/item", true
			case "records.where_pointer_byte_limit":
				in["pointer"], in["max_bytes"] = "/id", int64(12)
			case "records.expand_array_field":
				in["rows"] = []any{al.Inputs{"id": "a", "items": []any{"x", "y"}}}
				in["field"], in["item_field"], in["index_field"] = "items", "item", "position"
			case "records.coalesce_fields":
				in["rows"], in["fields"] = []any{al.Inputs{"first": true}}, []any{"first", "second"}
				in["output"], in["source"] = "selected", "selected_from"
			case "records.resolve_alias_chains":
				in["aliases"] = []any{al.Inputs{"from": "old", "to": "revised"}, al.Inputs{"from": "revised", "to": "current"}}
			case "records.map_value_aliases":
				in["field"], in["output"], in["missing"] = "code", "mapped", "omit"
				in["rows"], in["aliases"] = []any{al.Inputs{"code": "A"}}, []any{al.Inputs{"from": "A", "to": true}}
			case "time.walk_forward_windows_int":
				in["start"], in["end"], in["train_width"], in["validation_width"], in["step"], in["gap"], in["expanding"] = int64(0), int64(10), int64(3), int64(2), int64(2), int64(1), false
			case "time.split_intervals_by_grid_int":
				in["rows"] = []any{al.Inputs{"id": "work", "start": int64(-3), "end": int64(8)}}
				in["origin"], in["width"] = int64(0), int64(5)
			case "records.match_ordered_quantities_int":
				in["supply"] = []any{al.Inputs{"id": "lot", "key": "part", "quantity": int64(3)}}
				in["demand"] = []any{al.Inputs{"id": "request", "key": "part", "quantity": int64(2)}}
			case "time.count_interval_overlaps":
				in["rows"] = []any{al.Inputs{"id": "a", "start": int64(0), "end": int64(2)}, al.Inputs{"id": "b", "start": int64(1), "end": int64(3)}}
				in["witness_limit"] = int64(1)
			case "time.pair_interval_overlaps", "time.pair_all_interval_overlaps":
				in["left"], in["right"] = []any{al.Inputs{"id": "a", "start": int64(0), "end": int64(3)}}, []any{al.Inputs{"id": "b", "start": int64(1), "end": int64(4)}}
			case "records.audit_release_deadlines_int":
				in["expected"] = []any{al.Inputs{"key": "fixture", "observed": int64(0), "opens": int64(1), "due": int64(2)}}
				in["receipts"] = []any{al.Inputs{"key": "fixture", "observed": int64(0), "available": int64(2)}}
				in["cutoff"] = int64(2)
			case "records.observation_revision_history_int":
				in["rows"] = []any{al.Inputs{"key": "fixture", "observed": int64(0), "available": int64(1), "value": int64(2)}}
				in["cutoff"] = int64(1)
			case "records.join_known_asof_keyed":
				in["left_key"], in["right_key"] = "key", "key"
				in["left_decision"], in["right_observed"], in["right_available"] = "decision", "observed", "available"
				in["left"] = []any{al.Inputs{"key": "line", "decision": int64(3)}}
				in["right"] = []any{al.Inputs{"key": "line", "observed": int64(2), "available": int64(3)}}
			case "records.join_asof_keyed":
				in["left_key"], in["right_key"], in["left_tick"], in["right_tick"], in["max_age"] = "id", "id", "tick", "tick", int64(1)
				in["left"], in["right"] = []any{al.Inputs{"id": "sensor", "tick": int64(2)}}, []any{al.Inputs{"id": "sensor", "tick": int64(1)}}
			case "dsv.audit_typed_cells":
				in["delimiter"], in["text"], in["example_limit"] = "comma", "code,active\n0007,TRUE\n", int64(1)
				in["schema"] = al.Inputs{"code": "string", "active": "bool"}
			case "dsv.audit_delimiters":
				in["text"], in["columns"], in["schema"], in["candidates"] = "x;y\na;1", []any{"x", "y"}, al.Inputs{"x": "string", "y": "int64"}, []any{"comma", "semicolon"}
			case "records.group_count_compound":
				in["rows"], in["keys"] = []any{al.Inputs{"a": true}}, []any{"a", "b"}
			case "records.multiset_diff":
				in["before"], in["after"] = []any{al.Inputs{"x": true}}, []any{}
			case "records.project_pointers", "records.pointer_presence":
				in["rows"], in["columns"] = []any{al.Inputs{"nested": al.Inputs{"v": int64(1)}}}, al.Inputs{"flat": "/nested/v"}
				if _, ok := in["missing"]; ok {
					in["missing"] = "omit"
				}
			case "text.line_records_exact":
				in["text"] = "a\r\nb"
			case "records.group_lag":
				in["key"], in["field"], in["output"], in["offset"] = "g", "v", "lag", int64(1)
				in["rows"] = []any{al.Inputs{"g": "a", "v": int64(2)}, al.Inputs{"g": "a", "v": int64(3)}}
			case "records.group_rolling_sum_int":
				in["key"], in["value"], in["output"], in["window"] = "g", "v", "sum", int64(1)
				in["rows"] = []any{al.Inputs{"g": "a", "v": int64(2)}}
			case "records.group_running_sum_int":
				in["key"], in["value"], in["output"] = "g", "v", "sum"
				in["rows"] = []any{al.Inputs{"g": "a", "v": int64(2)}}
			case "records.group_weighted_mean_int":
				in["key"], in["value"], in["weight"] = "g", "v", "w"
				in["rows"] = []any{al.Inputs{"g": "a", "v": int64(2), "w": int64(1)}}
			case "records.forward_fill_grouped":
				in["group"], in["field"] = "g", "v"
				in["rows"] = []any{al.Inputs{"g": "A", "v": false}, al.Inputs{"g": "A"}}
			case "records.fill_missing":
				in["defaults"] = al.Inputs{"source": "fixture"}
			case "records.histogram_int":
				in["rows"], in["field"], in["edges"] = []any{al.Inputs{"amount": int64(3)}}, "amount", []any{int64(0), int64(4)}
			case "records.rank_tag_overlap":
				in["rows"], in["query"], in["limit"] = []any{al.Inputs{"id": "manual", "tags": []any{"sensor"}}}, []any{"sensor"}, int64(1)
			case "records.latest_by":
				in["rows"], in["key"], in["revision"] = []any{al.Inputs{"id": "a", "version": int64(7)}}, "id", "version"
			case "records.audit_cursor_walk":
				in["pages"] = []any{al.Inputs{"cursor": nil, "next_cursor": nil}}
			case "records.purge_overlapping_windows_int":
				in["candidates"] = []any{al.Inputs{"start": int64(0), "end": int64(1)}}
				in["holdout"] = []any{al.Inputs{"start": int64(1), "end": int64(2)}}
			case "records.assign_group_buckets":
				in["bucket_count"] = int64(4)
			case "records.group_distinct_count":
				in["rows"], in["group"], in["field"] = []any{al.Inputs{"site": "two", "id": int64(7)}}, "site", "id"
			case "records.group_stats_int", "records.group_percentile_int":
				in["rows"] = []any{al.Inputs{"group": "a", "value": int64(17)}}
				in["key"], in["field"] = "group", "value"
				if _, ok := in["percentile"]; ok {
					in["percentile"] = int64(50)
				}
			case "records.snapshot_apply":
				in["base"] = []any{}
				in["changes"] = []any{al.Inputs{"id": "a", "before": nil, "after": al.Inputs{"id": "a"}}}
			case "http.decode_retry_after":
				in["values"], in["reference_unix"] = []any{"120"}, int64(1)
			case "http.audit_saved_range_set":
				in["parts"], in["complete_length"], in["strong_etag"] = []any{}, int64(0), `"sample"`
			case "http.decode_content_range":
				in["values"] = []any{"bytes 0-9/10"}
			case "http.decode_content_type":
				in["values"] = []any{"application/json; charset=UTF-8"}
			case "http.audit_saved_conditional_response":
				in["method"], in["status"], in["body_bytes"] = "GET", int64(304), int64(0)
				in["request_values"], in["current_values"], in["response_values"] = []any{`"sample"`}, []any{`"sample"`}, []any{`"sample"`}
			case "http.decode_etag":
				in["values"] = []any{`W/"sample,1"`}
			case "http.match_if_none_match":
				in["request_values"], in["current_values"], in["exists"] = []any{`"sample,1", "other"`}, []any{`W/"sample,1"`}, true
			case "http.audit_saved_redirect_chain":
				in["rows"] = []any{al.Inputs{"request_url": "https://example.invalid/", "status": int64(200), "location": nil}}
			case "http.inventory_saved_form_parts":
				in["content_type_values"], in["body_base64"] = []any{"multipart/form-data; boundary=demo"}, "LS1kZW1vLS0NCg=="
			case "http.decode_content_disposition":
				in["values"] = []any{"attachment; filename*=UTF-8''sample%20report.csv"}
			case "http.decode_link_header":
				in["value"] = `</items?page=2>; rel=next`
			case "http.decode_cache_control":
				in["lines"] = []any{"max-age=0"}
			case "sitemap.decode":
				in["text"] = `<urlset xmlns="http://www.sitemaps.org/schemas/sitemap/0.9"><url><loc>https://archive.example.test/a</loc></url></urlset>`
				in["origin"] = "https://archive.example.test"
			case "url.parse_http":
				in["url"] = "https://docs.example/intro"
			case "url.resolve_http":
				in["base"], in["reference"] = "https://docs.example/intro", "next"
			case "url.query_pairs":
				in["query"] = "a=1&a="
			case "url.encode_query_pairs":
				in["pairs"] = []any{al.Inputs{"key": "a", "value": "1"}}
			case "geo.filter_polygon_e6":
				in["polygon"] = []any{al.Inputs{"lon_e6": int64(0), "lat_e6": int64(0)}, al.Inputs{"lon_e6": int64(3), "lat_e6": int64(0)}, al.Inputs{"lon_e6": int64(0), "lat_e6": int64(3)}}
				in["rows"] = []any{al.Inputs{"lon_e6": int64(1), "lat_e6": int64(1)}}
			case "property.prepare_house_polygon":
				in["source"], in["previous"] = "avito", al.Inputs{}
				in["capture"] = al.Inputs{"captured_at": int64(10), "rows": []any{}}
				in["polygon"] = []any{al.Inputs{"lon_e6": int64(0), "lat_e6": int64(0)}, al.Inputs{"lon_e6": int64(3), "lat_e6": int64(0)}, al.Inputs{"lon_e6": int64(0), "lat_e6": int64(3)}}
			case "property.reconcile_house_capture":
				in["prepared"] = al.Inputs{"availability": "not_obtained", "previous": al.Inputs{"source": "avito", "scope": "regional", "captured_at": nil, "listings": []any{}}}
			case "property.combine_house_registry":
				for _, source := range []string{"avito", "cian"} {
					in[source] = al.Inputs{"state": al.Inputs{"source": source, "scope": "house-test", "listings": []any{}}, "events": []any{}}
					in[source+"_context"] = al.Inputs{"outside": []any{}, "unknown_location": []any{}, "not_house_for_sale": []any{}, "details": []any{}}
				}
			case "property.rows_from_cards":
				in["currency"], in["minor_digits"] = "RUB", int64(2)
				in["cards"] = []any{al.Inputs{"external_id": "a", "title": "Sample", "price_decimal": "25.17", "status": "active"}}
			case "property.scan_from_rows":
				in["source"], in["scope"], in["captured_at"], in["complete"] = "demo", "regional", int64(10), false
				in["rows"] = []any{al.Inputs{"external_id": "a", "title": "Sample", "currency": "RUB", "price_minor": int64(100), "status": "active"}}
			case "property.reconcile_scan":
				in["previous"] = al.Inputs{"source": "demo", "scope": "regional", "captured_at": nil, "listings": []any{}}
				in["scan"] = al.Inputs{"source": "demo", "scope": "regional", "captured_at": int64(10), "complete": true, "listings": []any{al.Inputs{"external_id": "a", "title": "Sample", "price": al.Inputs{"currency": "RUB", "minor": int64(100)}, "status": "active"}}}
			case "html.card_fields":
				in["html"], in["card_selector"] = "<article><h2>Sample</h2></article>", "article"
				in["fields"] = []any{al.Inputs{"name": "title", "selector": "h2", "required": true}}
			case "source.inventory":
				in["policy"], in["manifest"], in["manifest_sha256"], in["evidence"] = `{"schema":1,"allowed_origins":["https://archive.example.invalid"],"allowed_formats":["csv"],"coverage":{"start_unix":100,"end_unix":200},"reference_unix":260,"max_age_seconds":40}`, `{"schema":1,"sources":[{"id":"sensor-ok","origin":"https://archive.example.invalid","format":"csv","revision":"v1","acquired_unix":220,"coverage":{"start_unix":100,"end_unix":200},"sha256":"f904c2d88a3d775f4da64bde840245a2cacee906fd9d324e47ca5fd04d3437de"}]}`, "2741d7e3a3772dccf949ea3ca0c2205b8b92c5d8d3aa9708bb880ef73ed0634a", []any{}
			case "review.mr_reference":
				in["origin"], in["links"] = "https://git.example.invalid", []any{"https://git.example.invalid/team/project/-/merge_requests/17"}
			case "review.mr_policy_decide":
				head := "1111111111111111111111111111111111111111"
				in["rule"] = al.Inputs{"id": "review-a", "revision": int64(1), "enabled": true, "source": "dm", "sender": "peer", "instance": "git-demo", "project": int64(1), "target": "main", "reviewer": "my-reviewer", "expires_ms": int64(2000)}
				in["event"] = al.Inputs{"id": "event-a", "rule_id": "review-a", "rule_revision": int64(1), "authenticated": true, "direct": true, "source": "dm", "sender": "peer", "instance": "git-demo", "project": int64(1), "iid": int64(2), "observed_head": head}
				in["current"] = al.Inputs{"verified": true, "instance": "git-demo", "project": int64(1), "iid": int64(2), "head": head, "target": "main", "state": "open", "draft": false, "ready": true, "observed_ms": int64(1000), "now_ms": int64(1001)}
				in["prior"] = al.Inputs{"instance": "git-demo", "project": int64(1), "iid": int64(2), "head": head, "reviewer": "my-reviewer", "state": "none"}
			case "fixedwidth.inspect", "fixedwidth.decode":
				in["text"], in["width"] = "Å", int64(2)
				in["fields"] = []any{al.Inputs{"name": "site", "start_byte": int64(0), "end_byte": int64(2)}}
			case "text.find_literal_spans":
				in["text"], in["needle"] = "сыр / сыр", "сыр"
			case "text.redact_spans":
				in["text"], in["marker"] = "сыр / сыр", "[x]"
				in["spans"] = []any{al.Inputs{"start_byte": int64(0), "end_byte": int64(6)}}
			case "records.merge_three_way":
				in["key"] = "id"
				in["base"], in["left"], in["right"] = []any{}, []any{}, []any{}
			case "json.merge_three_way":
				in["base"], in["left"], in["right"] = al.Inputs{"a": int64(0)}, al.Inputs{"a": int64(1)}, al.Inputs{"a": int64(0), "b": int64(2)}
			case "json.pointer_get", "json.pointer_replace", "json.pointer_remove":
				in["document"], in["pointer"] = al.Inputs{"id": "a"}, "/id"
				if _, ok := in["replacement"]; ok {
					in["replacement"] = al.Inputs{"value": "b"}
				}
			case "archive.cpio_newc_create_bytes":
				in["entries"] = []any{al.Inputs{"path": "item.bin", "kind": "file", "data": "AP8="}}
			case "archive.cpio_newc_read_text", "archive.cpio_newc_read_bytes", "archive.cpio_newc_list":
				in["data"], in["path"] = "MDcwNzAxMDAwMDAwMDAwMDAwODE4MDAwMDAwMDAwMDAwMDAwMDAwMDAwMDAwMTAwMDAwMDAwMDAwMDAwMDEwMDAwMDAwMDAwMDAwMDAwMDAwMDAwMDAwMDAwMDAwMDAwMDAwMDA5MDAwMDAwMDBpdGVtLnR4dAAAeAAAADA3MDcwMTAwMDAwMDAwMDAwMDAwMDAwMDAwMDAwMDAwMDAwMDAwMDAwMDAwMDEwMDAwMDAwMDAwMDAwMDAwMDAwMDAwMDAwMDAwMDAwMDAwMDAwMDAwMDAwMDAwMDAwMDAwMDAwYjAwMDAwMDAwVFJBSUxFUiEhIQAAAAA=", "item.txt"
				if spec.Name == "archive.cpio_newc_list" {
					delete(in, "path")
				}
			case "archive.tar_create_bytes":
				in["entries"] = []any{al.Inputs{"name": "report.bin", "data": "AP8="}}
			case "archive.tar_list", "archive.tar_read_text", "archive.tar_read_bytes":
				var buf bytes.Buffer
				w := tar.NewWriter(&buf)
				if err := w.WriteHeader(&tar.Header{Name: "item.txt", Size: 1, Mode: 0600, Format: tar.FormatUSTAR}); err != nil {
					t.Fatal(err)
				}
				if _, err := w.Write([]byte("x")); err != nil {
					t.Fatal(err)
				}
				if err := w.Close(); err != nil {
					t.Fatal(err)
				}
				in["data"] = base64.StdEncoding.EncodeToString(buf.Bytes())
				if _, ok := in["path"]; ok {
					in["path"] = "item.txt"
				}
			case "archive.zip_metadata_changes":
				in["before"], in["after"] = "UEsDBBQAAAAAAAAAIQDl1F0/AwAAAAMAAAAMAAAAb2Jzb2xldGUudHh0b2xkUEsDBBQAAAAAAAAAIQCLntnTAQAAAAEAAAAJAAAAbm90ZXMudHh0QVBLAwQUAAAAAAAAACEAC0jwywQAAAAEAAAACAAAAHNhbWUudHh0a2VlcFBLAQIUAxQAAAAAAAAAIQDl1F0/AwAAAAMAAAAMAAAAAAAAAAAAAACAAQAAAABvYnNvbGV0ZS50eHRQSwECFAMUAAAAAAAAACEAi57Z0wEAAAABAAAACQAAAAAAAAAAAAAAgAEtAAAAbm90ZXMudHh0UEsBAhQDFAAAAAAAAAAhAAtI8MsEAAAABAAAAAgAAAAAAAAAAAAAAIABVQAAAHNhbWUudHh0UEsFBgAAAAADAAMApwAAAH8AAAAAAA==", "UEsDBBQAAAAIAAAAIQALSPDLBgAAAAQAAAAIAAAAc2FtZS50eHTLTk0tAABQSwMEFAAAAAgAAAAhADHP0EoDAAAAAQAAAAkAAABub3Rlcy50eHRzAgBQSwMEFAAAAAgAAAAhAGdBV5gGAAAABAAAAAkAAABndWlkZS50eHQrSk1MAQBQSwECFAMUAAAACAAAACEAC0jwywYAAAAEAAAACAAAAAAAAAAAAAAAgAEAAAAAc2FtZS50eHRQSwECFAMUAAAACAAAACEAMc/QSgMAAAABAAAACQAAAAAAAAAAAAAAgAEsAAAAbm90ZXMudHh0UEsBAhQDFAAAAAgAAAAhAGdBV5gGAAAABAAAAAkAAAAAAAAAAAAAAIABVgAAAGd1aWRlLnR4dFBLBQYAAAAAAwADAKQAAACDAAAAAAA="
			case "archive.zip_content_manifest", "archive.zip_list", "archive.zip_read_text", "archive.zip_read_bytes":
				in["data"] = "UEsDBBQAAAAAAAAAIVAAAAAAAAAAAAAAAAAGAAAAbm90ZXMvUEsDBBQAAAAAAAAAIVC5vrq+FwAAABcAAAAQAAAAbm90ZXMvcmVwb3J0LnR4dNCh0LrQu9Cw0LQ6IHJlYWR5IPCfp6oKUEsDBBQAAAAAAAAAIVDU55r5CgAAAAoAAAAJAAAAZXh0cmEudHh0UmVmZXJlbmNlClBLAQIUAxQAAAAAAAAAIVAAAAAAAAAAAAAAAAAGAAAAAAAAAAAAAADtQQAAAABub3Rlcy9QSwECFAMUAAAAAAAAACFQub66vhcAAAAXAAAAEAAAAAAAAAAAAAAApIEkAAAAbm90ZXMvcmVwb3J0LnR4dFBLAQIUAxQAAAAAAAAAIVDU55r5CgAAAAoAAAAJAAAAAAAAAAAAAACkgWkAAABleHRyYS50eHRQSwUGAAAAAAMAAwCpAAAAmgAAAAAA"
				if _, ok := in["path"]; ok {
					in["path"] = "notes/report.txt"
				}
			case "archive.gzip_encode_bytes":
				in["data"] = "AP8="
			case "archive.gzip_decode_bytes":
				in["data"] = "H4sIAAAAAAAC/2P4DwBy/dtsAgAAAA=="
			case "archive.gzip_decode_text":
				in["data"] = "H4sIAAAAAAAC/3POSE3OTk0BAB+DvmIHAAAA"
			case "money.sum", "money.totals_by_currency":
				in["amounts"] = []any{values[al.Money]}
				if _, ok := in["currency"]; ok {
					in["currency"] = "USD"
				}
			case "money.scale":
				in["rounding"] = "half_even"
			case "money.allocate":
				in["weights"] = []any{int64(1), int64(2)}
			case "metrics.percentile_nearest_rank", "metrics.threshold_count", "metrics.histogram",
				"metrics.deltas", "metrics.rolling_sum", "metrics.rolling_extrema_int", "metrics.max_drop_int", "metrics.violation_runs":
				in["samples"] = []any{int64(1), int64(2)}
				if _, ok := in["bounds"]; ok {
					in["bounds"] = []any{int64(1)}
				}
			case "metrics.window_percentiles", "metrics.pool_windows":
				in["windows"] = []any{al.Inputs{"window": "a", "samples": []any{int64(1)}}}
			case "records.join_full":
				in["left_keys"], in["right_keys"] = []any{"id"}, []any{"id"}
			case "quality.join_coverage", "quality.join_expansion":
				in["left_keys"], in["right_keys"] = []any{"id"}, []any{"id"}
				in["left"], in["right"] = []any{al.Inputs{"id": "a"}}, []any{al.Inputs{"id": "a"}}
			case "quality.audit_presence_rules", "quality.audit_int_relations":
				op := "exactly_one"
				in["rows"] = []any{al.Inputs{"x": int64(0)}}
				if spec.Name == "quality.audit_int_relations" {
					op = "le"
					in["rows"] = []any{al.Inputs{"x": int64(0), "y": int64(1)}}
				}
				in["rules"] = []any{al.Inputs{"op": op, "fields": []any{"x", "y"}}}
				in["witness_limit"] = int64(1)
			case "quality.audit_portable_paths":
				in["entries"], in["witness_limit"] = []any{al.Inputs{"path": "Reports/A.csv", "kind": "file"}}, int64(1)
			case "quality.audit_compound_reference":
				in["children"] = []any{al.Inputs{"site": "a", "id": int64(1)}}
				in["references"] = []any{al.Inputs{"location": "a", "ref": int64(1)}}
				in["keys"] = []any{al.Inputs{"child": "site", "reference": "location", "kind": "string"}, al.Inputs{"child": "id", "reference": "ref", "kind": "int64"}}
				in["witness_limit"] = int64(1)
			case "quality.audit_keyed_intervals_int":
				in["rows"] = []any{al.Inputs{"asset": "synthetic", "start": int64(-1), "end": int64(1)}}
				in["key_field"], in["key_kind"], in["witness_limit"] = "asset", "string", int64(1)
			case "quality.audit_bipartite_candidates":
				in["left"], in["right"], in["witness_limit"] = []any{"a"}, []any{"b"}, int64(1)
				in["edges"] = []any{al.Inputs{"left": "a", "right": "b"}}
			case "quality.audit_partition_isolation":
				in["partitions"], in["witness_limit"] = []any{"one", "two"}, int64(1)
				in["rows"] = []any{al.Inputs{"partition": "one", "identities": []any{al.Inputs{"namespace": "sample", "key": "example"}}}}
			case "quality.functional_dependency":
				in["determinants"], in["dependents"], in["witness_limit"] = []any{"id"}, []any{"scale"}, int64(1)
				in["rows"] = []any{al.Inputs{"id": "a", "scale": int64(1)}}
			case "quality.column_types":
				in["schema"] = al.Inputs{"id": "string"}
			case "json.profile_paths":
				in["text"] = `{"items":[{"id":1},{"id":null}]}`
			case "json.decode_array", "json.decode_records", "json.inspect_document":
				in["text"] = `[{"id":1}]`
			case "jsonseq.encode":
				in["values"] = []any{al.Inputs{"id": int64(1)}, false, nil}
			case "jsonseq.decode":
				in["text"] = "\x1e{\n\"id\":1\n}\n"
			case "json.decode", "jsonl.decode":
				in["text"] = `{"id":1}`
			case "vtt.encode":
				in["rows"] = []any{al.Inputs{"start_ms": int64(1000), "end_ms": int64(2000), "text": "demo"}}
			case "vtt.decode":
				in["text"] = "WEBVTT\n\n00:01.000 --> 00:02.000\ntext"
			case "srt.decode", "srt.decode_timing_for_audit":
				in["text"] = "1\n00:00:00,000 --> 00:00:00,010\ntext\n"
			case "srt.encode":
				in["rows"] = []any{al.Inputs{"start_ms": int64(0), "end_ms": int64(10), "text": "text"}}
			case "dsv.export_typed":
				in["delimiter"] = "tab"
				fallthrough
			case "csv.export_typed":
				in["rows"] = []any{al.Inputs{"id": int64(17)}}
				in["schema"] = al.Inputs{"id": "int64"}
			case "csv.export_escape_locations":
				in["columns"] = []any{"id"}
			case "table.align_headers":
				in["headers"] = []any{"number", "active"}
				in["columns"] = []any{al.Inputs{"name": "id", "kind": "string", "aliases": []any{"number"}},
					al.Inputs{"name": "ready", "kind": "bool", "aliases": []any{"active"}}}
			case "dsv.decode_typed":
				in["delimiter"] = "comma"
				fallthrough
			case "csv.inspect", "csv.require_header", "csv.decode_typed":
				in["text"] = "id,ready\n17,true\n"
				if _, ok := in["columns"]; ok {
					in["columns"] = []any{"id", "ready"}
				}
				if _, ok := in["schema"]; ok {
					in["schema"] = al.Inputs{"id": "int64", "ready": "bool"}
				}
			case "csv.decode":
				in["text"] = "id\na\n"
			case "openapi.operations", "openapi.select_operation":
				in["text"] = "{\"openapi\":\"3.1.0\",\"paths\":{\"/api/status\":{\"get\":{\"operationId\":\"status\"}}}}"
				if _, ok := in["method"]; ok {
					in["method"], in["path"] = "GET", "/api/status"
				}
			case "html.render_static_table":
				in["caption"] = "Count"
				in["columns"] = []any{al.Inputs{"key": "n", "label": "Number", "kind": "int64"}}
			case "html.inspect_form_controls":
				in["html"], in["form_id"] = `<form id="saved"><input name="quantity"></form>`, "saved"
			case "html.parse_srcset":
				in["srcset"] = "image.png 1x, image-large.png 2x"
			case "html.select_attributes":
				in["html"], in["selector"], in["attributes"] = `<a href="/saved">omit this text</a>`, "a", []any{"href", "title"}
			case "html.select_elements":
				in["html"] = "<section><p>checked</p></section>"
				in["selector"] = "section > p"
			case "html.document_metadata", "html.outline":
				in["html"] = "<title>Checked</title><h1>Checked</h1>"
			case "html.table_grid", "html.table_grid_spans":
				in["html"] = "<table><tr><th>Checked</th></tr><tr><td>Yes</td></tr></table>"
				in["index"] = int64(0)
			case "html.feed":
				in["html"] = `<section id="feed" data-view="current" data-complete="yes" data-count="0" data-page="1" data-pages="1"></section>`
			case "rss.decode":
				in["text"] = `<rss version="2.0"><channel><title>Demo</title><link>https://example.org/</link><description>Demo</description><item><guid>id</guid><title>Demo</title></item></channel></rss>`
			case "atomfeed.decode":
				in["text"] = `<feed xmlns="http://www.w3.org/2005/Atom"><title>Demo</title><id>urn:example:feed</id><updated>2024-01-01T00:00:00Z</updated><entry><title>Demo</title><id>urn:example:1</id><updated>2024-01-01T00:00:00Z</updated></entry></feed>`
			case "jsonfeed.decode":
				in["text"] = `{"version":"https://jsonfeed.org/version/1.1","title":"Demo","items":[{"id":"a","content_text":"Demo"}]}`
			case "opml.subscriptions":
				in["text"] = `<opml version="2.0"><head><title>Demo</title></head><body><outline text="Demo" xmlUrl="https://example.org/feed.xml"/></body></opml>`
			case "gpx.decode_trackpoints_e6":
				in["text"] = `<gpx xmlns="http://www.topografix.com/GPX/1/1" version="1.1" creator="Demo"><trk><trkseg><trkpt lat="1.000001" lon="-2"/></trkseg></trk></gpx>`
			case "worksheet.resolve_member":
				in["workbook"] = `<workbook xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main" xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships"><sheets><sheet name="Named" sheetId="1" r:id="rId7"/></sheets></workbook>`
				in["relationships"] = `<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships"><Relationship Id="rId7" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/worksheet" Target="worksheets/a.xml"/></Relationships>`
				in["sheet"] = "Named"
			case "worksheet.decode_shared_strings":
				in["text"] = `<sst xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main"><si><t>test</t></si></sst>`
			case "worksheet.decode_ods_cells":
				in["text"] = `<office:document-content xmlns:office="urn:oasis:names:tc:opendocument:xmlns:office:1.0" xmlns:table="urn:oasis:names:tc:opendocument:xmlns:table:1.0" office:version="1.3"><office:body><office:spreadsheet><table:table table:name="Fixture"><table:table-row><table:table-cell office:value-type="float" office:value="0"/></table:table-row></table:table></office:spreadsheet></office:body></office:document-content>`
				in["sheet"], in["row_limit"], in["column_limit"] = "Fixture", int64(1), int64(1)
			case "worksheet.decode_exported_cells":
				in["text"] = `<worksheet xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main"><sheetData><row r="1"><c r="A1" s="0" t="s"><v>0</v></c></row></sheetData></worksheet>`
				in["shared_strings"] = []any{"test"}
			case "worksheet.decode_sparse":
				in["text"] = `<worksheet xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main"><sheetData><row r="1"><c r="A1"><v>1</v></c></row></sheetData></worksheet>`
			case "xml.attribute_rows":
				in["text"] = `<demo key="demo"/>`
				in["path"] = []any{al.Inputs{"namespace": "", "local": "demo"}}
				in["columns"] = []any{al.Inputs{"field": "id", "namespace": "", "local": "key"}}
			case "xml.select_attribute":
				in["text"] = `<demo key="demo"/>`
				in["path"] = []any{al.Inputs{"namespace": "", "local": "demo"}}
				in["attribute"] = al.Inputs{"namespace": "", "local": "key"}
			case "xml.profile_element_paths":
				in["text"] = `<demo xmlns="urn:demo"><row/><row>text</row></demo>`
			case "xml.root_name", "xml.select_text":
				in["text"] = `<demo>yes</demo>`
				if _, ok := in["path"]; ok {
					in["path"] = []any{al.Inputs{"namespace": "", "local": "demo"}}
				}
			case "feed.merge_identity", "feed.changed_content":
				row := []any{al.Inputs{"source": "demo", "id": "a", "title": "", "url": "", "published": "", "text": "Demo"}}
				for k := range in {
					in[k] = row
				}
			case "records.unique_by":
				in["policy"] = "error"
			case "array.flatten":
				in["items"] = []any{[]any{"id"}}
			case "object.merge_disjoint":
				in["right"] = al.Inputs{"other": "value"}
			case "records.rename_field":
				in["to"] = "renamed"
			case "records.where_int_range", "records.min_int", "records.max_int", "records.mean_int", "records.median_int", "records.top_int":
				in["field"] = "n"
			case "records.sum":
				in["key"] = "n"
			case "encoding.base64_decode":
				in["text"] = "aGVsbG8="
			case "digest.sha256_base64":
				in["data"] = "/w=="
			case "time.decode_elapsed_duration":
				in["text"] = "P1DT2H3M4.000000001S"
			case "time.decode_rfc3339_instant":
				in["text"] = "1969-12-31T23:59:59.999999999Z"
			case "time.normalize", "time.rfc3339_to_unix":
				in["time"] = "2020-01-01T00:00:00Z"
			case "time.delta":
				in["start"] = "2020-01-01T00:00:00Z"
				in["end"] = "2020-01-01T00:00:01Z"
			}
			got, err := c.Invoke(context.Background(), spec.Key(), in, al.Limits{})
			if err != nil || !al.Matches(spec.Output, got) {
				t.Fatalf("%v: %v", spec.Name, err)
			}
			if strings.HasPrefix(spec.Name, "logic.equal_") && got != true {
				t.Fatal("equality")
			}
			if strings.HasPrefix(spec.Name, "object.set_") && in["object"].(al.Inputs)["id"] != "a" {
				t.Fatal("mutated input")
			}
			if _, err = c.Invoke(context.Background(), spec.Key(), al.Inputs{}, al.Limits{}); !al.Is(err, al.Invalid) {
				t.Fatal("invalid input accepted")
			}
		})
	}
}

func TestArithmeticBounds(t *testing.T) {
	c := al.Compiler{Atoms: std.Registry().Snapshot()}
	for _, op := range []struct {
		fn   string
		a, b int64
	}{
		{"add", math.MaxInt64, 1}, {"add", math.MinInt64, -1}, {"multiply", math.MinInt64, -1}, {"multiply", -1, math.MinInt64}, {"multiply", math.MaxInt64, 2},
	} {
		_, err := c.Invoke(context.Background(), "integer."+op.fn+"@1.0.0", al.Inputs{"left": op.a, "right": op.b}, al.Limits{})
		if !al.Is(err, al.Invalid) {
			t.Fatal(op)
		}
	}
}
