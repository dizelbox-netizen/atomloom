package std_test

import (
	"archive/tar"
	"bytes"
	"context"
	"encoding/base64"
	"encoding/binary"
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
			case "design.successive_pps_subset_law_int":
				in["weights"] = []any{int64(1), int64(2), int64(3)}
				in["count"] = int64(2)
			case "design.ordered_pivotal_subset_law_int":
				in["denominator"] = int64(5)
				in["inclusion_numerators"] = []any{int64(2), int64(3), int64(5)}
			case "design.uniform_joint_quota_subset_law_int":
				in["unit_count"] = int64(4)
				in["count"] = int64(2)
				in["quotas"] = []any{[]any{int64(3), int64(1), int64(1)}, []any{int64(5), int64(0), int64(1)}}
			case "design.independent_overlapping_frame_srs_union_law_int":
				in["unit_count"] = int64(3)
				in["frame_a"] = int64(3)
				in["frame_b"] = int64(6)
				in["count_a"] = int64(1)
				in["count_b"] = int64(1)
			case "metrics.finite_design_hajek_ratio_distribution_int":
				in["unit_count"] = int64(3)
				in["mask_weights"] = []any{int64(1), int64(1), int64(1), int64(0), int64(1), int64(2), int64(0), int64(1)}
				in["auxiliary"] = []any{int64(0), int64(1), int64(3)}
				in["values"] = []any{int64(-2), int64(5), int64(4)}
			case "metrics.finite_design_ht_box_maximum_variance_int":
				in["unit_count"] = int64(3)
				in["mask_weights"] = []any{int64(1), int64(1), int64(1), int64(0), int64(1), int64(2), int64(0), int64(1)}
				in["bounds"] = []any{[]any{int64(-2), int64(3)}, []any{int64(0), int64(2)}, []any{int64(-1), int64(1)}}
			case "design.audit_finite_subset_law_group_exchangeability_int":
				in["unit_count"] = int64(3)
				in["mask_weights"] = []any{int64(1), int64(1), int64(1), int64(0), int64(1), int64(2), int64(0), int64(1)}
				in["groups"] = []any{int64(0), int64(0), int64(1)}
			case "design.independent_nonresponse_thinned_subset_law_int":
				in["unit_count"] = int64(3)
				in["mask_weights"] = []any{int64(1), int64(1), int64(1), int64(0), int64(1), int64(2), int64(0), int64(1)}
				in["denominator"] = int64(3)
				in["response_numerators"] = []any{int64(0), int64(1), int64(3)}
			case "math.compute_integer_lattice_dual_basis_gram_int":
				in["basis"] = []any{[]any{int64(2), int64(1)}, []any{int64(0), int64(3)}}
			case "math.reduce_integer_lattice_basis_lll_exact_int":
				in["basis"] = []any{[]any{int64(4), int64(1)}, []any{int64(5), int64(1)}}
				in["delta"] = "3/4"
			case "math.canonical_rank_two_lattice_column_hnf_int":
				in["generators"] = []any{[]any{int64(4), int64(2)}, []any{int64(2), int64(4)}, []any{int64(6), int64(0)}}
			case "math.closest_lattice_vector_proven_finite_box_int":
				in["basis"] = []any{[]any{int64(2), int64(1)}, []any{int64(0), int64(2)}}
				in["target"] = []any{"3/2", "1/2"}
			case "math.intersect_full_rank_planar_integer_lattices_int":
				in["left"] = []any{[]any{int64(2), int64(0)}, []any{int64(1), int64(2)}}
				in["right"] = []any{[]any{int64(3), int64(0)}, []any{int64(0), int64(2)}}
			case "math.enumerate_finite_composite_modular_linear_system_int":
				in["modulus"] = int64(6)
				in["variables"] = int64(2)
				in["matrix"] = []any{[]any{int64(2), int64(0)}, []any{int64(0), int64(3)}}
				in["rhs"] = []any{int64(2), int64(3)}
			case "math.close_declared_affine_periodic_grid_symmetry_group_int":
				in["dimension"] = int64(2)
				in["modulus"] = int64(4)
				in["point"] = []any{int64(1), int64(0)}
				in["generators"] = []any{al.Inputs{"matrix": []any{[]any{int64(0), int64(3)}, []any{int64(1), int64(0)}}, "offset": []any{int64(0), int64(0)}}, al.Inputs{"matrix": []any{[]any{int64(1), int64(0)}, []any{int64(0), int64(1)}}, "offset": []any{int64(2), int64(0)}}}
			case "science.enumerate_finite_reciprocal_lattice_metric_shells_int":
				in["basis"] = []any{[]any{int64(2), int64(0)}, []any{int64(0), int64(3)}}
				in["radius"] = int64(2)
			case "math.periodic_weighted_point_difference_measure_int":
				in["moduli"] = []any{int64(4), int64(3)}
				in["points"] = []any{[]any{[]any{int64(0), int64(0)}, int64(2)}, []any{[]any{int64(1), int64(2)}, "-1/2"}, []any{[]any{int64(1), int64(2)}, int64(1)}}
			case "math.count_integer_points_in_bounded_rational_polyhedron_int":
				in["lower"] = []any{int64(-2), int64(-2)}
				in["upper"] = []any{int64(2), int64(2)}
				in["inequalities"] = []any{[]any{[]any{int64(1), int64(1)}, int64(2)}, []any{[]any{int64(-1), "1/2"}, int64(1)}}
			case "math.construct_complete_planar_lattice_voronoi_cell_int":
				in["basis"] = []any{[]any{int64(2), int64(0)}, []any{int64(1), int64(2)}}
			case "math.evaluate_rational_expression_dag_reverse_gradient_int":
				in["model"] = al.Inputs{"variables": int64(2), "nodes": []any{[]any{"variable", int64(0)}, []any{"variable", int64(1)}, []any{"*", int64(0), int64(1)}, []any{"+", int64(2), int64(0)}, []any{"constant", int64(2)}, []any{"+", int64(1), int64(4)}, []any{"/", int64(3), int64(5)}}, "output": int64(6)}
				in["point"] = []any{int64(2), int64(1)}
			case "math.evaluate_rational_expression_dag_hessian_vector_int":
				in["model"] = al.Inputs{"variables": int64(2), "nodes": []any{[]any{"variable", int64(0)}, []any{"variable", int64(1)}, []any{"*", int64(0), int64(1)}, []any{"+", int64(2), int64(0)}, []any{"constant", int64(2)}, []any{"+", int64(1), int64(4)}, []any{"/", int64(3), int64(5)}}, "output": int64(6)}
				in["point"] = []any{int64(2), int64(1)}
				in["direction"] = []any{int64(1), int64(-1)}
			case "math.evaluate_rational_expression_dag_directional_taylor_jet_int":
				in["model"] = al.Inputs{"variables": int64(2), "nodes": []any{[]any{"variable", int64(0)}, []any{"variable", int64(1)}, []any{"*", int64(0), int64(1)}, []any{"+", int64(2), int64(0)}, []any{"constant", int64(2)}, []any{"+", int64(1), int64(4)}, []any{"/", int64(3), int64(5)}}, "output": int64(6)}
				in["point"] = []any{int64(2), int64(1)}
				in["direction"] = []any{int64(1), int64(-1)}
				in["order"] = int64(5)
			case "math.expand_multivariate_expression_dag_sparse_polynomial_int":
				in["model"] = al.Inputs{"variables": int64(2), "nodes": []any{[]any{"variable", int64(0)}, []any{"variable", int64(1)}, []any{"*", int64(0), int64(0)}, []any{"*", int64(0), int64(1)}, []any{"+", int64(2), int64(3)}, []any{"-", int64(4), int64(1)}}, "output": int64(5)}
			case "math.audit_rational_expression_dag_cross_product_identity_int":
				in["left"] = al.Inputs{"variables": int64(1), "nodes": []any{[]any{"variable", int64(0)}, []any{"/", int64(0), int64(0)}}, "output": int64(1)}
				in["right"] = al.Inputs{"variables": int64(1), "nodes": []any{[]any{"constant", int64(1)}}, "output": int64(0)}
			case "math.enclose_rational_expression_dag_interval_int":
				in["model"] = al.Inputs{"variables": int64(2), "nodes": []any{[]any{"variable", int64(0)}, []any{"variable", int64(1)}, []any{"*", int64(0), int64(1)}, []any{"+", int64(2), int64(0)}, []any{"constant", int64(2)}, []any{"+", int64(1), int64(4)}, []any{"/", int64(3), int64(5)}}, "output": int64(6)}
				in["box"] = []any{[]any{int64(0), int64(2)}, []any{int64(0), int64(1)}}
			case "math.enclose_polynomial_expression_dag_correlated_affine_int":
				in["model"] = al.Inputs{"variables": int64(2), "nodes": []any{[]any{"variable", int64(0)}, []any{"variable", int64(1)}, []any{"*", int64(0), int64(1)}, []any{"-", int64(2), int64(2)}}, "output": int64(3)}
				in["box"] = []any{[]any{int64(-1), int64(2)}, []any{int64(0), int64(3)}}
			case "math.contract_rational_expression_dag_root_range_int":
				in["model"] = al.Inputs{"variables": int64(2), "nodes": []any{[]any{"variable", int64(0)}, []any{"variable", int64(1)}, []any{"+", int64(0), int64(1)}}, "output": int64(2)}
				in["box"] = []any{[]any{int64(0), int64(5)}, []any{int64(0), int64(5)}}
				in["target"] = []any{int64(8), int64(9)}
				in["iterations"] = int64(8)
			case "math.multivariate_expression_dag_tensor_bernstein_bounds_int":
				in["model"] = al.Inputs{"variables": int64(2), "nodes": []any{[]any{"variable", int64(0)}, []any{"variable", int64(1)}, []any{"*", int64(0), int64(0)}, []any{"*", int64(0), int64(1)}, []any{"+", int64(2), int64(3)}, []any{"-", int64(4), int64(1)}}, "output": int64(5)}
				in["box"] = []any{[]any{int64(0), int64(2)}, []any{int64(0), int64(1)}}
			case "math.enclose_rational_expression_dag_gradient_box_int":
				in["model"] = al.Inputs{"variables": int64(2), "nodes": []any{[]any{"variable", int64(0)}, []any{"variable", int64(1)}, []any{"*", int64(0), int64(1)}, []any{"+", int64(2), int64(0)}, []any{"constant", int64(2)}, []any{"+", int64(1), int64(4)}, []any{"/", int64(3), int64(5)}}, "output": int64(6)}
				in["box"] = []any{[]any{int64(0), int64(2)}, []any{int64(0), int64(1)}}
			case "optimization.certify_bounded_expression_box_range_sample_gaps_int":
				in["model"] = al.Inputs{"variables": int64(2), "nodes": []any{[]any{"variable", int64(0)}, []any{"variable", int64(1)}, []any{"*", int64(0), int64(0)}, []any{"*", int64(0), int64(1)}, []any{"+", int64(2), int64(3)}, []any{"-", int64(4), int64(1)}}, "output": int64(5)}
				in["box"] = []any{[]any{int64(0), int64(2)}, []any{int64(0), int64(1)}}
				in["leaf_limit"] = int64(8)
			case "math.simple_planar_polygon_intersection_area_exact_int":
				in["left"] = []any{[]any{int64(0), int64(0)}, []any{int64(3), int64(0)}, []any{int64(3), int64(1)}, []any{int64(1), int64(1)}, []any{int64(1), int64(3)}, []any{int64(0), int64(3)}}
				in["right"] = []any{[]any{int64(1), int64(0)}, []any{int64(3), int64(0)}, []any{int64(3), int64(2)}, []any{int64(1), int64(2)}}
			case "math.simple_planar_polygon_coverage_depth_areas_int":
				in["polygons"] = []any{[]any{[]any{int64(0), int64(0)}, []any{int64(3), int64(0)}, []any{int64(3), int64(1)}, []any{int64(1), int64(1)}, []any{int64(1), int64(3)}, []any{int64(0), int64(3)}}, []any{[]any{int64(1), int64(0)}, []any{int64(3), int64(0)}, []any{int64(3), int64(2)}, []any{int64(1), int64(2)}}, []any{[]any{int64(0), int64(0)}, []any{int64(4), int64(0)}, []any{int64(2), int64(3)}}}
			case "math.node_planar_segment_arrangement_with_provenance_int":
				in["segments"] = []any{[]any{[]any{int64(0), int64(0)}, []any{int64(3), int64(0)}}, []any{[]any{int64(1), int64(0)}, []any{int64(4), int64(0)}}, []any{[]any{int64(0), int64(-1)}, []any{int64(3), int64(2)}}, []any{[]any{int64(0), int64(2)}, []any{int64(3), int64(-1)}}, []any{[]any{int64(0), int64(0)}, []any{int64(0), int64(3)}}, []any{[]any{int64(0), int64(3)}, []any{int64(3), int64(0)}}}
			case "math.audit_noded_planar_graph_boundary_walks_int":
				in["vertices"] = []any{[]any{"0", "-1"}, []any{"0", "0"}, []any{"0", "2"}, []any{"0", "3"}, []any{"1", "0"}, []any{"3/2", "1/2"}, []any{"2", "0"}, []any{"2", "1"}, []any{"3", "-1"}, []any{"3", "0"}, []any{"3", "2"}, []any{"4", "0"}}
				in["edges"] = []any{[]any{int64(0), int64(4)}, []any{int64(1), int64(2)}, []any{int64(1), int64(4)}, []any{int64(2), int64(3)}, []any{int64(2), int64(5)}, []any{int64(3), int64(7)}, []any{int64(4), int64(5)}, []any{int64(4), int64(6)}, []any{int64(5), int64(6)}, []any{int64(5), int64(7)}, []any{int64(6), int64(8)}, []any{int64(6), int64(9)}, []any{int64(7), int64(9)}, []any{int64(7), int64(10)}, []any{int64(9), int64(11)}}
			case "math.classify_segment_intervals_in_simple_planar_polygon_int":
				in["polygon"] = []any{[]any{int64(0), int64(0)}, []any{int64(3), int64(0)}, []any{int64(3), int64(1)}, []any{int64(1), int64(1)}, []any{int64(1), int64(3)}, []any{int64(0), int64(3)}}
				in["segment"] = []any{[]any{int64(-1), int64(2)}, []any{int64(4), int64(2)}}
			case "math.construct_simple_planar_polygon_vertex_visibility_graph_int":
				in["polygon"] = []any{[]any{int64(0), int64(0)}, []any{int64(3), int64(0)}, []any{int64(3), int64(1)}, []any{int64(1), int64(1)}, []any{int64(1), int64(3)}, []any{int64(0), int64(3)}}
			case "math.classify_nested_planar_rings_parity_regions_int":
				in["rings"] = []any{[]any{[]any{int64(1), int64(1)}, []any{int64(5), int64(1)}, []any{int64(5), int64(5)}, []any{int64(1), int64(5)}}, []any{[]any{int64(2), int64(2)}, []any{int64(4), int64(2)}, []any{int64(4), int64(4)}, []any{int64(2), int64(4)}}, []any{[]any{int64(0), int64(0)}, []any{int64(6), int64(0)}, []any{int64(6), int64(6)}, []any{int64(0), int64(6)}}, []any{[]any{int64(8), int64(0)}, []any{int64(10), int64(0)}, []any{int64(10), int64(2)}, []any{int64(8), int64(2)}}}
				in["queries"] = []any{[]any{int64(0), int64(0)}, []any{int64(1), int64(2)}, []any{int64(2), int64(2)}, []any{int64(3), int64(3)}, []any{int64(5), int64(5)}, []any{int64(7), int64(1)}, []any{int64(9), int64(1)}}
			case "math.extract_planar_polygon_boolean_boundary_edges_int":
				in["polygons"] = []any{[]any{[]any{int64(0), int64(0)}, []any{int64(3), int64(0)}, []any{int64(3), int64(1)}, []any{int64(1), int64(1)}, []any{int64(1), int64(3)}, []any{int64(0), int64(3)}}, []any{[]any{int64(1), int64(0)}, []any{int64(3), int64(0)}, []any{int64(3), int64(2)}, []any{int64(1), int64(2)}}}
				in["operation"] = "xor"
			case "math.measure_simple_planar_polygon_grid_cell_fractions_int":
				in["polygon"] = []any{[]any{int64(0), int64(0)}, []any{int64(3), int64(0)}, []any{int64(3), int64(1)}, []any{int64(1), int64(1)}, []any{int64(1), int64(3)}, []any{int64(0), int64(3)}}
				in["x_boundaries"] = []any{int64(-1), int64(1), int64(2), int64(4)}
				in["y_boundaries"] = []any{int64(0), int64(1), int64(2), int64(4)}
			case "math.minimum_squared_diagonal_simple_polygon_triangulation_int":
				in["polygon"] = []any{[]any{int64(0), int64(0)}, []any{int64(3), int64(0)}, []any{int64(3), int64(1)}, []any{int64(1), int64(1)}, []any{int64(1), int64(3)}, []any{int64(0), int64(3)}}
			case "optimization.minimum_disjoint_occupied_grid_rectangle_partition_int":
				in["grid"] = []any{[]any{true, true, false}, []any{true, true, true}, []any{false, true, true}}
			case "optimization.minimum_cost_bounded_depth_binary_decision_tree_int":
				in["features"] = int64(2)
				in["classes"] = int64(2)
				in["rows"] = []any{[]any{[]any{int64(0), int64(0)}, int64(0), int64(1)}, []any{[]any{int64(0), int64(1)}, int64(1), int64(2)}, []any{[]any{int64(1), int64(0)}, int64(1), int64(2)}, []any{[]any{int64(1), int64(1)}, int64(0), int64(1)}}
				in["max_depth"] = int64(2)
				in["node_penalty"] = int64(1)
			case "optimization.optimal_declared_tree_cost_complexity_pruning_grid_int":
				in["nodes"] = []any{[]any{int64(8), int64(1), int64(2)}, []any{int64(4), int64(3), int64(4)}, []any{int64(1), int64(-1), int64(-1)}, []any{int64(0), int64(-1), int64(-1)}, []any{int64(1), int64(-1), int64(-1)}}
				in["alphas"] = []any{int64(0), int64(1), int64(2), int64(3), "3/2"}
			case "metrics.exact_decision_tree_pair_disagreement_box_counts_int":
				in["model"] = al.Inputs{"domains": []any{[]any{int64(0), int64(2)}, []any{int64(0), int64(2)}}, "classes": int64(3), "trees": []any{al.Inputs{"weight": int64(2), "nodes": []any{[]any{"split", int64(0), int64(1), int64(1), int64(2)}, []any{"leaf", int64(0)}, []any{"leaf", int64(2)}}}, al.Inputs{"weight": int64(1), "nodes": []any{[]any{"split", int64(1), int64(0), int64(1), int64(2)}, []any{"leaf", int64(1)}, []any{"leaf", int64(2)}}}}}
			case "metrics.finite_decision_ensemble_vote_margin_profile_int":
				in["model"] = al.Inputs{"domains": []any{[]any{int64(0), int64(2)}, []any{int64(0), int64(2)}}, "classes": int64(3), "trees": []any{al.Inputs{"weight": int64(2), "nodes": []any{[]any{"split", int64(0), int64(1), int64(1), int64(2)}, []any{"leaf", int64(0)}, []any{"leaf", int64(2)}}}, al.Inputs{"weight": int64(1), "nodes": []any{[]any{"split", int64(1), int64(0), int64(1), int64(2)}, []any{"leaf", int64(1)}, []any{"leaf", int64(2)}}}, al.Inputs{"weight": int64(1), "nodes": []any{[]any{"split", int64(1), int64(1), int64(1), int64(2)}, []any{"leaf", int64(2)}, []any{"leaf", int64(1)}}}}}
			case "metrics.finite_decision_ensemble_vote_share_shapley_int":
				in["model"] = al.Inputs{"domains": []any{[]any{int64(0), int64(2)}, []any{int64(0), int64(2)}}, "classes": int64(3), "trees": []any{al.Inputs{"weight": int64(2), "nodes": []any{[]any{"split", int64(0), int64(1), int64(1), int64(2)}, []any{"leaf", int64(0)}, []any{"leaf", int64(2)}}}, al.Inputs{"weight": int64(1), "nodes": []any{[]any{"split", int64(1), int64(0), int64(1), int64(2)}, []any{"leaf", int64(1)}, []any{"leaf", int64(2)}}}, al.Inputs{"weight": int64(1), "nodes": []any{[]any{"split", int64(1), int64(1), int64(1), int64(2)}, []any{"leaf", int64(2)}, []any{"leaf", int64(1)}}}}}
				in["point"] = []any{int64(2), int64(1)}
				in["target_class"] = int64(2)
				in["weights"] = []any{[]any{int64(1), int64(0), int64(3)}, []any{int64(2), int64(1), int64(1)}}
			case "logic.minimum_feature_fixing_decision_ensemble_certificates_int":
				in["model"] = al.Inputs{"domains": []any{[]any{int64(0), int64(2)}, []any{int64(0), int64(2)}}, "classes": int64(3), "trees": []any{al.Inputs{"weight": int64(2), "nodes": []any{[]any{"split", int64(0), int64(1), int64(1), int64(2)}, []any{"leaf", int64(0)}, []any{"leaf", int64(2)}}}, al.Inputs{"weight": int64(1), "nodes": []any{[]any{"split", int64(1), int64(0), int64(1), int64(2)}, []any{"leaf", int64(1)}, []any{"leaf", int64(2)}}}, al.Inputs{"weight": int64(1), "nodes": []any{[]any{"split", int64(1), int64(1), int64(1), int64(2)}, []any{"leaf", int64(2)}, []any{"leaf", int64(1)}}}}}
				in["point"] = []any{int64(2), int64(1)}
			case "optimization.minimum_weighted_l1_finite_decision_ensemble_target_points_int":
				in["model"] = al.Inputs{"domains": []any{[]any{int64(0), int64(2)}, []any{int64(0), int64(2)}}, "classes": int64(3), "trees": []any{al.Inputs{"weight": int64(2), "nodes": []any{[]any{"split", int64(0), int64(1), int64(1), int64(2)}, []any{"leaf", int64(0)}, []any{"leaf", int64(2)}}}, al.Inputs{"weight": int64(1), "nodes": []any{[]any{"split", int64(1), int64(0), int64(1), int64(2)}, []any{"leaf", int64(1)}, []any{"leaf", int64(2)}}}, al.Inputs{"weight": int64(1), "nodes": []any{[]any{"split", int64(1), int64(1), int64(1), int64(2)}, []any{"leaf", int64(2)}, []any{"leaf", int64(1)}}}}}
				in["point"] = []any{int64(0), int64(0)}
				in["target_class"] = int64(2)
				in["weights"] = []any{int64(2), int64(1)}
			case "metrics.audit_finite_ordinal_decision_ensemble_monotonicity_int":
				in["model"] = al.Inputs{"domains": []any{[]any{int64(0), int64(2)}, []any{int64(0), int64(2)}}, "classes": int64(3), "trees": []any{al.Inputs{"weight": int64(2), "nodes": []any{[]any{"split", int64(0), int64(1), int64(1), int64(2)}, []any{"leaf", int64(0)}, []any{"leaf", int64(2)}}}, al.Inputs{"weight": int64(1), "nodes": []any{[]any{"split", int64(1), int64(0), int64(1), int64(2)}, []any{"leaf", int64(1)}, []any{"leaf", int64(2)}}}, al.Inputs{"weight": int64(1), "nodes": []any{[]any{"split", int64(1), int64(1), int64(1), int64(2)}, []any{"leaf", int64(2)}, []any{"leaf", int64(1)}}}}}
				in["directions"] = []any{int64(1), int64(-1)}
			case "optimization.minimum_cost_finite_ensemble_winner_preserving_subset_int":
				in["model"] = al.Inputs{"domains": []any{[]any{int64(0), int64(2)}, []any{int64(0), int64(2)}}, "classes": int64(3), "trees": []any{al.Inputs{"weight": int64(2), "nodes": []any{[]any{"split", int64(0), int64(1), int64(1), int64(2)}, []any{"leaf", int64(0)}, []any{"leaf", int64(2)}}}, al.Inputs{"weight": int64(1), "nodes": []any{[]any{"split", int64(1), int64(0), int64(1), int64(2)}, []any{"leaf", int64(1)}, []any{"leaf", int64(2)}}}, al.Inputs{"weight": int64(1), "nodes": []any{[]any{"split", int64(1), int64(1), int64(1), int64(2)}, []any{"leaf", int64(2)}, []any{"leaf", int64(1)}}}}}
				in["costs"] = []any{int64(2), int64(1), int64(3)}
			case "optimization.minimum_cost_ordered_finite_equality_decision_list_int":
				in["domains"] = []any{[]any{int64(0), int64(1)}, []any{int64(0), int64(1)}}
				in["classes"] = int64(2)
				in["rows"] = []any{[]any{[]any{int64(0), int64(0)}, int64(0), int64(1)}, []any{[]any{int64(0), int64(1)}, int64(1), int64(2)}, []any{[]any{int64(1), int64(0)}, int64(1), int64(2)}, []any{[]any{int64(1), int64(1)}, int64(0), int64(1)}}
				in["rules"] = []any{[]any{[]any{[]any{int64(0), int64(0)}, []any{int64(1), int64(1)}}, int64(1), int64(1)}, []any{[]any{[]any{int64(0), int64(1)}, []any{int64(1), int64(0)}}, int64(1), int64(1)}, []any{[]any{[]any{int64(0), int64(1)}}, int64(0), int64(0)}, []any{[]any{}, int64(0), int64(2)}}
				in["max_rules"] = int64(3)
			case "metrics.exact_decision_tree_leaf_box_reachability_int":
				in["model"] = al.Inputs{"domains": []any{[]any{int64(0), int64(2)}, []any{int64(0), int64(2)}}, "classes": int64(3), "trees": []any{al.Inputs{"weight": int64(1), "nodes": []any{[]any{"split", int64(0), int64(0), int64(1), int64(2)}, []any{"split", int64(0), int64(1), int64(3), int64(4)}, []any{"leaf", int64(2)}, []any{"leaf", int64(0)}, []any{"leaf", int64(1)}}}}}
			case "optimization.bounded_integer_linear_program_int":
				in["lower"] = []any{int64(0), int64(0)}
				in["upper"] = []any{int64(3), int64(3)}
				in["constraints"] = []any{al.Inputs{"coefficients": []any{int64(1), int64(2)}, "rhs": int64(4)}, al.Inputs{"coefficients": []any{int64(-1), int64(-1)}, "rhs": int64(-2)}}
				in["objective"] = []any{int64(-2), int64(1)}
			case "optimization.bounded_integer_biobjective_nondominated_witnesses_int":
				in["lower"] = []any{int64(0), int64(0)}
				in["upper"] = []any{int64(3), int64(3)}
				in["constraints"] = []any{al.Inputs{"coefficients": []any{int64(1), int64(1)}, "rhs": int64(3)}}
				in["objectives"] = []any{[]any{int64(-1), int64(0)}, []any{int64(0), int64(-1)}}
			case "optimization.enumerate_minimal_integer_infeasible_constraint_subsets_int":
				in["lower"] = []any{int64(0), int64(0)}
				in["upper"] = []any{int64(2), int64(2)}
				in["constraints"] = []any{al.Inputs{"coefficients": []any{int64(1), int64(0)}, "rhs": int64(0)}, al.Inputs{"coefficients": []any{int64(-1), int64(0)}, "rhs": int64(-1)}, al.Inputs{"coefficients": []any{int64(0), int64(1)}, "rhs": int64(0)}, al.Inputs{"coefficients": []any{int64(0), int64(-1)}, "rhs": int64(-1)}}
			case "optimization.audit_rational_farkas_infeasibility_certificate_int":
				in["constraints"] = []any{al.Inputs{"coefficients": []any{int64(1)}, "rhs": int64(0)}, al.Inputs{"coefficients": []any{int64(-1)}, "rhs": int64(-1)}}
				in["multipliers"] = []any{al.Inputs{"numerator": int64(1), "denominator": int64(1)}, al.Inputs{"numerator": int64(1), "denominator": int64(1)}}
			case "optimization.audit_bounded_linear_primal_dual_optimality_certificate_int":
				in["lower"] = []any{int64(0), int64(0)}
				in["upper"] = []any{int64(4), int64(4)}
				in["constraints"] = []any{al.Inputs{"coefficients": []any{int64(-1), int64(-1)}, "rhs": int64(-2)}}
				in["objective"] = []any{int64(1), int64(2)}
				in["point"] = []any{al.Inputs{"numerator": int64(2), "denominator": int64(1)}, al.Inputs{"numerator": int64(0), "denominator": int64(1)}}
				in["row_dual"] = []any{al.Inputs{"numerator": int64(1), "denominator": int64(1)}}
				in["lower_dual"] = []any{al.Inputs{"numerator": int64(0), "denominator": int64(1)}, al.Inputs{"numerator": int64(1), "denominator": int64(1)}}
				in["upper_dual"] = []any{al.Inputs{"numerator": int64(0), "denominator": int64(1)}, al.Inputs{"numerator": int64(0), "denominator": int64(1)}}
			case "math.audit_total_unimodularity_minor_witness_int":
				in["matrix"] = []any{[]any{int64(1), int64(1)}, []any{int64(1), int64(-1)}}
			case "optimization.minimum_cost_lower_bounded_directed_circulation_int":
				in["balances"] = []any{int64(1), int64(0), int64(-1)}
				in["arcs"] = []any{al.Inputs{"to": int64(1), "lower": int64(1), "upper": int64(3), "from": int64(0), "cost": int64(2)}, al.Inputs{"to": int64(2), "lower": int64(0), "upper": int64(3), "from": int64(1), "cost": int64(-4)}, al.Inputs{"to": int64(0), "lower": int64(0), "upper": int64(3), "from": int64(2), "cost": int64(1)}, al.Inputs{"to": int64(0), "lower": int64(0), "upper": int64(2), "from": int64(0), "cost": int64(-1)}}
			case "graph.maximum_hoffman_circulation_cut_deficit_int":
				in["balances"] = []any{int64(1), int64(0), int64(-1)}
				in["arcs"] = []any{al.Inputs{"to": int64(1), "lower": int64(1), "upper": int64(3), "from": int64(0)}, al.Inputs{"to": int64(2), "lower": int64(0), "upper": int64(3), "from": int64(1)}, al.Inputs{"to": int64(0), "lower": int64(0), "upper": int64(3), "from": int64(2)}, al.Inputs{"to": int64(0), "lower": int64(0), "upper": int64(2), "from": int64(0)}}
			case "optimization.minimum_cost_generalized_assignment_resource_capacities_int":
				in["capacities"] = []any{int64(3), int64(4)}
				in["choices"] = []any{[]any{al.Inputs{"resource": int64(2), "cost": int64(1)}, al.Inputs{"resource": int64(2), "cost": int64(3)}}, []any{al.Inputs{"resource": int64(2), "cost": int64(-1)}, al.Inputs{"resource": int64(1), "cost": int64(2)}}, []any{nil, al.Inputs{"resource": int64(2), "cost": int64(1)}}}
			case "optimization.minimum_cost_two_stage_finite_scenario_integer_recourse_int":
				in["plans"] = []any{al.Inputs{"capacity": []any{int64(1), int64(1)}, "cost": int64(1)}, al.Inputs{"capacity": []any{int64(2), int64(1)}, "cost": int64(3)}, al.Inputs{"capacity": []any{int64(2), int64(2)}, "cost": int64(4)}}
				in["scenarios"] = []any{al.Inputs{"probability": al.Inputs{"numerator": int64(1), "denominator": int64(3)}, "options": []any{al.Inputs{"required": []any{int64(1), int64(1)}, "cost": int64(8)}, al.Inputs{"required": []any{int64(2), int64(1)}, "cost": int64(2)}}}, al.Inputs{"probability": al.Inputs{"numerator": int64(2), "denominator": int64(3)}, "options": []any{al.Inputs{"required": []any{int64(1), int64(2)}, "cost": int64(8)}, al.Inputs{"required": []any{int64(2), int64(2)}, "cost": int64(0)}}}}
			case "optimization.maximum_violated_binary_knapsack_cover_cut_int":
				in["weights"] = []any{int64(2), int64(2), int64(3)}
				in["capacity"] = int64(3)
				in["point"] = []any{al.Inputs{"numerator": int64(3), "denominator": int64(4)}, al.Inputs{"numerator": int64(3), "denominator": int64(4)}, al.Inputs{"numerator": int64(0), "denominator": int64(1)}}
			case "process.discover_saved_weighted_directly_follows_profile_int":
				in["alphabet"] = int64(4)
				in["traces"] = []any{al.Inputs{"activities": []any{int64(0), int64(1), int64(2), int64(3)}, "count": int64(2)}, al.Inputs{"activities": []any{int64(0), int64(2), int64(1), int64(3)}, "count": int64(1)}, al.Inputs{"activities": []any{}, "count": int64(3)}}
			case "process.discover_finite_alpha_candidate_place_pairs_int":
				in["alphabet"] = int64(4)
				in["traces"] = []any{al.Inputs{"activities": []any{int64(0), int64(1), int64(2), int64(3)}, "count": int64(2)}, al.Inputs{"activities": []any{int64(0), int64(2), int64(1), int64(3)}, "count": int64(1)}}
			case "process.replay_declared_petri_token_deficits_int":
				in["model"] = al.Inputs{"capacity": []any{int64(1), int64(1), int64(1), int64(1), int64(1), int64(1)}, "initial": []any{int64(1), int64(0), int64(0), int64(0), int64(0), int64(0)}, "final": []any{int64(0), int64(0), int64(0), int64(0), int64(0), int64(1)}, "transitions": []any{al.Inputs{"label": int64(0), "consume": []any{int64(1), int64(0), int64(0), int64(0), int64(0), int64(0)}, "produce": []any{int64(0), int64(1), int64(1), int64(0), int64(0), int64(0)}, "weight": int64(1)}, al.Inputs{"label": int64(1), "consume": []any{int64(0), int64(1), int64(0), int64(0), int64(0), int64(0)}, "produce": []any{int64(0), int64(0), int64(0), int64(1), int64(0), int64(0)}, "weight": int64(2)}, al.Inputs{"label": int64(2), "consume": []any{int64(0), int64(0), int64(1), int64(0), int64(0), int64(0)}, "produce": []any{int64(0), int64(0), int64(0), int64(0), int64(1), int64(0)}, "weight": int64(1)}, al.Inputs{"label": int64(3), "consume": []any{int64(0), int64(0), int64(0), int64(1), int64(1), int64(0)}, "produce": []any{int64(0), int64(0), int64(0), int64(0), int64(0), int64(1)}, "weight": int64(1)}}}
				in["transitions"] = []any{int64(0), int64(2), int64(1), int64(3)}
			case "process.minimum_cost_bounded_petri_trace_alignment_int":
				in["model"] = al.Inputs{"capacity": []any{int64(1), int64(1), int64(1), int64(1), int64(1), int64(1)}, "initial": []any{int64(1), int64(0), int64(0), int64(0), int64(0), int64(0)}, "final": []any{int64(0), int64(0), int64(0), int64(0), int64(0), int64(1)}, "transitions": []any{al.Inputs{"label": int64(0), "consume": []any{int64(1), int64(0), int64(0), int64(0), int64(0), int64(0)}, "produce": []any{int64(0), int64(1), int64(1), int64(0), int64(0), int64(0)}, "weight": int64(1)}, al.Inputs{"label": int64(1), "consume": []any{int64(0), int64(1), int64(0), int64(0), int64(0), int64(0)}, "produce": []any{int64(0), int64(0), int64(0), int64(1), int64(0), int64(0)}, "weight": int64(2)}, al.Inputs{"label": int64(2), "consume": []any{int64(0), int64(0), int64(1), int64(0), int64(0), int64(0)}, "produce": []any{int64(0), int64(0), int64(0), int64(0), int64(1), int64(0)}, "weight": int64(1)}, al.Inputs{"label": int64(3), "consume": []any{int64(0), int64(0), int64(0), int64(1), int64(1), int64(0)}, "produce": []any{int64(0), int64(0), int64(0), int64(0), int64(0), int64(1)}, "weight": int64(1)}}}
				in["observed"] = []any{int64(0), int64(1), int64(3)}
				in["log_cost"] = int64(3)
				in["model_costs"] = []any{int64(1), int64(1), int64(1), int64(1)}
				in["state_limit"] = int64(32)
			case "process.audit_bounded_workflow_net_soundness_evidence_int":
				in["model"] = al.Inputs{"capacity": []any{int64(1), int64(1), int64(1), int64(1), int64(1), int64(1)}, "initial": []any{int64(1), int64(0), int64(0), int64(0), int64(0), int64(0)}, "final": []any{int64(0), int64(0), int64(0), int64(0), int64(0), int64(1)}, "transitions": []any{al.Inputs{"label": int64(0), "consume": []any{int64(1), int64(0), int64(0), int64(0), int64(0), int64(0)}, "produce": []any{int64(0), int64(1), int64(1), int64(0), int64(0), int64(0)}, "weight": int64(1)}, al.Inputs{"label": int64(1), "consume": []any{int64(0), int64(1), int64(0), int64(0), int64(0), int64(0)}, "produce": []any{int64(0), int64(0), int64(0), int64(1), int64(0), int64(0)}, "weight": int64(2)}, al.Inputs{"label": int64(2), "consume": []any{int64(0), int64(0), int64(1), int64(0), int64(0), int64(0)}, "produce": []any{int64(0), int64(0), int64(0), int64(0), int64(1), int64(0)}, "weight": int64(1)}, al.Inputs{"label": int64(3), "consume": []any{int64(0), int64(0), int64(0), int64(1), int64(1), int64(0)}, "produce": []any{int64(0), int64(0), int64(0), int64(0), int64(0), int64(1)}, "weight": int64(1)}}}
				in["state_limit"] = int64(32)
			case "process.audit_saved_petri_escaping_enabled_transition_evidence_int":
				in["model"] = al.Inputs{"capacity": []any{int64(1), int64(1), int64(1), int64(1), int64(1), int64(1)}, "initial": []any{int64(1), int64(0), int64(0), int64(0), int64(0), int64(0)}, "final": []any{int64(0), int64(0), int64(0), int64(0), int64(0), int64(1)}, "transitions": []any{al.Inputs{"label": int64(0), "consume": []any{int64(1), int64(0), int64(0), int64(0), int64(0), int64(0)}, "produce": []any{int64(0), int64(1), int64(1), int64(0), int64(0), int64(0)}, "weight": int64(1)}, al.Inputs{"label": int64(1), "consume": []any{int64(0), int64(1), int64(0), int64(0), int64(0), int64(0)}, "produce": []any{int64(0), int64(0), int64(0), int64(1), int64(0), int64(0)}, "weight": int64(2)}, al.Inputs{"label": int64(2), "consume": []any{int64(0), int64(0), int64(1), int64(0), int64(0), int64(0)}, "produce": []any{int64(0), int64(0), int64(0), int64(0), int64(1), int64(0)}, "weight": int64(1)}, al.Inputs{"label": int64(3), "consume": []any{int64(0), int64(0), int64(0), int64(1), int64(1), int64(0)}, "produce": []any{int64(0), int64(0), int64(0), int64(0), int64(0), int64(1)}, "weight": int64(1)}}}
				in["traces"] = []any{al.Inputs{"activities": []any{int64(0), int64(1), int64(2), int64(3)}, "count": int64(2)}, al.Inputs{"activities": []any{int64(0), int64(2), int64(1), int64(3)}, "count": int64(1)}}
			case "process.enumerate_finite_trace_shuffle_factorizations_int":
				in["alphabet"] = int64(3)
				in["traces"] = []any{[]any{int64(0), int64(1)}, []any{int64(1), int64(0)}, []any{int64(0), int64(2), int64(1)}, []any{int64(1), int64(0), int64(2)}, []any{int64(0), int64(1), int64(2)}}
			case "process.minimum_cost_global_activity_hide_for_dfa_conformance_int":
				in["dfa"] = al.Inputs{"transitions": []any{[]any{int64(1), int64(3), int64(3)}, []any{int64(3), int64(2), int64(3)}, []any{int64(3), int64(3), int64(3)}, []any{int64(3), int64(3), int64(3)}}, "start": int64(0), "accepting": []any{false, false, true, false}}
				in["traces"] = []any{[]any{int64(0), int64(2), int64(1)}, []any{int64(2), int64(0), int64(1)}, []any{int64(0), int64(1), int64(2)}}
				in["costs"] = []any{int64(4), int64(4), int64(1)}
			case "process.count_dfa_accepted_event_partial_order_linearizations_int":
				in["dfa"] = al.Inputs{"transitions": []any{[]any{int64(1), int64(0)}, []any{int64(1), int64(2)}, []any{int64(2), int64(2)}}, "start": int64(0), "accepting": []any{false, false, true}}
				in["events"] = []any{al.Inputs{"label": int64(0), "predecessors": []any{}}, al.Inputs{"label": int64(1), "predecessors": []any{}}, al.Inputs{"label": int64(0), "predecessors": []any{int64(0)}}}
			case "process.audit_reachable_petri_transition_independence_diamonds_int":
				in["model"] = al.Inputs{"capacity": []any{int64(1), int64(1), int64(1), int64(1), int64(1), int64(1)}, "initial": []any{int64(1), int64(0), int64(0), int64(0), int64(0), int64(0)}, "final": []any{int64(0), int64(0), int64(0), int64(0), int64(0), int64(1)}, "transitions": []any{al.Inputs{"label": int64(0), "consume": []any{int64(1), int64(0), int64(0), int64(0), int64(0), int64(0)}, "produce": []any{int64(0), int64(1), int64(1), int64(0), int64(0), int64(0)}, "weight": int64(1)}, al.Inputs{"label": int64(1), "consume": []any{int64(0), int64(1), int64(0), int64(0), int64(0), int64(0)}, "produce": []any{int64(0), int64(0), int64(0), int64(1), int64(0), int64(0)}, "weight": int64(2)}, al.Inputs{"label": int64(2), "consume": []any{int64(0), int64(0), int64(1), int64(0), int64(0), int64(0)}, "produce": []any{int64(0), int64(0), int64(0), int64(0), int64(1), int64(0)}, "weight": int64(1)}, al.Inputs{"label": int64(3), "consume": []any{int64(0), int64(0), int64(0), int64(1), int64(1), int64(0)}, "produce": []any{int64(0), int64(0), int64(0), int64(0), int64(0), int64(1)}, "weight": int64(1)}}}
				in["state_limit"] = int64(32)
			case "process.finite_weighted_petri_observation_completion_mass_int":
				in["model"] = al.Inputs{"capacity": []any{int64(1), int64(1), int64(1), int64(1), int64(1), int64(1)}, "initial": []any{int64(1), int64(0), int64(0), int64(0), int64(0), int64(0)}, "final": []any{int64(0), int64(0), int64(0), int64(0), int64(0), int64(1)}, "transitions": []any{al.Inputs{"label": int64(0), "consume": []any{int64(1), int64(0), int64(0), int64(0), int64(0), int64(0)}, "produce": []any{int64(0), int64(1), int64(1), int64(0), int64(0), int64(0)}, "weight": int64(1)}, al.Inputs{"label": int64(1), "consume": []any{int64(0), int64(1), int64(0), int64(0), int64(0), int64(0)}, "produce": []any{int64(0), int64(0), int64(0), int64(1), int64(0), int64(0)}, "weight": int64(2)}, al.Inputs{"label": int64(2), "consume": []any{int64(0), int64(0), int64(1), int64(0), int64(0), int64(0)}, "produce": []any{int64(0), int64(0), int64(0), int64(0), int64(1), int64(0)}, "weight": int64(1)}, al.Inputs{"label": int64(3), "consume": []any{int64(0), int64(0), int64(0), int64(1), int64(1), int64(0)}, "produce": []any{int64(0), int64(0), int64(0), int64(0), int64(0), int64(1)}, "weight": int64(1)}}}
				in["observed"] = []any{int64(0), int64(1), int64(2), int64(3)}
				in["state_limit"] = int64(32)
			case "logic.compute_cfg_iterated_dominance_frontier_phi_sites_int":
				in["graph"] = al.Inputs{"nodes": int64(4), "entry": int64(0), "edges": []any{[]any{int64(0), int64(1)}, []any{int64(0), int64(2)}, []any{int64(1), int64(3)}, []any{int64(2), int64(3)}}}
				in["definitions"] = []any{[]any{int64(1), int64(2)}, []any{int64(0)}}
			case "logic.audit_cfg_natural_loop_backedge_regions_int":
				in["graph"] = al.Inputs{"nodes": int64(5), "entry": int64(0), "edges": []any{[]any{int64(0), int64(1)}, []any{int64(1), int64(2)}, []any{int64(2), int64(1)}, []any{int64(2), int64(3)}, []any{int64(3), int64(4)}}}
			case "logic.compute_cfg_exit_control_dependence_int":
				in["graph"] = al.Inputs{"nodes": int64(4), "entry": int64(0), "edges": []any{[]any{int64(0), int64(1)}, []any{int64(0), int64(2)}, []any{int64(1), int64(3)}, []any{int64(2), int64(3)}}}
				in["exit"] = int64(3)
			case "logic.audit_declared_ssa_definition_use_dominance_int":
				in["graph"] = al.Inputs{"nodes": int64(4), "entry": int64(0), "edges": []any{[]any{int64(0), int64(1)}, []any{int64(0), int64(2)}, []any{int64(1), int64(3)}, []any{int64(2), int64(3)}}}
				in["variables"] = int64(3)
				in["definitions"] = []any{[]any{int64(0), int64(0), int64(0)}, []any{int64(1), int64(1), int64(2)}}
				in["uses"] = []any{[]any{int64(0), int64(1), int64(1), nil}, []any{int64(1), int64(3), int64(0), int64(1)}, []any{int64(1), int64(3), int64(0), int64(2)}, []any{int64(2), int64(3), int64(5), nil}, []any{int64(1), int64(1), int64(2), nil}}
			case "logic.finite_ssa_sparse_conditional_constant_propagation_int":
				in["graph"] = al.Inputs{"nodes": int64(4), "entry": int64(0), "edges": []any{[]any{int64(0), int64(1)}, []any{int64(0), int64(2)}, []any{int64(1), int64(3)}, []any{int64(2), int64(3)}}}
				in["domain"] = int64(2)
				in["definitions"] = []any{al.Inputs{"block": int64(0), "kind": "table", "args": []any{}, "table": []any{int64(0)}, "preds": []any{}}, al.Inputs{"block": int64(1), "kind": "table", "args": []any{}, "table": []any{int64(1)}, "preds": []any{}}, al.Inputs{"block": int64(2), "kind": "table", "args": []any{}, "table": []any{int64(0)}, "preds": []any{}}, al.Inputs{"block": int64(3), "kind": "phi", "args": []any{int64(1), int64(2)}, "table": []any{}, "preds": []any{int64(1), int64(2)}}}
				in["branches"] = []any{[]any{int64(0), []any{int64(1), int64(2)}}, nil, nil, nil}
			case "logic.analyze_cfg_available_expression_must_int":
				in["graph"] = al.Inputs{"nodes": int64(4), "entry": int64(0), "edges": []any{[]any{int64(0), int64(1)}, []any{int64(0), int64(2)}, []any{int64(1), int64(3)}, []any{int64(2), int64(3)}}}
				in["expressions"] = int64(3)
				in["gen"] = []any{[]any{int64(0)}, []any{int64(1)}, []any{int64(1), int64(2)}, []any{}}
				in["kill"] = []any{[]any{}, []any{int64(0)}, []any{}, []any{}}
			case "logic.analyze_cfg_copy_equivalence_must_int":
				in["graph"] = al.Inputs{"nodes": int64(4), "entry": int64(0), "edges": []any{[]any{int64(0), int64(1)}, []any{int64(0), int64(2)}, []any{int64(1), int64(3)}, []any{int64(2), int64(3)}}}
				in["variables"] = int64(3)
				in["assignments"] = []any{[]any{[]any{int64(0), int64(1)}}, []any{[]any{int64(2), int64(0)}}, []any{[]any{int64(2), int64(1)}}, []any{[]any{int64(1), nil}}}
			case "logic.shortest_bounded_matched_call_return_path_int":
				in["nodes"] = int64(4)
				in["start"] = int64(0)
				in["goal"] = int64(3)
				in["max_stack"] = int64(2)
				in["edges"] = []any{[]any{int64(0), int64(1), int64(1), int64(3)}, []any{int64(1), int64(2), int64(0), int64(0)}, []any{int64(2), int64(3), int64(2), int64(3)}, []any{int64(0), int64(3), int64(2), int64(0)}}
			case "logic.solve_declared_andersen_points_to_fixedpoint_int":
				in["variables"] = int64(2)
				in["objects"] = int64(2)
				in["constraints"] = []any{[]any{"address", int64(0), int64(0)}, []any{"address", int64(1), int64(1)}, []any{"store", int64(0), int64(1)}, []any{"load", int64(1), int64(0)}}
			case "optimization.minimum_cost_register_assignment_copy_coalescing_int":
				in["registers"] = int64(2)
				in["variables"] = []any{[]any{[]any{int64(0), int64(1)}, int64(5)}, []any{[]any{int64(0), int64(1)}, int64(4)}, []any{[]any{int64(0)}, int64(3)}}
				in["interference"] = []any{[]any{int64(0), int64(1)}, []any{int64(1), int64(2)}}
				in["copies"] = []any{[]any{int64(0), int64(2), int64(2)}}
			case "logic.finite_bounded_cfg_interval_fixpoint_int":
				in["graph"] = al.Inputs{"nodes": int64(3), "entry": int64(0), "edges": []any{[]any{int64(0), int64(1)}, []any{int64(1), int64(1)}, []any{int64(1), int64(2)}}}
				in["domain"] = []any{int64(0), int64(5)}
				in["initial"] = []any{int64(0), int64(0)}
				in["saturate"] = true
				in["transfers"] = []any{[]any{int64(1), int64(0)}, []any{int64(1), int64(1)}, []any{int64(1), int64(0)}}
				in["guards"] = []any{[]any{int64(1), int64(1), []any{int64(0), int64(3)}}, []any{int64(1), int64(2), []any{int64(3), int64(5)}}}
			case "science.assemble_planar_p1_scalar_element_matrices_int":
				in["mesh"] = al.Inputs{"vertices": []any{[]any{int64(0), int64(0)}, []any{int64(2), int64(0)}, []any{int64(2), int64(2)}, []any{int64(0), int64(2)}}, "faces": []any{[]any{int64(0), int64(1), int64(2)}, []any{int64(0), int64(2), int64(3)}}}
				in["diffusivity"] = []any{int64(1), int64(2)}
				in["source"] = []any{int64(2), int64(-1)}
			case "science.condense_declared_affine_dof_constraints_int":
				in["matrix"] = []any{[]any{int64(3), int64(-1), int64(0)}, []any{int64(-1), int64(3), int64(-1)}, []any{int64(0), int64(-1), int64(3)}}
				in["rhs"] = []any{int64(1), int64(2), int64(3)}
				in["equalities"] = []any{[]any{int64(1), int64(0), int64(2)}}
				in["fixed"] = []any{[]any{int64(2), int64(1)}}
			case "science.audit_p1_interior_normal_flux_jump_energy_int":
				in["mesh"] = al.Inputs{"vertices": []any{[]any{int64(0), int64(0)}, []any{int64(2), int64(0)}, []any{int64(2), int64(2)}, []any{int64(0), int64(2)}}, "faces": []any{[]any{int64(0), int64(1), int64(2)}, []any{int64(0), int64(2), int64(3)}}}
				in["values"] = []any{int64(0), int64(0), int64(2), int64(1)}
				in["diffusivity"] = []any{int64(1), int64(2)}
			case "science.refine_marked_planar_triangle_edges_conforming_int":
				in["mesh"] = al.Inputs{"vertices": []any{[]any{int64(0), int64(0)}, []any{int64(2), int64(0)}, []any{int64(2), int64(2)}, []any{int64(0), int64(2)}}, "faces": []any{[]any{int64(0), int64(1), int64(2)}, []any{int64(0), int64(2), int64(3)}}}
				in["marked_edges"] = []any{[]any{int64(0), int64(2)}, []any{int64(0), int64(1)}}
			case "science.conservative_piecewise_constant_triangle_mesh_remap_int":
				in["source_mesh"] = al.Inputs{"vertices": []any{[]any{int64(0), int64(0)}, []any{int64(2), int64(0)}, []any{int64(2), int64(2)}, []any{int64(0), int64(2)}}, "faces": []any{[]any{int64(0), int64(1), int64(2)}, []any{int64(0), int64(2), int64(3)}}}
				in["target_mesh"] = al.Inputs{"vertices": []any{[]any{int64(0), int64(0)}, []any{int64(2), int64(0)}, []any{int64(2), int64(2)}, []any{int64(0), int64(2)}}, "faces": []any{[]any{int64(0), int64(1), int64(3)}, []any{int64(1), int64(2), int64(3)}}}
				in["source_values"] = []any{int64(2), int64(6)}
			case "science.assemble_nonuniform_cell_centered_diffusion_balance_int":
				in["boundaries"] = []any{int64(0), int64(1), int64(3)}
				in["diffusivity"] = []any{int64(1), int64(2)}
				in["source"] = []any{int64(2), int64(3)}
				in["left"] = []any{"dirichlet", int64(2)}
				in["right"] = []any{"inward_flux", int64(-1)}
			case "science.minimum_quadratic_energy_balanced_edge_flux_int":
				in["balances"] = []any{int64(3), int64(-3)}
				in["edges"] = []any{[]any{int64(0), int64(1), int64(1)}, []any{int64(1), int64(0), int64(2)}}
			case "science.audit_bilinear_quadrilateral_jacobian_orientation_int":
				in["vertices"] = []any{[]any{int64(0), int64(0)}, []any{int64(3), int64(0)}, []any{int64(2), int64(2)}, []any{int64(0), int64(2)}}
			case "science.recover_p1_patch_gradient_error_indicator_int":
				in["mesh"] = al.Inputs{"vertices": []any{[]any{int64(0), int64(0)}, []any{int64(2), int64(0)}, []any{int64(2), int64(2)}, []any{int64(0), int64(2)}}, "faces": []any{[]any{int64(0), int64(1), int64(2)}, []any{int64(0), int64(2), int64(3)}}}
				in["values"] = []any{int64(0), int64(1), int64(3), int64(1)}
			case "science.construct_nested_planar_p1_prolongation_weights_int":
				in["coarse_mesh"] = al.Inputs{"vertices": []any{[]any{int64(0), int64(0)}, []any{int64(2), int64(0)}, []any{int64(2), int64(2)}, []any{int64(0), int64(2)}}, "faces": []any{[]any{int64(0), int64(1), int64(2)}, []any{int64(0), int64(2), int64(3)}}}
				in["points"] = []any{[]any{int64(0), int64(0)}, []any{int64(1), int64(1)}, []any{int64(1), int64(0)}, []any{int64(0), int64(1)}, []any{int64(3), int64(0)}}
			case "science.extract_planar_p1_level_set_complex_int":
				in["mesh"] = al.Inputs{"vertices": []any{[]any{int64(0), int64(0)}, []any{int64(2), int64(0)}, []any{int64(2), int64(2)}, []any{int64(0), int64(2)}}, "faces": []any{[]any{int64(0), int64(1), int64(2)}, []any{int64(0), int64(2), int64(3)}}}
				in["values"] = []any{int64(-1), int64(1), int64(0), int64(-1)}
				in["level"] = int64(0)
			case "geo.strict_d8_downhill_receivers_int":
				in["grid"] = []any{[]any{int64(5), int64(4), nil}, []any{int64(1), int64(3), int64(0)}, []any{int64(2), int64(0), int64(0)}}
			case "geo.fractional_drainage_source_accumulation_int":
				in["nodes"] = []any{al.Inputs{"edges": []any{al.Inputs{"to": int64(1), "weight": int64(1)}, al.Inputs{"to": int64(2), "weight": int64(2)}}}, al.Inputs{"edges": []any{al.Inputs{"to": int64(3), "weight": int64(1)}}}, al.Inputs{"edges": []any{al.Inputs{"to": int64(3), "weight": int64(1)}, al.Inputs{"to": int64(4), "weight": int64(1)}}}, al.Inputs{"edges": []any{}}, al.Inputs{"edges": []any{}}}
				in["source_mass"] = []any{int64(6), int64(1), int64(0), int64(2), int64(1)}
			case "geo.single_receiver_stream_orders_int":
				in["receivers"] = []any{int64(2), int64(2), int64(4), int64(4), nil, nil}
			case "geo.contract_single_receiver_stream_segments_int":
				in["receivers"] = []any{int64(2), int64(2), int64(4), int64(4), nil, nil}
			case "geo.exact_triangular_surface_contour_int":
				in["faces"] = []any{[]any{int64(0), int64(1), int64(2)}, []any{int64(1), int64(3), int64(2)}}
				in["level"] = int64(2)
				in["vertices"] = []any{[]any{int64(0), int64(0), int64(0)}, []any{int64(4), int64(0), int64(4)}, []any{int64(0), int64(4), int64(2)}, []any{int64(4), int64(4), int64(4)}}
			case "geo.piecewise_affine_terrain_stage_storage_int":
				in["faces"] = []any{[]any{int64(0), int64(1), int64(2)}, []any{int64(1), int64(3), int64(2)}}
				in["levels"] = []any{int64(-1), int64(0), int64(1), int64(2), int64(3), int64(4), int64(5)}
				in["vertices"] = []any{[]any{int64(0), int64(0), int64(0)}, []any{int64(4), int64(0), int64(4)}, []any{int64(0), int64(4), int64(2)}, []any{int64(4), int64(4), int64(4)}}
			case "geo.finite_fractional_drainage_arrival_distribution_int":
				in["events"] = []any{al.Inputs{"amount": int64(6), "node": int64(0), "time": int64(0)}, al.Inputs{"amount": int64(3), "node": int64(2), "time": int64(1)}}
				in["horizon"] = int64(10)
				in["nodes"] = []any{al.Inputs{"edges": []any{al.Inputs{"to": int64(1), "travel": int64(1), "weight": int64(1)}, al.Inputs{"to": int64(2), "travel": int64(2), "weight": int64(2)}}}, al.Inputs{"edges": []any{al.Inputs{"to": int64(3), "travel": int64(1), "weight": int64(1)}}}, al.Inputs{"edges": []any{al.Inputs{"to": int64(3), "travel": int64(1), "weight": int64(1)}, al.Inputs{"to": int64(4), "travel": int64(2), "weight": int64(1)}}}, al.Inputs{"edges": []any{}}, al.Inputs{"edges": []any{}}}
			case "geo.declared_cumulative_curve_runoff_trace_int":
				in["initial_abstraction"] = int64(3)
				in["rainfall"] = []any{int64(0), int64(2), int64(1), int64(2), int64(4), int64(0)}
				in["retention"] = int64(5)
			case "geo.sampled_profile_line_of_sight_envelope_int":
				in["observer_height"] = int64(1)
				in["profile"] = []any{al.Inputs{"distance": int64(0), "elevation": int64(2)}, al.Inputs{"distance": int64(1), "elevation": int64(4)}, al.Inputs{"distance": int64(2), "elevation": int64(6)}, al.Inputs{"distance": int64(3), "elevation": int64(9)}, al.Inputs{"distance": int64(4), "elevation": int64(7)}}
			case "geo.pareto_simple_grid_distance_ascent_routes_int":
				in["grid"] = []any{[]any{int64(0), int64(6), int64(2)}, []any{int64(0), int64(0), int64(2)}}
				in["source"] = int64(0)
				in["target"] = int64(2)
			case "geo.interval_d8_receiver_possibility_witnesses_int":
				in["grid"] = []any{[]any{[]any{int64(0), int64(1)}, []any{int64(0), int64(1)}}, []any{[]any{int64(1), int64(2)}, nil}}
			case "design.audit_crossover_period_carryover_balance_int":
				in["sequences"] = []any{al.Inputs{"count": int64(2), "sequence": []any{int64(0), int64(1)}}, al.Inputs{"count": int64(2), "sequence": []any{int64(1), int64(0)}}}
				in["treatments"] = int64(2)
			case "design.minimum_cost_crossover_sequence_allocation_int":
				in["candidates"] = []any{al.Inputs{"cost": int64(2), "maximum": int64(4), "sequence": []any{int64(0), int64(1)}}, al.Inputs{"cost": int64(1), "maximum": int64(4), "sequence": []any{int64(1), int64(0)}}, al.Inputs{"cost": int64(2), "maximum": int64(4), "sequence": []any{int64(0), int64(1)}}}
				in["carryover_target"] = []any{[]any{int64(0), int64(2)}, []any{int64(2), int64(0)}}
				in["period_target"] = []any{[]any{int64(2), int64(2)}, []any{int64(2), int64(2)}}
				in["subjects"] = int64(4)
				in["treatments"] = int64(2)
			case "metrics.balanced_split_plot_error_strata_int":
				in["observations"] = []any{[]any{[]any{int64(1), int64(4)}, []any{int64(3), int64(3)}}, []any{[]any{int64(2), int64(7)}, []any{int64(4), int64(8)}}}
			case "design.incomplete_block_treatment_information_int":
				in["blocks"] = []any{[]any{int64(0), int64(1)}, []any{int64(1), int64(2)}, []any{int64(0), int64(2)}}
				in["contrasts"] = []any{[]any{int64(1), int64(-1), int64(0), int64(0)}, []any{int64(1), int64(0), int64(0), int64(-1)}, []any{int64(0), int64(0), int64(0), int64(0)}}
				in["treatments"] = int64(4)
			case "design.finite_mahalanobis_rerandomization_distribution_int":
				in["assignments"] = []any{[]any{int64(0), int64(0), int64(1), int64(1)}, []any{int64(0), int64(1), int64(0), int64(1)}, []any{int64(0), int64(1), int64(1), int64(0)}, []any{int64(1), int64(0), int64(0), int64(1)}, []any{int64(1), int64(0), int64(1), int64(0)}, []any{int64(1), int64(1), int64(0), int64(0)}}
				in["covariates"] = []any{[]any{int64(0)}, []any{int64(1)}, []any{int64(4)}, []any{int64(5)}}
				in["threshold"] = al.Inputs{"denominator": int64(1), "numerator": int64(1)}
			case "metrics.declared_joint_max_t_tail_masses_int":
				in["observed"] = int64(0)
				in["statistics"] = []any{[]any{int64(1), int64(-2)}, []any{int64(0), int64(3)}, []any{int64(-2), int64(1)}, []any{int64(1), int64(1)}}
			case "metrics.closed_testing_complete_intersection_masses_int":
				in["hypotheses"] = int64(3)
				in["intersections"] = []any{al.Inputs{"mask": int64(1), "mass": al.Inputs{"denominator": int64(7), "numerator": int64(3)}}, al.Inputs{"mask": int64(2), "mass": al.Inputs{"denominator": int64(7), "numerator": int64(6)}}, al.Inputs{"mask": int64(3), "mass": al.Inputs{"denominator": int64(7), "numerator": int64(2)}}, al.Inputs{"mask": int64(4), "mass": al.Inputs{"denominator": int64(7), "numerator": int64(5)}}, al.Inputs{"mask": int64(5), "mass": al.Inputs{"denominator": int64(7), "numerator": int64(1)}}, al.Inputs{"mask": int64(6), "mass": al.Inputs{"denominator": int64(7), "numerator": int64(4)}}, al.Inputs{"mask": int64(7), "mass": al.Inputs{"denominator": int64(7), "numerator": int64(0)}}}
			case "metrics.declared_graphical_alpha_recycling_trace_int":
				in["alpha"] = []any{al.Inputs{"denominator": int64(10), "numerator": int64(1)}, al.Inputs{"denominator": int64(20), "numerator": int64(1)}, al.Inputs{"denominator": int64(1), "numerator": int64(0)}}
				in["masses"] = []any{al.Inputs{"denominator": int64(20), "numerator": int64(1)}, al.Inputs{"denominator": int64(10), "numerator": int64(1)}, al.Inputs{"denominator": int64(5), "numerator": int64(1)}}
				in["transitions"] = []any{[]any{al.Inputs{"denominator": int64(1), "numerator": int64(0)}, al.Inputs{"denominator": int64(2), "numerator": int64(1)}, al.Inputs{"denominator": int64(2), "numerator": int64(1)}}, []any{al.Inputs{"denominator": int64(2), "numerator": int64(1)}, al.Inputs{"denominator": int64(1), "numerator": int64(0)}, al.Inputs{"denominator": int64(2), "numerator": int64(1)}}, []any{al.Inputs{"denominator": int64(1), "numerator": int64(1)}, al.Inputs{"denominator": int64(1), "numerator": int64(0)}, al.Inputs{"denominator": int64(1), "numerator": int64(0)}}}
			case "probability.finite_binary_play_winner_urn_distribution_int":
				in["initial"] = []any{int64(1), int64(2)}
				in["steps"] = int64(3)
				in["success_probabilities"] = []any{al.Inputs{"denominator": int64(3), "numerator": int64(1)}, al.Inputs{"denominator": int64(3), "numerator": int64(2)}}
			case "probability.finite_multiarm_staged_selection_mass_int":
				in["probabilities"] = []any{al.Inputs{"denominator": int64(3), "numerator": int64(1)}, al.Inputs{"denominator": int64(3), "numerator": int64(2)}}
				in["stages"] = []any{al.Inputs{"draws": []any{int64(1), int64(1)}, "thresholds": []any{int64(1), int64(0)}}, al.Inputs{"draws": []any{int64(2), int64(1)}, "thresholds": []any{int64(2), int64(1)}}}
			case "design.minimum_cost_contrast_estimability_augmentation_int":
				in["candidates"] = []any{al.Inputs{"cost": int64(2), "row": []any{int64(0), int64(1), int64(0)}}, al.Inputs{"cost": int64(2), "row": []any{int64(0), int64(0), int64(1)}}, al.Inputs{"cost": int64(3), "row": []any{int64(0), int64(1), int64(-1)}}}
				in["contrasts"] = []any{[]any{int64(0), int64(1), int64(-1)}}
				in["existing"] = []any{[]any{int64(1), int64(0), int64(0)}}
			case "media.decode_supported_smpte_timecode":
				in["profile"] = "29.97df"
				in["timecode"] = "00:01:00;02"
			case "media.encode_supported_smpte_timecode":
				in["frame"] = int64(35964)
				in["profile"] = "59.94df"
			case "media.rescale_cumulative_frame_durations_int":
				in["denominator"] = int64(3)
				in["durations"] = []any{int64(3), int64(2), int64(4), int64(3)}
				in["numerator"] = int64(2)
			case "media.project_source_cue_intervals_through_edits_int":
				in["cues"] = []any{al.Inputs{"end": int64(9), "source": "a", "start": int64(2)}, al.Inputs{"end": int64(25), "source": "b", "start": int64(21)}, al.Inputs{"end": int64(4), "source": "c", "start": int64(1)}}
				in["edits"] = []any{al.Inputs{"destination_end": int64(6), "destination_start": int64(0), "reverse": false, "source": "a", "source_end": int64(10), "source_start": int64(0)}, al.Inputs{"destination_end": int64(12), "destination_start": int64(8), "reverse": true, "source": "b", "source_end": int64(30), "source_start": int64(20)}, al.Inputs{"destination_end": int64(17), "destination_start": int64(13), "reverse": false, "source": "a", "source_end": int64(4), "source_start": int64(0)}}
			case "media.compose_affine_edit_lists_int":
				in["first"] = []any{al.Inputs{"destination_end": int64(6), "destination_start": int64(0), "reverse": false, "source": "a", "source_end": int64(10), "source_start": int64(0)}, al.Inputs{"destination_end": int64(12), "destination_start": int64(8), "reverse": true, "source": "b", "source_end": int64(30), "source_start": int64(20)}, al.Inputs{"destination_end": int64(17), "destination_start": int64(13), "reverse": false, "source": "a", "source_end": int64(4), "source_start": int64(0)}}
				in["intermediate_id"] = "middle"
				in["second"] = []any{al.Inputs{"destination_end": int64(11), "destination_start": int64(0), "reverse": true, "source": "middle", "source_end": int64(13), "source_start": int64(2)}, al.Inputs{"destination_end": int64(16), "destination_start": int64(12), "reverse": false, "source": "middle", "source_end": int64(4), "source_start": int64(0)}}
			case "media.minimum_loss_adjacent_transition_overlaps_int":
				in["durations"] = []any{int64(6), int64(5), int64(7)}
				in["protected"] = []any{int64(2), int64(2), int64(3)}
				in["targets"] = []any{int64(3), int64(4)}
				in["weights"] = []any{int64(1), int64(2)}
			case "media.minimum_cost_timed_caption_line_segmentation_int":
				in["cue_cost"] = int64(4)
				in["line_width"] = int64(6)
				in["max_chars_per_second"] = int64(4)
				in["max_duration"] = int64(8)
				in["max_lines"] = int64(2)
				in["min_duration"] = int64(1)
				in["ticks_per_second"] = int64(1)
				in["tokens"] = []any{al.Inputs{"end": int64(1), "length": int64(2), "start": int64(0)}, al.Inputs{"end": int64(3), "length": int64(3), "start": int64(2)}, al.Inputs{"end": int64(5), "length": int64(1), "start": int64(4)}, al.Inputs{"end": int64(7), "length": int64(4), "start": int64(6)}}
			case "media.minimum_weighted_cue_retiming_int":
				in["cues"] = []any{al.Inputs{"end_anchor": int64(3), "end_max": int64(4), "end_min": int64(2), "max_duration": int64(4), "min_duration": int64(1), "start_anchor": int64(1), "start_max": int64(2), "start_min": int64(0), "weight": int64(1)}, al.Inputs{"end_anchor": int64(5), "end_max": int64(7), "end_min": int64(4), "max_duration": int64(4), "min_duration": int64(1), "start_anchor": int64(3), "start_max": int64(5), "start_min": int64(2), "weight": int64(2)}}
				in["min_gap"] = int64(1)
			case "media.audit_saved_packet_reorder_evidence_int":
				in["packets"] = []any{al.Inputs{"deps": []any{}, "dts": int64(0), "duration": int64(2), "pts": int64(0)}, al.Inputs{"deps": []any{int64(0)}, "dts": int64(1), "duration": int64(2), "pts": int64(4)}, al.Inputs{"deps": []any{int64(1)}, "dts": int64(2), "duration": int64(2), "pts": int64(2)}, al.Inputs{"deps": []any{int64(3)}, "dts": int64(1), "duration": int64(1), "pts": int64(7)}}
			case "media.minimum_gop_seek_decode_cache_plan_int":
				in["cache_capacity"] = int64(2)
				in["frame_count"] = int64(5)
				in["keyframes"] = []any{int64(0), int64(3)}
				in["requests"] = []any{int64(2), int64(4), int64(1)}
			case "media.sample_declared_rational_frame_cadence_int":
				in["boundaries"] = []any{int64(0), int64(2), int64(5), int64(7)}
				in["count"] = int64(7)
				in["origin"] = int64(-1)
				in["step_denominator"] = int64(2)
				in["step_numerator"] = int64(3)
			case "logic.minimum_homomorphic_conjunctive_query_core_int":
				in["model"] = al.Inputs{"arities": []any{int64(2), int64(1)}, "domain": int64(2), "tuples": []any{al.Inputs{"relation": int64(0), "values": []any{int64(0), int64(0)}}, al.Inputs{"relation": int64(0), "values": []any{int64(0), int64(1)}}, al.Inputs{"relation": int64(0), "values": []any{int64(1), int64(0)}}, al.Inputs{"relation": int64(0), "values": []any{int64(1), int64(1)}}, al.Inputs{"relation": int64(1), "values": []any{int64(0)}}, al.Inputs{"relation": int64(1), "values": []any{int64(1)}}}}
				in["query"] = al.Inputs{"atoms": []any{al.Inputs{"args": []any{int64(0), int64(1)}, "relation": int64(0)}, al.Inputs{"args": []any{int64(0), int64(2)}, "relation": int64(0)}}, "head": []any{int64(0)}, "variables": int64(3)}
			case "sql.minimum_bounded_bag_conjunctive_counterexample_int":
				in["constraints"] = []any{}
				in["left"] = al.Inputs{"atoms": []any{al.Inputs{"args": []any{int64(0), int64(1)}, "relation": int64(0)}}, "head": []any{int64(0)}, "variables": int64(2)}
				in["model"] = al.Inputs{"arities": []any{int64(2), int64(1)}, "domain": int64(2), "tuples": []any{al.Inputs{"relation": int64(0), "values": []any{int64(0), int64(0)}}, al.Inputs{"relation": int64(0), "values": []any{int64(0), int64(1)}}, al.Inputs{"relation": int64(0), "values": []any{int64(1), int64(0)}}, al.Inputs{"relation": int64(0), "values": []any{int64(1), int64(1)}}, al.Inputs{"relation": int64(1), "values": []any{int64(0)}}, al.Inputs{"relation": int64(1), "values": []any{int64(1)}}}}
				in["multiplicity_cap"] = int64(2)
				in["right"] = al.Inputs{"atoms": []any{al.Inputs{"args": []any{int64(0), int64(1)}, "relation": int64(0)}, al.Inputs{"args": []any{int64(1)}, "relation": int64(1)}}, "head": []any{int64(0)}, "variables": int64(2)}
			case "sql.finite_view_determinacy_counterexample_int":
				in["constraints"] = []any{}
				in["model"] = al.Inputs{"arities": []any{int64(2), int64(1)}, "domain": int64(2), "tuples": []any{al.Inputs{"relation": int64(0), "values": []any{int64(0), int64(0)}}, al.Inputs{"relation": int64(0), "values": []any{int64(0), int64(1)}}, al.Inputs{"relation": int64(0), "values": []any{int64(1), int64(0)}}, al.Inputs{"relation": int64(0), "values": []any{int64(1), int64(1)}}, al.Inputs{"relation": int64(1), "values": []any{int64(0)}}, al.Inputs{"relation": int64(1), "values": []any{int64(1)}}}}
				in["target"] = al.Inputs{"atoms": []any{al.Inputs{"args": []any{int64(0), int64(1)}, "relation": int64(0)}}, "head": []any{int64(0)}, "variables": int64(2)}
				in["views"] = []any{al.Inputs{"atoms": []any{al.Inputs{"args": []any{int64(0)}, "relation": int64(1)}}, "head": []any{int64(0)}, "variables": int64(1)}}
			case "records.minimum_cost_fd_inclusion_tuple_repair_int":
				in["constraints"] = []any{al.Inputs{"kind": "fd", "lhs": []any{int64(0)}, "relation": int64(0), "rhs": []any{int64(1)}}, al.Inputs{"from": int64(0), "kind": "ind", "lhs": []any{int64(1)}, "rhs": []any{int64(0)}, "to": int64(1)}}
				in["costs"] = []any{int64(2), int64(1), int64(3), int64(4), int64(1), int64(2)}
				in["model"] = al.Inputs{"arities": []any{int64(2), int64(1)}, "domain": int64(2), "tuples": []any{al.Inputs{"relation": int64(0), "values": []any{int64(0), int64(0)}}, al.Inputs{"relation": int64(0), "values": []any{int64(0), int64(1)}}, al.Inputs{"relation": int64(0), "values": []any{int64(1), int64(0)}}, al.Inputs{"relation": int64(0), "values": []any{int64(1), int64(1)}}, al.Inputs{"relation": int64(1), "values": []any{int64(0)}}, al.Inputs{"relation": int64(1), "values": []any{int64(1)}}}}
				in["present"] = []any{int64(0), int64(1), int64(2), int64(4)}
			case "schema.minimum_finite_dependency_implication_counterexample_int":
				in["conclusion"] = al.Inputs{"from": int64(0), "kind": "ind", "lhs": []any{int64(1)}, "rhs": []any{int64(0)}, "to": int64(1)}
				in["model"] = al.Inputs{"arities": []any{int64(2), int64(1)}, "domain": int64(2), "tuples": []any{al.Inputs{"relation": int64(0), "values": []any{int64(0), int64(0)}}, al.Inputs{"relation": int64(0), "values": []any{int64(0), int64(1)}}, al.Inputs{"relation": int64(0), "values": []any{int64(1), int64(0)}}, al.Inputs{"relation": int64(0), "values": []any{int64(1), int64(1)}}, al.Inputs{"relation": int64(1), "values": []any{int64(0)}}, al.Inputs{"relation": int64(1), "values": []any{int64(1)}}}}
				in["premises"] = []any{al.Inputs{"kind": "fd", "lhs": []any{int64(0)}, "relation": int64(0), "rhs": []any{int64(1)}}}
			case "schema.bounded_restricted_inclusion_fd_chase_int":
				in["arities"] = []any{int64(2), int64(2)}
				in["constraints"] = []any{al.Inputs{"from": int64(0), "kind": "ind", "lhs": []any{int64(0), int64(1)}, "rhs": []any{int64(0), int64(1)}, "to": int64(1)}, al.Inputs{"kind": "fd", "lhs": []any{int64(0)}, "relation": int64(1), "rhs": []any{int64(1)}}}
				in["facts"] = []any{al.Inputs{"relation": int64(0), "values": []any{int64(0), int64(1)}}, al.Inputs{"relation": int64(1), "values": []any{int64(0), int64(2)}}}
				in["max_steps"] = int64(8)
			case "sql.minimum_finite_conjunctive_view_update_int":
				in["constraints"] = []any{al.Inputs{"from": int64(0), "kind": "ind", "lhs": []any{int64(1)}, "rhs": []any{int64(0)}, "to": int64(1)}}
				in["costs"] = []any{int64(1), int64(2), int64(2), int64(2), int64(1), int64(1)}
				in["desired"] = []any{[]any{int64(1)}}
				in["model"] = al.Inputs{"arities": []any{int64(2), int64(1)}, "domain": int64(2), "tuples": []any{al.Inputs{"relation": int64(0), "values": []any{int64(0), int64(0)}}, al.Inputs{"relation": int64(0), "values": []any{int64(0), int64(1)}}, al.Inputs{"relation": int64(0), "values": []any{int64(1), int64(0)}}, al.Inputs{"relation": int64(0), "values": []any{int64(1), int64(1)}}, al.Inputs{"relation": int64(1), "values": []any{int64(0)}}, al.Inputs{"relation": int64(1), "values": []any{int64(1)}}}}
				in["present"] = []any{int64(0), int64(4)}
				in["query"] = al.Inputs{"atoms": []any{al.Inputs{"args": []any{int64(0), int64(1)}, "relation": int64(0)}, al.Inputs{"args": []any{int64(1)}, "relation": int64(1)}}, "head": []any{int64(0)}, "variables": int64(2)}
			case "records.finite_positive_query_tuple_contingency_int":
				in["answer"] = []any{int64(0)}
				in["model"] = al.Inputs{"arities": []any{int64(2), int64(1)}, "domain": int64(2), "tuples": []any{al.Inputs{"relation": int64(0), "values": []any{int64(0), int64(0)}}, al.Inputs{"relation": int64(0), "values": []any{int64(0), int64(1)}}, al.Inputs{"relation": int64(0), "values": []any{int64(1), int64(0)}}, al.Inputs{"relation": int64(0), "values": []any{int64(1), int64(1)}}, al.Inputs{"relation": int64(1), "values": []any{int64(0)}}, al.Inputs{"relation": int64(1), "values": []any{int64(1)}}}}
				in["present"] = []any{int64(0), int64(1), int64(4), int64(5)}
				in["query"] = al.Inputs{"atoms": []any{al.Inputs{"args": []any{int64(0), int64(1)}, "relation": int64(0)}, al.Inputs{"args": []any{int64(1)}, "relation": int64(1)}}, "head": []any{int64(0)}, "variables": int64(2)}
				in["target_tuple"] = int64(0)
			case "records.minimal_missing_conjunctive_answer_tuple_supports_int":
				in["answer"] = []any{int64(1)}
				in["model"] = al.Inputs{"arities": []any{int64(2), int64(1)}, "domain": int64(2), "tuples": []any{al.Inputs{"relation": int64(0), "values": []any{int64(0), int64(0)}}, al.Inputs{"relation": int64(0), "values": []any{int64(0), int64(1)}}, al.Inputs{"relation": int64(0), "values": []any{int64(1), int64(0)}}, al.Inputs{"relation": int64(0), "values": []any{int64(1), int64(1)}}, al.Inputs{"relation": int64(1), "values": []any{int64(0)}}, al.Inputs{"relation": int64(1), "values": []any{int64(1)}}}}
				in["present"] = []any{int64(0)}
				in["query"] = al.Inputs{"atoms": []any{al.Inputs{"args": []any{int64(0), int64(1)}, "relation": int64(0)}, al.Inputs{"args": []any{int64(1)}, "relation": int64(1)}}, "head": []any{int64(0)}, "variables": int64(2)}
			case "design.minimum_finite_conjunctive_mutation_database_suite_int":
				in["constraints"] = []any{}
				in["model"] = al.Inputs{"arities": []any{int64(2), int64(1)}, "domain": int64(2), "tuples": []any{al.Inputs{"relation": int64(0), "values": []any{int64(0), int64(0)}}, al.Inputs{"relation": int64(0), "values": []any{int64(0), int64(1)}}, al.Inputs{"relation": int64(0), "values": []any{int64(1), int64(0)}}, al.Inputs{"relation": int64(0), "values": []any{int64(1), int64(1)}}, al.Inputs{"relation": int64(1), "values": []any{int64(0)}}, al.Inputs{"relation": int64(1), "values": []any{int64(1)}}}}
				in["mutants"] = []any{al.Inputs{"atoms": []any{al.Inputs{"args": []any{int64(0), int64(1)}, "relation": int64(0)}, al.Inputs{"args": []any{int64(1)}, "relation": int64(1)}}, "head": []any{int64(0)}, "variables": int64(2)}, al.Inputs{"atoms": []any{al.Inputs{"args": []any{int64(0)}, "relation": int64(1)}}, "head": []any{int64(0)}, "variables": int64(1)}, al.Inputs{"atoms": []any{al.Inputs{"args": []any{int64(0), int64(1)}, "relation": int64(0)}, al.Inputs{"args": []any{int64(0), int64(1)}, "relation": int64(0)}}, "head": []any{int64(0)}, "variables": int64(2)}}
				in["reference"] = al.Inputs{"atoms": []any{al.Inputs{"args": []any{int64(0), int64(1)}, "relation": int64(0)}}, "head": []any{int64(0)}, "variables": int64(2)}
			case "records.certain_possible_conjunctive_answers_maximal_fd_repairs_int":
				in["constraints"] = []any{al.Inputs{"kind": "fd", "lhs": []any{int64(0)}, "relation": int64(0), "rhs": []any{int64(1)}}}
				in["model"] = al.Inputs{"arities": []any{int64(2), int64(1)}, "domain": int64(2), "tuples": []any{al.Inputs{"relation": int64(0), "values": []any{int64(0), int64(0)}}, al.Inputs{"relation": int64(0), "values": []any{int64(0), int64(1)}}, al.Inputs{"relation": int64(0), "values": []any{int64(1), int64(0)}}, al.Inputs{"relation": int64(0), "values": []any{int64(1), int64(1)}}, al.Inputs{"relation": int64(1), "values": []any{int64(0)}}, al.Inputs{"relation": int64(1), "values": []any{int64(1)}}}}
				in["present"] = []any{int64(0), int64(1), int64(2), int64(4)}
				in["query"] = al.Inputs{"atoms": []any{al.Inputs{"args": []any{int64(0), int64(1)}, "relation": int64(0)}}, "head": []any{int64(0)}, "variables": int64(2)}
			case "lsp.decode_saved_content_length_frames":
				in["wire"] = "Content-Length: 66\r\n\r\n{\"jsonrpc\":\"2.0\",\"id\":9223372036854775807,\"result\":\"привет\"}Content-Length: 38\r\n\r\n[{\"jsonrpc\":\"2.0\",\"method\":\"example\"}]"
			case "lsp.encode_saved_content_length_frames":
				in["bodies"] = []any{"{\"jsonrpc\":\"2.0\",\"id\":9223372036854775807,\"result\":\"привет\"}", "[{\"jsonrpc\":\"2.0\",\"method\":\"example\"}]"}
			case "lsp.resolve_saved_line_positions":
				in["encoding"] = "utf16"
				in["positions"] = []any{al.Inputs{"character": int64(0), "line": int64(0)}, al.Inputs{"character": int64(1), "line": int64(0)}, al.Inputs{"character": int64(3), "line": int64(0)}, al.Inputs{"character": int64(0), "line": int64(1)}, al.Inputs{"character": int64(3), "line": int64(2)}}
				in["text"] = "A😀\r\nβx\nend"
			case "lsp.resolve_saved_byte_offsets":
				in["encoding"] = "utf16"
				in["offsets"] = []any{int64(0), int64(1), int64(5), int64(7), int64(14)}
				in["text"] = "A😀\r\nβx\nend"
			case "lsp.replay_saved_versioned_document_changes":
				in["base_sha256"] = "449454ba03ba1ecfb718853267159e3e9c0284ed415e1b2cb7f2fc555c9b20dc"
				in["encoding"] = "utf16"
				in["text"] = "A😀\r\nβx\nend"
				in["updates"] = []any{al.Inputs{"changes": []any{al.Inputs{"range": al.Inputs{"end": al.Inputs{"character": int64(3), "line": int64(0)}, "start": al.Inputs{"character": int64(1), "line": int64(0)}}, "range_length": int64(2), "text": "Ω"}, al.Inputs{"range": al.Inputs{"end": al.Inputs{"character": int64(2), "line": int64(0)}, "start": al.Inputs{"character": int64(2), "line": int64(0)}}, "text": "!"}}, "version": int64(8)}, al.Inputs{"changes": []any{al.Inputs{"range": al.Inputs{"end": al.Inputs{"character": int64(2), "line": int64(1)}, "start": al.Inputs{"character": int64(0), "line": int64(1)}}, "text": "z"}}, "version": int64(10)}}
				in["version"] = int64(7)
			case "lsp.apply_saved_simultaneous_text_edits":
				in["base_sha256"] = "449454ba03ba1ecfb718853267159e3e9c0284ed415e1b2cb7f2fc555c9b20dc"
				in["edits"] = []any{al.Inputs{"range": al.Inputs{"end": al.Inputs{"character": int64(1), "line": int64(1)}, "start": al.Inputs{"character": int64(0), "line": int64(1)}}, "text": "γγ"}, al.Inputs{"range": al.Inputs{"end": al.Inputs{"character": int64(0), "line": int64(0)}, "start": al.Inputs{"character": int64(0), "line": int64(0)}}, "text": "!"}}
				in["encoding"] = "utf16"
				in["text"] = "A😀\r\nβx\nend"
			case "lsp.decode_saved_semantic_token_data":
				in["data"] = []any{int64(0), int64(0), int64(2), int64(0), int64(1), int64(0), int64(2), int64(2), int64(1), int64(0), int64(1), int64(0), int64(1), int64(0), int64(2), int64(0), int64(2), int64(2), int64(0), int64(3)}
				in["encoding"] = "utf16"
				in["legend"] = al.Inputs{"modifiers": []any{"decl", "local"}, "types": []any{"word", "symbol"}}
				in["text"] = "ab😀c\nx yz"
			case "lsp.encode_saved_semantic_token_data":
				in["encoding"] = "utf16"
				in["legend"] = al.Inputs{"modifiers": []any{"decl", "local"}, "types": []any{"word", "symbol"}}
				in["text"] = "ab😀c\nx yz"
				in["tokens"] = []any{al.Inputs{"character": int64(0), "length": int64(2), "line": int64(0), "modifiers": int64(1), "type": int64(0)}, al.Inputs{"character": int64(2), "length": int64(2), "line": int64(0), "modifiers": int64(0), "type": int64(1)}, al.Inputs{"character": int64(0), "length": int64(1), "line": int64(1), "modifiers": int64(2), "type": int64(0)}, al.Inputs{"character": int64(2), "length": int64(2), "line": int64(1), "modifiers": int64(3), "type": int64(0)}}
			case "lsp.apply_saved_semantic_token_delta":
				in["base_sha256"] = "ef9bb557abe9b766778fbbd2ffe0771904da861a9844d09faee6dc822315405c"
				in["data"] = []any{int64(0), int64(0), int64(2), int64(0), int64(1), int64(0), int64(2), int64(2), int64(1), int64(0), int64(1), int64(0), int64(1), int64(0), int64(2), int64(0), int64(2), int64(2), int64(0), int64(3)}
				in["edits"] = []any{al.Inputs{"data": []any{int64(1)}, "delete_count": int64(1), "start": int64(19)}, al.Inputs{"data": []any{int64(1)}, "delete_count": int64(1), "start": int64(3)}}
				in["encoding"] = "utf16"
				in["legend"] = al.Inputs{"modifiers": []any{"decl", "local"}, "types": []any{"word", "symbol"}}
				in["text"] = "ab😀c\nx yz"
			case "lsp.audit_saved_document_symbol_hierarchy":
				in["cursor"] = al.Inputs{"character": int64(2), "line": int64(2)}
				in["encoding"] = "utf16"
				in["symbols"] = []any{al.Inputs{"name": "root", "parent": int64(-1), "range": al.Inputs{"end": al.Inputs{"character": int64(0), "line": int64(3)}, "start": al.Inputs{"character": int64(0), "line": int64(0)}}, "selection_range": al.Inputs{"end": al.Inputs{"character": int64(4), "line": int64(0)}, "start": al.Inputs{"character": int64(0), "line": int64(0)}}}, al.Inputs{"name": "a", "parent": int64(0), "range": al.Inputs{"end": al.Inputs{"character": int64(3), "line": int64(1)}, "start": al.Inputs{"character": int64(2), "line": int64(1)}}, "selection_range": al.Inputs{"end": al.Inputs{"character": int64(3), "line": int64(1)}, "start": al.Inputs{"character": int64(2), "line": int64(1)}}}, al.Inputs{"name": "b", "parent": int64(0), "range": al.Inputs{"end": al.Inputs{"character": int64(3), "line": int64(2)}, "start": al.Inputs{"character": int64(2), "line": int64(2)}}, "selection_range": al.Inputs{"end": al.Inputs{"character": int64(3), "line": int64(2)}, "start": al.Inputs{"character": int64(2), "line": int64(2)}}}}
				in["text"] = "root:\n  a\n  b\n"
			case "lsp.reconcile_saved_diagnostic_ranges":
				in["base_sha256"] = "449454ba03ba1ecfb718853267159e3e9c0284ed415e1b2cb7f2fc555c9b20dc"
				in["diagnostics"] = []any{al.Inputs{"range": al.Inputs{"end": al.Inputs{"character": int64(3), "line": int64(0)}, "start": al.Inputs{"character": int64(1), "line": int64(0)}}}, al.Inputs{"range": al.Inputs{"end": al.Inputs{"character": int64(1), "line": int64(1)}, "start": al.Inputs{"character": int64(0), "line": int64(1)}}}, al.Inputs{"range": al.Inputs{"end": al.Inputs{"character": int64(3), "line": int64(2)}, "start": al.Inputs{"character": int64(0), "line": int64(2)}}}}
				in["edits"] = []any{al.Inputs{"range": al.Inputs{"end": al.Inputs{"character": int64(1), "line": int64(1)}, "start": al.Inputs{"character": int64(0), "line": int64(1)}}, "text": "γγ"}, al.Inputs{"range": al.Inputs{"end": al.Inputs{"character": int64(0), "line": int64(0)}, "start": al.Inputs{"character": int64(0), "line": int64(0)}}, "text": "!"}}
				in["encoding"] = "utf16"
				in["text"] = "A😀\r\nβx\nend"
			case "logic.minimum_cost_finite_semantic_expression_int":
				in["examples"] = []any{al.Inputs{"output": int64(1), "values": []any{int64(0), int64(1)}}, al.Inputs{"output": int64(0), "values": []any{int64(1), int64(2)}}, al.Inputs{"output": int64(2), "values": []any{int64(2), int64(0)}}}
				in["max_nodes"] = int64(4)
				in["model"] = al.Inputs{"inputs": []any{int64(0), int64(0)}, "operators": []any{al.Inputs{"args": []any{int64(0), int64(0)}, "cost": int64(2), "result": int64(0), "table": []any{int64(0), int64(1), int64(2), int64(1), int64(2), int64(0), int64(2), int64(0), int64(1)}}, al.Inputs{"args": []any{int64(0), int64(0)}, "cost": int64(1), "result": int64(0), "table": []any{int64(0), int64(0), int64(0), int64(0), int64(1), int64(2), int64(0), int64(2), int64(1)}}, al.Inputs{"args": []any{int64(0)}, "cost": int64(1), "result": int64(0), "table": []any{int64(1), int64(2), int64(0)}}, al.Inputs{"args": []any{int64(0)}, "cost": int64(1), "result": int64(0), "table": []any{nil, int64(0), int64(1)}}}, "sizes": []any{int64(3)}}
				in["target_type"] = int64(0)
			case "logic.complete_shared_literal_hole_sketch_int":
				in["examples"] = []any{al.Inputs{"output": int64(1), "values": []any{int64(0), int64(1)}}, al.Inputs{"output": int64(2), "values": []any{int64(1), int64(0)}}}
				in["holes"] = []any{al.Inputs{"costs": []any{int64(0), int64(4), int64(2)}, "type": int64(0), "values": []any{int64(0), int64(1), int64(2)}}}
				in["model"] = al.Inputs{"inputs": []any{int64(0), int64(0)}, "operators": []any{al.Inputs{"args": []any{int64(0), int64(0)}, "cost": int64(2), "result": int64(0), "table": []any{int64(0), int64(1), int64(2), int64(1), int64(2), int64(0), int64(2), int64(0), int64(1)}}, al.Inputs{"args": []any{int64(0), int64(0)}, "cost": int64(1), "result": int64(0), "table": []any{int64(0), int64(0), int64(0), int64(0), int64(1), int64(2), int64(0), int64(2), int64(1)}}, al.Inputs{"args": []any{int64(0)}, "cost": int64(1), "result": int64(0), "table": []any{int64(1), int64(2), int64(0)}}, al.Inputs{"args": []any{int64(0)}, "cost": int64(1), "result": int64(0), "table": []any{nil, int64(0), int64(1)}}}, "sizes": []any{int64(3)}}
				in["nodes"] = []any{al.Inputs{"input": int64(0)}, al.Inputs{"hole": int64(0)}, al.Inputs{"args": []any{int64(0), int64(1)}, "op": int64(0)}, al.Inputs{"args": []any{int64(2), int64(1)}, "op": int64(0)}}
			case "logic.minimum_declared_dag_operator_repair_int":
				in["examples"] = []any{al.Inputs{"output": int64(1), "values": []any{int64(0), int64(1)}}, al.Inputs{"output": int64(0), "values": []any{int64(1), int64(2)}}, al.Inputs{"output": int64(2), "values": []any{int64(2), int64(0)}}}
				in["model"] = al.Inputs{"inputs": []any{int64(0), int64(0)}, "operators": []any{al.Inputs{"args": []any{int64(0), int64(0)}, "cost": int64(2), "result": int64(0), "table": []any{int64(0), int64(1), int64(2), int64(1), int64(2), int64(0), int64(2), int64(0), int64(1)}}, al.Inputs{"args": []any{int64(0), int64(0)}, "cost": int64(1), "result": int64(0), "table": []any{int64(0), int64(0), int64(0), int64(0), int64(1), int64(2), int64(0), int64(2), int64(1)}}, al.Inputs{"args": []any{int64(0)}, "cost": int64(1), "result": int64(0), "table": []any{int64(1), int64(2), int64(0)}}, al.Inputs{"args": []any{int64(0)}, "cost": int64(1), "result": int64(0), "table": []any{nil, int64(0), int64(1)}}}, "sizes": []any{int64(3)}}
				in["nodes"] = []any{al.Inputs{"input": int64(0)}, al.Inputs{"input": int64(1)}, al.Inputs{"args": []any{int64(0), int64(1)}, "costs": []any{int64(0), int64(3)}, "ops": []any{int64(1), int64(0)}}}
			case "optimization.minimum_expected_multiclass_query_tree_int":
				in["costs"] = []any{int64(1), int64(2)}
				in["scenarios"] = []any{al.Inputs{"answers": []any{int64(0), int64(1)}, "label": int64(0), "weight": int64(3)}, al.Inputs{"answers": []any{int64(1), int64(1)}, "label": int64(1), "weight": int64(1)}, al.Inputs{"answers": []any{int64(1), int64(2)}, "label": int64(2), "weight": int64(2)}}
			case "logic.enumerate_finite_partial_dag_precondition_int":
				in["allowed"] = []any{int64(0)}
				in["model"] = al.Inputs{"inputs": []any{int64(0), int64(0)}, "operators": []any{al.Inputs{"args": []any{int64(0), int64(0)}, "cost": int64(2), "result": int64(0), "table": []any{int64(0), int64(1), int64(2), int64(1), int64(2), int64(0), int64(2), int64(0), int64(1)}}, al.Inputs{"args": []any{int64(0), int64(0)}, "cost": int64(1), "result": int64(0), "table": []any{int64(0), int64(0), int64(0), int64(0), int64(1), int64(2), int64(0), int64(2), int64(1)}}, al.Inputs{"args": []any{int64(0)}, "cost": int64(1), "result": int64(0), "table": []any{int64(1), int64(2), int64(0)}}, al.Inputs{"args": []any{int64(0)}, "cost": int64(1), "result": int64(0), "table": []any{nil, int64(0), int64(1)}}}, "sizes": []any{int64(3)}}
				in["nodes"] = []any{al.Inputs{"input": int64(0)}, al.Inputs{"args": []any{int64(0)}, "op": int64(3)}}
			case "logic.exact_shared_nondeterministic_dag_outputs_int":
				in["assignments"] = []any{[]any{}}
				in["model"] = al.Inputs{"inputs": []any{}, "operators": []any{al.Inputs{"args": []any{}, "cost": int64(1), "result": int64(0), "table": []any{[]any{int64(0), int64(1)}}}, al.Inputs{"args": []any{int64(0), int64(0)}, "cost": int64(1), "result": int64(0), "table": []any{[]any{int64(0)}, []any{int64(1)}, []any{int64(1)}, []any{int64(0)}}}}, "sizes": []any{int64(2)}}
				in["nodes"] = []any{al.Inputs{"args": []any{}, "op": int64(0)}, al.Inputs{"args": []any{int64(0), int64(0)}, "op": int64(1)}}
			case "optimization.minimum_peak_live_dag_schedule_int":
				in["nodes"] = []any{al.Inputs{"cost": int64(3), "deps": []any{}, "size": int64(2)}, al.Inputs{"cost": int64(1), "deps": []any{}, "size": int64(3)}, al.Inputs{"cost": int64(2), "deps": []any{int64(0), int64(1)}, "size": int64(2)}, al.Inputs{"cost": int64(1), "deps": []any{int64(0)}, "size": int64(1)}, al.Inputs{"cost": int64(1), "deps": []any{int64(2), int64(3)}, "size": int64(2)}}
				in["outputs"] = []any{int64(4)}
			case "optimization.minimum_cost_bounded_dag_recomputation_int":
				in["memory"] = int64(7)
				in["nodes"] = []any{al.Inputs{"cost": int64(3), "deps": []any{}, "size": int64(2)}, al.Inputs{"cost": int64(1), "deps": []any{}, "size": int64(3)}, al.Inputs{"cost": int64(2), "deps": []any{int64(0), int64(1)}, "size": int64(2)}, al.Inputs{"cost": int64(1), "deps": []any{int64(0)}, "size": int64(1)}, al.Inputs{"cost": int64(1), "deps": []any{int64(2), int64(3)}, "size": int64(2)}}
				in["outputs"] = []any{int64(4)}
			case "optimization.minimum_shared_macro_dictionary_parse_cost_int":
				in["macros"] = []any{al.Inputs{"dictionary_cost": int64(1), "tokens": []any{int64(1), int64(2)}, "use_cost": int64(1)}, al.Inputs{"dictionary_cost": int64(2), "tokens": []any{int64(1), int64(2), int64(3)}, "use_cost": int64(1)}}
				in["sequences"] = []any{[]any{int64(1), int64(2), int64(1), int64(2), int64(3)}, []any{int64(1), int64(2), int64(1), int64(2)}}
			case "logic.enumerate_first_order_rewrite_critical_overlaps_int":
				in["rules"] = []any{al.Inputs{"lhs": al.Inputs{"args": []any{al.Inputs{"v": int64(0)}}, "f": int64(1)}, "rhs": al.Inputs{"v": int64(0)}}, al.Inputs{"lhs": al.Inputs{"args": []any{al.Inputs{"args": []any{}, "f": int64(0)}}, "f": int64(1)}, "rhs": al.Inputs{"args": []any{}, "f": int64(2)}}}
			case "logic.explore_bounded_ground_rewrite_graph_int":
				in["node_limit"] = int64(16)
				in["rules"] = []any{al.Inputs{"lhs": al.Inputs{"args": []any{al.Inputs{"v": int64(0)}}, "f": int64(1)}, "rhs": al.Inputs{"v": int64(0)}}, al.Inputs{"lhs": al.Inputs{"args": []any{al.Inputs{"args": []any{}, "f": int64(0)}}, "f": int64(1)}, "rhs": al.Inputs{"args": []any{}, "f": int64(2)}}}
				in["start"] = al.Inputs{"args": []any{al.Inputs{"args": []any{al.Inputs{"args": []any{}, "f": int64(0)}}, "f": int64(1)}}, "f": int64(1)}
				in["state_limit"] = int64(16)
			case "bibliography.audit_declared_identifier_checksums":
				in["identifiers"] = []any{al.Inputs{"kind": "isbn10", "value": "0000000000"}, al.Inputs{"kind": "isbn13", "value": "9780000000002"}, al.Inputs{"kind": "issn", "value": "0000-0000"}, al.Inputs{"kind": "orcid", "value": "0000-0000-0000-0001"}, al.Inputs{"kind": "orcid", "value": "0000-0000-0000-0002"}, al.Inputs{"kind": "isbn10", "value": "bad"}}
			case "bibliography.finite_cited_core_indices_int":
				in["counts"] = []any{int64(6), int64(4), int64(4), int64(1), int64(0)}
			case "bibliography.observed_citation_age_coverage_int":
				in["age_starts"] = []any{int64(0), int64(2), int64(5)}
				in["citations"] = []any{al.Inputs{"cited": "a", "citing": "b"}, al.Inputs{"cited": "b", "citing": "a"}, al.Inputs{"cited": "a", "citing": "d"}, al.Inputs{"cited": "a", "citing": "c"}, al.Inputs{"cited": "a", "citing": "z"}}
				in["cutoff_year"] = int64(2024)
				in["works"] = []any{al.Inputs{"id": "a", "year": int64(2020)}, al.Inputs{"id": "b", "year": int64(2022)}, al.Inputs{"id": "c", "year": nil}, al.Inputs{"id": "d", "year": int64(2026)}}
			case "bibliography.fractional_paper_citation_credit_int":
				in["papers"] = []any{al.Inputs{"authors": []any{"u", "v"}, "citations": int64(5), "id": "x"}, al.Inputs{"authors": []any{"u"}, "citations": int64(2), "id": "y"}, al.Inputs{"authors": []any{"v", "w", "u"}, "citations": int64(7), "id": "z"}}
			case "bibliography.reference_field_year_normalization_int":
				in["reference"] = []any{al.Inputs{"citations": int64(2), "field": "A", "id": "r1", "year": int64(2020)}, al.Inputs{"citations": int64(6), "field": "A", "id": "r2", "year": int64(2020)}, al.Inputs{"citations": int64(0), "field": "B", "id": "r3", "year": int64(2020)}}
				in["targets"] = []any{al.Inputs{"citations": int64(6), "field": "A", "id": "t1", "year": int64(2020)}, al.Inputs{"citations": int64(1), "field": "B", "id": "t2", "year": int64(2020)}, al.Inputs{"citations": int64(7), "field": "C", "id": "t3", "year": int64(2024)}}
			case "bibliography.fractional_cocitation_pair_support":
				in["papers"] = []any{al.Inputs{"id": "p1", "references": []any{"a", "b", "c"}}, al.Inputs{"id": "p2", "references": []any{"b", "c"}}, al.Inputs{"id": "p3", "references": []any{"a"}}, al.Inputs{"id": "p4", "references": []any{}}}
			case "bibliography.inverse_frequency_weighted_coupling":
				in["papers"] = []any{al.Inputs{"id": "p1", "references": []any{"a", "b", "c"}}, al.Inputs{"id": "p2", "references": []any{"b", "c"}}, al.Inputs{"id": "p3", "references": []any{"a"}}, al.Inputs{"id": "p4", "references": []any{}}}
			case "bibliography.classify_declared_citation_author_overlap":
				in["citations"] = []any{al.Inputs{"cited": "b", "citing": "a"}, al.Inputs{"cited": "c", "citing": "b"}, al.Inputs{"cited": "d", "citing": "a"}, al.Inputs{"cited": "unknown", "citing": "a"}}
				in["works"] = []any{al.Inputs{"authors": []any{"u", "v"}, "id": "a"}, al.Inputs{"authors": []any{"u", "w"}, "id": "b"}, al.Inputs{"authors": []any{"z"}, "id": "c"}, al.Inputs{"authors": nil, "id": "d"}}
			case "bibliography.rao_stirling_reference_diversity_int":
				in["categories"] = []any{"a", "b", "c"}
				in["distances"] = []any{[]any{int64(0), int64(2), int64(7)}, []any{int64(2), int64(0), int64(3)}, []any{int64(7), int64(3), int64(0)}}
				in["observations"] = []any{"a", "b", "b", "c"}
			case "bibliography.finite_citation_disruption_contrast_int":
				in["end_year"] = int64(2023)
				in["focal"] = "f"
				in["papers"] = []any{al.Inputs{"id": "f", "references": []any{"r1", "r2"}, "year": int64(2020)}, al.Inputs{"id": "a", "references": []any{"f"}, "year": int64(2021)}, al.Inputs{"id": "b", "references": []any{"r1", "f"}, "year": int64(2022)}, al.Inputs{"id": "c", "references": []any{"r2"}, "year": int64(2023)}, al.Inputs{"id": "d", "references": []any{}, "year": int64(2023)}, al.Inputs{"id": "e", "references": []any{"f"}, "year": int64(2024)}}
			case "bibliography.corrected_review_study_overlap":
				in["reviews"] = []any{al.Inputs{"id": "r1", "studies": []any{"a", "b"}}, al.Inputs{"id": "r2", "studies": []any{"b", "c"}}, al.Inputs{"id": "r3", "studies": nil}, al.Inputs{"id": "r4", "studies": []any{"a"}}}
			case "records.maximal_common_revision_ancestors_int":
				in["heads"] = []any{int64(4), int64(5)}
				in["parents"] = []any{[]any{}, []any{}, []any{int64(0), int64(1)}, []any{int64(0), int64(1)}, []any{int64(2), int64(3)}, []any{int64(2), int64(3)}}
			case "digest.fingerprint_declared_artifact_dependency_graph":
				in["artifacts"] = []any{al.Inputs{"digest": "5feceb66ffc86f38d952786c6d696c79c2dbc239dd4e91b46729d73a27fb57e9", "inputs": []any{}}, al.Inputs{"digest": "6b86b273ff34fce19d6b804eff5a3f5747ada4eaa22f1d49c01e52ddb7875b4b", "inputs": []any{al.Inputs{"artifact": int64(0), "role": "left"}}}, al.Inputs{"digest": "d4735e3a265e16eee03f59718b9b5d03019c07d8b6c51f90da3a666eec13ab35", "inputs": []any{al.Inputs{"artifact": int64(1), "role": "b"}, al.Inputs{"artifact": int64(0), "role": "a"}}}}
			case "records.group_declared_reproducibility_run_receipts":
				in["receipts"] = []any{al.Inputs{"code": "6b86b273ff34fce19d6b804eff5a3f5747ada4eaa22f1d49c01e52ddb7875b4b", "config": "4e07408562bedb8b60ce05c1decfe3ad16b72230967de01f640b7e4729b49fce", "environment": "d4735e3a265e16eee03f59718b9b5d03019c07d8b6c51f90da3a666eec13ab35", "inputs": "4b227777d4dd1fc61c6f884f48641d02b4d121d3fd328cb08b5531fcacdabf8a", "output": "e7f6c011776e8db7cd330b54174fd76f7d0216b612387a5ffcfb81e6f0919683", "seed": "ef2d127de37b942baad06145e54b0c619a1f22327b2ebbcfbec78f5564afe39d"}, al.Inputs{"code": "6b86b273ff34fce19d6b804eff5a3f5747ada4eaa22f1d49c01e52ddb7875b4b", "config": "4e07408562bedb8b60ce05c1decfe3ad16b72230967de01f640b7e4729b49fce", "environment": "d4735e3a265e16eee03f59718b9b5d03019c07d8b6c51f90da3a666eec13ab35", "inputs": "4b227777d4dd1fc61c6f884f48641d02b4d121d3fd328cb08b5531fcacdabf8a", "output": "7902699be42c8a8e46fbbb4501726517e86b22c56a189f7625a6da49081b2451", "seed": "ef2d127de37b942baad06145e54b0c619a1f22327b2ebbcfbec78f5564afe39d"}, al.Inputs{"code": "6b86b273ff34fce19d6b804eff5a3f5747ada4eaa22f1d49c01e52ddb7875b4b", "config": "4e07408562bedb8b60ce05c1decfe3ad16b72230967de01f640b7e4729b49fce", "environment": "d4735e3a265e16eee03f59718b9b5d03019c07d8b6c51f90da3a666eec13ab35", "inputs": "4b227777d4dd1fc61c6f884f48641d02b4d121d3fd328cb08b5531fcacdabf8a", "output": "e7f6c011776e8db7cd330b54174fd76f7d0216b612387a5ffcfb81e6f0919683", "seed": nil}, al.Inputs{"code": "19581e27de7ced00ff1ce50b2047e7a567c76b1cbaebabe5ef03f7c3017bb5b7", "config": "4e07408562bedb8b60ce05c1decfe3ad16b72230967de01f640b7e4729b49fce", "environment": "d4735e3a265e16eee03f59718b9b5d03019c07d8b6c51f90da3a666eec13ab35", "inputs": "4b227777d4dd1fc61c6f884f48641d02b4d121d3fd328cb08b5531fcacdabf8a", "output": "e7f6c011776e8db7cd330b54174fd76f7d0216b612387a5ffcfb81e6f0919683", "seed": "ef2d127de37b942baad06145e54b0c619a1f22327b2ebbcfbec78f5564afe39d"}}
			case "records.audit_paired_step_divergence_frontier_int":
				in["left"] = []any{al.Inputs{"output": "4a44dc15364204a80fe80e9039455cc1608281820fe2b24f1e5233ade6af1dd5", "pin": "5feceb66ffc86f38d952786c6d696c79c2dbc239dd4e91b46729d73a27fb57e9"}, al.Inputs{"output": "4fc82b26aecb47d2868c4efbe3581732a3e7cbcc6c2efb32062c08170a05eeb8", "pin": "6b86b273ff34fce19d6b804eff5a3f5747ada4eaa22f1d49c01e52ddb7875b4b"}, al.Inputs{"output": "6b51d431df5d7f141cbececcf79edf3dd861c3b4069f0b11661a3eefacbba918", "pin": "d4735e3a265e16eee03f59718b9b5d03019c07d8b6c51f90da3a666eec13ab35"}, al.Inputs{"output": "3fdba35f04dc8c462986c992bcf875546257113072a909c162f7e470e581e278", "pin": "4e07408562bedb8b60ce05c1decfe3ad16b72230967de01f640b7e4729b49fce"}}
				in["parents"] = []any{[]any{}, []any{int64(0)}, []any{int64(0)}, []any{int64(1), int64(2)}}
				in["right"] = []any{al.Inputs{"output": "f5ca38f748a1d6eaf726b8a42fb575c3c71f1864a8143301782de13da2d9202b", "pin": "5feceb66ffc86f38d952786c6d696c79c2dbc239dd4e91b46729d73a27fb57e9"}, al.Inputs{"output": "4fc82b26aecb47d2868c4efbe3581732a3e7cbcc6c2efb32062c08170a05eeb8", "pin": "6b86b273ff34fce19d6b804eff5a3f5747ada4eaa22f1d49c01e52ddb7875b4b"}, al.Inputs{"output": "6b51d431df5d7f141cbececcf79edf3dd861c3b4069f0b11661a3eefacbba918", "pin": "785f3ec7eb32f30b90cd0fcf3657d388b5ff4297f2f9716ff66e9b69c05ddd09"}, al.Inputs{"output": nil, "pin": "4e07408562bedb8b60ce05c1decfe3ad16b72230967de01f640b7e4729b49fce"}}
			case "storage.minimum_cost_fault_domain_replica_repair_int":
				in["contents"] = []any{al.Inputs{"required_domains": int64(2), "size": int64(2)}, al.Inputs{"required_domains": int64(2), "size": int64(3)}}
				in["existing"] = []any{al.Inputs{"content": int64(0), "store": int64(0)}, al.Inputs{"content": int64(1), "store": int64(0)}}
				in["stores"] = []any{al.Inputs{"capacity": int64(5), "domain": int64(0), "write_cost": int64(1)}, al.Inputs{"capacity": int64(3), "domain": int64(1), "write_cost": int64(3)}, al.Inputs{"capacity": int64(4), "domain": int64(2), "write_cost": int64(2)}}
			case "storage.minimal_source_loss_reconstruction_cut_sets_int":
				in["recipes"] = []any{[]any{}, []any{}, []any{}, []any{[]any{int64(0), int64(1)}, []any{int64(2)}}, []any{[]any{int64(3)}}}
				in["sources"] = []any{int64(0), int64(1), int64(2)}
				in["target"] = int64(4)
			case "schema.compare_finite_version_migration_path_outputs_int":
				in["edges"] = []any{al.Inputs{"from": int64(0), "map": []any{int64(0), int64(1)}, "to": int64(1)}, al.Inputs{"from": int64(1), "map": []any{int64(1), int64(0)}, "to": int64(3)}, al.Inputs{"from": int64(0), "map": []any{int64(1), int64(0)}, "to": int64(2)}, al.Inputs{"from": int64(2), "map": []any{int64(1), nil}, "to": int64(3)}}
				in["sizes"] = []any{int64(2), int64(2), int64(2), int64(2)}
				in["source"] = int64(0)
				in["target"] = int64(3)
			case "records.evaluate_declared_provenance_polynomial_int":
				in["nodes"] = []any{al.Inputs{"variable": int64(0)}, al.Inputs{"variable": int64(1)}, al.Inputs{"sum": []any{int64(0), int64(1)}}, al.Inputs{"product": []any{int64(2), int64(2)}}, al.Inputs{"sum": []any{int64(3), int64(0)}}}
				in["variables"] = int64(2)
			case "records.audit_cross_split_declared_source_lineage_int":
				in["exempt_sources"] = []any{int64(1)}
				in["left"] = []any{int64(4)}
				in["parents"] = []any{[]any{}, []any{}, []any{int64(0), int64(1)}, []any{int64(0), int64(1)}, []any{int64(2), int64(3)}, []any{int64(2), int64(3)}}
				in["right"] = []any{int64(5)}
			case "digest.verify_saved_merkle_prefix_frontier_consistency":
				in["new_count"] = int64(11)
				in["new_root"] = "65b07199c8192c9a287a06327b03fd799c694b9953aae4fc19c968a1700cf0d5"
				in["old_count"] = int64(5)
				in["old_frontier"] = []any{"9f4a3fc20d4162dc37d4e23d907848731a76043ffff6d69288bf1abfbcff478e", "11e1f558223f4c71b6be1cecfd1f0de87146d2594877c27b29ec519f9040213c"}
				in["old_root"] = "b6748f6ed7a99de7da84fd97e1a3bac6fab8999f4a43695cab9528a2de431147"
				in["suffix"] = []any{"53304f5e3fd4bcd20b39abdef2fe118031cc5ae8217bcea008dea7e27869348a", "f384a00ff1483ad123c05cb5035c9bfa46a2d925548a5fa36acf1776c9b0f448", "083f26cb62e982bf2dee404ad94736c02b0fe4ec2fc3d3281f4c0f410d740462", "5c889ef4c9cafba7f5124ffda20294a2d7b85bddeb60f899a2acd6f7c5e466a3"}
			case "storage.union_artifact_dependency_retention_windows_int":
				in["digests"] = []any{"5feceb66ffc86f38d952786c6d696c79c2dbc239dd4e91b46729d73a27fb57e9", "6b86b273ff34fce19d6b804eff5a3f5747ada4eaa22f1d49c01e52ddb7875b4b", "d4735e3a265e16eee03f59718b9b5d03019c07d8b6c51f90da3a666eec13ab35", "d4735e3a265e16eee03f59718b9b5d03019c07d8b6c51f90da3a666eec13ab35", "4b227777d4dd1fc61c6f884f48641d02b4d121d3fd328cb08b5531fcacdabf8a", "ef2d127de37b942baad06145e54b0c619a1f22327b2ebbcfbec78f5564afe39d"}
				in["parents"] = []any{[]any{}, []any{}, []any{int64(0), int64(1)}, []any{int64(0), int64(1)}, []any{int64(2), int64(3)}, []any{int64(2), int64(3)}}
				in["roots"] = []any{al.Inputs{"end": int64(10), "node": int64(4), "start": int64(-5)}, al.Inputs{"end": int64(20), "node": int64(5), "start": int64(10)}, al.Inputs{"end": int64(40), "node": int64(0), "start": int64(30)}}
			case "privacy.audit_distinct_class_diversity_int":
				in["histograms"] = []any{[]any{int64(1), int64(0), int64(0)}, []any{int64(1), int64(1), int64(0)}, []any{int64(1), int64(1), int64(2)}}
				in["minimum_distinct"] = int64(2)
			case "privacy.audit_ordered_class_closeness_int":
				in["histograms"] = []any{[]any{int64(1), int64(0), int64(0)}, []any{int64(1), int64(1), int64(0)}, []any{int64(1), int64(1), int64(2)}}
				in["positions"] = []any{int64(0), int64(2), int64(5)}
				in["maximum_distance"] = al.Inputs{"numerator": int64(2), "denominator": int64(1)}
			case "privacy.minimum_cost_global_generalization_int":
				in["rows"] = []any{[]any{int64(0), int64(0)}, []any{int64(1), int64(0)}, []any{int64(2), int64(1)}, []any{int64(2), int64(1)}}
				in["hierarchies"] = []any{[]any{[]any{int64(0), int64(1), int64(2)}, []any{int64(0), int64(0), int64(1)}, []any{int64(0), int64(0), int64(0)}}, []any{[]any{int64(0), int64(1)}, []any{int64(0), int64(0)}}}
				in["level_costs"] = []any{[]any{int64(0), int64(1), int64(4)}, []any{int64(0), int64(2)}}
				in["minimum_size"] = int64(2)
			case "privacy.partition_numeric_minimum_group_int":
				in["rows"] = []any{[]any{int64(-5), int64(0)}, []any{int64(-4), int64(2)}, []any{int64(0), int64(3)}, []any{int64(1), int64(4)}, []any{int64(9), int64(10)}, []any{int64(10), int64(10)}}
				in["minimum_size"] = int64(2)
			case "privacy.finite_vector_query_sensitivity_int":
				in["outputs"] = []any{[]any{int64(0), int64(1)}, []any{int64(2), int64(-1)}, []any{int64(3), int64(5)}}
				in["adjacency"] = []any{al.Inputs{"left": int64(0), "right": int64(1)}, al.Inputs{"left": int64(1), "right": int64(2)}}
			case "privacy.finite_channel_maximum_likelihood_ratio_int":
				in["weights"] = []any{[]any{int64(3), int64(1), int64(0)}, []any{int64(1), int64(2), int64(1)}, []any{int64(0), int64(1), int64(3)}}
				in["adjacency"] = []any{al.Inputs{"left": int64(0), "right": int64(1)}, al.Inputs{"left": int64(1), "right": int64(2)}}
			case "privacy.finite_channel_hockey_stick_delta_int":
				in["weights"] = []any{[]any{int64(3), int64(1), int64(0)}, []any{int64(1), int64(2), int64(1)}, []any{int64(0), int64(1), int64(3)}}
				in["adjacency"] = []any{al.Inputs{"left": int64(0), "right": int64(1)}, al.Inputs{"left": int64(1), "right": int64(2)}}
				in["multiplier"] = al.Inputs{"numerator": int64(2), "denominator": int64(1)}
			case "privacy.independent_product_channel_delta_int":
				in["channels"] = []any{[]any{[]any{int64(3), int64(1), int64(0)}, []any{int64(1), int64(2), int64(1)}, []any{int64(0), int64(1), int64(3)}}, []any{[]any{int64(1), int64(2)}, []any{int64(2), int64(1)}, []any{int64(1), int64(1)}}}
				in["adjacency"] = []any{al.Inputs{"left": int64(0), "right": int64(1)}, al.Inputs{"left": int64(1), "right": int64(2)}}
				in["multiplier"] = al.Inputs{"numerator": int64(2), "denominator": int64(1)}
			case "privacy.finite_two_row_ratio_distribution_int":
				in["left"] = []any{int64(3), int64(1), int64(0)}
				in["right"] = []any{int64(1), int64(2), int64(1)}
			case "privacy.finite_channel_bayes_vulnerability_int":
				in["weights"] = []any{[]any{int64(3), int64(1), int64(0)}, []any{int64(1), int64(2), int64(1)}, []any{int64(0), int64(1), int64(3)}}
				in["prior_weights"] = []any{int64(2), int64(1), int64(1)}
			case "records.query_ordered_slop_phrase_alignments_int":
				in["documents"] = []any{al.Inputs{"id": "A", "tokens": []any{"alpha", "x", "beta", "beta", "gamma"}}, al.Inputs{"id": "B", "tokens": []any{"alpha", "beta", "gamma"}}, al.Inputs{"id": "C", "tokens": []any{"beta", "gamma", "delta"}}, al.Inputs{"id": "D", "tokens": []any{}}}
				in["query"] = []any{"alpha", "beta", "gamma"}
				in["max_slop"] = int64(2)
			case "records.align_weighted_ordered_query_units_int":
				in["documents"] = []any{al.Inputs{"id": "A", "tokens": []any{"alpha", "x", "beta", "beta", "gamma"}}, al.Inputs{"id": "B", "tokens": []any{"alpha", "beta", "gamma"}}, al.Inputs{"id": "C", "tokens": []any{"beta", "gamma", "delta"}}, al.Inputs{"id": "D", "tokens": []any{}}}
				in["units"] = []any{al.Inputs{"alternatives": []any{"alpha"}, "required": true, "weight": int64(2)}, al.Inputs{"alternatives": []any{"x", "beta"}, "required": false, "weight": int64(3)}, al.Inputs{"alternatives": []any{"gamma"}, "required": true, "weight": int64(1)}}
				in["max_span"] = int64(4)
			case "records.evaluate_partial_boolean_term_query":
				in["documents"] = []any{al.Inputs{"id": "A", "present": []any{"a"}, "absent": []any{"b"}}, al.Inputs{"id": "B", "present": []any{"b"}, "absent": []any{}}, al.Inputs{"id": "C", "present": []any{}, "absent": []any{"a"}}}
				in["query"] = al.Inputs{"op": "and", "args": []any{al.Inputs{"term": "a"}, al.Inputs{"op": "not", "args": []any{al.Inputs{"term": "b"}}}}}
			case "records.rank_bm25f_explicit_field_idf_int":
				in["documents"] = []any{al.Inputs{"id": "A", "fields": al.Inputs{"title": []any{"alpha"}, "body": []any{"alpha", "beta", "beta"}}}, al.Inputs{"id": "B", "fields": al.Inputs{"title": []any{"beta"}, "body": []any{"alpha"}}}, al.Inputs{"id": "C", "fields": al.Inputs{"title": []any{}, "body": []any{}}}}
				in["fields"] = []any{al.Inputs{"field": "title", "weight_num": int64(2), "weight_den": int64(1), "b_num": int64(1), "b_den": int64(2)}, al.Inputs{"field": "body", "weight_num": int64(1), "weight_den": int64(1), "b_num": int64(1), "b_den": int64(2)}}
				in["weights"] = []any{al.Inputs{"term": "alpha", "numerator": int64(1), "denominator": int64(1)}, al.Inputs{"term": "beta", "numerator": int64(2), "denominator": int64(1)}}
				in["k1_num"] = int64(1)
				in["k1_den"] = int64(1)
			case "records.rank_dirichlet_query_likelihood_int":
				in["documents"] = []any{al.Inputs{"id": "A", "tokens": []any{"alpha", "x", "beta", "beta", "gamma"}}, al.Inputs{"id": "B", "tokens": []any{"alpha", "beta", "gamma"}}, al.Inputs{"id": "C", "tokens": []any{"beta", "gamma", "delta"}}, al.Inputs{"id": "D", "tokens": []any{}}}
				in["query"] = []any{"alpha", "beta", "beta"}
				in["mu"] = int64(3)
			case "records.rerank_maximal_marginal_relevance_int":
				in["documents"] = []any{al.Inputs{"id": "A", "tokens": []any{"alpha", "x", "beta", "beta", "gamma"}}, al.Inputs{"id": "B", "tokens": []any{"alpha", "beta", "gamma"}}, al.Inputs{"id": "C", "tokens": []any{"beta", "gamma", "delta"}}, al.Inputs{"id": "D", "tokens": []any{}}}
				in["relevance"] = []any{al.Inputs{"id": "A", "numerator": int64(9), "denominator": int64(10)}, al.Inputs{"id": "B", "numerator": int64(8), "denominator": int64(10)}, al.Inputs{"id": "C", "numerator": int64(7), "denominator": int64(10)}, al.Inputs{"id": "D", "numerator": int64(1), "denominator": int64(10)}}
				in["lambda_num"] = int64(1)
				in["lambda_den"] = int64(2)
				in["count"] = int64(3)
			case "records.cluster_document_shingles_complete_link_int":
				in["documents"] = []any{al.Inputs{"id": "A", "tokens": []any{"alpha", "x", "beta", "beta", "gamma"}}, al.Inputs{"id": "B", "tokens": []any{"alpha", "beta", "gamma"}}, al.Inputs{"id": "C", "tokens": []any{"beta", "gamma", "delta"}}, al.Inputs{"id": "D", "tokens": []any{}}}
				in["shingle_size"] = int64(1)
				in["threshold_num"] = int64(1)
				in["threshold_den"] = int64(2)
			case "text.audit_all_optimal_token_lcs_alignment_support":
				in["left"] = []any{"a", "a", "b"}
				in["right"] = []any{"a", "b"}
			case "records.find_shortest_corpus_unique_token_anchors":
				in["documents"] = []any{al.Inputs{"id": "A", "tokens": []any{"alpha", "x", "beta", "beta", "gamma"}}, al.Inputs{"id": "B", "tokens": []any{"alpha", "beta", "gamma"}}, al.Inputs{"id": "C", "tokens": []any{"beta", "gamma", "delta"}}, al.Inputs{"id": "D", "tokens": []any{}}}
				in["max_length"] = int64(3)
			case "records.optimal_weighted_bipartite_link_support_int":
				in["left_count"] = int64(3)
				in["right_count"] = int64(2)
				in["edges"] = []any{al.Inputs{"left": int64(0), "right": int64(0), "weight": int64(4)}, al.Inputs{"left": int64(0), "right": int64(1), "weight": int64(4)}, al.Inputs{"left": int64(1), "right": int64(0), "weight": int64(4)}, al.Inputs{"left": int64(1), "right": int64(1), "weight": int64(4)}, al.Inputs{"left": int64(2), "right": int64(1), "weight": int64(0)}}
			case "records.maximum_weight_multisource_identity_partition_int":
				in["sources"] = []any{"a", "b", "c", "a"}
				in["pairs"] = []any{al.Inputs{"left": int64(0), "right": int64(1), "weight": int64(4)}, al.Inputs{"left": int64(1), "right": int64(2), "weight": int64(3)}, al.Inputs{"left": int64(0), "right": int64(2), "weight": int64(-2)}, al.Inputs{"left": int64(1), "right": int64(3), "weight": int64(4)}}
				in["cannot_link"] = []any{al.Inputs{"left": int64(2), "right": int64(3)}}
			case "records.minimum_weight_identity_constraint_deletion_int":
				in["node_count"] = int64(3)
				in["evidence"] = []any{al.Inputs{"left": int64(0), "right": int64(1), "same": true, "cost": int64(3)}, al.Inputs{"left": int64(1), "right": int64(2), "same": true, "cost": int64(2)}, al.Inputs{"left": int64(0), "right": int64(2), "same": false, "cost": int64(4)}}
			case "records.minimum_cost_temporal_track_cover_int":
				in["nodes"] = []any{al.Inputs{"tick": int64(1), "start_cost": int64(4), "end_cost": int64(3)}, al.Inputs{"tick": int64(2), "start_cost": int64(4), "end_cost": int64(3)}, al.Inputs{"tick": int64(2), "start_cost": int64(4), "end_cost": int64(3)}, al.Inputs{"tick": int64(3), "start_cost": int64(4), "end_cost": int64(3)}}
				in["links"] = []any{al.Inputs{"left": int64(0), "right": int64(1), "weight": int64(1)}, al.Inputs{"left": int64(0), "right": int64(2), "weight": int64(1)}, al.Inputs{"left": int64(1), "right": int64(3), "weight": int64(2)}, al.Inputs{"left": int64(2), "right": int64(3), "weight": int64(1)}}
			case "records.audit_labeled_blocking_pass_coverage":
				in["truth"] = []any{al.Inputs{"left": int64(0), "right": int64(0)}, al.Inputs{"left": int64(1), "right": int64(2)}}
				in["passes"] = []any{[]any{al.Inputs{"left": int64(0), "right": int64(0)}, al.Inputs{"left": int64(0), "right": int64(1)}}, []any{al.Inputs{"left": int64(0), "right": int64(0)}, al.Inputs{"left": int64(1), "right": int64(2)}}}
				in["left_count"] = int64(3)
				in["right_count"] = int64(3)
			case "metrics.discrete_unknown_state_transition_bounds_int":
				in["states"] = []any{int64(0), nil, nil, int64(1), nil, int64(0)}
			case "metrics.transition_budget_held_presence_duration_bounds_int":
				in["ticks"] = []any{int64(0), int64(2), int64(5), int64(7)}
				in["states"] = []any{int64(0), nil, int64(1), nil}
				in["end"] = int64(10)
				in["budget"] = int64(2)
			case "metrics.matched_comparable_bilateral_price_indices_int":
				in["before"] = []any{al.Inputs{"id": "a", "tick": int64(1), "currency": "RUB", "unit": "m", "price": int64(10), "quantity": int64(2)}, al.Inputs{"id": "b", "tick": int64(1), "currency": "RUB", "unit": "unit", "price": int64(5), "quantity": int64(4)}, al.Inputs{"id": "c", "tick": int64(1), "currency": "RUB", "unit": "m", "price": int64(7), "quantity": int64(1)}, al.Inputs{"id": "d", "tick": int64(1), "currency": "USD", "unit": "m", "price": int64(3), "quantity": int64(1)}}
				in["after"] = []any{al.Inputs{"id": "a", "tick": int64(2), "currency": "RUB", "unit": "m", "price": int64(12), "quantity": int64(3)}, al.Inputs{"id": "b", "tick": int64(2), "currency": "RUB", "unit": "unit", "price": int64(7), "quantity": int64(2)}, al.Inputs{"id": "d", "tick": int64(2), "currency": "USD", "unit": "kg", "price": int64(4), "quantity": int64(1)}, al.Inputs{"id": "e", "tick": int64(2), "currency": "RUB", "unit": "m", "price": int64(9), "quantity": int64(1)}}
				in["before_tick"] = int64(1)
				in["after_tick"] = int64(2)
			case "metrics.partial_label_rand_agreement_bounds_int":
				in["predicted"] = []any{"a", "a", "b", "c"}
				in["known"] = []any{"x", nil, "y", nil}
			case "records.maximum_budgeted_source_family_evidence_coverage_int":
				in["candidates"] = []any{al.Inputs{"family": "a", "fields": []any{"x", "y"}, "cost": int64(2)}, al.Inputs{"family": "a", "fields": []any{"x"}, "cost": int64(1)}, al.Inputs{"family": "b", "fields": []any{"x"}, "cost": int64(2)}, al.Inputs{"family": "c", "fields": []any{"y"}, "cost": int64(3)}}
				in["requirements"] = []any{al.Inputs{"field": "x", "weight": int64(5), "min_families": int64(2)}, al.Inputs{"field": "y", "weight": int64(2), "min_families": int64(1)}}
				in["budget"] = int64(4)
			case "metrics.finite_capture_overlap_population_compatibility_int":
				in["first"] = int64(5)
				in["second"] = int64(6)
				in["overlap"] = int64(3)
				in["maximum_population"] = int64(30)
				in["alpha_numerator"] = int64(1)
				in["alpha_denominator"] = int64(10)
			case "api.encode_declared_structured_query":
				in["rules"] = []any{al.Inputs{"explode": true, "fields": al.Inputs{}, "item": "int64", "kind": "array", "name": "ids", "required": true, "style": "form"}, al.Inputs{"explode": true, "fields": al.Inputs{"active": "bool", "tag": "string"}, "item": "", "kind": "object", "name": "filter", "required": true, "style": "deepObject"}, al.Inputs{"explode": false, "fields": al.Inputs{}, "item": "string", "kind": "array", "name": "sort", "required": false, "style": "pipeDelimited"}, al.Inputs{"explode": false, "fields": al.Inputs{}, "item": "string", "kind": "scalar", "name": "note", "required": false, "style": "form"}}
				in["values"] = al.Inputs{"filter": al.Inputs{"active": false, "tag": "a&b, c"}, "ids": []any{int64(-9223372036854775808), int64(9223372036854775807)}, "note": "", "sort": []any{"x,y", "space ok"}}
			case "api.bind_declared_structured_query":
				in["rules"] = []any{al.Inputs{"explode": true, "fields": al.Inputs{}, "item": "int64", "kind": "array", "name": "ids", "required": true, "style": "form"}, al.Inputs{"explode": true, "fields": al.Inputs{"active": "bool", "tag": "string"}, "item": "", "kind": "object", "name": "filter", "required": true, "style": "deepObject"}, al.Inputs{"explode": false, "fields": al.Inputs{}, "item": "string", "kind": "array", "name": "sort", "required": false, "style": "pipeDelimited"}, al.Inputs{"explode": false, "fields": al.Inputs{}, "item": "string", "kind": "scalar", "name": "note", "required": false, "style": "form"}}
				in["wire"] = "ids=-9223372036854775808&ids=9223372036854775807&filter%5Bactive%5D=false&filter%5Btag%5D=a%26b%2C%20c&sort=x%2Cy%7Cspace%20ok&note="
			case "api.encode_declared_structured_path_segment":
				in["input"] = al.Inputs{"value": []any{"north east", "x,y"}}
				in["rule"] = al.Inputs{"explode": true, "fields": al.Inputs{}, "item": "string", "kind": "array", "name": "places", "required": true, "style": "label"}
			case "api.bind_declared_structured_path_segment":
				in["rule"] = al.Inputs{"explode": true, "fields": al.Inputs{"flag": "bool", "num": "int64"}, "item": "", "kind": "object", "name": "params", "required": true, "style": "matrix"}
				in["wire"] = ";flag=false;num=-7"
			case "api.encode_declared_simple_header_collection":
				in["input"] = al.Inputs{"value": al.Inputs{"active": false, "n": int64(-8)}}
				in["rule"] = al.Inputs{"explode": true, "fields": al.Inputs{"active": "bool", "n": "int64"}, "item": "", "kind": "object", "name": "h", "required": true, "style": "simple"}
			case "api.bind_declared_simple_header_collection":
				in["rule"] = al.Inputs{"explode": true, "fields": al.Inputs{"active": "bool", "n": "int64"}, "item": "", "kind": "object", "name": "h", "required": true, "style": "simple"}
				in["wire"] = "active=false,n=-8"
			case "api.audit_declared_query_name_collisions":
				in["rules"] = []any{al.Inputs{"explode": true, "fields": al.Inputs{"id": "string", "tag": "string"}, "item": "", "kind": "object", "name": "filter", "required": true, "style": "form"}, al.Inputs{"explode": true, "fields": al.Inputs{}, "item": "int64", "kind": "array", "name": "id", "required": true, "style": "form"}}
			case "api.evaluate_saved_link_runtime_expression":
				in["exchange"] = al.Inputs{"request": al.Inputs{"body": nil, "header": al.Inputs{"x-demo": "hello"}, "method": "GET", "path": al.Inputs{"id": int64(7)}, "query": al.Inputs{"page": int64(1)}}, "response": al.Inputs{"body": al.Inputs{"data": []any{al.Inputs{"x": nil}}}, "header": al.Inputs{}, "status": int64(200)}}
				in["expression"] = "$response.body#/data/0/x"
			case "api.compare_declared_structured_parameter_wire_contracts":
				in["after"] = []any{al.Inputs{"explode": false, "fields": al.Inputs{}, "item": "int64", "kind": "array", "name": "ids", "required": false, "style": "form"}}
				in["before"] = []any{al.Inputs{"explode": true, "fields": al.Inputs{}, "item": "int64", "kind": "array", "name": "ids", "required": false, "style": "form"}}
				in["witnesses"] = []any{al.Inputs{"ids": []any{int64(1)}}, al.Inputs{"ids": []any{int64(1), int64(2)}}, al.Inputs{}, al.Inputs{"ids": nil}}
			case "api.coerce_declared_graphql_input_values":
				in["schema"] = al.Inputs{"fields": al.Inputs{"explicit": al.Inputs{"type": al.Inputs{"kind": "scalar", "nullable": true, "scalar": "String"}}, "id": al.Inputs{"type": al.Inputs{"kind": "scalar", "nullable": false, "scalar": "ID"}}, "items": al.Inputs{"type": al.Inputs{"element": al.Inputs{"kind": "scalar", "nullable": false, "scalar": "Int"}, "kind": "list", "nullable": false}}, "mode": al.Inputs{"default": "fast", "type": al.Inputs{"kind": "enum", "nullable": false, "values": []any{"fast", "slow"}}}, "optional": al.Inputs{"type": al.Inputs{"kind": "scalar", "nullable": true, "scalar": "String"}}}, "kind": "object", "nullable": false}
				in["values"] = al.Inputs{"explicit": nil, "id": int64(42), "items": int64(7)}
			case "api.audit_declared_graphql_null_propagation":
				in["declarations"] = []any{al.Inputs{"nullable": true, "path": []any{}}, al.Inputs{"nullable": true, "path": []any{"data"}}, al.Inputs{"nullable": false, "path": []any{"data", "items"}}, al.Inputs{"nullable": false, "path": []any{"data", "items", int64(0)}}, al.Inputs{"nullable": false, "path": []any{"data", "items", int64(0), "name"}}, al.Inputs{"nullable": true, "path": []any{"other"}}}
				in["envelope"] = al.Inputs{"data": al.Inputs{"data": nil, "other": "unexpected"}}
				in["error_paths"] = []any{[]any{"data", "items", int64(0), "name"}, []any{"other"}}
			case "metrics.bounded_outcome_manski_ate_bounds_int":
				in["rows"] = []any{al.Inputs{"treated": int64(1), "outcome": int64(7)}, al.Inputs{"treated": int64(0), "outcome": int64(3)}, al.Inputs{"treated": int64(1), "outcome": nil}}
				in["lower"] = int64(0)
				in["upper"] = int64(10)
			case "metrics.lee_monotone_selection_trim_bounds_int":
				in["treated_selected"] = []any{int64(1), int64(4), int64(8)}
				in["control_selected"] = []any{int64(2), int64(5)}
				in["treated_total"] = int64(4)
				in["control_total"] = int64(3)
			case "causal.binary_iv_response_type_ate_bounds_int":
				in["table"] = []any{[]any{int64(2), int64(1), int64(0), int64(1)}, []any{int64(1), int64(0), int64(1), int64(2)}}
			case "causal.monotone_binary_iv_principal_strata_int":
				in["table"] = []any{[]any{int64(2), int64(1), int64(0), int64(1)}, []any{int64(1), int64(0), int64(1), int64(2)}}
			case "causal.declared_mediation_g_formula_contrasts_int":
				in["mediator_control"] = []any{int64(3), int64(1)}
				in["mediator_treated"] = []any{int64(1), int64(3)}
				in["outcome_control"] = []any{int64(2), int64(4)}
				in["outcome_treated"] = []any{int64(4), int64(8)}
				in["scale"] = int64(4)
			case "metrics.staggered_group_time_did_not_yet_controls_int":
				in["units"] = []any{al.Inputs{"adopt": int64(1), "outcomes": []any{int64(1), int64(3), int64(4), int64(5)}}, al.Inputs{"adopt": int64(2), "outcomes": []any{int64(2), int64(3), int64(6), int64(7)}}, al.Inputs{"adopt": nil, "outcomes": []any{int64(0), int64(1), int64(2), nil}}}
			case "metrics.supplied_propensity_overlap_balance_int":
				in["rows"] = []any{al.Inputs{"treated": int64(0), "propensity": int64(1), "covariates": []any{int64(1), int64(2)}}, al.Inputs{"treated": int64(1), "propensity": int64(2), "covariates": []any{int64(3), int64(5)}}, al.Inputs{"treated": int64(0), "propensity": int64(3), "covariates": []any{int64(2), int64(4)}}}
				in["scale"] = int64(4)
			case "metrics.binary_potential_outcome_benefit_harm_bounds_int":
				in["control_probability"] = int64(2)
				in["treated_probability"] = int64(3)
				in["scale"] = int64(5)
			case "metrics.finite_anderson_rubin_assignment_inversion_int":
				in["outcomes"] = []any{int64(1), int64(3), int64(6), int64(8)}
				in["received"] = []any{int64(0), int64(1), int64(0), int64(1)}
				in["observed"] = []any{int64(0), int64(0), int64(1), int64(1)}
				in["assignments"] = []any{[]any{int64(0), int64(0), int64(1), int64(1)}, []any{int64(0), int64(1), int64(0), int64(1)}, []any{int64(0), int64(1), int64(1), int64(0)}, []any{int64(1), int64(0), int64(0), int64(1)}, []any{int64(1), int64(0), int64(1), int64(0)}, []any{int64(1), int64(1), int64(0), int64(0)}}
				in["effects"] = []any{int64(-1), int64(0), int64(1), int64(2)}
				in["alpha_numerator"] = int64(1)
				in["alpha_denominator"] = int64(3)
			case "metrics.supplied_placebo_pre_post_squared_error_rank_int":
				in["units"] = []any{al.Inputs{"pre_errors": []any{int64(1), int64(2)}, "post_errors": []any{int64(2), int64(3)}}, al.Inputs{"pre_errors": []any{int64(1), int64(1)}, "post_errors": []any{int64(3), int64(3)}}, al.Inputs{"pre_errors": []any{int64(0), int64(0)}, "post_errors": []any{int64(1), int64(2)}}}
				in["target"] = int64(0)
			case "metrics.additive_binary_confounding_bias_interval_int":
				in["observed_difference"] = int64(5)
				in["treated_prevalence"] = []any{int64(1), int64(3)}
				in["control_prevalence"] = []any{int64(2), int64(4)}
				in["confounder_effect"] = []any{int64(-2), int64(6)}
				in["scale"] = int64(5)
			case "metrics.fixed_order_statistic_tolerance_content_mass_int":
				in["samples"] = []any{int64(8), int64(2), int64(5), int64(1), int64(9), int64(3)}
				in["lower_rank"] = int64(1)
				in["upper_rank"] = int64(5)
				in["content_numerator"] = int64(2)
				in["content_denominator"] = int64(3)
			case "math.monotone_lipschitz_interval_calibration_envelope_int":
				in["knots"] = []any{al.Inputs{"x": int64(0), "lower": int64(0), "upper": int64(1)}, al.Inputs{"x": int64(2), "lower": int64(2), "upper": int64(3)}}
				in["queries"] = []any{int64(0), int64(1), int64(2), int64(3)}
				in["slope_numerator"] = int64(1)
				in["slope_denominator"] = int64(1)
			case "metrics.three_cornered_hat_variance_int":
				in["series"] = []any{[]any{int64(2), int64(4), int64(1), int64(5)}, []any{int64(3), int64(3), int64(2), int64(4)}, []any{int64(1), int64(1), int64(3), int64(3)}}
			case "metrics.nonnegative_pair_noise_variance_projection_int":
				in["instruments"] = int64(3)
				in["pairs"] = []any{al.Inputs{"left": int64(0), "right": int64(1), "variance": int64(2)}, al.Inputs{"left": int64(0), "right": int64(2), "variance": int64(3)}, al.Inputs{"left": int64(1), "right": int64(2), "variance": int64(8)}}
			case "metrics.pooled_covariance_determinant_power_ratio_int":
				in["groups"] = []any{[]any{[]any{int64(0), int64(0)}, []any{int64(2), int64(0)}, []any{int64(0), int64(2)}}, []any{[]any{int64(0), int64(0)}, []any{int64(3), int64(0)}, []any{int64(0), int64(3)}, []any{int64(2), int64(2)}}}
			case "metrics.delete_k_multivariate_prediction_envelope_int":
				in["matrix"] = []any{[]any{int64(1), int64(0)}, []any{int64(1), int64(1)}, []any{int64(1), int64(2)}, []any{int64(1), int64(3)}, []any{int64(1), int64(4)}}
				in["response"] = []any{int64(0), int64(3), int64(3), int64(6), int64(7)}
				in["queries"] = []any{[]any{int64(1), int64(2)}, []any{int64(1), int64(5)}}
				in["delete_count"] = int64(2)
			case "metrics.affine_interval_calibration_region_int":
				in["observations"] = []any{al.Inputs{"reference": int64(0), "lower": int64(0), "upper": int64(2)}, al.Inputs{"reference": int64(2), "lower": int64(3), "upper": int64(5)}}
				in["slope_bounds"] = []any{int64(0), int64(4)}
				in["intercept_bounds"] = []any{int64(-1), int64(3)}
			case "metrics.three_binary_tests_declared_latent_class_witness_int":
				in["counts"] = []any{int64(3), int64(1), int64(1), int64(3), int64(3), int64(0), int64(1), int64(0)}
				in["prevalence_numerator"] = int64(1)
				in["prevalence_denominator"] = int64(3)
			case "metrics.finite_paired_vs_product_simulation_variance_int":
				in["rows"] = []any{al.Inputs{"left": int64(1), "right": int64(3), "weight": int64(2)}, al.Inputs{"left": int64(3), "right": int64(2), "weight": int64(1)}, al.Inputs{"left": int64(5), "right": int64(7), "weight": int64(3)}}
			case "metrics.stratified_simulation_cdf_discrepancy_int":
				in["strata"] = []any{al.Inputs{"observed": []any{int64(0), int64(1)}, "simulated": []any{int64(3), int64(4)}}, al.Inputs{"observed": []any{int64(3), int64(4)}, "simulated": []any{int64(0), int64(1)}}}
			case "metrics.interval_weight_normalized_mean_sharp_bounds_int":
				in["rows"] = []any{al.Inputs{"value": int64(0), "lower_weight": int64(0), "upper_weight": int64(2)}, al.Inputs{"value": int64(3), "lower_weight": int64(1), "upper_weight": int64(2)}, al.Inputs{"value": int64(5), "lower_weight": int64(0), "upper_weight": int64(1)}}
			case "quality.aggregate_complete_ohlc_intervals_int":
				in["rows"] = []any{al.Inputs{"start": int64(0), "end": int64(1), "open": int64(4), "high": int64(6), "low": int64(3), "close": int64(5)}, al.Inputs{"start": int64(1), "end": int64(2), "open": int64(5), "high": int64(7), "low": int64(4), "close": int64(6)}, al.Inputs{"start": int64(3), "end": int64(4), "open": int64(6), "high": int64(8), "low": int64(5), "close": int64(7)}}
				in["start"] = int64(0)
				in["end"] = int64(4)
				in["step"] = int64(1)
				in["width"] = int64(2)
			case "metrics.ohlc_extremum_order_drawdown_envelope_int":
				in["bars"] = []any{al.Inputs{"open": int64(5), "high": int64(9), "low": int64(2), "close": int64(6)}, al.Inputs{"open": int64(6), "high": int64(10), "low": int64(4), "close": int64(8)}}
			case "metrics.interval_average_inverse_concurrency_int":
				in["intervals"] = []any{al.Inputs{"start": int64(0), "end": int64(4)}, al.Inputs{"start": int64(2), "end": int64(6)}, al.Inputs{"start": int64(3), "end": int64(5)}}
			case "research.combinatorial_purged_group_fold_plan_int":
				in["rows"] = []any{al.Inputs{"group": int64(0), "start": int64(0), "end": int64(2)}, al.Inputs{"group": int64(1), "start": int64(2), "end": int64(4)}, al.Inputs{"group": int64(2), "start": int64(5), "end": int64(7)}, al.Inputs{"group": int64(2), "start": int64(8), "end": int64(9)}}
				in["groups"] = int64(3)
				in["test_groups"] = int64(1)
				in["embargo"] = int64(1)
			case "metrics.finite_moving_block_mean_distribution_int":
				in["samples"] = []any{int64(1), int64(2), int64(4), int64(8)}
				in["width"] = int64(2)
				in["blocks"] = int64(2)
			case "metrics.bartlett_hac_mean_variance_int":
				in["samples"] = []any{int64(1), int64(3), int64(-2), int64(4)}
				in["lag"] = int64(2)
			case "metrics.block_sign_flip_absolute_sum_exact_int":
				in["blocks"] = []any{[]any{int64(1), int64(2)}, []any{int64(-1)}, []any{int64(2), int64(-1)}}
			case "metrics.binary_likelihood_ratio_capital_path_int":
				in["outcomes"] = []any{int64(1), int64(0), int64(1), int64(1)}
				in["null_probability"] = int64(2)
				in["alternative_probability"] = int64(3)
				in["scale"] = int64(4)
			case "metrics.optimal_convex_two_prediction_squared_mix_int":
				in["rows"] = []any{al.Inputs{"actual": int64(3), "left": int64(4), "right": int64(0)}, al.Inputs{"actual": int64(4), "left": int64(6), "right": int64(2)}}
			case "metrics.binary_discrete_threshold_loss_dominance_int":
				in["rows"] = []any{al.Inputs{"actual": int64(0), "left": int64(1), "right": int64(3)}, al.Inputs{"actual": int64(1), "left": int64(3), "right": int64(2)}, al.Inputs{"actual": int64(1), "left": int64(1), "right": int64(4)}}
				in["scale"] = int64(4)
			case "metrics.ordered_categorical_ranked_probability_score_int":
				in["rows"] = []any{al.Inputs{"actual": int64(1), "probabilities": []any{int64(1), int64(2), int64(1)}}, al.Inputs{"actual": int64(2), "probabilities": []any{int64(0), int64(1), int64(3)}}}
				in["classes"] = int64(3)
				in["scale"] = int64(4)
			case "math.monotone_pchip_cubic_segments_int":
				in["points"] = []any{al.Inputs{"x": int64(0), "y": int64(0)}, al.Inputs{"x": int64(1), "y": int64(2)}, al.Inputs{"x": int64(3), "y": int64(3)}, al.Inputs{"x": int64(4), "y": int64(3)}}
			case "math.moment_matching_quadrature_weights_int":
				in["nodes"] = []any{int64(-1), int64(0), int64(1)}
				in["moments"] = []any{al.Inputs{"numerator": int64(2), "denominator": int64(1)}, al.Inputs{"numerator": int64(0), "denominator": int64(1)}, al.Inputs{"numerator": int64(2), "denominator": int64(3)}, al.Inputs{"numerator": int64(0), "denominator": int64(1)}, al.Inputs{"numerator": int64(2), "denominator": int64(5)}}
			case "math.richardson_geometric_extrapolation_table_int":
				in["samples"] = []any{int64(20), int64(8), int64(5), int64(4)}
				in["ratio"] = int64(2)
				in["order"] = int64(1)
			case "math.polynomial_interval_newton_contractor_int":
				in["coefficients"] = []any{int64(-2), int64(0), int64(1)}
				in["lower"] = int64(1)
				in["upper"] = int64(2)
			case "metrics.finite_minimax_polynomial_approximation_int":
				in["points"] = []any{al.Inputs{"x": int64(-2), "y": int64(3)}, al.Inputs{"x": int64(-1), "y": int64(0)}, al.Inputs{"x": int64(0), "y": int64(2)}, al.Inputs{"x": int64(1), "y": int64(0)}, al.Inputs{"x": int64(2), "y": int64(3)}}
				in["degree"] = int64(2)
			case "optimization.affine_parameter_lower_envelope_int":
				in["lines"] = []any{al.Inputs{"slope": int64(2), "intercept": int64(0)}, al.Inputs{"slope": int64(-1), "intercept": int64(3)}, al.Inputs{"slope": int64(0), "intercept": int64(1)}}
				in["lower"] = int64(-1)
				in["upper"] = int64(4)
			case "optimization.minimum_worst_affine_parameter_regret_int":
				in["lines"] = []any{al.Inputs{"slope": int64(2), "intercept": int64(0)}, al.Inputs{"slope": int64(-1), "intercept": int64(3)}, al.Inputs{"slope": int64(0), "intercept": int64(1)}}
				in["lower"] = int64(-1)
				in["upper"] = int64(4)
			case "design.morris_declared_trajectory_effects_int":
				in["trajectories"] = []any{[]any{al.Inputs{"x": []any{int64(0), int64(0)}, "y": int64(1)}, al.Inputs{"x": []any{int64(2), int64(0)}, "y": int64(5)}, al.Inputs{"x": []any{int64(2), int64(1)}, "y": int64(9)}}, []any{al.Inputs{"x": []any{int64(3), int64(2)}, "y": int64(9)}, al.Inputs{"x": []any{int64(3), int64(0)}, "y": int64(3)}, al.Inputs{"x": []any{int64(1), int64(0)}, "y": int64(1)}}}
			case "design.balanced_product_grid_sobol_components_int":
				in["levels"] = []any{int64(2), int64(3)}
				in["responses"] = []any{int64(0), int64(1), int64(2), int64(4), int64(6), int64(8)}
			case "design.weighted_dependent_explained_variance_shapley_int":
				in["rows"] = []any{al.Inputs{"levels": []any{int64(0), int64(0)}, "value": int64(1), "weight": int64(2)}, al.Inputs{"levels": []any{int64(1), int64(1)}, "value": int64(5), "weight": int64(1)}, al.Inputs{"levels": []any{int64(1), int64(1)}, "value": int64(7), "weight": int64(1)}, al.Inputs{"levels": []any{int64(0), int64(1)}, "value": int64(2), "weight": int64(1)}}
			case "optimization.finite_grid_coordinate_descent_trace_int":
				in["levels"] = []any{int64(2), int64(3)}
				in["objective"] = []any{int64(5), int64(3), int64(4), int64(2), int64(4), int64(1)}
				in["initial"] = []any{int64(0), int64(0)}
				in["max_sweeps"] = int64(3)
			case "messaging.match_bounded_mqtt_topic_filters":
				in["topic"] = "site//temp"
				in["filters"] = []any{"site/+/temp", "site/#", "#", "site/+", "$SYS/#"}
			case "messaging.bounded_mqtt_filter_inclusion_witness":
				in["subset"] = "site/#"
				in["superset"] = "site/+/temp"
			case "messaging.replay_declared_retained_message_snapshot":
				in["events"] = []any{al.Inputs{"topic": "a", "kind": "put", "payload": "x"}, al.Inputs{"topic": "b", "kind": "put", "payload": "y"}, al.Inputs{"topic": "a", "kind": "drop", "payload": ""}, al.Inputs{"topic": "b", "kind": "put", "payload": "z"}}
			case "messaging.audit_saved_sender_qos_packet_lifecycle":
				in["events"] = []any{al.Inputs{"id": int64(1), "qos": int64(2), "kind": "publish", "digest": "d"}, al.Inputs{"id": int64(1), "qos": int64(2), "kind": "publish", "digest": "d"}, al.Inputs{"id": int64(1), "qos": int64(2), "kind": "pubrec", "digest": "d"}, al.Inputs{"id": int64(1), "qos": int64(2), "kind": "pubrel", "digest": "d"}, al.Inputs{"id": int64(1), "qos": int64(2), "kind": "pubrec", "digest": "d"}, al.Inputs{"id": int64(1), "qos": int64(2), "kind": "pubcomp", "digest": "d"}, al.Inputs{"id": int64(1), "qos": int64(2), "kind": "pubcomp", "digest": "d"}, al.Inputs{"id": int64(1), "qos": int64(1), "kind": "publish", "digest": "e"}}
			case "messaging.minimum_move_partition_target_assignment_int":
				in["owners"] = []any{int64(0), int64(0), int64(0), int64(1), int64(-1)}
				in["targets"] = []any{int64(2), int64(2), int64(1)}
			case "messaging.replay_declared_queue_visibility_receipts_int":
				in["messages"] = []any{al.Inputs{"id": "a", "ready": int64(0)}, al.Inputs{"id": "b", "ready": int64(9)}}
				in["events"] = []any{al.Inputs{"at": int64(0), "id": "a", "kind": "claim", "receipt": "r1"}, al.Inputs{"at": int64(3), "id": "a", "kind": "ack", "receipt": "r1"}, al.Inputs{"at": int64(3), "id": "a", "kind": "claim", "receipt": "r2"}, al.Inputs{"at": int64(4), "id": "a", "kind": "release", "receipt": "r2"}, al.Inputs{"at": int64(4), "id": "a", "kind": "claim", "receipt": "r2"}, al.Inputs{"at": int64(5), "id": "a", "kind": "claim", "receipt": "r3"}, al.Inputs{"at": int64(6), "id": "a", "kind": "ack", "receipt": "r3"}}
				in["visibility"] = int64(3)
			case "messaging.audit_declared_outbox_commit_delivery_int":
				in["transactions"] = []any{al.Inputs{"tx": "t", "decision": "commit", "at": int64(2)}, al.Inputs{"tx": "u", "decision": "abort", "at": int64(1)}}
				in["messages"] = []any{al.Inputs{"id": "a", "tx": "t", "digest": "d"}, al.Inputs{"id": "b", "tx": "u", "digest": "e"}, al.Inputs{"id": "c", "tx": "v", "digest": "f"}}
				in["observations"] = []any{al.Inputs{"id": "a", "kind": "publish", "digest": "d", "at": int64(1)}, al.Inputs{"id": "a", "kind": "ack", "digest": "d", "at": int64(2)}, al.Inputs{"id": "b", "kind": "publish", "digest": "e", "at": int64(2)}, al.Inputs{"id": "a", "kind": "publish", "digest": "d", "at": int64(2)}, al.Inputs{"id": "a", "kind": "ack", "digest": "d", "at": int64(3)}, al.Inputs{"id": "a", "kind": "ack", "digest": "d", "at": int64(4)}, al.Inputs{"id": "c", "kind": "publish", "digest": "f", "at": int64(4)}}
			case "messaging.replay_contiguous_partition_ack_frontiers_int":
				in["partitions"] = []any{al.Inputs{"partition": "p", "start": int64(2), "end": int64(6)}}
				in["acks"] = []any{al.Inputs{"partition": "p", "offset": int64(4)}, al.Inputs{"partition": "p", "offset": int64(2)}, al.Inputs{"partition": "p", "offset": int64(4)}, al.Inputs{"partition": "p", "offset": int64(3)}, al.Inputs{"partition": "p", "offset": int64(1)}, al.Inputs{"partition": "p", "offset": int64(5)}}
			case "messaging.replay_fixed_expiry_message_dedup_int":
				in["events"] = []any{al.Inputs{"key": "k", "digest": "a", "at": int64(0)}, al.Inputs{"key": "k", "digest": "a", "at": int64(1)}, al.Inputs{"key": "k", "digest": "b", "at": int64(2)}, al.Inputs{"key": "k", "digest": "b", "at": int64(3)}, al.Inputs{"key": "k", "digest": "a", "at": int64(4)}}
				in["ttl"] = int64(3)
			case "messaging.plan_declared_shared_subscription_fanout":
				in["subscriptions"] = []any{al.Inputs{"member": "a", "group": "", "filter": "site/#"}, al.Inputs{"member": "a", "group": "g", "filter": "site/+"}, al.Inputs{"member": "b", "group": "g", "filter": "site/#"}, al.Inputs{"member": "c", "group": "g", "filter": "site/x"}}
				in["topics"] = []any{"site/x", "site/y", "site/x", "site/x", "$SYS/a"}
			case "messaging.audit_generation_fenced_partition_commits_int":
				in["events"] = []any{al.Inputs{"partition": "p", "consumer": "a", "generation": int64(1), "at": int64(0), "kind": "grant", "offset": int64(-1)}, al.Inputs{"partition": "p", "consumer": "a", "generation": int64(1), "at": int64(1), "kind": "commit", "offset": int64(3)}, al.Inputs{"partition": "p", "consumer": "b", "generation": int64(2), "at": int64(2), "kind": "grant", "offset": int64(-1)}, al.Inputs{"partition": "p", "consumer": "a", "generation": int64(1), "at": int64(3), "kind": "revoke", "offset": int64(-1)}, al.Inputs{"partition": "p", "consumer": "b", "generation": int64(2), "at": int64(4), "kind": "grant", "offset": int64(-1)}, al.Inputs{"partition": "p", "consumer": "a", "generation": int64(1), "at": int64(5), "kind": "commit", "offset": int64(4)}, al.Inputs{"partition": "p", "consumer": "b", "generation": int64(2), "at": int64(6), "kind": "commit", "offset": int64(2)}, al.Inputs{"partition": "p", "consumer": "b", "generation": int64(2), "at": int64(7), "kind": "commit", "offset": int64(4)}}
			case "schema.reduce_gyo_hypergraph_acyclicity":
				in["edges"] = []any{[]any{"a", "b"}, []any{"b", "c"}, []any{"c", "d"}}
			case "records.reduce_acyclic_join_tree_semijoins_int":
				in["relations"] = []any{al.Inputs{"fields": []any{"a", "b"}, "rows": []any{[]any{int64(1), int64(2)}, []any{int64(2), int64(3)}, []any{int64(1), int64(4)}}}, al.Inputs{"fields": []any{"b", "c"}, "rows": []any{[]any{int64(2), int64(8)}, []any{int64(3), int64(9)}, []any{int64(5), int64(10)}}}, al.Inputs{"fields": []any{"c"}, "rows": []any{[]any{int64(8)}, []any{int64(10)}}}}
				in["parents"] = []any{int64(-1), int64(0), int64(1)}
			case "optimization.minimum_weighted_fractional_edge_cover_int":
				in["edges"] = []any{[]any{"a", "b"}, []any{"b", "c"}, []any{"a", "c"}}
				in["costs"] = []any{int64(1), int64(1), int64(1)}
			case "storage.estimate_exact_equijoin_frequency_cardinality_int":
				in["left"] = []any{al.Inputs{"key": int64(1), "count": int64(4)}, al.Inputs{"key": int64(2), "count": int64(2)}, al.Inputs{"key": nil, "count": int64(3)}}
				in["right"] = []any{al.Inputs{"key": int64(1), "count": int64(5)}, al.Inputs{"key": int64(3), "count": int64(2)}, al.Inputs{"key": nil, "count": int64(1)}}
			case "storage.model_merge_join_duplicate_buffer_cost_int":
				in["left"] = []any{al.Inputs{"key": int64(1), "count": int64(4)}, al.Inputs{"key": int64(2), "count": int64(2)}, al.Inputs{"key": nil, "count": int64(3)}}
				in["right"] = []any{al.Inputs{"key": int64(1), "count": int64(5)}, al.Inputs{"key": int64(3), "count": int64(2)}, al.Inputs{"key": nil, "count": int64(1)}}
				in["memory_rows"] = int64(2)
			case "storage.model_hash_partition_join_spill_int":
				in["partitions"] = []any{al.Inputs{"left": int64(4), "right": int64(2)}, al.Inputs{"left": int64(5), "right": int64(6)}, al.Inputs{"left": int64(0), "right": int64(10)}}
				in["memory_rows"] = int64(3)
			case "sql.audit_declared_composite_index_prefix":
				in["index_fields"] = []any{"a", "b", "c"}
				in["predicates"] = []any{al.Inputs{"field": "c", "op": "eq"}, al.Inputs{"field": "a", "op": "eq"}, al.Inputs{"field": "b", "op": "range"}}
				in["projected"] = []any{"c"}
			case "optimization.minimum_budgeted_workload_index_cost_int":
				in["sizes"] = []any{int64(3), int64(2), int64(4)}
				in["baseline"] = []any{int64(10), int64(9)}
				in["costs"] = []any{[]any{int64(2), int64(5), int64(0)}, []any{int64(7), int64(2), int64(4)}}
				in["budget"] = int64(5)
			case "sql.evaluate_saved_three_valued_predicate":
				in["rows"] = []any{al.Inputs{"a": int64(1), "b": nil}, al.Inputs{"a": int64(2), "b": int64(3)}, al.Inputs{"a": nil, "b": int64(4)}, al.Inputs{"a": int64(3), "b": int64(1)}}
				in["predicate"] = al.Inputs{"op": "and", "args": []any{al.Inputs{"op": "ge", "left": al.Inputs{"field": "a"}, "right": al.Inputs{"value": int64(2)}}, al.Inputs{"op": "not", "arg": al.Inputs{"op": "eq", "left": al.Inputs{"field": "b"}, "right": al.Inputs{"value": int64(1)}}}}}
			case "sql.compare_null_aware_anti_join_predicates_int":
				in["left"] = []any{nil, int64(1), int64(2), int64(3)}
				in["right"] = []any{nil, int64(1), int64(3)}
			case "records.enumerate_minimal_positive_join_provenance_int":
				in["relations"] = []any{al.Inputs{"fields": []any{"a", "b"}, "rows": []any{al.Inputs{"values": []any{int64(1), int64(2)}, "token": "x"}, al.Inputs{"values": []any{int64(1), int64(2)}, "token": "y"}}}, al.Inputs{"fields": []any{"b"}, "rows": []any{al.Inputs{"values": []any{int64(2)}, "token": "x"}, al.Inputs{"values": []any{int64(2)}, "token": "z"}}}}
				in["projected"] = []any{"a"}
			case "policy.audit_decision_shadow_certificates":
				in["cases"] = []any{al.Inputs{"id": "a", "values": []any{"x", "1"}}, al.Inputs{"id": "b", "values": []any{"x", "2"}}, al.Inputs{"id": "c", "values": []any{"y", "1"}}, al.Inputs{"id": "d", "values": []any{"y", "2"}}}
				in["rules"] = []any{al.Inputs{"when": []any{[]any{"x"}, []any{"1"}}, "decision": "accept"}, al.Inputs{"when": []any{[]any{"x"}, []any{"2"}}, "decision": "review"}, al.Inputs{"when": []any{[]any{"x"}, nil}, "decision": "reject"}, al.Inputs{"when": []any{[]any{"z"}, nil}, "decision": "accept"}}
				in["default"] = "reject"
			case "policy.compare_declared_decision_lists":
				in["cases"] = []any{al.Inputs{"id": "a", "values": []any{"x", "1"}}, al.Inputs{"id": "b", "values": []any{"x", "2"}}, al.Inputs{"id": "c", "values": []any{"y", "1"}}, al.Inputs{"id": "d", "values": []any{"y", "2"}}}
				in["before"] = []any{al.Inputs{"when": []any{[]any{"x"}, []any{"1"}}, "decision": "accept"}, al.Inputs{"when": []any{[]any{"x"}, []any{"2"}}, "decision": "review"}, al.Inputs{"when": []any{[]any{"x"}, nil}, "decision": "reject"}, al.Inputs{"when": []any{[]any{"z"}, nil}, "decision": "accept"}}
				in["after"] = []any{al.Inputs{"when": []any{[]any{"x"}, nil}, "decision": "review"}}
				in["before_default"] = "reject"
				in["after_default"] = "reject"
			case "policy.audit_equal_priority_decision_ambiguity_int":
				in["cases"] = []any{al.Inputs{"id": "a", "values": []any{"x", "1"}}, al.Inputs{"id": "b", "values": []any{"x", "2"}}, al.Inputs{"id": "c", "values": []any{"y", "1"}}, al.Inputs{"id": "d", "values": []any{"y", "2"}}}
				in["rules"] = []any{al.Inputs{"when": []any{[]any{"x"}, nil}, "decision": "accept", "priority": int64(1)}, al.Inputs{"when": []any{nil, []any{"1"}}, "decision": "reject", "priority": int64(1)}, al.Inputs{"when": []any{nil, nil}, "decision": "review", "priority": int64(2)}}
				in["default"] = "reject"
			case "policy.minimum_equivalent_decision_subsequence":
				in["cases"] = []any{al.Inputs{"id": "a", "values": []any{"x", "1"}}, al.Inputs{"id": "b", "values": []any{"x", "2"}}, al.Inputs{"id": "c", "values": []any{"y", "1"}}, al.Inputs{"id": "d", "values": []any{"y", "2"}}}
				in["rules"] = []any{al.Inputs{"when": []any{[]any{"x"}, []any{"1"}}, "decision": "accept"}, al.Inputs{"when": []any{[]any{"x"}, []any{"2"}}, "decision": "review"}, al.Inputs{"when": []any{[]any{"x"}, nil}, "decision": "reject"}, al.Inputs{"when": []any{[]any{"z"}, nil}, "decision": "accept"}}
				in["default"] = "reject"
			case "policy.minimum_conservative_reject_overrides_int":
				in["cases"] = []any{al.Inputs{"id": "a", "values": []any{"x", "1"}, "baseline": "accept", "requirement": "prohibited"}, al.Inputs{"id": "b", "values": []any{"x", "2"}, "baseline": "accept", "requirement": "preserve"}, al.Inputs{"id": "c", "values": []any{"y", "1"}, "baseline": "review", "requirement": "prohibited"}}
				in["overrides"] = []any{al.Inputs{"when": []any{nil, []any{"1"}}, "cost": int64(2)}, al.Inputs{"when": []any{[]any{"x"}, nil}, "cost": int64(1)}, al.Inputs{"when": []any{[]any{"y"}, nil}, "cost": int64(1)}}
			case "policy.audit_declared_role_capability_separation":
				in["roles"] = []any{al.Inputs{"id": "base", "parents": []any{}, "capabilities": []any{"read"}}, al.Inputs{"id": "edit", "parents": []any{"base"}, "capabilities": []any{"write"}}, al.Inputs{"id": "review", "parents": []any{"base"}, "capabilities": []any{"approve"}}}
				in["subjects"] = []any{al.Inputs{"id": "a", "roles": []any{"edit", "review"}}, al.Inputs{"id": "b", "roles": []any{"base"}}}
				in["conflicts"] = []any{al.Inputs{"left": "approve", "right": "write"}}
			case "policy.maximum_independent_reviewer_slot_evidence":
				in["slots"] = []any{al.Inputs{"id": "one", "eligible": []any{"a", "b"}}, al.Inputs{"id": "two", "eligible": []any{"b", "c"}}, al.Inputs{"id": "three", "eligible": []any{"a", "c"}}}
				in["evidence"] = []any{"c", "b", "a"}
				in["conflicts"] = []any{al.Inputs{"left": "a", "right": "c"}}
			case "policy.audit_pinned_approval_time_revocation_int":
				in["approvals"] = []any{al.Inputs{"subject": "s", "action": "a", "scope": "scope", "request": "req", "id": "x", "issued": int64(0), "expires": int64(5)}, al.Inputs{"subject": "s", "action": "a", "scope": "scope", "request": "other", "id": "y", "issued": int64(0), "expires": int64(9)}}
				in["revocations"] = []any{al.Inputs{"approval": "x", "tick": int64(3)}}
				in["requests"] = []any{al.Inputs{"subject": "s", "action": "a", "scope": "scope", "request": "req", "tick": int64(-1)}, al.Inputs{"subject": "s", "action": "a", "scope": "scope", "request": "req", "tick": int64(2)}, al.Inputs{"subject": "s", "action": "a", "scope": "scope", "request": "req", "tick": int64(3)}, al.Inputs{"subject": "s", "action": "a", "scope": "scope", "request": "req", "tick": int64(6)}}
			case "policy.replay_multidimensional_reservation_evidence_int":
				in["budget"] = []any{int64(5), int64(4)}
				in["events"] = []any{al.Inputs{"tick": int64(0), "kind": "reserve", "id": "x", "amounts": []any{int64(3), int64(2)}, "expires": int64(3)}, al.Inputs{"tick": int64(1), "kind": "reserve", "id": "y", "amounts": []any{int64(3), int64(1)}, "expires": int64(5)}, al.Inputs{"tick": int64(2), "kind": "commit", "id": "x", "amounts": nil, "expires": nil}, al.Inputs{"tick": int64(3), "kind": "reserve", "id": "y", "amounts": []any{int64(2), int64(2)}, "expires": int64(4)}, al.Inputs{"tick": int64(4), "kind": "release", "id": "y", "amounts": nil, "expires": nil}}
				in["horizon"] = int64(5)
			case "policy.audit_declared_delegation_attenuation_int":
				in["grants"] = []any{al.Inputs{"id": "r", "parent": nil, "actions": []any{"a", "b"}, "resources": []any{"x"}, "from": int64(0), "to": int64(10)}, al.Inputs{"id": "c", "parent": "r", "actions": []any{"a"}, "resources": []any{"x", "y"}, "from": int64(1), "to": int64(9)}, al.Inputs{"id": "d", "parent": "c", "actions": []any{"a"}, "resources": []any{"x"}, "from": int64(2), "to": int64(8)}}
			case "policy.audit_decision_obligation_evidence":
				in["cases"] = []any{al.Inputs{"id": "x", "decision": "accept", "facts": []any{al.Inputs{"key": "a", "value": true}, al.Inputs{"key": "b", "value": nil}}}, al.Inputs{"id": "y", "decision": "accept", "facts": []any{al.Inputs{"key": "a", "value": false}, al.Inputs{"key": "b", "value": true}}}, al.Inputs{"id": "z", "decision": "review", "facts": []any{}}}
				in["obligations"] = []any{al.Inputs{"decision": "accept", "required": []any{"a"}, "prohibited": []any{"b"}}}
			case "workflow.minimum_dag_trace_edit_alignment_int":
				in["labels"] = []any{"a", "b", "c"}
				in["arcs"] = []any{al.Inputs{"from": int64(0), "to": int64(2)}, al.Inputs{"from": int64(1), "to": int64(2)}}
				in["observed"] = []any{"b", "x", "c"}
				in["extra_cost"] = int64(2)
				in["missing_cost"] = int64(2)
				in["substitute_cost"] = int64(1)
			case "workflow.enumerate_constrained_branch_presence_int":
				in["costs"] = []any{int64(2), int64(3), int64(5)}
				in["requirements"] = []any{al.Inputs{"node": int64(2), "alternatives": []any{int64(0), int64(1)}}}
				in["choices"] = []any{al.Inputs{"members": []any{int64(0), int64(1)}, "minimum": int64(1), "maximum": int64(1)}}
				in["required"] = []any{int64(2)}
			case "workflow.reverse_compensation_closure_int":
				in["node_count"] = int64(4)
				in["arcs"] = []any{al.Inputs{"from": int64(0), "to": int64(1)}, al.Inputs{"from": int64(0), "to": int64(2)}, al.Inputs{"from": int64(2), "to": int64(3)}}
				in["completed"] = []any{int64(0), int64(1), int64(2), int64(3)}
				in["compensatable"] = []any{int64(0), int64(1), int64(3)}
			case "workflow.audit_recorded_retry_lifecycle_int":
				in["attempts"] = []any{al.Inputs{"start": int64(0), "end": int64(2), "outcome": "fail"}, al.Inputs{"start": int64(4), "end": int64(5), "outcome": "success"}, al.Inputs{"start": int64(6), "end": int64(9), "outcome": "fail"}}
				in["backoff"] = []any{al.Inputs{"minimum": int64(1), "maximum": int64(3)}}
				in["earliest"] = int64(0)
				in["deadline"] = int64(8)
			case "workflow.audit_idempotency_attempt_evidence":
				in["attempts"] = []any{al.Inputs{"key": "K", "attempt": "a", "request": "r", "result": "ok", "effect": "e1"}, al.Inputs{"key": "K", "attempt": "b", "request": "r", "result": "ok", "effect": "e2"}, al.Inputs{"key": "J", "attempt": "c", "request": "other", "result": nil, "effect": nil}}
			case "workflow.minimum_checkpoint_replay_closure_int":
				in["costs"] = []any{int64(2), int64(3), int64(5)}
				in["arcs"] = []any{al.Inputs{"from": int64(0), "to": int64(2)}, al.Inputs{"from": int64(1), "to": int64(2)}}
				in["nonrepeatable"] = []any{int64(0)}
				in["checkpoints"] = []any{al.Inputs{"id": "a", "available": []any{}}, al.Inputs{"id": "b", "available": []any{int64(0)}}, al.Inputs{"id": "c", "available": []any{int64(2)}}}
				in["targets"] = []any{int64(2)}
			case "workflow.audit_recorded_quorum_join_int":
				in["branches"] = []any{"a", "b", "c"}
				in["quorum"] = int64(2)
				in["events"] = []any{al.Inputs{"kind": "join", "branch": nil}, al.Inputs{"kind": "complete", "branch": "a"}, al.Inputs{"kind": "fail", "branch": "b"}, al.Inputs{"kind": "complete", "branch": "c"}, al.Inputs{"kind": "join", "branch": nil}}
			case "workflow.structured_virtual_workflow_bounds_int":
				in["expression"] = al.Inputs{"kind": "sequence", "children": []any{al.Inputs{"kind": "task", "work": int64(1), "duration": int64(2)}, al.Inputs{"kind": "parallel", "children": []any{al.Inputs{"kind": "task", "work": int64(3), "duration": int64(4)}, al.Inputs{"kind": "repeat", "minimum": int64(1), "maximum": int64(2), "body": al.Inputs{"kind": "task", "work": int64(2), "duration": int64(3)}}}}, al.Inputs{"kind": "choice", "children": []any{al.Inputs{"kind": "task", "work": int64(1), "duration": int64(1)}, al.Inputs{"kind": "task", "work": int64(8), "duration": int64(2)}}}}}
			case "workflow.explore_ordered_resource_acquisition_int":
				in["capacity"] = []any{int64(1), int64(1)}
				in["requests"] = []any{[]any{int64(0), int64(1)}, []any{int64(1), int64(0)}}
			case "workflow.compare_dependency_projected_traces":
				in["alphabet"] = []any{"a", "b", "c"}
				in["dependent"] = []any{al.Inputs{"left": "a", "right": "c"}}
				in["left"] = []any{"a", "b", "c"}
				in["right"] = []any{"b", "a", "c"}
			case "workflow.finite_independent_outcome_work_distribution_int":
				in["expression"] = al.Inputs{"kind": "sequence", "children": []any{al.Inputs{"kind": "task", "success": int64(2), "work": int64(1)}, al.Inputs{"kind": "retry", "attempts": int64(2), "body": al.Inputs{"kind": "task", "success": int64(1), "work": int64(3)}}}}
				in["scale"] = int64(2)
			case "accounting.audit_multicurrency_double_entry_int":
				in["opening"] = []any{al.Inputs{"account": "cash", "currency": "USD", "balance": int64(5)}, al.Inputs{"account": "equity", "currency": "USD", "balance": int64(-5)}}
				in["postings"] = []any{al.Inputs{"entry": "t", "account": "cash", "currency": "USD", "debit": int64(10), "credit": int64(0)}, al.Inputs{"entry": "t", "account": "sales", "currency": "USD", "debit": int64(0), "credit": int64(10)}, al.Inputs{"entry": "u", "account": "cash", "currency": "EUR", "debit": int64(2), "credit": int64(0)}}
			case "accounting.audit_referenced_journal_reversals_int":
				in["original"] = []any{al.Inputs{"entry": "a", "account": "cash", "currency": "USD", "amount": int64(10)}, al.Inputs{"entry": "a", "account": "sales", "currency": "USD", "amount": int64(-10)}}
				in["reversals"] = []any{al.Inputs{"entry": "r", "account": "cash", "currency": "USD", "amount": int64(-6), "original": "a"}, al.Inputs{"entry": "r", "account": "sales", "currency": "USD", "amount": int64(6), "original": "a"}}
			case "accounting.allocate_dated_receivable_payments_int":
				in["invoices"] = []any{al.Inputs{"id": "a", "customer": "X", "currency": "USD", "issued": int64(0), "due": int64(2), "amount": int64(5)}, al.Inputs{"id": "b", "customer": "X", "currency": "USD", "issued": int64(1), "due": int64(3), "amount": int64(8)}, al.Inputs{"id": "c", "customer": "X", "currency": "EUR", "issued": int64(0), "due": int64(2), "amount": int64(4)}}
				in["payments"] = []any{al.Inputs{"id": "p", "customer": "X", "currency": "USD", "tick": int64(0), "amount": int64(7)}, al.Inputs{"id": "q", "customer": "X", "currency": "USD", "tick": int64(2), "amount": int64(4)}, al.Inputs{"id": "r", "customer": "X", "currency": "EUR", "tick": int64(1), "amount": int64(5)}}
			case "accounting.match_disjoint_statement_line_subsets_int":
				in["statements"] = []any{al.Inputs{"id": "s1", "currency": "USD", "tick": int64(1), "amount": int64(5)}, al.Inputs{"id": "s2", "currency": "USD", "tick": int64(1), "amount": int64(5)}}
				in["lines"] = []any{al.Inputs{"id": "a", "currency": "USD", "tick": int64(0), "amount": int64(2)}, al.Inputs{"id": "b", "currency": "USD", "tick": int64(1), "amount": int64(3)}, al.Inputs{"id": "c", "currency": "USD", "tick": int64(2), "amount": int64(5)}}
				in["maximum_lag"] = int64(1)
			case "accounting.receivable_aging_asof_int":
				in["invoices"] = []any{al.Inputs{"id": "a", "customer": "X", "currency": "USD", "issued": int64(0), "due": int64(2), "amount": int64(5)}, al.Inputs{"id": "b", "customer": "X", "currency": "USD", "issued": int64(1), "due": int64(3), "amount": int64(8)}, al.Inputs{"id": "c", "customer": "X", "currency": "EUR", "issued": int64(0), "due": int64(2), "amount": int64(4)}}
				in["allocations"] = []any{al.Inputs{"invoice": "a", "tick": int64(1), "amount": int64(2)}, al.Inputs{"invoice": "b", "tick": int64(4), "amount": int64(1)}}
				in["as_of"] = int64(4)
				in["overdue_boundaries"] = []any{int64(1), int64(3)}
			case "accounting.invoice_tax_rounding_components_int":
				in["lines"] = []any{al.Inputs{"quantity": int64(1), "unit_minor": int64(5), "discount_numerator": int64(0), "discount_denominator": int64(1), "tax_numerator": int64(1), "tax_denominator": int64(2), "inclusive": false}, al.Inputs{"quantity": int64(1), "unit_minor": int64(5), "discount_numerator": int64(0), "discount_denominator": int64(1), "tax_numerator": int64(1), "tax_denominator": int64(2), "inclusive": true}}
				in["rounding"] = "half_up"
			case "accounting.perpetual_fifo_inventory_cost_int":
				in["events"] = []any{al.Inputs{"kind": "receipt", "quantity": int64(3), "unit_cost": int64(2)}, al.Inputs{"kind": "receipt", "quantity": int64(2), "unit_cost": int64(5)}, al.Inputs{"kind": "sale", "quantity": int64(4), "unit_cost": nil}, al.Inputs{"kind": "receipt", "quantity": int64(2), "unit_cost": int64(4)}, al.Inputs{"kind": "sale", "quantity": int64(1), "unit_cost": nil}}
			case "accounting.perpetual_weighted_average_cost_int":
				in["events"] = []any{al.Inputs{"kind": "receipt", "quantity": int64(3), "unit_cost": int64(2)}, al.Inputs{"kind": "receipt", "quantity": int64(2), "unit_cost": int64(5)}, al.Inputs{"kind": "sale", "quantity": int64(4), "unit_cost": nil}, al.Inputs{"kind": "receipt", "quantity": int64(2), "unit_cost": int64(4)}, al.Inputs{"kind": "sale", "quantity": int64(1), "unit_cost": nil}}
			case "accounting.partial_foreign_settlement_difference_int":
				in["quantity"] = int64(6)
				in["book_numerator"] = int64(2)
				in["book_denominator"] = int64(1)
				in["side"] = "receivable"
				in["settlements"] = []any{al.Inputs{"quantity": int64(2), "numerator": int64(5), "denominator": int64(2)}, al.Inputs{"quantity": int64(1), "numerator": int64(1), "denominator": int64(1)}}
			case "accounting.allocate_service_period_accrual_int":
				in["amount"] = int64(10)
				in["boundaries"] = []any{int64(0), int64(1), int64(3), int64(6)}
				in["observed"] = []any{al.Inputs{"index": int64(0), "amount": int64(2)}, al.Inputs{"index": int64(2), "amount": int64(4)}}
			case "accounting.audit_declared_three_way_purchase_match_int":
				in["orders"] = []any{al.Inputs{"id": "a", "currency": "USD", "quantity": int64(5), "unit_price": int64(10)}, al.Inputs{"id": "b", "currency": "EUR", "quantity": int64(4), "unit_price": int64(3)}}
				in["receipts"] = []any{al.Inputs{"id": "r1", "order": "a", "quantity": int64(3)}, al.Inputs{"id": "r2", "order": "missing", "quantity": int64(1)}}
				in["invoices"] = []any{al.Inputs{"id": "i1", "order": "a", "currency": "USD", "quantity": int64(4), "unit_price": int64(11)}, al.Inputs{"id": "i2", "order": "b", "currency": "USD", "quantity": int64(1), "unit_price": int64(3)}}
			case "astro.phase_fold_weighted_bins_int":
				in["observations"] = []any{al.Inputs{"tick": int64(-1), "flux": int64(10), "weight": int64(2)}, al.Inputs{"tick": int64(0), "flux": int64(2), "weight": int64(1)}, al.Inputs{"tick": int64(1), "flux": nil, "weight": int64(1)}, al.Inputs{"tick": int64(4), "flux": int64(4), "weight": int64(3)}}
				in["epoch"] = int64(0)
				in["period"] = int64(4)
				in["bins"] = int64(4)
			case "astro.training_box_depth_holdout_int":
				in["training"] = []any{al.Inputs{"tick": int64(0), "flux": int64(2), "weight": int64(1)}, al.Inputs{"tick": int64(1), "flux": int64(10), "weight": int64(1)}, al.Inputs{"tick": int64(2), "flux": int64(10), "weight": int64(1)}, al.Inputs{"tick": int64(3), "flux": int64(10), "weight": int64(1)}, al.Inputs{"tick": int64(4), "flux": int64(2), "weight": int64(1)}, al.Inputs{"tick": int64(5), "flux": int64(10), "weight": int64(1)}, al.Inputs{"tick": int64(6), "flux": int64(10), "weight": int64(1)}, al.Inputs{"tick": int64(7), "flux": int64(10), "weight": int64(1)}}
				in["holdout"] = []any{al.Inputs{"tick": int64(8), "flux": int64(3), "weight": int64(1)}, al.Inputs{"tick": int64(9), "flux": int64(9), "weight": int64(1)}, al.Inputs{"tick": int64(10), "flux": int64(9), "weight": int64(1)}, al.Inputs{"tick": int64(11), "flux": int64(9), "weight": int64(1)}}
				in["candidates"] = []any{al.Inputs{"period": int64(4), "epoch": int64(0), "offset": int64(0), "width": int64(1)}, al.Inputs{"period": int64(4), "epoch": int64(0), "offset": int64(1), "width": int64(1)}}
				in["minimum_count"] = int64(2)
			case "astro.periodic_window_exposure_coverage_int":
				in["exposures"] = []any{al.Inputs{"start": int64(-1), "end": int64(2)}, al.Inputs{"start": int64(1), "end": int64(3)}, al.Inputs{"start": int64(5), "end": int64(7)}}
				in["epoch"] = int64(0)
				in["period"] = int64(4)
				in["duration"] = int64(2)
				in["start"] = int64(-2)
				in["end"] = int64(8)
			case "astro.aperture_mean_background_photometry_int":
				in["pixels"] = []any{[]any{int64(1), int64(2), int64(3)}, []any{int64(4), int64(20), int64(6)}, []any{int64(7), nil, int64(9)}}
				in["variances"] = []any{[]any{int64(1), int64(1), int64(1)}, []any{int64(1), int64(4), int64(1)}, []any{int64(1), nil, int64(1)}}
				in["source_mask"] = []any{[]any{false, false, false}, []any{false, true, false}, []any{false, true, false}}
				in["background_mask"] = []any{[]any{true, true, false}, []any{false, false, false}, []any{false, false, true}}
			case "astro.annular_median_mad_background_int":
				in["pixels"] = []any{[]any{int64(1), int64(2), int64(3)}, []any{int64(4), int64(20), int64(6)}, []any{int64(7), nil, int64(9)}}
				in["eligible"] = []any{[]any{true, true, true}, []any{true, true, true}, []any{true, true, true}}
				in["center_x"] = int64(1)
				in["center_y"] = int64(1)
				in["inner_squared"] = int64(1)
				in["outer_squared"] = int64(3)
				in["clip_mad"] = int64(2)
			case "astro.bias_dark_flat_correct_saved_frames_int":
				in["science"] = []any{[]any{int64(20), int64(10)}, []any{nil, int64(5)}}
				in["bias"] = []any{[]any{int64(2), int64(2)}, []any{int64(2), int64(2)}}
				in["dark"] = []any{[]any{int64(4), int64(4)}, []any{int64(4), int64(4)}}
				in["flat"] = []any{[]any{int64(5), int64(0)}, []any{int64(5), int64(10)}}
				in["exposure_numerator"] = int64(1)
				in["exposure_denominator"] = int64(2)
				in["flat_reference"] = int64(10)
			case "astro.difference_saved_frames_known_offset_int":
				in["reference"] = []any{[]any{int64(1), int64(2), int64(3)}, []any{int64(4), nil, int64(6)}}
				in["moving"] = []any{[]any{int64(1), int64(2)}, []any{int64(3), int64(4)}}
				in["offset_x"] = int64(1)
				in["offset_y"] = int64(0)
				in["scale_numerator"] = int64(1)
				in["scale_denominator"] = int64(2)
			case "astro.catalogue_signed_angular_similarity_int":
				in["query"] = []any{int64(1), int64(0), int64(0)}
				in["catalogue"] = []any{al.Inputs{"id": "opposite", "vector": []any{int64(-1), int64(0), int64(0)}}, al.Inputs{"id": "same", "vector": []any{int64(2), int64(0), int64(0)}}, al.Inputs{"id": "tilt", "vector": []any{int64(1), int64(1), int64(0)}}, al.Inputs{"id": "right", "vector": []any{int64(0), int64(1), int64(0)}}}
			case "astro.spectral_equivalent_width_trapezoids_int":
				in["samples"] = []any{al.Inputs{"wavelength": int64(10), "flux": int64(10), "continuum": int64(10)}, al.Inputs{"wavelength": int64(11), "flux": int64(8), "continuum": int64(10)}, al.Inputs{"wavelength": int64(13), "flux": int64(6), "continuum": int64(10)}, al.Inputs{"wavelength": int64(14), "flux": nil, "continuum": int64(10)}, al.Inputs{"wavelength": int64(15), "flux": int64(10), "continuum": int64(10)}}
			case "astro.spectral_excess_centroid_shift_int":
				in["samples"] = []any{al.Inputs{"wavelength": int64(10), "flux": int64(10), "continuum": int64(10)}, al.Inputs{"wavelength": int64(11), "flux": int64(8), "continuum": int64(10)}, al.Inputs{"wavelength": int64(13), "flux": int64(6), "continuum": int64(10)}, al.Inputs{"wavelength": int64(14), "flux": nil, "continuum": int64(10)}, al.Inputs{"wavelength": int64(15), "flux": int64(10), "continuum": int64(10)}}
				in["lower"] = int64(10)
				in["upper"] = int64(15)
				in["rest"] = int64(12)
				in["kind"] = "absorption"
			case "astro.coadd_saved_aligned_inverse_variance_int":
				in["frames"] = []any{al.Inputs{"values": []any{[]any{int64(2), nil}, []any{int64(3), int64(4)}}, "variances": []any{[]any{int64(1), int64(1)}, []any{int64(2), int64(2)}}}, al.Inputs{"values": []any{[]any{int64(4), int64(5)}, []any{nil, int64(6)}}, "variances": []any{[]any{int64(3), int64(1)}, []any{int64(2), int64(2)}}}}
			case "records.audit_saved_token_citation_offsets":
				in["documents"] = []any{al.Inputs{"id": "A", "tokens": []any{"alpha", "x", "beta", "beta", "gamma"}}, al.Inputs{"id": "B", "tokens": []any{"alpha", "beta", "gamma"}}, al.Inputs{"id": "C", "tokens": []any{"beta", "gamma", "delta"}}, al.Inputs{"id": "D", "tokens": []any{}}}
				in["citations"] = []any{al.Inputs{"id": "ok", "document": "B", "start": int64(0), "end": int64(2), "tokens": []any{"alpha", "beta"}}, al.Inputs{"id": "stale", "document": "B", "start": int64(0), "end": int64(1), "tokens": []any{"gamma"}}, al.Inputs{"id": "amb", "document": "A", "start": int64(0), "end": int64(1), "tokens": []any{"beta"}}, al.Inputs{"id": "missing", "document": "Z", "start": int64(0), "end": int64(1), "tokens": []any{"a"}}}
			case "records.audit_declared_claim_evidence_family_coverage":
				in["claims"] = []any{al.Inputs{"id": "claim", "requirements": []any{"date", "amount", "place"}}}
				in["evidence"] = []any{al.Inputs{"claim": "claim", "requirement": "date", "document": "A", "family": "F1", "status": "support"}, al.Inputs{"claim": "claim", "requirement": "date", "document": "B", "family": "F1", "status": "support"}, al.Inputs{"claim": "claim", "requirement": "date", "document": "C", "family": "F1", "status": "contradict"}, al.Inputs{"claim": "claim", "requirement": "amount", "document": "D", "family": "F2", "status": "support"}, al.Inputs{"claim": "claim", "requirement": "place", "document": "E", "family": "F3", "status": "unknown"}}
			case "records.audit_declared_relation_type_cardinality":
				in["entities"] = []any{al.Inputs{"id": "a", "types": []any{"A"}}, al.Inputs{"id": "b", "types": []any{"B"}}, al.Inputs{"id": "c", "types": []any{"A"}}}
				in["triples"] = []any{al.Inputs{"subject": "a", "predicate": "p", "object": "b"}, al.Inputs{"subject": "b", "predicate": "p", "object": "c"}, al.Inputs{"subject": "a", "predicate": "p", "object": "c"}, al.Inputs{"subject": "c", "predicate": "q", "object": "d"}}
				in["schema"] = []any{al.Inputs{"predicate": "p", "domain": "A", "range": "B", "min_out": int64(1), "max_out": int64(1)}}
			case "records.join_ordered_labeled_relation_paths":
				in["triples"] = []any{al.Inputs{"subject": "a", "predicate": "p", "object": "b"}, al.Inputs{"subject": "b", "predicate": "p", "object": "c"}, al.Inputs{"subject": "a", "predicate": "p", "object": "c"}, al.Inputs{"subject": "c", "predicate": "q", "object": "d"}}
				in["starts"] = []any{"a"}
				in["path"] = []any{al.Inputs{"predicate": "p", "reverse": false}, al.Inputs{"predicate": "q", "reverse": false}}
			case "records.derive_declared_binary_relation_closure":
				in["triples"] = []any{al.Inputs{"subject": "a", "predicate": "p", "object": "b"}, al.Inputs{"subject": "b", "predicate": "p", "object": "c"}, al.Inputs{"subject": "a", "predicate": "p", "object": "c"}, al.Inputs{"subject": "c", "predicate": "q", "object": "d"}}
				in["rules"] = []any{al.Inputs{"id": "trans", "kind": "compose", "left": "p", "right": "p", "output": "p"}, al.Inputs{"id": "inv", "kind": "inverse", "left": "p", "right": "", "output": "back"}, al.Inputs{"id": "link", "kind": "compose", "left": "p", "right": "q", "output": "r"}}
			case "records.rewrite_declared_entity_equivalence_triples":
				in["triples"] = []any{al.Inputs{"subject": "a", "predicate": "p", "object": "b"}, al.Inputs{"subject": "b", "predicate": "p", "object": "c"}, al.Inputs{"subject": "a", "predicate": "p", "object": "c"}, al.Inputs{"subject": "c", "predicate": "q", "object": "d"}}
				in["equal"] = []any{al.Inputs{"left": "a", "right": "b"}, al.Inputs{"left": "b", "right": "c"}}
				in["different"] = []any{al.Inputs{"left": "a", "right": "c"}, al.Inputs{"left": "a", "right": "d"}}
			case "records.audit_declared_subclass_disjoint_type_closure":
				in["types"] = []any{al.Inputs{"entity": "x", "type": "Child"}, al.Inputs{"entity": "x", "type": "Other"}}
				in["subclasses"] = []any{al.Inputs{"child": "Child", "parent": "Parent"}, al.Inputs{"child": "Parent", "parent": "Top"}}
				in["disjoint"] = []any{al.Inputs{"left": "Top", "right": "Other"}}
			case "records.audit_temporal_exclusive_relation_fact_conflicts_int":
				in["facts"] = []any{al.Inputs{"subject": "a", "predicate": "status", "object": "x", "start": int64(0), "end": int64(3), "source": "one"}, al.Inputs{"subject": "a", "predicate": "status", "object": "y", "start": int64(2), "end": int64(5), "source": "two"}, al.Inputs{"subject": "a", "predicate": "status", "object": "z", "start": int64(5), "end": int64(6), "source": "three"}, al.Inputs{"subject": "a", "predicate": "status", "object": "x", "start": int64(1), "end": int64(4), "source": "same"}}
				in["exclusive_predicates"] = []any{"status"}
			case "records.enumerate_minimal_relation_fact_supports":
				in["triples"] = []any{al.Inputs{"subject": "a", "predicate": "p", "object": "b"}, al.Inputs{"subject": "b", "predicate": "p", "object": "c"}, al.Inputs{"subject": "a", "predicate": "p", "object": "c"}, al.Inputs{"subject": "c", "predicate": "q", "object": "d"}}
				in["rules"] = []any{al.Inputs{"id": "trans", "kind": "compose", "left": "p", "right": "p", "output": "p"}, al.Inputs{"id": "inv", "kind": "inverse", "left": "p", "right": "", "output": "back"}, al.Inputs{"id": "link", "kind": "compose", "left": "p", "right": "q", "output": "r"}}
				in["target"] = al.Inputs{"subject": "a", "predicate": "r", "object": "d"}
			case "records.find_deletion_minimal_relation_inconsistency_core":
				in["triples"] = []any{al.Inputs{"subject": "a", "predicate": "p", "object": "b"}, al.Inputs{"subject": "b", "predicate": "p", "object": "c"}, al.Inputs{"subject": "a", "predicate": "p", "object": "c"}, al.Inputs{"subject": "c", "predicate": "q", "object": "d"}}
				in["rules"] = []any{al.Inputs{"id": "trans", "kind": "compose", "left": "p", "right": "p", "output": "p"}, al.Inputs{"id": "inv", "kind": "inverse", "left": "p", "right": "", "output": "back"}, al.Inputs{"id": "link", "kind": "compose", "left": "p", "right": "q", "output": "r"}}
				in["forbidden"] = []any{al.Inputs{"subject": "a", "predicate": "r", "object": "d"}, al.Inputs{"subject": "c", "predicate": "back", "object": "a"}}
			case "records.minimum_relation_fact_deletion_repair":
				in["triples"] = []any{al.Inputs{"subject": "a", "predicate": "p", "object": "b"}, al.Inputs{"subject": "b", "predicate": "p", "object": "c"}, al.Inputs{"subject": "a", "predicate": "p", "object": "c"}, al.Inputs{"subject": "c", "predicate": "q", "object": "d"}}
				in["rules"] = []any{al.Inputs{"id": "trans", "kind": "compose", "left": "p", "right": "p", "output": "p"}, al.Inputs{"id": "inv", "kind": "inverse", "left": "p", "right": "", "output": "back"}, al.Inputs{"id": "link", "kind": "compose", "left": "p", "right": "q", "output": "r"}}
				in["forbidden"] = []any{al.Inputs{"subject": "a", "predicate": "r", "object": "d"}, al.Inputs{"subject": "c", "predicate": "back", "object": "a"}}
			case "records.join_conjunctive_relation_patterns":
				in["triples"] = []any{al.Inputs{"subject": "a", "predicate": "p", "object": "b"}, al.Inputs{"subject": "b", "predicate": "p", "object": "c"}, al.Inputs{"subject": "a", "predicate": "p", "object": "c"}, al.Inputs{"subject": "c", "predicate": "q", "object": "d"}}
				in["patterns"] = []any{al.Inputs{"subject": al.Inputs{"var": "x"}, "predicate": "p", "object": al.Inputs{"var": "y"}}, al.Inputs{"subject": al.Inputs{"var": "y"}, "predicate": "q", "object": al.Inputs{"var": "z"}}}
			case "records.find_conjunctive_pattern_homomorphism":
				in["source"] = []any{al.Inputs{"subject": al.Inputs{"var": "x"}, "predicate": "p", "object": al.Inputs{"var": "y"}}, al.Inputs{"subject": al.Inputs{"var": "y"}, "predicate": "q", "object": al.Inputs{"const": "d"}}}
				in["target"] = []any{al.Inputs{"subject": al.Inputs{"const": "a"}, "predicate": "p", "object": al.Inputs{"var": "u"}}, al.Inputs{"subject": al.Inputs{"var": "u"}, "predicate": "q", "object": al.Inputs{"const": "d"}}, al.Inputs{"subject": al.Inputs{"var": "z"}, "predicate": "p", "object": al.Inputs{"var": "z"}}}
			case "queue.replay_multilevel_feedback_ticks_int":
				in["jobs"] = []any{al.Inputs{"arrival": int64(0), "service": int64(5)}, al.Inputs{"arrival": int64(2), "service": int64(1)}, al.Inputs{"arrival": int64(1), "service": int64(3)}}
				in["quanta"] = []any{int64(1), int64(2)}
				in["horizon"] = int64(9)
			case "queue.replay_shortest_remaining_ticks_int":
				in["jobs"] = []any{al.Inputs{"arrival": int64(0), "service": int64(5)}, al.Inputs{"arrival": int64(2), "service": int64(1)}, al.Inputs{"arrival": int64(1), "service": int64(3)}}
				in["horizon"] = int64(9)
			case "queue.replay_fork_join_fifo_branches_int":
				in["jobs"] = []any{al.Inputs{"arrival": int64(0), "services": []any{int64(3), int64(1)}}, al.Inputs{"arrival": int64(1), "services": []any{int64(1), int64(3)}}}
				in["branches"] = int64(2)
			case "queue.replay_gated_cyclic_polling_int":
				in["jobs"] = []any{al.Inputs{"arrival": int64(0), "service": int64(2), "queue": int64(0)}, al.Inputs{"arrival": int64(1), "service": int64(1), "queue": int64(0)}, al.Inputs{"arrival": int64(1), "service": int64(1), "queue": int64(1)}}
				in["queues"] = int64(2)
				in["switch_ticks"] = int64(1)
				in["horizon"] = int64(7)
			case "queue.replay_bulk_service_timeout_int":
				in["arrivals"] = []any{int64(0), int64(1), int64(2), int64(3)}
				in["capacity"] = int64(2)
				in["timeout"] = int64(1)
				in["service"] = int64(3)
				in["horizon"] = int64(7)
			case "queue.replay_hedged_fifo_cancel_int":
				in["jobs"] = []any{al.Inputs{"arrival": int64(0), "primary": int64(5), "secondary": int64(1), "delay": int64(2)}, al.Inputs{"arrival": int64(1), "primary": int64(1), "secondary": int64(3), "delay": int64(0)}}
				in["horizon"] = int64(6)
			case "queue.delivered_age_sawtooth_integral_int":
				in["deliveries"] = []any{al.Inputs{"generation": int64(1), "delivery": int64(2)}, al.Inputs{"generation": int64(0), "delivery": int64(3)}, al.Inputs{"generation": int64(4), "delivery": int64(4)}}
				in["initial_generation"] = int64(0)
				in["horizon"] = int64(5)
			case "queue.finite_batch_buffer_distribution_int":
				in["arrivals"] = []any{int64(1), int64(1), int64(1)}
				in["capacity"] = int64(2)
				in["service"] = int64(1)
				in["initial"] = int64(1)
				in["steps"] = int64(3)
			case "probability.alternating_renewal_availability_int":
				in["uptime"] = []any{int64(1), int64(1)}
				in["downtime"] = []any{int64(1)}
				in["horizon"] = int64(5)
			case "probability.shared_repair_pool_count_distribution_int":
				in["components"] = int64(2)
				in["repairers"] = int64(1)
				in["initial_failed"] = int64(1)
				in["failure_weight"] = int64(1)
				in["repair_weight"] = int64(1)
				in["scale"] = int64(2)
				in["steps"] = int64(3)
			case "probability.ordered_cold_spare_mission_int":
				in["lifetimes"] = []any{[]any{int64(1), int64(1)}, []any{int64(0), int64(1)}}
				in["switch_weights"] = []any{int64(1)}
				in["scale"] = int64(2)
				in["horizon"] = int64(5)
			case "metrics.masked_local_quadratic_derivatives_int":
				in["samples"] = []any{int64(1), int64(4), nil, int64(16), int64(25)}
				in["centers"] = []any{int64(0), int64(2), int64(4)}
				in["radius"] = int64(2)
			case "metrics.training_phase_median_holdout_int":
				in["samples"] = []any{int64(1), int64(10), int64(3), nil, int64(5), int64(20), nil, int64(30)}
				in["period"] = int64(2)
				in["split"] = int64(5)
			case "metrics.missing_aware_holt_replay_int":
				in["samples"] = []any{int64(3), nil, int64(7), int64(1)}
				in["initial_level"] = int64(0)
				in["initial_trend"] = int64(1)
				in["alpha"] = int64(1)
				in["beta"] = int64(1)
				in["scale"] = int64(2)
			case "metrics.fixed_recursive_ar_holdout_int":
				in["samples"] = []any{int64(2), int64(4), nil, int64(12), int64(20)}
				in["split"] = int64(2)
				in["intercept"] = int64(0)
				in["coefficients"] = []any{int64(2)}
				in["scale"] = int64(1)
			case "metrics.nested_lag_regression_holdout_int":
				in["target"] = []any{int64(0), int64(2), int64(1), int64(4), int64(0), int64(3), int64(1), nil, int64(3)}
				in["predictor"] = []any{int64(1), int64(0), int64(2), int64(1), int64(3), int64(0), int64(2), int64(1), int64(2)}
				in["order"] = int64(1)
				in["split"] = int64(6)
			case "metrics.training_continuous_hinge_holdout_int":
				in["samples"] = []any{int64(0), int64(1), int64(2), int64(5), int64(8), nil, int64(14), int64(17)}
				in["breakpoints"] = []any{int64(1), int64(2), int64(3)}
				in["split"] = int64(5)
			case "metrics.training_analog_successor_int":
				in["samples"] = []any{int64(1), int64(2), int64(4), int64(1), int64(2), int64(8), nil, int64(99), int64(100)}
				in["pattern"] = []any{int64(1), int64(2)}
				in["split"] = int64(7)
				in["neighbors"] = int64(2)
			case "metrics.masked_grid_total_variation_l1_int":
				in["samples"] = []any{int64(0), nil, int64(3), int64(3)}
				in["levels"] = []any{int64(0), int64(1), int64(3)}
				in["penalty"] = int64(1)
			case "metrics.overlapping_held_interval_covariance_int":
				in["left"] = []any{al.Inputs{"start": int64(0), "end": int64(3), "value": int64(1)}, al.Inputs{"start": int64(4), "end": int64(6), "value": int64(3)}}
				in["right"] = []any{al.Inputs{"start": int64(1), "end": int64(2), "value": int64(2)}, al.Inputs{"start": int64(2), "end": int64(5), "value": int64(4)}}
			case "metrics.causal_clipped_innovation_replay_int":
				in["samples"] = []any{int64(8), nil, int64(-7), int64(2)}
				in["initial"] = int64(0)
				in["clip"] = int64(2)
				in["gain"] = int64(1)
				in["scale"] = int64(2)
			case "metrics.bounded_increment_missing_bridge_int":
				in["samples"] = []any{nil, int64(0), nil, nil, int64(3), nil}
				in["increment"] = int64(2)
			case "optimization.enumerate_resource_calendar_start_support_int":
				in["tasks"] = []any{al.Inputs{"duration": int64(2), "earliest": int64(0), "latest": int64(2), "demands": []any{int64(1), int64(1)}, "predecessors": []any{}}, al.Inputs{"duration": int64(1), "earliest": int64(0), "latest": int64(3), "demands": []any{int64(1), int64(0)}, "predecessors": []any{}}, al.Inputs{"duration": int64(1), "earliest": int64(1), "latest": int64(3), "demands": []any{int64(0), int64(1)}, "predecessors": []any{int64(0)}}}
				in["capacity"] = []any{[]any{int64(1), int64(1), int64(1), int64(1)}, []any{int64(1), int64(0), int64(1), int64(1)}}
			case "optimization.minimum_resource_calendar_overtime_cost_int":
				in["tasks"] = []any{al.Inputs{"duration": int64(2), "earliest": int64(0), "latest": int64(2), "demands": []any{int64(1), int64(1)}, "predecessors": []any{}}, al.Inputs{"duration": int64(1), "earliest": int64(0), "latest": int64(3), "demands": []any{int64(1), int64(0)}, "predecessors": []any{}}, al.Inputs{"duration": int64(1), "earliest": int64(1), "latest": int64(3), "demands": []any{int64(0), int64(1)}, "predecessors": []any{int64(0)}}}
				in["base"] = []any{[]any{int64(1), int64(0), int64(1), int64(1)}, []any{int64(1), int64(0), int64(1), int64(1)}}
				in["extra"] = []any{[]any{int64(1), int64(1), int64(1), int64(1)}, []any{int64(1), int64(1), int64(1), int64(1)}}
				in["rates"] = []any{[]any{int64(3), int64(2), int64(1), int64(3)}, []any{int64(3), int64(4), int64(2), int64(1)}}
			case "optimization.minimum_weighted_earliness_tardiness_calendar_int":
				in["jobs"] = []any{al.Inputs{"duration": int64(1), "release": int64(0), "due": int64(4), "early_cost": int64(4), "late_cost": int64(3)}, al.Inputs{"duration": int64(2), "release": int64(0), "due": int64(2), "early_cost": int64(1), "late_cost": int64(2)}}
				in["horizon"] = int64(5)
			case "optimization.minimum_open_shop_makespan_int":
				in["durations"] = []any{[]any{int64(2), int64(1)}, []any{int64(1), int64(2)}}
			case "optimization.minimum_blocking_flow_shop_permutation_makespan_int":
				in["durations"] = []any{[]any{int64(2), int64(1), int64(2)}, []any{int64(1), int64(3), int64(1)}, []any{int64(2), int64(2), int64(1)}}
			case "optimization.minimum_job_sequence_scenario_regret_int":
				in["durations"] = []any{[]any{int64(2), int64(1), int64(4)}, []any{int64(1), int64(4), int64(1)}, []any{int64(2), int64(2), int64(1)}}
				in["weights"] = []any{int64(2), int64(3), int64(1)}
			case "optimization.minimum_family_batch_changeover_completion_int":
				in["jobs"] = []any{al.Inputs{"family": int64(0), "duration": int64(2)}, al.Inputs{"family": int64(0), "duration": int64(3)}, al.Inputs{"family": int64(1), "duration": int64(1)}}
				in["capacity"] = int64(2)
				in["initial_setup"] = []any{int64(1), int64(2)}
				in["setup"] = []any{[]any{int64(0), int64(3)}, []any{int64(1), int64(0)}}
			case "optimization.find_periodic_phase_collision_free_int":
				in["tasks"] = []any{al.Inputs{"period": int64(4), "duration": int64(1), "phases": []any{int64(0), int64(1)}}, al.Inputs{"period": int64(2), "duration": int64(1), "phases": []any{int64(0), int64(1)}}}
			case "optimization.minimum_replanning_start_deviation_int":
				in["tasks"] = []any{al.Inputs{"duration": int64(1), "earliest": int64(0), "latest": int64(3), "demands": []any{int64(1)}, "predecessors": []any{}}, al.Inputs{"duration": int64(1), "earliest": int64(0), "latest": int64(3), "demands": []any{int64(1)}, "predecessors": []any{}}, al.Inputs{"duration": int64(1), "earliest": int64(0), "latest": int64(3), "demands": []any{int64(1)}, "predecessors": []any{}}}
				in["capacity"] = []any{[]any{int64(1), int64(1), int64(1), int64(1)}}
				in["baseline"] = []any{int64(0), int64(0), int64(1)}
				in["weights"] = []any{int64(3), int64(1), int64(2)}
				in["frozen"] = []any{true, false, false}
			case "optimization.find_deletion_minimal_calendar_task_conflict_int":
				in["tasks"] = []any{al.Inputs{"duration": int64(2), "earliest": int64(0), "latest": int64(0), "demands": []any{int64(1)}, "predecessors": []any{}}, al.Inputs{"duration": int64(2), "earliest": int64(1), "latest": int64(1), "demands": []any{int64(1)}, "predecessors": []any{}}, al.Inputs{"duration": int64(1), "earliest": int64(3), "latest": int64(3), "demands": []any{int64(1)}, "predecessors": []any{}}}
				in["capacity"] = []any{[]any{int64(1), int64(1), int64(1), int64(1)}}
			case "optimization.minimum_preemptive_slot_restart_cost_int":
				in["jobs"] = []any{al.Inputs{"work": int64(2), "release": int64(0), "deadline": int64(5), "activation_cost": int64(3)}, al.Inputs{"work": int64(1), "release": int64(1), "deadline": int64(4), "activation_cost": int64(1)}}
				in["slot_costs"] = []any{int64(1), int64(7), int64(1), int64(1), int64(7)}
			case "html.bind_saved_dom_fields_to_nearest_owner":
				in["nodes"] = []any{al.Inputs{"parent": int64(-1), "tag": "main", "attributes": al.Inputs{"id": "r"}, "text": ""}, al.Inputs{"parent": int64(0), "tag": "section", "attributes": al.Inputs{"id": "a", "role": "card"}, "text": ""}, al.Inputs{"parent": int64(1), "tag": "h2", "attributes": al.Inputs{"id": "x"}, "text": "Alpha"}, al.Inputs{"parent": int64(1), "tag": "section", "attributes": al.Inputs{"id": "b", "role": "card"}, "text": ""}, al.Inputs{"parent": int64(3), "tag": "h2", "attributes": al.Inputs{"id": "y"}, "text": "Beta"}, al.Inputs{"parent": int64(0), "tag": "section", "attributes": al.Inputs{"id": "c", "role": "card"}, "text": ""}, al.Inputs{"parent": int64(5), "tag": "h2", "attributes": al.Inputs{"id": "z"}, "text": "Gamma"}, al.Inputs{"parent": int64(0), "tag": "aside", "attributes": al.Inputs{"id": "Q"}, "text": ""}, al.Inputs{"parent": int64(7), "tag": "div", "attributes": al.Inputs{"id": "d"}, "text": ""}, al.Inputs{"parent": int64(8), "tag": "span", "attributes": al.Inputs{"id": "s"}, "text": ""}, al.Inputs{"parent": int64(7), "tag": "div", "attributes": al.Inputs{"id": "e"}, "text": ""}, al.Inputs{"parent": int64(10), "tag": "span", "attributes": al.Inputs{"id": "t"}, "text": ""}}
				in["owners"] = []any{int64(1), int64(3), int64(5)}
				in["candidates"] = []any{al.Inputs{"node": int64(2), "field": "title", "value": "Alpha"}, al.Inputs{"node": int64(4), "field": "title", "value": "Beta"}, al.Inputs{"node": int64(6), "field": "title", "value": "Beta"}, al.Inputs{"node": int64(0), "field": "title", "value": "Outside"}}
			case "html.group_repeated_sibling_subtree_shapes":
				in["nodes"] = []any{al.Inputs{"parent": int64(-1), "tag": "main", "attributes": al.Inputs{"id": "r"}, "text": ""}, al.Inputs{"parent": int64(0), "tag": "section", "attributes": al.Inputs{"id": "a", "role": "card"}, "text": ""}, al.Inputs{"parent": int64(1), "tag": "h2", "attributes": al.Inputs{"id": "x"}, "text": "Alpha"}, al.Inputs{"parent": int64(1), "tag": "section", "attributes": al.Inputs{"id": "b", "role": "card"}, "text": ""}, al.Inputs{"parent": int64(3), "tag": "h2", "attributes": al.Inputs{"id": "y"}, "text": "Beta"}, al.Inputs{"parent": int64(0), "tag": "section", "attributes": al.Inputs{"id": "c", "role": "card"}, "text": ""}, al.Inputs{"parent": int64(5), "tag": "h2", "attributes": al.Inputs{"id": "z"}, "text": "Gamma"}, al.Inputs{"parent": int64(0), "tag": "aside", "attributes": al.Inputs{"id": "Q"}, "text": ""}, al.Inputs{"parent": int64(7), "tag": "div", "attributes": al.Inputs{"id": "d"}, "text": ""}, al.Inputs{"parent": int64(8), "tag": "span", "attributes": al.Inputs{"id": "s"}, "text": ""}, al.Inputs{"parent": int64(7), "tag": "div", "attributes": al.Inputs{"id": "e"}, "text": ""}, al.Inputs{"parent": int64(10), "tag": "span", "attributes": al.Inputs{"id": "t"}, "text": ""}}
			case "html.minimum_labeled_dom_predicate_conjunction":
				in["nodes"] = []any{al.Inputs{"parent": int64(-1), "tag": "main", "attributes": al.Inputs{"id": "r"}, "text": ""}, al.Inputs{"parent": int64(0), "tag": "section", "attributes": al.Inputs{"id": "a", "role": "card"}, "text": ""}, al.Inputs{"parent": int64(1), "tag": "h2", "attributes": al.Inputs{"id": "x"}, "text": "Alpha"}, al.Inputs{"parent": int64(1), "tag": "section", "attributes": al.Inputs{"id": "b", "role": "card"}, "text": ""}, al.Inputs{"parent": int64(3), "tag": "h2", "attributes": al.Inputs{"id": "y"}, "text": "Beta"}, al.Inputs{"parent": int64(0), "tag": "section", "attributes": al.Inputs{"id": "c", "role": "card"}, "text": ""}, al.Inputs{"parent": int64(5), "tag": "h2", "attributes": al.Inputs{"id": "z"}, "text": "Gamma"}, al.Inputs{"parent": int64(0), "tag": "aside", "attributes": al.Inputs{"id": "Q"}, "text": ""}, al.Inputs{"parent": int64(7), "tag": "div", "attributes": al.Inputs{"id": "d"}, "text": ""}, al.Inputs{"parent": int64(8), "tag": "span", "attributes": al.Inputs{"id": "s"}, "text": ""}, al.Inputs{"parent": int64(7), "tag": "div", "attributes": al.Inputs{"id": "e"}, "text": ""}, al.Inputs{"parent": int64(10), "tag": "span", "attributes": al.Inputs{"id": "t"}, "text": ""}}
				in["positive"] = []any{int64(1), int64(3), int64(5)}
				in["negative"] = []any{int64(0), int64(2), int64(4), int64(7), int64(8)}
				in["predicates"] = []any{al.Inputs{"kind": "tag", "name": "section", "value": ""}, al.Inputs{"kind": "attribute_present", "name": "role", "value": ""}, al.Inputs{"kind": "attribute_equals", "name": "role", "value": "card"}}
			case "html.build_unique_anchor_relative_dom_address":
				in["nodes"] = []any{al.Inputs{"parent": int64(-1), "tag": "main", "attributes": al.Inputs{"id": "r"}, "text": ""}, al.Inputs{"parent": int64(0), "tag": "section", "attributes": al.Inputs{"id": "a", "role": "card"}, "text": ""}, al.Inputs{"parent": int64(1), "tag": "h2", "attributes": al.Inputs{"id": "x"}, "text": "Alpha"}, al.Inputs{"parent": int64(1), "tag": "section", "attributes": al.Inputs{"id": "b", "role": "card"}, "text": ""}, al.Inputs{"parent": int64(3), "tag": "h2", "attributes": al.Inputs{"id": "y"}, "text": "Beta"}, al.Inputs{"parent": int64(0), "tag": "section", "attributes": al.Inputs{"id": "c", "role": "card"}, "text": ""}, al.Inputs{"parent": int64(5), "tag": "h2", "attributes": al.Inputs{"id": "z"}, "text": "Gamma"}, al.Inputs{"parent": int64(0), "tag": "aside", "attributes": al.Inputs{"id": "Q"}, "text": ""}, al.Inputs{"parent": int64(7), "tag": "div", "attributes": al.Inputs{"id": "d"}, "text": ""}, al.Inputs{"parent": int64(8), "tag": "span", "attributes": al.Inputs{"id": "s"}, "text": ""}, al.Inputs{"parent": int64(7), "tag": "div", "attributes": al.Inputs{"id": "e"}, "text": ""}, al.Inputs{"parent": int64(10), "tag": "span", "attributes": al.Inputs{"id": "t"}, "text": ""}}
				in["target"] = int64(4)
				in["anchor_attribute"] = "role"
			case "html.audit_stable_identity_dom_changes":
				in["before"] = []any{al.Inputs{"parent": int64(-1), "tag": "main", "attributes": al.Inputs{"id": "r"}, "text": ""}, al.Inputs{"parent": int64(0), "tag": "section", "attributes": al.Inputs{"id": "a", "role": "card"}, "text": ""}, al.Inputs{"parent": int64(1), "tag": "h2", "attributes": al.Inputs{"id": "x"}, "text": "Alpha"}, al.Inputs{"parent": int64(1), "tag": "section", "attributes": al.Inputs{"id": "b", "role": "card"}, "text": ""}, al.Inputs{"parent": int64(3), "tag": "h2", "attributes": al.Inputs{"id": "y"}, "text": "Beta"}, al.Inputs{"parent": int64(0), "tag": "section", "attributes": al.Inputs{"id": "c", "role": "card"}, "text": ""}, al.Inputs{"parent": int64(5), "tag": "h2", "attributes": al.Inputs{"id": "z"}, "text": "Gamma"}, al.Inputs{"parent": int64(0), "tag": "aside", "attributes": al.Inputs{"id": "Q"}, "text": ""}, al.Inputs{"parent": int64(7), "tag": "div", "attributes": al.Inputs{"id": "d"}, "text": ""}, al.Inputs{"parent": int64(8), "tag": "span", "attributes": al.Inputs{"id": "s"}, "text": ""}, al.Inputs{"parent": int64(7), "tag": "div", "attributes": al.Inputs{"id": "e"}, "text": ""}, al.Inputs{"parent": int64(10), "tag": "span", "attributes": al.Inputs{"id": "t"}, "text": ""}}
				in["after"] = []any{al.Inputs{"parent": int64(-1), "tag": "main", "attributes": al.Inputs{"id": "r"}, "text": ""}, al.Inputs{"parent": int64(0), "tag": "section", "attributes": al.Inputs{"id": "c", "role": "card"}, "text": ""}, al.Inputs{"parent": int64(1), "tag": "h2", "attributes": al.Inputs{"id": "z"}, "text": "Gamma"}, al.Inputs{"parent": int64(0), "tag": "section", "attributes": al.Inputs{"id": "a", "role": "updated"}, "text": ""}, al.Inputs{"parent": int64(3), "tag": "h2", "attributes": al.Inputs{"id": "x"}, "text": "Alpha!"}, al.Inputs{"parent": int64(0), "tag": "section", "attributes": al.Inputs{"id": "b", "role": "card"}, "text": ""}, al.Inputs{"parent": int64(5), "tag": "h2", "attributes": al.Inputs{"id": "y"}, "text": "Beta"}, al.Inputs{"parent": int64(0), "tag": "aside", "attributes": al.Inputs{"id": "Q"}, "text": ""}, al.Inputs{"parent": int64(7), "tag": "div", "attributes": al.Inputs{"id": "e"}, "text": ""}, al.Inputs{"parent": int64(8), "tag": "span", "attributes": al.Inputs{"id": "t"}, "text": ""}, al.Inputs{"parent": int64(7), "tag": "div", "attributes": al.Inputs{"id": "d"}, "text": ""}, al.Inputs{"parent": int64(10), "tag": "span", "attributes": al.Inputs{"id": "s"}, "text": ""}, al.Inputs{"parent": int64(0), "tag": "footer", "attributes": al.Inputs{"id": "new"}, "text": ""}}
				in["identity_attribute"] = "id"
			case "html.audit_owned_field_cardinality_and_uniqueness":
				in["owners"] = []any{int64(1), int64(3), int64(5)}
				in["bindings"] = []any{al.Inputs{"node": int64(2), "field": "title", "value": "Alpha", "candidate": int64(0), "owner": int64(1), "distance": int64(1)}, al.Inputs{"node": int64(4), "field": "title", "value": "Beta", "candidate": int64(1), "owner": int64(3), "distance": int64(1)}, al.Inputs{"node": int64(6), "field": "title", "value": "Beta", "candidate": int64(2), "owner": int64(5), "distance": int64(1)}, al.Inputs{"node": int64(0), "field": "title", "value": "Outside", "candidate": int64(3), "owner": nil, "distance": nil}}
				in["rules"] = []any{al.Inputs{"field": "title", "min": int64(1), "max": int64(1), "unique_across_owners": true}}
			case "html.choose_declared_responsive_image_candidate_int":
				in["candidates"] = []any{al.Inputs{"url": "saved-small", "mode": "w", "value": int64(400)}, al.Inputs{"url": "saved-medium", "mode": "w", "value": int64(800)}, al.Inputs{"url": "saved-large", "mode": "w", "value": int64(1200)}}
				in["slot_width"] = int64(360)
				in["dpr_milli"] = int64(2000)
			case "html.audit_saved_image_descriptor_dimensions_int":
				in["observations"] = []any{al.Inputs{"url": "same", "mode": "w", "value": int64(400), "intrinsic_width": int64(400), "intrinsic_height": int64(200)}, al.Inputs{"url": "same", "mode": "w", "value": int64(800), "intrinsic_width": int64(700), "intrinsic_height": int64(350)}, al.Inputs{"url": "unknown", "mode": "w", "value": int64(800), "intrinsic_width": nil, "intrinsic_height": nil}, al.Inputs{"url": "other", "mode": "w", "value": int64(1200), "intrinsic_width": int64(1200), "intrinsic_height": int64(600)}}
			case "html.audit_saved_pagination_link_graph":
				in["start"] = "p1"
				in["pages"] = []any{al.Inputs{"id": "p1", "next": []any{"p2", "missing"}, "card_ids": []any{"A", "A"}}, al.Inputs{"id": "p2", "next": []any{"p1", "p3"}, "card_ids": []any{"B", "A"}}, al.Inputs{"id": "p3", "next": []any{}, "card_ids": []any{"C"}}, al.Inputs{"id": "isolated", "next": []any{}, "card_ids": []any{"D"}}}
			case "html.align_saved_hierarchical_header_rows":
				in["before"] = []any{[]any{"Price", "min"}, []any{"Price", "max"}, []any{"Name"}}
				in["after"] = []any{[]any{"Name"}, []any{"Price", "max"}, []any{"New"}}
				in["rows"] = []any{[]any{int64(3), int64(5), "x"}, []any{nil, int64(9), "y"}}
			case "html.normalize_saved_text_runs_with_source_spans":
				in["runs"] = []any{al.Inputs{"node": int64(2), "text": "  Hello", "break_before": false}, al.Inputs{"node": int64(3), "text": "🌟 world ", "break_before": false}, al.Inputs{"node": int64(4), "text": "line", "break_before": true}, al.Inputs{"node": int64(5), "text": "\n end ", "break_before": false}}
			case "logic.unify_first_order_type_terms":
				in["left"] = al.Inputs{"type": "Pair", "args": []any{al.Inputs{"var": "X"}, al.Inputs{"type": "List", "args": []any{al.Inputs{"var": "Y"}}}}}
				in["right"] = al.Inputs{"type": "Pair", "args": []any{al.Inputs{"type": "Int", "args": []any{}}, al.Inputs{"type": "List", "args": []any{al.Inputs{"var": "X"}}}}}
			case "logic.anti_unify_ground_type_terms":
				in["left"] = al.Inputs{"type": "Pair", "args": []any{al.Inputs{"type": "Int", "args": []any{}}, al.Inputs{"type": "Int", "args": []any{}}}}
				in["right"] = al.Inputs{"type": "Pair", "args": []any{al.Inputs{"type": "Text", "args": []any{}}, al.Inputs{"type": "Text", "args": []any{}}}}
			case "logic.derive_typed_signature_closure":
				in["signatures"] = []any{al.Inputs{"id": "a", "inputs": []any{"Raw"}, "output": "A", "cost": int64(3)}, al.Inputs{"id": "b", "inputs": []any{"Raw"}, "output": "B", "cost": int64(4)}, al.Inputs{"id": "combine", "inputs": []any{"A", "A"}, "output": "C", "cost": int64(1)}, al.Inputs{"id": "alt", "inputs": []any{"A", "B"}, "output": "C", "cost": int64(0)}, al.Inputs{"id": "fromC", "inputs": []any{"C"}, "output": "D", "cost": int64(2)}, al.Inputs{"id": "const", "inputs": []any{}, "output": "Z", "cost": int64(5)}, al.Inputs{"id": "cycle", "inputs": []any{"E"}, "output": "E", "cost": int64(0)}}
				in["sources"] = []any{"Raw"}
			case "optimization.minimum_typed_expression_tree_cost_int":
				in["signatures"] = []any{al.Inputs{"id": "a", "inputs": []any{"Raw"}, "output": "A", "cost": int64(3)}, al.Inputs{"id": "b", "inputs": []any{"Raw"}, "output": "B", "cost": int64(4)}, al.Inputs{"id": "combine", "inputs": []any{"A", "A"}, "output": "C", "cost": int64(1)}, al.Inputs{"id": "alt", "inputs": []any{"A", "B"}, "output": "C", "cost": int64(0)}, al.Inputs{"id": "fromC", "inputs": []any{"C"}, "output": "D", "cost": int64(2)}, al.Inputs{"id": "const", "inputs": []any{}, "output": "Z", "cost": int64(5)}, al.Inputs{"id": "cycle", "inputs": []any{"E"}, "output": "E", "cost": int64(0)}}
				in["sources"] = []any{"Raw"}
				in["target"] = "C"
				in["max_nodes"] = int64(5)
			case "optimization.minimum_shared_typed_construction_cost_int":
				in["signatures"] = []any{al.Inputs{"id": "a", "inputs": []any{"Raw"}, "output": "A", "cost": int64(3)}, al.Inputs{"id": "b", "inputs": []any{"Raw"}, "output": "B", "cost": int64(4)}, al.Inputs{"id": "combine", "inputs": []any{"A", "A"}, "output": "C", "cost": int64(1)}, al.Inputs{"id": "alt", "inputs": []any{"A", "B"}, "output": "C", "cost": int64(0)}, al.Inputs{"id": "fromC", "inputs": []any{"C"}, "output": "D", "cost": int64(2)}, al.Inputs{"id": "const", "inputs": []any{}, "output": "Z", "cost": int64(5)}, al.Inputs{"id": "cycle", "inputs": []any{"E"}, "output": "E", "cost": int64(0)}}
				in["sources"] = []any{"Raw"}
				in["targets"] = []any{"C", "D"}
			case "optimization.minimum_typed_source_addition_cost_int":
				in["signatures"] = []any{al.Inputs{"id": "a", "inputs": []any{"Raw"}, "output": "A", "cost": int64(3)}, al.Inputs{"id": "b", "inputs": []any{"Raw"}, "output": "B", "cost": int64(4)}, al.Inputs{"id": "combine", "inputs": []any{"A", "A"}, "output": "C", "cost": int64(1)}, al.Inputs{"id": "alt", "inputs": []any{"A", "B"}, "output": "C", "cost": int64(0)}, al.Inputs{"id": "fromC", "inputs": []any{"C"}, "output": "D", "cost": int64(2)}, al.Inputs{"id": "const", "inputs": []any{}, "output": "Z", "cost": int64(5)}, al.Inputs{"id": "cycle", "inputs": []any{"E"}, "output": "E", "cost": int64(0)}}
				in["sources"] = []any{}
				in["targets"] = []any{"D", "E"}
				in["candidates"] = []any{al.Inputs{"type": "Raw", "cost": int64(2)}, al.Inputs{"type": "A", "cost": int64(4)}, al.Inputs{"type": "E", "cost": int64(1)}}
			case "logic.count_typed_expression_trees_by_size":
				in["signatures"] = []any{al.Inputs{"id": "a", "inputs": []any{"Raw"}, "output": "A", "cost": int64(3)}, al.Inputs{"id": "b", "inputs": []any{"Raw"}, "output": "B", "cost": int64(4)}, al.Inputs{"id": "combine", "inputs": []any{"A", "A"}, "output": "C", "cost": int64(1)}, al.Inputs{"id": "alt", "inputs": []any{"A", "B"}, "output": "C", "cost": int64(0)}, al.Inputs{"id": "fromC", "inputs": []any{"C"}, "output": "D", "cost": int64(2)}, al.Inputs{"id": "const", "inputs": []any{}, "output": "Z", "cost": int64(5)}, al.Inputs{"id": "cycle", "inputs": []any{"E"}, "output": "E", "cost": int64(0)}}
				in["sources"] = []any{"Raw"}
				in["target"] = "C"
				in["max_nodes"] = int64(7)
			case "logic.enumerate_typed_node_rebinding_mutations":
				in["signatures"] = []any{al.Inputs{"id": "a", "inputs": []any{"Raw"}, "output": "A", "cost": int64(3)}, al.Inputs{"id": "b", "inputs": []any{"Raw"}, "output": "B", "cost": int64(4)}, al.Inputs{"id": "combine", "inputs": []any{"A", "A"}, "output": "C", "cost": int64(1)}, al.Inputs{"id": "alt", "inputs": []any{"A", "B"}, "output": "C", "cost": int64(0)}, al.Inputs{"id": "fromC", "inputs": []any{"C"}, "output": "D", "cost": int64(2)}, al.Inputs{"id": "const", "inputs": []any{}, "output": "Z", "cost": int64(5)}, al.Inputs{"id": "cycle", "inputs": []any{"E"}, "output": "E", "cost": int64(0)}}
				in["plan"] = al.Inputs{"inputs": []any{"Raw", "Raw"}, "steps": []any{al.Inputs{"operation": "a", "args": []any{int64(0)}}, al.Inputs{"operation": "a", "args": []any{int64(0)}}, al.Inputs{"operation": "b", "args": []any{int64(1)}}, al.Inputs{"operation": "combine", "args": []any{int64(2), int64(3)}}, al.Inputs{"operation": "fromC", "args": []any{int64(5)}}}, "outputs": []any{int64(2), int64(3), int64(6)}}
				in["step"] = int64(3)
			case "logic.inspect_typed_subgraph_cut_interface":
				in["signatures"] = []any{al.Inputs{"id": "a", "inputs": []any{"Raw"}, "output": "A", "cost": int64(3)}, al.Inputs{"id": "b", "inputs": []any{"Raw"}, "output": "B", "cost": int64(4)}, al.Inputs{"id": "combine", "inputs": []any{"A", "A"}, "output": "C", "cost": int64(1)}, al.Inputs{"id": "alt", "inputs": []any{"A", "B"}, "output": "C", "cost": int64(0)}, al.Inputs{"id": "fromC", "inputs": []any{"C"}, "output": "D", "cost": int64(2)}, al.Inputs{"id": "const", "inputs": []any{}, "output": "Z", "cost": int64(5)}, al.Inputs{"id": "cycle", "inputs": []any{"E"}, "output": "E", "cost": int64(0)}}
				in["plan"] = al.Inputs{"inputs": []any{"Raw", "Raw"}, "steps": []any{al.Inputs{"operation": "a", "args": []any{int64(0)}}, al.Inputs{"operation": "a", "args": []any{int64(0)}}, al.Inputs{"operation": "b", "args": []any{int64(1)}}, al.Inputs{"operation": "combine", "args": []any{int64(2), int64(3)}}, al.Inputs{"operation": "fromC", "args": []any{int64(5)}}}, "outputs": []any{int64(2), int64(3), int64(6)}}
				in["selected"] = []any{int64(0), int64(4)}
			case "logic.share_identical_typed_expression_nodes":
				in["signatures"] = []any{al.Inputs{"id": "a", "inputs": []any{"Raw"}, "output": "A", "cost": int64(3)}, al.Inputs{"id": "b", "inputs": []any{"Raw"}, "output": "B", "cost": int64(4)}, al.Inputs{"id": "combine", "inputs": []any{"A", "A"}, "output": "C", "cost": int64(1)}, al.Inputs{"id": "alt", "inputs": []any{"A", "B"}, "output": "C", "cost": int64(0)}, al.Inputs{"id": "fromC", "inputs": []any{"C"}, "output": "D", "cost": int64(2)}, al.Inputs{"id": "const", "inputs": []any{}, "output": "Z", "cost": int64(5)}, al.Inputs{"id": "cycle", "inputs": []any{"E"}, "output": "E", "cost": int64(0)}}
				in["plan"] = al.Inputs{"inputs": []any{"Raw", "Raw"}, "steps": []any{al.Inputs{"operation": "a", "args": []any{int64(0)}}, al.Inputs{"operation": "a", "args": []any{int64(0)}}, al.Inputs{"operation": "b", "args": []any{int64(1)}}, al.Inputs{"operation": "combine", "args": []any{int64(2), int64(3)}}, al.Inputs{"operation": "fromC", "args": []any{int64(5)}}}, "outputs": []any{int64(2), int64(3), int64(6)}}
			case "optimization.maximum_diverse_scenario_candidate_portfolio_int":
				in["candidates"] = []any{al.Inputs{"id": "a", "operations": []any{"x", "y"}, "scores": []any{int64(9), int64(1), int64(2)}}, al.Inputs{"id": "b", "operations": []any{"y", "z"}, "scores": []any{int64(1), int64(8), int64(3)}}, al.Inputs{"id": "c", "operations": []any{"x"}, "scores": []any{int64(3), int64(2), int64(9)}}, al.Inputs{"id": "d", "operations": []any{"x", "y"}, "scores": []any{int64(8), int64(8), int64(8)}}}
				in["count"] = int64(2)
				in["minimum_distance"] = int64(2)
			case "metrics.bound_saved_message_clock_offsets_int":
				in["clocks"] = []any{al.Inputs{"id": "A", "lower": int64(0), "upper": int64(0)}, al.Inputs{"id": "B", "lower": int64(-3), "upper": int64(3)}, al.Inputs{"id": "C", "lower": int64(-3), "upper": int64(3)}}
				in["messages"] = []any{al.Inputs{"from": "A", "to": "B", "send": int64(0), "receive": int64(2), "min_delay": int64(1), "max_delay": int64(3)}, al.Inputs{"from": "B", "to": "C", "send": int64(3), "receive": int64(4), "min_delay": int64(2), "max_delay": int64(3)}}
			case "metrics.tighten_saved_event_time_lag_bounds_int":
				in["events"] = []any{al.Inputs{"id": "a", "lower": int64(0), "upper": int64(2)}, al.Inputs{"id": "b", "lower": int64(1), "upper": int64(4)}, al.Inputs{"id": "c", "lower": int64(2), "upper": int64(5)}}
				in["constraints"] = []any{al.Inputs{"from": "a", "to": "b", "min_lag": int64(1), "max_lag": int64(2)}, al.Inputs{"from": "b", "to": "c", "min_lag": int64(1), "max_lag": int64(1)}}
				in["queries"] = []any{al.Inputs{"from": "a", "to": "c"}, al.Inputs{"from": "c", "to": "a"}}
			case "metrics.audit_critical_path_stage_reduction_sensitivity_int":
				in["durations"] = []any{int64(2), int64(4), int64(3), int64(1)}
				in["arcs"] = []any{al.Inputs{"from": int64(0), "to": int64(1)}, al.Inputs{"from": int64(0), "to": int64(2)}, al.Inputs{"from": int64(1), "to": int64(3)}, al.Inputs{"from": int64(2), "to": int64(3)}}
				in["reductions"] = []any{int64(1), int64(3), int64(2), int64(1)}
			case "trace.audit_declared_immediate_child_span_contract":
				in["spans"] = []any{al.Inputs{"id": "r", "parent": nil, "operation": "root"}, al.Inputs{"id": "a", "parent": "r", "operation": "db"}, al.Inputs{"id": "b", "parent": "r", "operation": "db"}, al.Inputs{"id": "c", "parent": "r", "operation": "cache"}, al.Inputs{"id": "z", "parent": "lost", "operation": "db"}}
				in["rules"] = []any{al.Inputs{"parent_operation": "root", "child_operation": "db", "min": int64(1), "max": int64(1)}, al.Inputs{"parent_operation": "root", "child_operation": "http", "min": int64(1), "max": int64(2)}}
			case "metrics.bound_uncertain_child_exclusive_wall_ticks_int":
				in["start"] = int64(0)
				in["end"] = int64(8)
				in["children"] = []any{al.Inputs{"start_lower": int64(1), "start_upper": int64(3), "end_lower": int64(4), "end_upper": int64(5)}, al.Inputs{"start_lower": int64(4), "start_upper": int64(5), "end_lower": int64(6), "end_upper": int64(7)}}
			case "metrics.bound_modular_multiwrap_counter_deltas_int":
				in["modulus"] = int64(10)
				in["pairs"] = []any{al.Inputs{"start": int64(0), "end": int64(1), "before": int64(9), "after": int64(2), "max_increment": int64(25)}, al.Inputs{"start": int64(1), "end": int64(2), "before": int64(2), "after": int64(5), "max_increment": int64(2)}, al.Inputs{"start": int64(2), "end": int64(3), "before": int64(5), "after": int64(5), "max_increment": int64(10)}}
			case "metrics.reconcile_explicit_counter_reset_epochs_int":
				in["samples"] = []any{al.Inputs{"tick": int64(0), "value": int64(3)}, al.Inputs{"tick": int64(5), "value": int64(4)}, al.Inputs{"tick": int64(9), "value": int64(6)}}
				in["resets"] = []any{al.Inputs{"tick": int64(2), "before": int64(5), "after": nil}, al.Inputs{"tick": int64(7), "before": nil, "after": int64(2)}}
				in["max_rate"] = int64(2)
			case "metrics.bound_paired_latency_interval_changes_int":
				in["pairs"] = []any{al.Inputs{"id": "r1", "before_lower": int64(2), "before_upper": int64(3), "after_lower": int64(4), "after_upper": int64(6)}, al.Inputs{"id": "r2", "before_lower": int64(3), "before_upper": int64(5), "after_lower": int64(2), "after_upper": int64(4)}, al.Inputs{"id": "r3", "before_lower": int64(1), "before_upper": int64(1), "after_lower": int64(1), "after_upper": int64(2)}}
				in["threshold"] = int64(0)
			case "metrics.bound_missing_binary_symptom_jaccard_int":
				in["windows"] = []any{al.Inputs{"left": int64(1), "right": int64(1)}, al.Inputs{"left": int64(1), "right": int64(-1)}, al.Inputs{"left": int64(-1), "right": int64(0)}, al.Inputs{"left": int64(-1), "right": int64(-1)}}
			case "metrics.bound_paired_symptom_onset_leads_int":
				in["incidents"] = []any{al.Inputs{"id": "i1", "left_lower": int64(1), "left_upper": int64(2), "right_lower": int64(3), "right_upper": int64(4)}, al.Inputs{"id": "i2", "left_lower": int64(3), "left_upper": int64(5), "right_lower": int64(2), "right_upper": int64(4)}, al.Inputs{"id": "i3", "left_lower": int64(2), "left_upper": int64(2), "right_lower": int64(2), "right_upper": int64(2)}}
			case "metrics.bound_discrete_outage_ticks_with_transition_budget_int":
				in["status"] = []any{int64(0), int64(-1), int64(1), int64(-1), int64(-1), int64(0)}
				in["max_transitions"] = int64(2)
			case "privacy.audit_equivalence_class_sizes_int":
				in["sizes"] = []any{int64(2), int64(2)}
				in["minimum_size"] = int64(2)
			case "logic.audit_finite_inductive_invariant":
				in["model"] = al.Inputs{"state_count": int64(4), "alphabet_size": int64(2), "initial": []any{int64(0)}, "accepting": []any{int64(2)}, "edges": []any{al.Inputs{"from": int64(0), "symbol": int64(0), "to": int64(1)}, al.Inputs{"from": int64(0), "symbol": int64(0), "to": int64(3)}, al.Inputs{"from": int64(1), "symbol": int64(1), "to": int64(2)}, al.Inputs{"from": int64(3), "symbol": int64(1), "to": int64(3)}}}
				in["invariant"] = []any{int64(0), int64(1), int64(2)}
			case "logic.shortest_ordered_milestone_trace":
				in["model"] = al.Inputs{"state_count": int64(4), "alphabet_size": int64(2), "initial": []any{int64(0)}, "accepting": []any{int64(2)}, "edges": []any{al.Inputs{"from": int64(0), "symbol": int64(0), "to": int64(1)}, al.Inputs{"from": int64(0), "symbol": int64(0), "to": int64(3)}, al.Inputs{"from": int64(1), "symbol": int64(1), "to": int64(2)}, al.Inputs{"from": int64(3), "symbol": int64(1), "to": int64(3)}}}
				in["milestones"] = []any{int64(1), int64(2)}
				in["forbidden"] = []any{int64(3)}
			case "logic.shortest_nfa_inclusion_counterexample":
				in["left"] = al.Inputs{"state_count": int64(4), "alphabet_size": int64(2), "initial": []any{int64(0)}, "accepting": []any{int64(2)}, "edges": []any{al.Inputs{"from": int64(0), "symbol": int64(0), "to": int64(1)}, al.Inputs{"from": int64(0), "symbol": int64(0), "to": int64(3)}, al.Inputs{"from": int64(1), "symbol": int64(1), "to": int64(2)}, al.Inputs{"from": int64(3), "symbol": int64(1), "to": int64(3)}}}
				in["right"] = al.Inputs{"state_count": int64(3), "alphabet_size": int64(2), "initial": []any{int64(0)}, "accepting": []any{int64(2)}, "edges": []any{al.Inputs{"from": int64(0), "symbol": int64(0), "to": int64(1)}, al.Inputs{"from": int64(1), "symbol": int64(0), "to": int64(2)}, al.Inputs{"from": int64(2), "symbol": int64(1), "to": int64(2)}}}
			case "logic.shortest_nfa_current_state_disclosure":
				in["model"] = al.Inputs{"state_count": int64(4), "alphabet_size": int64(2), "initial": []any{int64(0)}, "accepting": []any{int64(2)}, "edges": []any{al.Inputs{"from": int64(0), "symbol": int64(0), "to": int64(1)}, al.Inputs{"from": int64(0), "symbol": int64(0), "to": int64(3)}, al.Inputs{"from": int64(1), "symbol": int64(1), "to": int64(2)}, al.Inputs{"from": int64(3), "symbol": int64(1), "to": int64(3)}}}
				in["secret"] = []any{int64(3)}
			case "logic.greatest_cross_model_forward_simulation":
				in["left"] = al.Inputs{"state_count": int64(4), "alphabet_size": int64(2), "initial": []any{int64(0)}, "accepting": []any{int64(2)}, "edges": []any{al.Inputs{"from": int64(0), "symbol": int64(0), "to": int64(1)}, al.Inputs{"from": int64(0), "symbol": int64(0), "to": int64(3)}, al.Inputs{"from": int64(1), "symbol": int64(1), "to": int64(2)}, al.Inputs{"from": int64(3), "symbol": int64(1), "to": int64(3)}}}
				in["right"] = al.Inputs{"state_count": int64(3), "alphabet_size": int64(2), "initial": []any{int64(0)}, "accepting": []any{int64(2)}, "edges": []any{al.Inputs{"from": int64(0), "symbol": int64(0), "to": int64(1)}, al.Inputs{"from": int64(1), "symbol": int64(0), "to": int64(2)}, al.Inputs{"from": int64(2), "symbol": int64(1), "to": int64(2)}}}
			case "logic.refine_tau_weak_bisimulation":
				in["model"] = al.Inputs{"state_count": int64(3), "alphabet_size": int64(1), "initial": []any{int64(0)}, "accepting": []any{int64(2)}, "edges": []any{al.Inputs{"from": int64(0), "symbol": int64(-1), "to": int64(1)}, al.Inputs{"from": int64(1), "symbol": int64(0), "to": int64(2)}, al.Inputs{"from": int64(0), "symbol": int64(0), "to": int64(2)}}}
			case "logic.audit_partial_action_commutation_diamonds":
				in["model"] = al.Inputs{"state_count": int64(3), "alphabet_size": int64(2), "initial": []any{int64(0)}, "accepting": []any{int64(2)}, "edges": []any{al.Inputs{"from": int64(0), "symbol": int64(0), "to": int64(1)}, al.Inputs{"from": int64(0), "symbol": int64(1), "to": int64(2)}, al.Inputs{"from": int64(1), "symbol": int64(0), "to": int64(1)}, al.Inputs{"from": int64(2), "symbol": int64(0), "to": int64(2)}, al.Inputs{"from": int64(2), "symbol": int64(1), "to": int64(2)}}}
				in["action_pairs"] = []any{al.Inputs{"first": int64(0), "second": int64(1)}}
			case "logic.classify_dfa_monitor_prefix_verdict":
				in["model"] = al.Inputs{"state_count": int64(3), "alphabet_size": int64(2), "initial": []any{int64(0)}, "accepting": []any{int64(2)}, "edges": []any{al.Inputs{"from": int64(0), "symbol": int64(0), "to": int64(1)}, al.Inputs{"from": int64(0), "symbol": int64(1), "to": int64(2)}, al.Inputs{"from": int64(1), "symbol": int64(0), "to": int64(2)}, al.Inputs{"from": int64(1), "symbol": int64(1), "to": int64(1)}, al.Inputs{"from": int64(2), "symbol": int64(0), "to": int64(2)}, al.Inputs{"from": int64(2), "symbol": int64(1), "to": int64(2)}}}
				in["prefix"] = []any{int64(0)}
			case "logic.find_bounded_fault_observation_ambiguity":
				in["model"] = al.Inputs{"state_count": int64(4), "alphabet_size": int64(2), "initial": []any{int64(0)}, "accepting": []any{int64(2)}, "edges": []any{al.Inputs{"from": int64(0), "symbol": int64(0), "to": int64(1)}, al.Inputs{"from": int64(0), "symbol": int64(0), "to": int64(3)}, al.Inputs{"from": int64(1), "symbol": int64(1), "to": int64(2)}, al.Inputs{"from": int64(3), "symbol": int64(1), "to": int64(3)}}}
				in["fault_states"] = []any{int64(3)}
				in["delay"] = int64(1)
			case "logic.shortest_mealy_homing_word_int":
				in["next"] = []any{[]any{int64(0), int64(1)}, []any{int64(1), int64(2)}, []any{int64(2), int64(2)}}
				in["outputs"] = []any{[]any{int64(0), int64(0)}, []any{int64(0), int64(1)}, []any{int64(1), int64(0)}}
			case "logic.audit_reachable_nonblocking_model":
				in["model"] = al.Inputs{"state_count": int64(4), "alphabet_size": int64(2), "initial": []any{int64(0)}, "accepting": []any{int64(2)}, "edges": []any{al.Inputs{"from": int64(0), "symbol": int64(0), "to": int64(1)}, al.Inputs{"from": int64(0), "symbol": int64(0), "to": int64(3)}, al.Inputs{"from": int64(1), "symbol": int64(1), "to": int64(2)}, al.Inputs{"from": int64(3), "symbol": int64(1), "to": int64(3)}}}
			case "design.regular_fractional_factorial_generators_int":
				in["factors"] = int64(3)
				in["generators"] = []any{al.Inputs{"mask": int64(7), "sign": int64(1)}}
			case "design.minimum_interaction_foldover_mask_int":
				in["runs"] = []any{[]any{int64(1), int64(1), int64(1)}, []any{int64(-1), int64(-1), int64(1)}, []any{int64(-1), int64(1), int64(-1)}, []any{int64(1), int64(-1), int64(-1)}}
				in["effect_pairs"] = []any{al.Inputs{"left_mask": int64(1), "right_mask": int64(6)}}
			case "design.weighted_omitted_term_alias_matrix_int":
				in["included"] = []any{[]any{int64(1), int64(-1)}, []any{int64(1), int64(0)}, []any{int64(1), int64(1)}, []any{int64(1), int64(2)}}
				in["omitted"] = []any{[]any{int64(1)}, []any{int64(0)}, []any{int64(1)}, []any{int64(4)}}
				in["weights"] = []any{int64(1), int64(1), int64(1), int64(1)}
			case "design.g_optimal_subset_int":
				in["candidates"] = []any{[]any{int64(1), int64(-1)}, []any{int64(1), int64(0)}, []any{int64(1), int64(1)}, []any{int64(1), int64(2)}}
				in["evaluation"] = []any{[]any{int64(1), int64(-2)}, []any{int64(1), int64(3)}}
				in["count"] = int64(2)
			case "metrics.correlated_covariance_gls_int":
				in["matrix"] = []any{[]any{int64(1), int64(0)}, []any{int64(1), int64(1)}, []any{int64(1), int64(2)}}
				in["response"] = []any{int64(1), int64(2), int64(5)}
				in["covariance"] = []any{[]any{int64(2), int64(1), int64(0)}, []any{int64(1), int64(2), int64(0)}, []any{int64(0), int64(0), int64(1)}}
			case "metrics.leave_group_out_refit_press_int":
				in["matrix"] = []any{[]any{int64(1), int64(-1)}, []any{int64(1), int64(0)}, []any{int64(1), int64(1)}, []any{int64(1), int64(2)}}
				in["response"] = []any{int64(1), int64(2), int64(3), int64(7)}
				in["groups"] = []any{int64(0), int64(0), int64(1), int64(1)}
			case "math.quadratic_stationary_point_class_int":
				in["hessian"] = []any{[]any{int64(2), int64(0)}, []any{int64(0), int64(-4)}}
				in["gradient"] = []any{int64(2), int64(8)}
				in["constant"] = int64(3)
			case "metrics.fieller_ratio_inequality_set_int":
				in["numerator_estimate"] = int64(2)
				in["denominator_estimate"] = int64(3)
				in["variance_numerator"] = int64(1)
				in["variance_denominator"] = int64(1)
				in["covariance"] = int64(0)
				in["multiplier"] = al.Inputs{"numerator": int64(1), "denominator": int64(1)}
			case "metrics.satterthwaite_effective_df_int":
				in["components"] = []any{al.Inputs{"variance": int64(2), "df": int64(4)}, al.Inputs{"variance": int64(3), "df": int64(6)}}
			case "metrics.incomplete_block_adjusted_treatments_int":
				in["rows"] = []any{al.Inputs{"block": int64(0), "treatment": int64(0), "response": int64(10)}, al.Inputs{"block": int64(0), "treatment": int64(1), "response": int64(13)}, al.Inputs{"block": int64(1), "treatment": int64(1), "response": int64(23)}, al.Inputs{"block": int64(1), "treatment": int64(2), "response": int64(25)}, al.Inputs{"block": int64(2), "treatment": int64(0), "response": int64(30)}, al.Inputs{"block": int64(2), "treatment": int64(2), "response": int64(35)}}
				in["treatment_count"] = int64(3)
				in["block_count"] = int64(3)
			case "metrics.calibration_hysteresis_loop_area_int":
				in["knots"] = []any{al.Inputs{"x": int64(0), "up": int64(4), "down": int64(2)}, al.Inputs{"x": int64(3), "up": int64(1), "down": int64(2)}, al.Inputs{"x": int64(5), "up": int64(4), "down": int64(0)}}
			case "schema.audit_stable_field_id_compatibility":
				in["old"] = []any{al.Inputs{"id": int64(1), "name": "old", "kind": "int64", "required": true, "nullable": false, "has_default": false, "default": nil}, al.Inputs{"id": int64(2), "name": "retire", "kind": "string", "required": false, "nullable": true, "has_default": false, "default": nil}, al.Inputs{"id": int64(3), "name": "maybe", "kind": "bool", "required": false, "nullable": true, "has_default": false, "default": nil}}
				in["new"] = []any{al.Inputs{"id": int64(1), "name": "new", "kind": "int64", "required": true, "nullable": false, "has_default": false, "default": nil}, al.Inputs{"id": int64(3), "name": "maybe2", "kind": "bool", "required": false, "nullable": true, "has_default": false, "default": nil}, al.Inputs{"id": int64(4), "name": "added", "kind": "string", "required": true, "nullable": false, "has_default": true, "default": "x"}}
			case "records.migrate_stable_field_id_rows":
				in["writer"] = []any{al.Inputs{"id": int64(1), "name": "old", "kind": "int64", "required": true, "nullable": false, "has_default": false, "default": nil}, al.Inputs{"id": int64(2), "name": "retire", "kind": "string", "required": false, "nullable": true, "has_default": false, "default": nil}, al.Inputs{"id": int64(3), "name": "maybe", "kind": "bool", "required": false, "nullable": true, "has_default": false, "default": nil}}
				in["reader"] = []any{al.Inputs{"id": int64(1), "name": "new", "kind": "int64", "required": true, "nullable": false, "has_default": false, "default": nil}, al.Inputs{"id": int64(3), "name": "maybe2", "kind": "bool", "required": false, "nullable": true, "has_default": false, "default": nil}, al.Inputs{"id": int64(4), "name": "added", "kind": "string", "required": true, "nullable": false, "has_default": true, "default": "x"}}
				in["rows"] = []any{al.Inputs{"old": int64(3), "retire": nil}, al.Inputs{"old": int64(5), "maybe": false}, al.Inputs{"old": int64(-2), "maybe": nil}}
			case "records.apply_signed_bag_multiplicity_delta_int":
				in["base"] = []any{al.Inputs{"row": al.Inputs{"id": "a", "key": int64(1), "value": int64(3)}, "count": int64(2)}, al.Inputs{"row": al.Inputs{"id": "b", "key": int64(1), "value": int64(9)}, "count": int64(1)}, al.Inputs{"row": al.Inputs{"id": "c", "key": int64(2), "value": int64(1)}, "count": int64(1)}}
				in["delta"] = []any{al.Inputs{"row": al.Inputs{"id": "a", "key": int64(1), "value": int64(3)}, "count": int64(-2)}, al.Inputs{"row": al.Inputs{"id": "d", "key": int64(2), "value": int64(7)}, "count": int64(2)}}
			case "records.incremental_bag_inner_join_delta_int":
				in["left"] = []any{al.Inputs{"row": al.Inputs{"id": "a", "key": int64(1), "value": int64(3)}, "count": int64(2)}, al.Inputs{"row": al.Inputs{"id": "b", "key": int64(1), "value": int64(9)}, "count": int64(1)}, al.Inputs{"row": al.Inputs{"id": "c", "key": int64(2), "value": int64(1)}, "count": int64(1)}}
				in["left_delta"] = []any{al.Inputs{"row": al.Inputs{"id": "a", "key": int64(1), "value": int64(3)}, "count": int64(-2)}, al.Inputs{"row": al.Inputs{"id": "d", "key": int64(2), "value": int64(7)}, "count": int64(2)}}
				in["right"] = []any{al.Inputs{"row": al.Inputs{"key": int64(1), "name": "one"}, "count": int64(2)}}
				in["right_delta"] = []any{al.Inputs{"row": al.Inputs{"key": int64(1), "name": "one"}, "count": int64(-2)}, al.Inputs{"row": al.Inputs{"key": int64(2), "name": "two"}, "count": int64(3)}}
				in["left_key"] = "key"
				in["right_key"] = "key"
			case "records.incremental_bag_left_outer_join_delta_int":
				in["left"] = []any{al.Inputs{"row": al.Inputs{"id": "a", "key": int64(1), "value": int64(3)}, "count": int64(2)}, al.Inputs{"row": al.Inputs{"id": "b", "key": int64(1), "value": int64(9)}, "count": int64(1)}, al.Inputs{"row": al.Inputs{"id": "c", "key": int64(2), "value": int64(1)}, "count": int64(1)}}
				in["left_delta"] = []any{al.Inputs{"row": al.Inputs{"id": "a", "key": int64(1), "value": int64(3)}, "count": int64(-2)}, al.Inputs{"row": al.Inputs{"id": "d", "key": int64(2), "value": int64(7)}, "count": int64(2)}}
				in["right"] = []any{al.Inputs{"row": al.Inputs{"key": int64(1), "name": "one"}, "count": int64(2)}}
				in["right_delta"] = []any{al.Inputs{"row": al.Inputs{"key": int64(1), "name": "one"}, "count": int64(-2)}, al.Inputs{"row": al.Inputs{"key": int64(2), "name": "two"}, "count": int64(3)}}
				in["left_key"] = "key"
				in["right_key"] = "key"
			case "records.incremental_bag_group_extrema_delta_int":
				in["base"] = []any{al.Inputs{"row": al.Inputs{"id": "a", "key": int64(1), "value": int64(3)}, "count": int64(2)}, al.Inputs{"row": al.Inputs{"id": "b", "key": int64(1), "value": int64(9)}, "count": int64(1)}, al.Inputs{"row": al.Inputs{"id": "c", "key": int64(2), "value": int64(1)}, "count": int64(1)}}
				in["delta"] = []any{al.Inputs{"row": al.Inputs{"id": "a", "key": int64(1), "value": int64(3)}, "count": int64(-2)}, al.Inputs{"row": al.Inputs{"id": "d", "key": int64(2), "value": int64(7)}, "count": int64(2)}}
				in["group_field"] = "key"
				in["value_field"] = "value"
			case "records.incremental_distinct_projection_support_int":
				in["base"] = []any{al.Inputs{"row": al.Inputs{"id": "a", "key": int64(1), "value": int64(3)}, "count": int64(2)}, al.Inputs{"row": al.Inputs{"id": "b", "key": int64(1), "value": int64(9)}, "count": int64(1)}, al.Inputs{"row": al.Inputs{"id": "c", "key": int64(2), "value": int64(1)}, "count": int64(1)}}
				in["delta"] = []any{al.Inputs{"row": al.Inputs{"id": "a", "key": int64(1), "value": int64(3)}, "count": int64(-2)}, al.Inputs{"row": al.Inputs{"id": "d", "key": int64(2), "value": int64(7)}, "count": int64(2)}}
				in["fields"] = []any{"key"}
			case "records.incremental_bag_top_k_membership_int":
				in["base"] = []any{al.Inputs{"row": al.Inputs{"id": "a", "key": int64(1), "value": int64(3)}, "count": int64(2)}, al.Inputs{"row": al.Inputs{"id": "b", "key": int64(1), "value": int64(9)}, "count": int64(1)}, al.Inputs{"row": al.Inputs{"id": "c", "key": int64(2), "value": int64(1)}, "count": int64(1)}}
				in["delta"] = []any{al.Inputs{"row": al.Inputs{"id": "a", "key": int64(1), "value": int64(3)}, "count": int64(-2)}, al.Inputs{"row": al.Inputs{"id": "d", "key": int64(2), "value": int64(7)}, "count": int64(2)}}
				in["score_field"] = "value"
				in["k"] = int64(3)
			case "records.audit_partition_commit_batches_int":
				in["frontiers"] = []any{al.Inputs{"partition": "a", "start": int64(0), "end": int64(5)}, al.Inputs{"partition": "b", "start": int64(0), "end": int64(4)}}
				in["transactions"] = []any{al.Inputs{"tx": "t1", "partitions": []any{"a", "b"}, "committed": true}, al.Inputs{"tx": "t2", "partitions": []any{"a"}, "committed": true}, al.Inputs{"tx": "t3", "partitions": []any{"b"}, "committed": false}}
				in["batches"] = []any{al.Inputs{"tx": "t1", "partition": "a", "start": int64(0), "end": int64(3), "committed": true}, al.Inputs{"tx": "t1", "partition": "b", "start": int64(0), "end": int64(2), "committed": true}, al.Inputs{"tx": "t2", "partition": "a", "start": int64(2), "end": int64(4), "committed": true}, al.Inputs{"tx": "t3", "partition": "b", "start": int64(2), "end": int64(4), "committed": false}}
			case "records.replay_versioned_before_image_transactions_int":
				in["base"] = []any{al.Inputs{"id": "a", "version": int64(1), "value": al.Inputs{"n": int64(3)}}}
				in["transactions"] = []any{al.Inputs{"tx": "t1", "events": []any{al.Inputs{"id": "a", "before": al.Inputs{"version": int64(1), "value": al.Inputs{"n": int64(3)}}, "after": al.Inputs{"version": int64(2), "value": al.Inputs{"n": int64(4)}}}, al.Inputs{"id": "b", "before": nil, "after": al.Inputs{"version": int64(1), "value": al.Inputs{"n": int64(8)}}}}}, al.Inputs{"tx": "t2", "events": []any{al.Inputs{"id": "a", "before": al.Inputs{"version": int64(2), "value": al.Inputs{"n": int64(4)}}, "after": nil}}}}
			case "records.propagate_declared_lineage_mass_int":
				in["nodes"] = []any{"s", "t", "a", "b", "z"}
				in["sources"] = []any{al.Inputs{"node": "s", "amount": int64(12)}, al.Inputs{"node": "t", "amount": int64(2)}}
				in["edges"] = []any{al.Inputs{"to": "a", "numerator": int64(1), "denominator": int64(2), "from": "s"}, al.Inputs{"to": "b", "numerator": int64(1), "denominator": int64(3), "from": "s"}, al.Inputs{"to": "z", "numerator": int64(1), "denominator": int64(2), "from": "a"}, al.Inputs{"to": "z", "numerator": int64(1), "denominator": int64(1), "from": "b"}, al.Inputs{"to": "z", "numerator": int64(1), "denominator": int64(2), "from": "t"}}
			case "storage.bplus_balanced_bulk_index_int":
				in["keys"] = []any{int64(-8), int64(-2), int64(0), int64(1), int64(5), int64(6), int64(7), int64(20)}
				in["leaf_capacity"] = int64(3)
				in["fanout"] = int64(2)
			case "storage.bplus_checked_range_seek_int":
				in["tree"] = al.Inputs{"leaf_capacity": int64(3), "fanout": int64(2), "root": int64(5), "pages": []any{al.Inputs{"id": int64(0), "leaf": true, "keys": []any{int64(-8), int64(-2), int64(0)}, "children": []any{}, "next": int64(1)}, al.Inputs{"id": int64(1), "leaf": true, "keys": []any{int64(1), int64(5), int64(6)}, "children": []any{}, "next": int64(2)}, al.Inputs{"id": int64(2), "leaf": true, "keys": []any{int64(7), int64(20)}, "children": []any{}, "next": nil}, al.Inputs{"id": int64(3), "leaf": false, "keys": []any{int64(1)}, "children": []any{int64(0), int64(1)}, "next": nil}, al.Inputs{"id": int64(4), "leaf": false, "keys": []any{}, "children": []any{int64(2)}, "next": nil}, al.Inputs{"id": int64(5), "leaf": false, "keys": []any{int64(7)}, "children": []any{int64(3), int64(4)}, "next": nil}}}
				in["lower"] = int64(-2)
				in["upper"] = int64(6)
			case "storage.lsm_snapshot_visibility_int":
				in["runs"] = []any{[]any{al.Inputs{"key": int64(1), "sequence": int64(5), "tombstone": false, "value": "a"}, al.Inputs{"key": int64(1), "sequence": int64(2), "tombstone": false, "value": "old"}, al.Inputs{"key": int64(2), "sequence": int64(7), "tombstone": true, "value": nil}}, []any{al.Inputs{"key": int64(1), "sequence": int64(8), "tombstone": true, "value": nil}, al.Inputs{"key": int64(2), "sequence": int64(3), "tombstone": false, "value": "b"}, al.Inputs{"key": int64(3), "sequence": int64(6), "tombstone": false, "value": "c"}}}
				in["cutoff"] = int64(6)
			case "storage.lsm_retain_pinned_versions_int":
				in["runs"] = []any{[]any{al.Inputs{"key": int64(1), "sequence": int64(5), "tombstone": false, "value": "a"}, al.Inputs{"key": int64(1), "sequence": int64(2), "tombstone": false, "value": "old"}, al.Inputs{"key": int64(2), "sequence": int64(7), "tombstone": true, "value": nil}}, []any{al.Inputs{"key": int64(1), "sequence": int64(8), "tombstone": true, "value": nil}, al.Inputs{"key": int64(2), "sequence": int64(3), "tombstone": false, "value": "b"}, al.Inputs{"key": int64(3), "sequence": int64(6), "tombstone": false, "value": "c"}}}
				in["snapshots"] = []any{int64(3), int64(6)}
			case "storage.leveled_overlap_closure_int":
				in["files"] = []any{al.Inputs{"level": int64(0), "minimum": int64(1), "maximum": int64(3), "bytes": int64(8)}, al.Inputs{"level": int64(1), "minimum": int64(3), "maximum": int64(9), "bytes": int64(9)}, al.Inputs{"level": int64(0), "minimum": int64(8), "maximum": int64(12), "bytes": int64(4)}, al.Inputs{"level": int64(2), "minimum": int64(1), "maximum": int64(12), "bytes": int64(1)}, al.Inputs{"level": int64(1), "minimum": int64(20), "maximum": int64(22), "bytes": int64(4)}}
				in["start_ordinal"] = int64(0)
				in["maximum_bytes"] = int64(20)
			case "storage.bloom_build_int":
				in["keys"] = []any{int64(-2), int64(0), int64(4), int64(7)}
				in["width"] = int64(17)
				in["hash_count"] = int64(3)
				in["salt"] = int64(-7)
			case "storage.bloom_query_int":
				in["filter"] = al.Inputs{"width": int64(17), "hash_count": int64(3), "salt": int64(-7), "bits_base64": "w5IB"}
				in["keys"] = []any{int64(-2), int64(0), int64(4), int64(7), int64(5), int64(8)}
			case "storage.robin_hood_table_replay_int":
				in["slots"] = int64(4)
				in["operations"] = []any{al.Inputs{"op": "insert", "key": int64(0)}, al.Inputs{"op": "insert", "key": int64(1)}, al.Inputs{"op": "insert", "key": int64(4)}, al.Inputs{"op": "insert", "key": int64(8)}, al.Inputs{"op": "insert", "key": int64(9)}, al.Inputs{"op": "search", "key": int64(4)}, al.Inputs{"op": "delete", "key": int64(0)}, al.Inputs{"op": "search", "key": int64(8)}, al.Inputs{"op": "search", "key": int64(0)}}
			case "storage.linear_hash_split_replay_int":
				in["keys"] = []any{int64(0), int64(2), int64(4), int64(6), int64(-2), int64(1), int64(3), int64(5)}
				in["target_load"] = int64(1)
			case "storage.external_merge_pass_plan_int":
				in["run_pages"] = []any{int64(4), int64(2), int64(3), int64(7), int64(5)}
				in["fan_in"] = int64(2)
			case "storage.minimum_bushy_join_work_int":
				in["relation_count"] = int64(3)
				in["subset_cardinalities"] = []any{int64(3), int64(4), int64(5), int64(2), int64(9), int64(6), int64(3)}
			case "decision.ranked_pairs_lock_trace_int":
				in["preferences"] = []any{[]any{int64(0), int64(6), int64(3)}, []any{int64(4), int64(0), int64(7)}, []any{int64(7), int64(3), int64(0)}}
			case "decision.single_peaked_axis_audit_int":
				in["axis"] = []any{int64(0), int64(1), int64(2), int64(3)}
				in["ballots"] = []any{[]any{int64(1), int64(0), int64(2), int64(3)}, []any{int64(1), int64(3), int64(2), int64(0)}}
			case "decision.minimum_conflicting_preference_row_removal_int":
				in["candidate_count"] = int64(3)
				in["candidate"] = int64(0)
				in["ballots"] = []any{al.Inputs{"ranking": []any{int64(0), int64(1), int64(2)}, "weight": int64(3)}, al.Inputs{"ranking": []any{int64(1), int64(2), int64(0)}, "weight": int64(2)}, al.Inputs{"ranking": []any{int64(2), int64(0), int64(1)}, "weight": int64(2)}}
			case "decision.majority_grade_median_sequence_int":
				in["grades"] = []any{[]any{int64(4), int64(1), int64(4)}, []any{int64(3), int64(5), int64(3)}, []any{int64(2), int64(2), int64(2)}, []any{int64(3), int64(3), int64(5)}}
			case "decision.maximum_proportional_approval_committee_int":
				in["candidate_count"] = int64(4)
				in["committee_size"] = int64(2)
				in["ballots"] = []any{al.Inputs{"approved": []any{int64(0), int64(1)}, "weight": int64(4)}, al.Inputs{"approved": []any{int64(2)}, "weight": int64(3)}, al.Inputs{"approved": []any{int64(3), int64(0)}, "weight": int64(1)}}
			case "decision.hamilton_largest_remainder_int":
				in["weights"] = []any{int64(10), int64(10), int64(3)}
				in["seats"] = int64(7)
			case "decision.sainte_lague_divisor_allocation_int":
				in["weights"] = []any{int64(10), int64(10), int64(3)}
				in["seats"] = int64(7)
			case "decision.many_to_one_deferred_acceptance_int":
				in["applicant_preferences"] = []any{[]any{int64(0), int64(1)}, []any{int64(0)}, []any{int64(1), int64(0)}}
				in["recipient_preferences"] = []any{[]any{int64(1), int64(0), int64(2)}, []any{int64(0), int64(2)}}
				in["capacities"] = []any{int64(1), int64(1)}
			case "decision.audit_many_to_one_blocking_pairs_int":
				in["applicant_preferences"] = []any{[]any{int64(0), int64(1)}, []any{int64(0)}, []any{int64(1), int64(0)}}
				in["recipient_preferences"] = []any{[]any{int64(1), int64(0), int64(2)}, []any{int64(0), int64(2)}}
				in["capacities"] = []any{int64(1), int64(1)}
				in["assignment"] = []any{int64(1), int64(0), int64(-1)}
			case "decision.audit_additive_envy_ef1_efx_int":
				in["valuations"] = []any{[]any{int64(5), int64(1), int64(3)}, []any{int64(2), int64(6), int64(1)}}
				in["owners"] = []any{int64(0), int64(1), int64(1)}
			case "decision.maximum_positive_nash_welfare_int":
				in["valuations"] = []any{[]any{int64(5), int64(1), int64(3)}, []any{int64(2), int64(6), int64(1)}}
			case "quantum.clifford_basis_statevector_int":
				in["qubits"] = int64(2)
				in["basis"] = int64(0)
				in["gates"] = []any{al.Inputs{"op": "H", "targets": []any{int64(0)}}, al.Inputs{"op": "CNOT", "targets": []any{int64(0), int64(1)}}}
			case "quantum.basis_subset_marginals_int":
				in["state"] = al.Inputs{"qubits": int64(2), "amplitudes": []any{al.Inputs{"real": int64(1), "imag": int64(0)}, al.Inputs{"real": int64(0), "imag": int64(0)}, al.Inputs{"real": int64(0), "imag": int64(0)}, al.Inputs{"real": int64(1), "imag": int64(0)}}, "norm_squared": "2"}
				in["subset"] = []any{int64(1)}
			case "quantum.pauli_expectation_int":
				in["state"] = al.Inputs{"qubits": int64(2), "amplitudes": []any{al.Inputs{"real": int64(1), "imag": int64(0)}, al.Inputs{"real": int64(0), "imag": int64(0)}, al.Inputs{"real": int64(0), "imag": int64(0)}, al.Inputs{"real": int64(1), "imag": int64(0)}}, "norm_squared": "2"}
				in["pauli"] = "YY"
			case "quantum.reduced_density_matrix_int":
				in["state"] = al.Inputs{"qubits": int64(2), "amplitudes": []any{al.Inputs{"real": int64(1), "imag": int64(0)}, al.Inputs{"real": int64(0), "imag": int64(0)}, al.Inputs{"real": int64(0), "imag": int64(0)}, al.Inputs{"real": int64(1), "imag": int64(0)}}, "norm_squared": "2"}
				in["subset"] = []any{int64(0)}
			case "quantum.pure_bipartition_schmidt_rank_int":
				in["state"] = al.Inputs{"qubits": int64(2), "amplitudes": []any{al.Inputs{"real": int64(1), "imag": int64(0)}, al.Inputs{"real": int64(0), "imag": int64(0)}, al.Inputs{"real": int64(0), "imag": int64(0)}, al.Inputs{"real": int64(1), "imag": int64(0)}}, "norm_squared": "2"}
				in["subset"] = []any{int64(0)}
			case "quantum.stabilizer_commutation_rank_int":
				in["qubits"] = int64(2)
				in["generators"] = []any{al.Inputs{"pauli": "XX", "sign": int64(1)}, al.Inputs{"pauli": "ZZ", "sign": int64(1)}}
			case "quantum.pauli_error_syndrome_int":
				in["qubits"] = int64(2)
				in["generators"] = []any{al.Inputs{"pauli": "XX", "sign": int64(1)}, al.Inputs{"pauli": "ZZ", "sign": int64(1)}}
				in["error"] = "XI"
			case "quantum.minimum_weight_pauli_syndrome_int":
				in["qubits"] = int64(2)
				in["generators"] = []any{al.Inputs{"pauli": "XX", "sign": int64(1)}, al.Inputs{"pauli": "ZZ", "sign": int64(1)}}
				in["syndrome"] = []any{int64(0), int64(1)}
			case "quantum.css_logical_distances_int":
				in["qubits"] = int64(3)
				in["x_checks"] = []any{}
				in["z_checks"] = []any{int64(3), int64(6)}
			case "quantum.clifford_conjugate_pauli_int":
				in["pauli"] = "XI"
				in["sign"] = int64(1)
				in["gates"] = []any{al.Inputs{"op": "H", "targets": []any{int64(0)}}, al.Inputs{"op": "CNOT", "targets": []any{int64(0), int64(1)}}}
			case "quantum.pure_state_fidelity_int":
				in["left"] = al.Inputs{"qubits": int64(2), "amplitudes": []any{al.Inputs{"real": int64(1), "imag": int64(0)}, al.Inputs{"real": int64(0), "imag": int64(0)}, al.Inputs{"real": int64(0), "imag": int64(0)}, al.Inputs{"real": int64(1), "imag": int64(0)}}, "norm_squared": "2"}
				in["right"] = al.Inputs{"qubits": int64(2), "amplitudes": []any{al.Inputs{"real": int64(1), "imag": int64(0)}, al.Inputs{"real": int64(0), "imag": int64(0)}, al.Inputs{"real": int64(0), "imag": int64(0)}, al.Inputs{"real": int64(-1), "imag": int64(0)}}, "norm_squared": "2"}
			case "inspection.single_lot_rectification_int":
				in["population"] = int64(6)
				in["defects"] = int64(2)
				in["sample"] = int64(2)
				in["accept_max"] = int64(0)
			case "inspection.grouped_sequential_lot_plan_int":
				in["population"] = int64(6)
				in["defects"] = int64(2)
				in["stages"] = []any{al.Inputs{"draw": int64(2), "accept_max": int64(0), "reject_min": int64(2)}, al.Inputs{"draw": int64(2), "accept_max": int64(1), "reject_min": int64(2)}}
			case "inspection.invert_lot_count_equal_tails_int":
				in["population"] = int64(6)
				in["sample"] = int64(3)
				in["observed"] = int64(1)
				in["tail"] = al.Inputs{"numerator": int64(1), "denominator": int64(10)}
			case "inspection.minimum_two_risk_sampling_plan_int":
				in["population"] = int64(6)
				in["good_defects"] = int64(0)
				in["bad_defects"] = int64(3)
				in["max_good_reject"] = al.Inputs{"numerator": int64(1), "denominator": int64(10)}
				in["max_bad_accept"] = al.Inputs{"numerator": int64(1), "denominator": int64(4)}
			case "inspection.maximum_rectified_outgoing_defects_int":
				in["population"] = int64(6)
				in["sample"] = int64(2)
				in["accept_max"] = int64(0)
			case "inspection.stratified_detection_probability_int":
				in["strata"] = []any{al.Inputs{"population": int64(4), "defects": int64(1), "sample": int64(1)}, al.Inputs{"population": int64(3), "defects": int64(2), "sample": int64(1)}}
			case "inspection.minimum_cost_stratified_detection_int":
				in["strata"] = []any{al.Inputs{"population": int64(4), "defects": int64(1), "unit_cost": int64(1)}, al.Inputs{"population": int64(3), "defects": int64(2), "unit_cost": int64(2)}}
				in["maximum_cost"] = int64(5)
				in["minimum_detection"] = al.Inputs{"numerator": int64(3), "denominator": int64(4)}
			case "inspection.repeat_screen_binary_decision_int":
				in["trials"] = int64(3)
				in["reject_min"] = int64(2)
				in["defective_prior"] = al.Inputs{"numerator": int64(1), "denominator": int64(5)}
				in["true_positive"] = al.Inputs{"numerator": int64(3), "denominator": int64(4)}
				in["false_positive"] = al.Inputs{"numerator": int64(1), "denominator": int64(4)}
			case "inspection.binary_window_first_alarm_int":
				in["window"] = int64(3)
				in["minimum_ones"] = int64(2)
				in["horizon"] = int64(5)
				in["p"] = al.Inputs{"numerator": int64(1), "denominator": int64(3)}
			case "inspection.ewma_limit_trace_int":
				in["samples"] = []any{int64(1), int64(7), int64(10), int64(1), int64(-8)}
				in["initial"] = int64(0)
				in["alpha"] = al.Inputs{"numerator": int64(1), "denominator": int64(2)}
				in["lower"] = int64(-2)
				in["upper"] = int64(4)
			case "inspection.optimal_finite_lot_stop_policy_int":
				in["population"] = int64(5)
				in["prior"] = []any{al.Inputs{"defects": int64(0), "weight": int64(1)}, al.Inputs{"defects": int64(3), "weight": int64(1)}}
				in["good_max"] = int64(1)
				in["max_draws"] = int64(3)
				in["draw_cost"] = int64(1)
				in["bad_accept_cost"] = int64(10)
				in["good_reject_cost"] = int64(8)
			case "meter.audit_register_deltas_int":
				in["readings"] = []any{al.Inputs{"tick": int64(-3), "reading": int64(98), "wraps": int64(0), "break_before": false}, al.Inputs{"tick": int64(0), "reading": int64(2), "wraps": int64(1), "break_before": false}, al.Inputs{"tick": int64(5), "reading": int64(20), "wraps": int64(0), "break_before": false}, al.Inputs{"tick": int64(7), "reading": int64(3), "wraps": int64(0), "break_before": true}, al.Inputs{"tick": int64(10), "reading": int64(7), "wraps": int64(0), "break_before": false}}
				in["modulus"] = int64(100)
			case "energy.bill_piecewise_usage_int":
				in["usage"] = []any{al.Inputs{"start": int64(0), "end": int64(5), "amount": int64(7)}, al.Inputs{"start": int64(6), "end": int64(8), "amount": int64(4)}}
				in["rates"] = []any{al.Inputs{"start": int64(0), "end": int64(2), "price": int64(3)}, al.Inputs{"start": int64(2), "end": int64(7), "price": int64(-1)}, al.Inputs{"start": int64(7), "end": int64(8), "price": int64(5)}}
			case "energy.progressive_tier_charge_int":
				in["usage"] = int64(26)
				in["fixed"] = int64(2)
				in["tiers"] = []any{al.Inputs{"limit": int64(5), "price": int64(3)}, al.Inputs{"limit": nil, "price": int64(1)}}
			case "energy.compare_progressive_tariff_regions_int":
				in["left"] = al.Inputs{"fixed": int64(2), "tiers": []any{al.Inputs{"limit": int64(5), "price": int64(3)}, al.Inputs{"limit": nil, "price": int64(1)}}}
				in["right"] = al.Inputs{"fixed": int64(7), "tiers": []any{al.Inputs{"limit": int64(8), "price": int64(1)}, al.Inputs{"limit": nil, "price": int64(3)}}}
				in["maximum_usage"] = int64(12)
			case "energy.continuous_rolling_peak_int":
				in["rates"] = []any{al.Inputs{"start": int64(0), "end": int64(3), "rate": int64(2)}, al.Inputs{"start": int64(3), "end": int64(6), "rate": int64(7)}, al.Inputs{"start": int64(6), "end": int64(10), "rate": int64(1)}}
				in["window"] = int64(4)
			case "energy.coincident_channel_peak_int":
				in["intervals"] = []any{al.Inputs{"duration": int64(3), "loads": []any{int64(4), int64(1), int64(2)}}, al.Inputs{"duration": int64(1), "loads": []any{int64(1), int64(6), int64(1)}}, al.Inputs{"duration": int64(2), "loads": []any{int64(0), int64(5), int64(6)}}}
			case "energy.duration_weighted_load_curve_int":
				in["intervals"] = []any{al.Inputs{"duration": int64(3), "rate": int64(2)}, al.Inputs{"duration": int64(3), "rate": int64(7)}, al.Inputs{"duration": int64(4), "rate": int64(1)}, al.Inputs{"duration": int64(5), "rate": int64(7)}}
			case "energy.replay_lossy_storage_int":
				in["initial"] = int64(10)
				in["capacity"] = int64(20)
				in["steps"] = []any{al.Inputs{"charge": int64(3), "discharge": int64(0)}, al.Inputs{"charge": int64(0), "discharge": int64(2)}, al.Inputs{"charge": int64(0), "discharge": int64(0)}}
				in["charge_efficiency"] = al.Inputs{"numerator": int64(3), "denominator": int64(4)}
				in["discharge_efficiency"] = al.Inputs{"numerator": int64(4), "denominator": int64(5)}
				in["retention"] = al.Inputs{"numerator": int64(9), "denominator": int64(10)}
			case "energy.degree_time_linear_knots_int":
				in["knots"] = []any{al.Inputs{"tick": int64(0), "temperature": int64(-3)}, al.Inputs{"tick": int64(4), "temperature": int64(5)}, al.Inputs{"tick": int64(9), "temperature": int64(1)}}
				in["threshold"] = int64(2)
			case "energy.minimum_continuous_curtailment_peak_int":
				in["intervals"] = []any{al.Inputs{"duration": int64(3), "rate": int64(2)}, al.Inputs{"duration": int64(3), "rate": int64(7)}, al.Inputs{"duration": int64(4), "rate": int64(1)}, al.Inputs{"duration": int64(5), "rate": int64(7)}}
				in["remaining_energy"] = int64(20)
			case "energy.net_contiguous_import_export_int":
				in["imports"] = []any{al.Inputs{"start": int64(0), "end": int64(3), "rate": int64(6)}, al.Inputs{"start": int64(3), "end": int64(7), "rate": int64(1)}}
				in["exports"] = []any{al.Inputs{"start": int64(0), "end": int64(2), "rate": int64(2)}, al.Inputs{"start": int64(2), "end": int64(4), "rate": int64(4)}, al.Inputs{"start": int64(4), "end": int64(7), "rate": int64(3)}}
			case "layout.group_baseline_token_lines_int":
				in["tokens"], in["tolerance"] = []any{}, int64(0)
			case "layout.recursive_xy_whitespace_order_int":
				in["boxes"], in["minimum_gap"] = []any{}, int64(1)
			case "layout.reconstruct_ruled_table_cells_int":
				in["x_edges"], in["y_edges"] = []any{int64(0), int64(1)}, []any{int64(0), int64(1)}
				in["horizontal"] = []any{al.Inputs{"row": int64(0), "start_col": int64(0), "end_col": int64(1)}, al.Inputs{"row": int64(1), "start_col": int64(0), "end_col": int64(1)}}
				in["vertical"] = []any{al.Inputs{"col": int64(0), "start_row": int64(0), "end_row": int64(1)}, al.Inputs{"col": int64(1), "start_row": int64(0), "end_row": int64(1)}}
			case "layout.assign_boxes_to_cells_int":
				in["boxes"], in["cells"], in["minimum_numerator"], in["minimum_denominator"] = []any{}, []any{}, int64(0), int64(1)
			case "layout.repeated_margin_fingerprints_int":
				in["page_heights"], in["tokens"], in["band_numerator"], in["band_denominator"], in["minimum_pages"] = []any{int64(10)}, []any{}, int64(1), int64(10), int64(1)
			case "layout.reading_order_precedence_int":
				in["boxes"] = []any{}
			case "layout.match_adjacent_captions_int":
				in["figures"], in["captions"], in["direction"], in["maximum_gap"], in["minimum_numerator"], in["minimum_denominator"] = []any{}, []any{}, "below", int64(1), int64(0), int64(1)
			case "layout.minimum_ragged_line_breaks_int":
				in["widths"], in["line_width"], in["gap"] = []any{int64(1)}, int64(1), int64(0)
			case "layout.align_ordered_box_sequences_int":
				in["left"], in["right"], in["minimum_numerator"], in["minimum_denominator"] = []any{}, []any{}, int64(0), int64(1)
			case "layout.selection_span_boxes_int":
				in["runs"], in["start"], in["end"] = []any{}, int64(0), int64(1)
			case "layout.maximum_empty_page_rectangle_int":
				in["page"], in["obstacles"] = al.Inputs{"x0": int64(0), "y0": int64(0), "x1": int64(1), "y1": int64(1)}, []any{}
			case "queue.birth_death_stationary_int", "queue.birth_death_endpoint_absorption_int":
				in["birth_rates"], in["death_rates"] = []any{int64(1), int64(1)}, []any{int64(1), int64(1)}
			case "queue.engset_finite_source_blocking_int":
				in["sources"], in["servers"] = int64(2), int64(1)
			case "queue.mg1_pollaczek_khinchin_int":
				in["service"], in["arrival_numerator"], in["arrival_denominator"] = []any{al.Inputs{"duration": int64(1), "weight": int64(1)}}, int64(1), int64(2)
			case "queue.replay_fcfs_patience_int":
				in["jobs"], in["servers"], in["waiting_capacity"] = []any{al.Inputs{"arrival": int64(0), "work": int64(1), "patience": int64(0)}}, int64(1), int64(0)
			case "queue.replay_processor_sharing_int":
				in["jobs"] = []any{al.Inputs{"arrival": int64(0), "work": int64(1)}}
			case "network.empirical_arrival_envelope_int":
				in["cumulative"] = []any{int64(0), int64(1)}
			case "network.finite_min_plus_convolution_int", "network.finite_min_plus_deconvolution_int":
				in["left"], in["right"] = []any{int64(0), int64(1)}, []any{int64(0), int64(1)}
			case "network.finite_curve_deviations_int":
				in["arrival"], in["service"] = []any{int64(0), int64(1)}, []any{int64(0), int64(1)}
			case "queue.replay_deficit_round_robin_packets_int":
				in["queues"], in["quanta"] = []any{[]any{int64(1)}}, []any{int64(1)}
			case "tensor.audit_signed_strided_view_int", "tensor.materialize_signed_strided_view_int", "tensor.contract_labeled_dense_int", "tensor.coalesce_sparse_coordinates_int", "tensor.contract_labeled_sparse_int", "tensor.plan_rectangular_chunks_with_halo_int", "tensor.stitch_rectangular_chunk_cores_int", "tensor.scatter_coordinate_reduce_int", "tensor.scan_axis_exact_int", "tensor.reduce_ragged_offset_segments_int", "tensor.query_summed_rectangles_int":
				one := []any{int64(1)}
				zero := []any{int64(0)}
				v := []any{int64(3)}
				switch spec.Name {
				case "tensor.audit_signed_strided_view_int":
					in["shape"], in["strides"], in["offset"], in["storage_count"] = one, one, int64(0), int64(1)
				case "tensor.materialize_signed_strided_view_int":
					in["shape"], in["strides"], in["offset"], in["storage"] = one, one, int64(0), v
				case "tensor.contract_labeled_dense_int":
					t := al.Inputs{"shape": one, "labels": []any{"x"}, "values": v}
					in["left"], in["right"], in["output_labels"] = t, t, []any{"x"}
				case "tensor.contract_labeled_sparse_int":
					t := al.Inputs{"shape": one, "labels": []any{"x"}, "entries": []any{al.Inputs{"coordinate": zero, "value": int64(3)}}}
					in["left"], in["right"], in["output_labels"] = t, t, []any{"x"}
				case "tensor.coalesce_sparse_coordinates_int":
					in["shape"], in["entries"] = one, []any{}
				case "tensor.plan_rectangular_chunks_with_halo_int":
					in["shape"], in["chunk_shape"], in["halo"] = one, one, zero
				case "tensor.stitch_rectangular_chunk_cores_int":
					in["shape"], in["chunks"] = one, []any{al.Inputs{"start": zero, "end": one, "values": v}}
				case "tensor.scatter_coordinate_reduce_int":
					in["shape"], in["entries"], in["reducer"] = one, []any{}, "sum"
				case "tensor.scan_axis_exact_int":
					in["shape"], in["values"], in["axis"] = one, v, int64(0)
				case "tensor.reduce_ragged_offset_segments_int":
					in["offsets"], in["values"], in["reducer"] = []any{int64(0), int64(1)}, v, "sum"
				case "tensor.query_summed_rectangles_int":
					in["shape"], in["values"], in["queries"] = one, v, []any{al.Inputs{"start": zero, "end": one}}
				}
			case "design.audit_feasible_t_way_test_coverage_int", "design.minimum_feasible_t_way_test_suite_int":
				in["level_counts"], in["feasible_rows"] = []any{int64(1)}, []any{[]any{int64(0)}}
				if spec.Name == "design.audit_feasible_t_way_test_coverage_int" {
					in["selected"] = []any{int64(0)}
				}
			case "design.audit_unique_cause_mcdc_int", "design.minimum_unique_cause_mcdc_suite_int":
				in["outputs"] = []any{false, true}
				if spec.Name == "design.audit_unique_cause_mcdc_int" {
					in["selected"] = []any{int64(0), int64(1)}
				}
			case "logic.audit_saved_mealy_trace_int", "logic.shortest_mealy_state_distinguishing_word_int", "logic.build_mealy_characterizing_suffix_suite_int", "logic.compare_mealy_output_languages_int", "logic.shortest_mealy_transition_cover_walk_int", "design.minimum_saved_mealy_transition_pair_suite_int", "design.shrink_mealy_terminal_output_mismatch_word_int":
				m := al.Inputs{"start": int64(0), "transitions": []any{[]any{int64(0)}}, "outputs": []any{[]any{int64(0)}}}
				switch spec.Name {
				case "logic.compare_mealy_output_languages_int":
					in["left"], in["right"] = m, m
				case "design.shrink_mealy_terminal_output_mismatch_word_int":
					in["left"], in["right"], in["word"] = m, al.Inputs{"start": int64(0), "transitions": []any{[]any{int64(0)}}, "outputs": []any{[]any{int64(1)}}}, []any{int64(0)}
				case "logic.audit_saved_mealy_trace_int":
					in["machine"], in["word"], in["observed"] = m, []any{int64(0)}, []any{int64(0)}
				case "logic.shortest_mealy_state_distinguishing_word_int":
					in["machine"], in["left"], in["right"] = m, int64(0), int64(0)
				case "design.minimum_saved_mealy_transition_pair_suite_int":
					in["machine"], in["words"] = m, []any{[]any{int64(0), int64(0)}}
				default:
					in["machine"] = m
				}
			case "version.filter_saved_semver_constraints":
				in["versions"], in["constraint"] = []any{"1.0.0"}, al.Inputs{"allow_prerelease": false, "any": []any{[]any{}}}
			case "package.resolve_saved_single_version_dependencies", "package.audit_saved_dependency_lock", "package.minimum_churn_saved_dependency_resolution", "package.find_deletion_minimal_root_conflict", "package.explain_locked_dependency_path", "package.plan_prune_unreachable_locked_packages":
				in["repository"], in["roots"] = []any{}, []any{}
				if spec.Name == "package.audit_saved_dependency_lock" || spec.Name == "package.explain_locked_dependency_path" || spec.Name == "package.plan_prune_unreachable_locked_packages" {
					in["lock"] = []any{}
				}
				if spec.Name == "package.minimum_churn_saved_dependency_resolution" {
					in["prior"] = []any{}
				}
			case "package.compare_saved_dependency_locks":
				in["before"], in["after"] = []any{}, []any{}
			case "build.plan_saved_content_addressed_rebuild":
				in["tasks"] = []any{}
			case "package.audit_saved_file_ownership_conflicts":
				in["entries"] = []any{}
			case "package.select_saved_platform_artifact_variant":
				in["variants"] = []any{}
			case "optimization.minimum_kerf_cutting_stock_bars_int":
				in["pieces"], in["kerf"] = []any{int64(1)}, int64(0)
			case "optimization.minimum_integral_strip_packing_height_int":
				in["rectangles"] = []any{al.Inputs{"width": int64(1), "height": int64(1), "rotate": false}}
			case "optimization.minimum_all_units_supplier_order_cost_int":
				in["suppliers"] = []any{al.Inputs{"minimum": int64(1), "maximum": int64(1), "fixed": int64(0), "tiers": []any{al.Inputs{"minimum": int64(1), "price": int64(1)}}}}
			case "optimization.minimum_fixed_charge_transport_int":
				in["supply"], in["demand"], in["lanes"] = []any{int64(1)}, []any{int64(1)}, []any{[]any{al.Inputs{"capacity": int64(1), "unit": int64(1), "fixed": int64(1)}}}
			case "optimization.minimum_pickup_delivery_time_window_tour_int":
				in["travel"], in["requests"] = []any{[]any{int64(0)}}, []any{}
			case "optimization.discrete_candidate_p_center_int", "optimization.maximum_fixed_count_service_coverage_int":
				in["distances"] = []any{[]any{int64(1)}}
				if spec.Name == "optimization.maximum_fixed_count_service_coverage_int" {
					in["weights"] = []any{int64(1)}
				}
			case "optimization.minimum_empirical_newsvendor_cost_int":
				in["scenarios"] = []any{al.Inputs{"demand": int64(1), "weight": int64(1)}}
			case "records.replay_fefo_expiring_stock_int":
				in["lots"], in["demands"] = []any{}, []any{}
			case "optimization.minimum_independent_demand_reorder_point_int":
				in["periods"] = []any{[]any{al.Inputs{"demand": int64(1), "weight": int64(1)}}}
			case "optimization.minimum_two_item_joint_replenishment_int":
				in["capacity"], in["initial"], in["terminal"], in["periods"] = []any{int64(1), int64(1)}, []any{int64(0), int64(0)}, []any{int64(0), int64(0)}, []any{}
			case "worksheet.translate_a1_formula_copy":
				in["formula"], in["source"], in["target"] = "=A1", "A1", "B1"
			case "worksheet.rewrite_a1_formula_axis_edit":
				in["formula"], in["axis"], in["kind"] = "=A1", "row", "insert"
			case "worksheet.audit_a1_formula_dependencies", "worksheet.evaluate_exact_a1_workbook", "worksheet.plan_incremental_a1_recalculation", "worksheet.discover_relative_a1_formula_families", "worksheet.audit_transitive_a1_formula_input_leaves":
				in["cells"] = []any{al.Inputs{"cell": "A1", "value": int64(1)}}
				if spec.Name == "worksheet.plan_incremental_a1_recalculation" {
					in["changed"] = []any{"A1"}
				}
				if spec.Name == "worksheet.audit_transitive_a1_formula_input_leaves" {
					in["targets"] = []any{"A1"}
				}
			case "worksheet.audit_merged_cell_regions":
				in["merges"], in["occupied"] = []any{}, []any{}
			case "worksheet.materialize_multilevel_merged_header_paths":
				in["cells"], in["merges"] = []any{}, []any{}
			case "worksheet.discover_sparse_occupied_cell_regions":
				in["occupied"] = []any{"A1"}
			case "worksheet.plan_vertical_row_block_pagination_int":
				in["heights"], in["header_rows"], in["keep_together"] = []any{int64(1)}, int64(0), []any{}
			case "image.resample_pixel_area_average_exact_int", "image.integer_cdf53_lifting_grid_int", "image.discrete_radon_line_sums_int", "image.signed_squared_template_correlation_int", "image.seeded_minimax_topographic_flood_int", "image.gray_level_cooccurrence_texture_int", "image.sauvola_dark_threshold_exact_int", "image.local_structure_tensor_harris_int", "image.superlevel_component_persistence_int", "image.label_region_geometric_moments_int":
				in["grid"] = []any{[]any{int64(0), int64(1)}, []any{int64(1), int64(0)}}
				switch spec.Name {
				case "image.integer_cdf53_lifting_grid_int":
					in["inverse"] = false
				case "image.discrete_radon_line_sums_int":
					in["dx"], in["dy"] = int64(1), int64(0)
				case "image.signed_squared_template_correlation_int":
					in["template"] = []any{[]any{int64(0), int64(1)}}
				case "image.seeded_minimax_topographic_flood_int":
					in["seeds"], in["connectivity"] = []any{al.Inputs{"row": int64(0), "column": int64(0), "label": int64(1)}}, int64(4)
				case "image.gray_level_cooccurrence_texture_int":
					in["levels"], in["dx"], in["dy"] = int64(2), int64(1), int64(0)
				case "image.sauvola_dark_threshold_exact_int", "image.local_structure_tensor_harris_int":
					in["radius"], in["k_numerator"], in["k_denominator"] = int64(1), int64(1), int64(2)
				case "image.superlevel_component_persistence_int":
					in["connectivity"] = int64(4)
				}
			case "image.grayscale_geodesic_reconstruction_int":
				in["marker"], in["mask"], in["mode"], in["connectivity"] = []any{[]any{int64(0)}}, []any{[]any{int64(1)}}, "dilation", int64(4)
			case "records.audit_view_serializability_int":
				in["observations"] = []any{}
			case "records.audit_transaction_recovery_properties_int":
				in["events"] = []any{al.Inputs{"transaction": int64(0), "kind": "commit"}}
			case "records.audit_committed_snapshot_isolation_int":
				in["transactions"] = []any{}
			case "records.check_finite_history_linearizability_int":
				in["model"], in["initial"], in["operations"] = "register", []any{int64(0)}, []any{}
			case "records.merge_observed_remove_set_states_int", "records.merge_pn_counter_states_int":
				in["states"] = []any{}
			case "records.plan_consistent_ring_reassignment_int":
				in["old"], in["new"] = []any{al.Inputs{"token": int64(0), "node": "a"}}, []any{al.Inputs{"token": int64(0), "node": "b"}}
			case "records.audit_cross_configuration_quorum_intersections_int":
				in["old"], in["new"] = al.Inputs{"members": []any{int64(0)}, "read": int64(1), "write": int64(1)}, al.Inputs{"members": []any{int64(0)}, "read": int64(1), "write": int64(1)}
			case "records.audit_message_consistent_cut_int":
				in["process_lengths"], in["cut"], in["links"] = []any{int64(1)}, []any{int64(0)}, []any{}
			case "records.audit_saved_raft_log_invariants_int":
				in["servers"] = []any{}
			case "records.audit_session_read_guarantees_int":
				in["events"] = []any{}
			case "text.build_unicode_suffix_array", "text.shortest_unique_starting_spans", "text.minimum_palindromic_partition", "text.cyclic_burrows_wheeler_transform":
				in["text"] = "aba"
			case "text.find_overlapping_multi_literal_spans":
				in["patterns"] = []any{"a"}
			case "text.find_bounded_levenshtein_spans":
				in["pattern"], in["max_distance"] = "id", int64(0)
			case "text.inverse_cyclic_burrows_wheeler_transform":
				in["last"], in["primary"] = "a", int64(0)
			case "text.analyze_ll1_grammar", "text.count_cnf_grammar_parses":
				in["terminals"], in["nonterminals"], in["start"], in["productions"] = []any{"a"}, []any{"S"}, "S", []any{al.Inputs{"lhs": "S", "rhs": []any{"a"}}}
				if spec.Name == "text.count_cnf_grammar_parses" {
					in["tokens"] = []any{"a"}
				}
			case "text.merge_base_relative_rune_edits":
				in["left"], in["right"] = []any{}, []any{}
			case "text.find_pairwise_maximal_exact_spans":
				in["minimum_length"] = int64(1)
			case "math.triangulate_simple_planar_polygon_int", "math.minimum_enclosing_planar_circle_int", "math.convex_planar_minkowski_sum_int", "math.clip_planar_voronoi_cell_int", "math.synchronized_planar_path_closest_approach_int", "math.audit_triangle_mesh_edge_incidence_int", "math.orient_triangle_mesh_faces_int", "math.audit_triangle_mesh_vertex_links_int", "math.closed_oriented_mesh_volume_centroid_int", "math.sample_planar_triangle_mesh_affine_int":
				p := func(x, y int64) al.Inputs { return al.Inputs{"x": x, "y": y} }
				z := func(x, y, z int64) al.Inputs { return al.Inputs{"x": x, "y": y, "z": z} }
				q := func(t, x, y int64) al.Inputs { return al.Inputs{"t": t, "x": x, "y": y} }
				triangle := []any{p(0, 0), p(4, 0), p(0, 4)}
				f := func(a, b, c int64) []any { return []any{a, b, c} }
				switch spec.Name {
				case "math.triangulate_simple_planar_polygon_int", "math.minimum_enclosing_planar_circle_int":
					in["points"] = triangle
				case "math.convex_planar_minkowski_sum_int":
					in["left"], in["right"] = triangle, triangle
				case "math.clip_planar_voronoi_cell_int":
					in["polygon"], in["sites"], in["site"] = triangle, []any{p(1, 1)}, int64(0)
				case "math.synchronized_planar_path_closest_approach_int":
					in["left"], in["right"] = []any{q(0, 0, 0), q(2, 2, 0)}, []any{q(0, 1, 1), q(2, 1, 1)}
				case "math.audit_triangle_mesh_edge_incidence_int", "math.orient_triangle_mesh_faces_int", "math.audit_triangle_mesh_vertex_links_int":
					in["vertex_count"], in["faces"] = int64(3), []any{f(0, 1, 2)}
				case "math.closed_oriented_mesh_volume_centroid_int":
					in["vertices"], in["faces"] = []any{z(0, 0, 0), z(1, 0, 0), z(0, 1, 0), z(0, 0, 1)}, []any{f(0, 2, 1), f(0, 1, 3), f(0, 3, 2), f(1, 2, 3)}
				case "math.sample_planar_triangle_mesh_affine_int":
					in["vertices"], in["faces"], in["values"], in["queries"] = triangle, []any{f(0, 1, 2)}, []any{int64(1), int64(2), int64(3)}, []any{p(1, 1)}
				}
			case "logic.solve_two_sat", "logic.infer_horn_least_model", "logic.audit_cnf_backbone", "logic.find_deletion_minimal_cnf_unsat_core", "logic.compile_ordered_reduced_cnf_decision_diagram":
				in["clauses"] = []any{}
			case "logic.solve_boolean_xor_affine":
				in["equations"] = []any{}
			case "optimization.maximum_weight_cnf_satisfaction_int":
				in["clauses"] = []any{}
			case "optimization.propagate_binary_arc_consistency_int", "optimization.filter_all_different_support_int", "optimization.filter_extensional_table_support_int":
				in["domains"] = []any{[]any{int64(1)}}
				if spec.Name == "optimization.propagate_binary_arc_consistency_int" {
					in["constraints"] = []any{}
				}
				if spec.Name == "optimization.filter_extensional_table_support_int" {
					in["tuples"] = []any{[]any{int64(1)}}
				}
			case "logic.evaluate_finite_ctl_model", "logic.evaluate_finite_trace_ltl":
				in["labels"] = []any{[]any{"a"}}
				in["formula"] = al.Inputs{"op": "atom", "label": "a"}
				if spec.Name == "logic.evaluate_finite_ctl_model" {
					in["arcs"], in["initial"] = []any{}, []any{int64(0)}
				}
			case "logic.find_generalized_buchi_accepting_lasso":
				in["arcs"], in["initial"], in["acceptance_sets"] = []any{}, []any{int64(0)}, []any{}
			case "logic.audit_periodic_action_fairness":
				in["loop"], in["rules"] = []any{al.Inputs{"enabled": []any{"a"}, "taken": "a"}}, []any{}
			case "logic.synthesize_turn_based_reachability_strategy":
				in["owners"], in["arcs"], in["targets"] = []any{int64(0)}, []any{}, []any{int64(0)}
			case "logic.refine_labelled_strong_bisimulation":
				in["labels"], in["transitions"] = []any{[]any{}}, []any{}
			case "logic.explore_bounded_petri_markings":
				in["initial"], in["capacity"], in["transitions"] = []any{int64(0)}, []any{int64(1)}, []any{}
			case "logic.analyze_cfg_live_variables", "logic.analyze_cfg_reaching_definitions", "logic.audit_cfg_definite_assignment":
				in["blocks"], in["arcs"], in["entry"] = []any{al.Inputs{"uses": []any{}, "defines": []any{}}}, []any{}, int64(0)
				if spec.Name == "logic.audit_cfg_definite_assignment" {
					in["entry_defined"] = []any{}
				}
			case "math.solve_zero_sum_game_exact_int":
				in["payoffs"] = []any{[]any{int64(1)}}
			case "math.audit_pure_nash_profiles_int", "math.eliminate_strict_pure_dominance_int", "math.maximize_correlated_equilibrium_welfare_int", "math.audit_mixed_strategy_regret_int":
				in["row_payoffs"] = []any{[]any{int64(1)}}
				in["column_payoffs"] = []any{[]any{int64(2)}}
				if spec.Name == "math.audit_mixed_strategy_regret_int" {
					in["row_weights"], in["column_weights"] = []any{int64(1)}, []any{int64(1)}
				}
			case "math.cooperative_shapley_allocation_int", "math.audit_cooperative_core_allocation_int", "math.minimum_nonnegative_least_core_slack_int":
				in["coalition_values"] = []any{int64(0), int64(1), int64(1), int64(2)}
				if spec.Name == "math.audit_cooperative_core_allocation_int" {
					in["allocation"] = []any{"1", "1"}
				}
			case "metrics.replay_set_associative_writeback_cache_int", "metrics.replay_asid_tagged_tlb_int", "metrics.replay_buddy_allocator_int", "metrics.replay_copy_on_write_pages_int", "metrics.replay_wal_checkpoint_crashes_int", "metrics.replay_append_only_segment_cleaning_int":
				in["events"] = []any{}
				if spec.Name == "metrics.replay_append_only_segment_cleaning_int" {
					in["segments"] = int64(2)
				}
			case "metrics.replay_disk_sstf_arrivals_int":
				in["requests"] = []any{al.Inputs{"arrival": int64(0), "cylinder": int64(1)}}
			case "metrics.account_batched_parity_stripe_writes_int":
				in["writes"] = []any{al.Inputs{"batch": int64(0), "block": int64(1)}}
				in["data_disks"] = int64(3)
			case "encoding.build_systematic_erasure_shards":
				in["data"] = []any{"YQ==", "Yg=="}
			case "encoding.recover_systematic_erasure_shards":
				in["shards"] = []any{"YQ==", "Yg==", nil}
				in["data_count"] = int64(2)
			case "encoding.encode_hamming_secded_words":
				in["data_base64"] = "AAAAAAAAAAA="
			case "encoding.decode_hamming_secded_words":
				in["code_base64"] = "AAAAAAAAAAAA"
			case "digest.build_saved_merkle_leaf_proof":
				in["leaves"] = []any{""}
				in["index"] = int64(0)
			case "digest.verify_saved_merkle_leaf_proof":
				in["leaf_base64"] = ""
				in["index"] = int64(0)
				in["siblings"] = []any{}
				in["expected_root"] = strings.Repeat("0", 64)
			case "binary.locate_rolling_block_matches":
				in["reference_base64"], in["target_base64"] = "", ""
				in["block_size"] = int64(8)
			case "binary.plan_content_defined_chunks":
				in["data_base64"] = ""
				in["min_size"], in["max_size"], in["mask_bits"] = int64(32), int64(64), int64(4)
			case "optimization.minimum_unrelated_machine_makespan_int":
				in["durations"] = []any{[]any{int64(1), nil}, []any{int64(2), int64(1)}}
			case "optimization.minimum_release_weighted_completion_int":
				in["jobs"] = []any{al.Inputs{"release": int64(0), "duration": int64(1), "weight": int64(1)}}
			case "optimization.minimum_no_wait_flow_shop_makespan_int":
				in["jobs"] = []any{al.Inputs{"first": int64(1), "second": int64(2)}}
			case "optimization.minimum_parallel_batch_completion_int":
				in["jobs"] = []any{al.Inputs{"size": int64(1), "duration": int64(1), "weight": int64(1)}}
			case "optimization.minimum_project_mode_cost_int":
				in["tasks"] = []any{al.Inputs{"modes": []any{al.Inputs{"duration": int64(1), "cost": int64(0)}}}}
				in["arcs"] = []any{}
			case "optimization.schedule_calendar_preemptive_deadlines_int":
				in["jobs"] = []any{al.Inputs{"release": int64(0), "deadline": int64(1), "duration": int64(1)}}
				in["availability"] = []any{al.Inputs{"start": int64(0), "end": int64(1)}}
			case "optimization.minimum_periodic_service_gap_int":
				in["ticks"] = []any{int64(0)}
			case "optimization.minimum_worker_continuity_switches_int":
				in["availability"] = []any{[]any{true}}
				in["demand"] = []any{int64(1)}

			case "records.replay_event_time_tumbling_windows_int", "records.replay_event_time_session_merges_int":
				in["events"] = []any{al.Inputs{"kind": "event", "key": "a", "at": int64(1), "value": int64(7)}, al.Inputs{"kind": "watermark", "at": int64(4)}}
			case "metrics.rolling_slo_burn_exact_int", "metrics.audit_multiwindow_slo_burn_int":
				in["rows"] = []any{al.Inputs{"at": int64(1), "total": int64(10), "failed": int64(1)}}
				in["evaluations"] = []any{int64(1)}
				if spec.Name == "metrics.audit_multiwindow_slo_burn_int" {
					in["rules"] = []any{al.Inputs{"id": "a", "short_width": int64(1), "long_width": int64(2), "threshold_num": int64(1), "threshold_den": int64(1), "minimum_total": int64(1)}}
				}
			case "metrics.rolling_weighted_top_categories_int":
				in["rows"] = []any{al.Inputs{"at": int64(1), "key": "a", "count": int64(2)}}
				in["evaluations"] = []any{int64(1)}
			case "metrics.build_count_min_sketch_int", "metrics.summarize_weighted_misra_gries_int":
				in["rows"] = []any{al.Inputs{"key": "a", "count": int64(2)}}
				if spec.Name == "metrics.build_count_min_sketch_int" {
					in["width"] = int64(2)
				}
			case "metrics.merge_count_min_sketches_int", "metrics.query_count_min_sketch_int":
				sketch := al.Inputs{"width": int64(2), "depth": int64(1), "seed": "s", "total": "0", "counters": []any{[]any{"0", "0"}}}
				if spec.Name == "metrics.merge_count_min_sketches_int" {
					in["left"], in["right"] = sketch, sketch
				} else {
					in["sketch"] = sketch
					in["keys"] = []any{"x"}
				}
			case "metrics.merge_weighted_misra_gries_int":
				summary := al.Inputs{"capacity": int64(2), "total": "0", "decrements": "0", "counters": []any{}}
				in["left"], in["right"] = summary, summary
			case "json.apply_saved_merge_patch":
				in["document"], in["patch"] = "{}", `{"a":1}`
			case "json.build_representable_merge_patch":
				in["before"], in["after"] = "{}", `{"a":1}`
			case "json.apply_ordered_saved_patch", "json.invert_ordered_saved_patch":
				in["document"], in["patch"] = "{}", `[{"op":"add","path":"/a","value":1}]`
			case "api.audit_route_table_intersections", "api.dispatch_decoded_route_table", "api.synthesize_exclusive_route_paths":
				in["routes"] = []any{al.Inputs{"id": "a", "method": "GET", "segments": []any{"items"}, "tail": true, "priority": int64(1)}}
				if spec.Name == "api.dispatch_decoded_route_table" {
					in["method"] = "GET"
					in["segments"] = []any{"items", "new"}
				}
			case "http.reassemble_saved_byte_fragments":
				in["total_bytes"] = int64(1)
				in["fragments"] = []any{al.Inputs{"offset": int64(0), "data_base64": "YQ=="}}
			case "image.binary_mask_morphology", "image.fill_enclosed_mask_holes", "image.mask_squared_euclidean_distance_int", "image.trace_binary_mask_boundary_loops", "image.thin_binary_mask_zhang_suen", "image.align_binary_masks_iou_int":
				grid := []any{[]any{true, false}, []any{false, true}}
				if spec.Name == "image.align_binary_masks_iou_int" {
					in["reference"], in["moving"] = grid, grid
					in["shifts"] = []any{al.Inputs{"dy": int64(0), "dx": int64(0)}}
				} else {
					in["grid"] = grid
				}
				if _, ok := in["offsets"]; ok {
					in["offsets"] = []any{al.Inputs{"dy": int64(0), "dx": int64(0)}}
					in["operation"] = "dilate"
				}
				if _, ok := in["background_connectivity"]; ok {
					in["background_connectivity"] = int64(4)
				}
			case "image.otsu_integer_threshold", "image.summed_area_rectangles_int", "image.label_grid_boundary_adjacency_int", "image.convolve_integer_grid":
				in["grid"] = []any{[]any{int64(0), int64(7)}, []any{int64(7), int64(1)}}
				if _, ok := in["rectangles"]; ok {
					in["rectangles"] = []any{al.Inputs{"top": int64(0), "left": int64(0), "bottom": int64(2), "right": int64(2)}}
				}
				if _, ok := in["kernel"]; ok {
					in["kernel"] = []any{[]any{int64(1)}}
					in["anchor_row"], in["anchor_col"] = int64(0), int64(0)
				}
			case "logic.determinize_epsilon_nfa":
				in["state_count"], in["alphabet_size"], in["start"] = int64(2), int64(1), int64(0)
				in["accepting"] = []any{int64(1)}
				in["edges"] = []any{al.Inputs{"from": int64(0), "to": int64(1), "symbol": int64(-1)}}
			case "logic.compare_dfa_languages", "logic.shortest_dfa_completion", "logic.count_dfa_words_by_length", "logic.analyze_dfa_language_finiteness", "logic.rank_dfa_accepted_word", "logic.unrank_dfa_accepted_word", "logic.audit_dfa_prefix_free", "logic.shortest_dfa_synchronizing_word":
				dfa := al.Inputs{"transitions": []any{[]any{int64(0)}}, "accepting": []any{true}, "start": int64(0)}
				if spec.Name == "logic.compare_dfa_languages" {
					in["left"], in["right"] = dfa, dfa
				} else {
					in["dfa"] = dfa
				}
				if _, ok := in["prefix"]; ok {
					in["prefix"] = []any{int64(0)}
				}
				if _, ok := in["word"]; ok {
					in["word"] = []any{int64(0)}
				}
				if _, ok := in["rank"]; ok {
					in["rank"] = "0"
				}
				if _, ok := in["states"]; ok {
					in["states"] = []any{int64(0)}
				}
			case "time.match_event_ticks_minimum_total_lag_int":
				in["expected"] = []any{int64(0)}
				in["observed"] = []any{int64(-3), int64(1)}
				in["max_lag"] = int64(3)
			case "optimization.minimum_maximum_lateness_release_int":
				in["jobs"] = []any{al.Inputs{"release": int64(0), "duration": int64(5), "due": int64(10)}, al.Inputs{"release": int64(1), "duration": int64(1), "due": int64(2)}}
			case "metrics.circular_shift_association_exact_int":
				in["left"] = []any{int64(1), int64(2), int64(3)}
				in["right"] = []any{int64(1), int64(2), int64(3)}
			case "metrics.stratified_assignment_randomization_exact_int":
				in["rows"] = []any{al.Inputs{"block": "A", "value": int64(3), "treated": true}, al.Inputs{"block": "A", "value": int64(1), "treated": false}}
			case "metrics.group_binary_error_rate_gaps_int":
				in["rows"] = []any{al.Inputs{"group": "A", "actual": true, "predicted": true}, al.Inputs{"group": "B", "actual": false, "predicted": true}}
			case "metrics.stratified_pair_auc_exact_int":
				in["rows"] = []any{al.Inputs{"stratum": "A", "positive": true, "score": int64(9)}, al.Inputs{"stratum": "A", "positive": false, "score": int64(1)}}
			case "metrics.online_fixed_expert_regret_int":
				in["losses"] = []any{[]any{int64(0), int64(2)}, []any{int64(3), int64(0)}}
				in["chosen"] = []any{int64(1), int64(0)}
			case "records.build_positional_token_index", "records.compare_document_shingle_jaccard_int", "records.find_document_shared_contiguous_passage_int":
				in["documents"] = []any{al.Inputs{"id": "a", "tokens": []any{"red"}}, al.Inputs{"id": "b", "tokens": []any{"red"}}}
				if spec.Name == "records.compare_document_shingle_jaccard_int" {
					in["shingle_size"] = int64(1)
				}
			case "records.query_exact_phrase_positions", "records.query_ordered_token_minimum_windows", "records.query_unordered_token_minimum_windows", "records.rank_bm25_explicit_idf_int":
				in["index"] = al.Inputs{"documents": []any{al.Inputs{"id": "a", "length": int64(1)}}, "postings": []any{al.Inputs{"token": "red", "postings": []any{al.Inputs{"id": "a", "positions": []any{int64(0)}}}}}}
				if spec.Name == "records.rank_bm25_explicit_idf_int" {
					in["weights"] = []any{al.Inputs{"token": "red", "numerator": int64(1), "denominator": int64(1)}}
					in["k1_num"] = int64(1)
					in["k1_den"] = int64(1)
					in["b_num"] = int64(0)
					in["b_den"] = int64(1)
				} else {
					in["query"] = []any{"red"}
				}
			case "records.fuse_partial_reciprocal_ranks_int":
				in["rankings"] = []any{al.Inputs{"id": "source", "documents": []any{"a", "b"}}}
				in["rank_constant"] = int64(1)
			case "metrics.rank_biased_precision_int":
				in["relevance"] = []any{true, false}
				in["p_num"] = int64(1)
				in["p_den"] = int64(2)
			case "metrics.expected_reciprocal_rank_int":
				in["grades"] = []any{int64(1), int64(0)}
				in["max_grade"] = int64(2)
			case "metrics.average_precision_unjudged_bounds_int":
				in["labels"] = []any{"relevant", "unjudged"}
			case "graph.undirected_cut_failures_int", "graph.undirected_core_numbers_int", "graph.undirected_bipartite_witness", "graph.undirected_euler_trail", "graph.dag_minimum_chain_cover", "graph.dag_topological_order_count_int", "graph.dag_maximum_antichain", "graph.directed_immediate_dominators":
				in["nodes"] = []any{"a", "b"}
				in["edges"] = []any{al.Inputs{"from": "a", "to": "b"}}
				if spec.Name == "graph.directed_immediate_dominators" {
					in["start"] = "a"
				}
			case "graph.bipartite_minimum_vertex_cover":
				in["left"] = []any{"a"}
				in["right"] = []any{"b"}
				in["edges"] = []any{al.Inputs{"left": "a", "right": "b"}}
			case "file.decode_bed3_intervals_int":
				in["text"] = "chr1\t0\t10\n"
			case "file.encode_bed3_intervals_int":
				in["rows"] = []any{al.Inputs{"chrom": "chr1", "start": int64(0), "end": int64(10)}}
			case "file.decode_posix_pax_extended_records":
				in["text"] = "9 path=a\n15 path=дом\n12 comment=\n"
			case "file.encode_posix_pax_extended_records":
				in["records"] = []any{al.Inputs{"key": "path", "value": "a"}, al.Inputs{"key": "path", "value": "дом"}, al.Inputs{"key": "comment", "value": ""}}
			case "records.project_source_field_fallback_paths":
				in["keys"] = []any{}
				in["rows"] = []any{}
				in["rules"] = []any{al.Inputs{"field": "price", "kind": "int64", "null_policy": "skip", "sources": []any{"A"}}}
			case "records.audit_source_failure_policy_scenarios":
				in["keys"] = []any{}
				in["rows"] = []any{}
				in["rules"] = []any{al.Inputs{"field": "price", "kind": "int64", "null_policy": "skip", "sources": []any{"A"}}}
				in["scenarios"] = []any{al.Inputs{"id": "none", "excluded_sources": []any{}}}
			case "records.audit_resolved_tuple_source_witnesses":
				in["keys"] = []any{}
				in["rows"] = []any{}
				in["rules"] = []any{al.Inputs{"field": "price", "kind": "int64", "null_policy": "skip", "sources": []any{"A"}}}
			case "records.group_source_field_admissibility_counts_int":
				in["keys"] = []any{}
				in["rows"] = []any{}
				in["rules"] = []any{al.Inputs{"field": "price", "kind": "int64", "null_policy": "skip", "sources": []any{"A"}}}
			case "metrics.huber_location_interval_int":
				in["samples"] = []any{int64(0), int64(10)}
				in["delta"] = int64(2)
			case "metrics.paired_brier_missing_outcome_bounds_int":
				in["rows"] = []any{al.Inputs{"left_score": int64(1), "right_score": int64(4), "event": "positive"}, al.Inputs{"left_score": int64(0), "right_score": int64(3), "event": "negative"}, al.Inputs{"left_score": int64(2), "right_score": int64(4), "event": "unknown"}}
				in["scale"] = int64(4)
			case "design.audit_linear_contrast_estimability_int":
				in["matrix"] = []any{[]any{int64(1), int64(0), int64(1)}, []any{int64(0), int64(1), int64(1)}}
				in["contrasts"] = []any{[]any{int64(1), int64(1), int64(2)}, []any{int64(0), int64(0), int64(1)}, []any{int64(0), int64(0), int64(0)}}
			case "metrics.adjusted_rand_index_exact":
				in["rows"] = []any{al.Inputs{"id": "0", "left": "A", "right": "X"}, al.Inputs{"id": "1", "left": "A", "right": "Y"}, al.Inputs{"id": "2", "left": "B", "right": "Y"}, al.Inputs{"id": "3", "left": "B", "right": "Y"}}
			case "optimization.minimum_unsplittable_commodity_route_cost_int":
				in["node_count"] = int64(3)
				in["arcs"] = []any{al.Inputs{"from": int64(0), "to": int64(1), "capacity": int64(3), "unit_cost": int64(1)}, al.Inputs{"from": int64(1), "to": int64(2), "capacity": int64(3), "unit_cost": int64(1)}}
				in["commodities"] = []any{al.Inputs{"source": int64(0), "target": int64(2), "demand": int64(2)}}
			case "optimization.minimum_cost_resource_interval_assignment_int":
				in["resource_count"] = int64(2)
				in["requests"] = []any{[]any{al.Inputs{"resource": int64(0), "start": int64(0), "end": int64(1), "cost": int64(2)}}, []any{al.Inputs{"resource": int64(0), "start": int64(1), "end": int64(3), "cost": int64(1)}}}
			case "optimization.minimum_cost_two_edge_connected_augmentation_int":
				in["node_count"] = int64(3)
				in["base_edges"] = []any{al.Inputs{"left": int64(0), "right": int64(1)}, al.Inputs{"left": int64(1), "right": int64(2)}}
				in["candidate_edges"] = []any{al.Inputs{"left": int64(2), "right": int64(0), "cost": int64(4)}}
			case "optimization.minimum_cost_capacity_tree_partition_int":
				in["parents"] = []any{int64(-1), int64(0), int64(0)}
				in["demands"] = []any{int64(1), int64(2), int64(1)}
				in["cut_costs"] = []any{int64(0), int64(3), int64(5)}
				in["capacity"] = int64(3)
			case "http.audit_saved_request_authority_observations":
				in["expected"] = "fixture.example"
				in["headers"] = []any{al.Inputs{"name": "Host", "value": "FIXTURE.example"}}
			case "api.audit_saved_graphql_enum_observation_coverage":
				in["text"] = `{"kind":"ENUM","enumValues":[{"name":"READY","isDeprecated":false}]}`
				in["values"] = []any{"READY", nil}
			case "html.audit_authored_autofocus_scope_conflicts":
				in["html"] = "<input autofocus><button autofocus></button>"
			case "openapi.audit_saved_security_inventory_coverage":
				in["text"] = `{"openapi":"3.1.0","components":{"securitySchemes":{"Key":{"type":"apiKey"}}},"paths":{"/fixture":{"get":{"security":[{"Key":[]}]}}}}`
				in["method"], in["path"] = "GET", "/fixture"
				in["inventory"] = al.Inputs{"Key": []any{}}
			case "file.decode_newick_labeled_tree":
				in["text"] = "(A,B)Root;\n"
			case "file.encode_newick_labeled_tree":
				in["nodes"] = []any{al.Inputs{"parent": int64(-1), "label": "Root"}, al.Inputs{"parent": int64(0), "label": "A"}, al.Inputs{"parent": int64(0), "label": "B"}}
			case "file.decode_wig_fixed_step_int":
				in["text"] = "fixedStep chrom=chr1 start=1 step=2 span=1\n-3\n5\n"
			case "file.encode_wig_fixed_step_int":
				in["blocks"] = []any{al.Inputs{"chrom": "chr1", "start": int64(1), "step": int64(2), "span": int64(1), "samples": []any{int64(-3), int64(5)}}}
			case "records.audit_cross_partition_signature_overlap":
				in["rows"] = []any{}
				in["partitions"] = []any{"train", "test"}
				in["feature_names"] = []any{"f"}
			case "records.audit_cross_partition_hamming_signatures_int":
				in["rows"] = []any{}
				in["partitions"] = []any{"train", "test"}
				in["feature_names"] = []any{"f"}
				in["max_distance"] = int64(0)
			case "records.audit_partition_feature_support_gaps":
				in["rows"] = []any{}
				in["partitions"] = []any{"train", "test"}
				in["feature_names"] = []any{"f"}
				in["reference_partition"] = "train"
			case "records.project_partition_nearest_label_evidence_int":
				in["rows"] = []any{}
				in["partitions"] = []any{"train", "test"}
				in["feature_names"] = []any{"f"}
				in["reference_partition"] = "train"
			case "metrics.siegel_repeated_median_regression_int":
				in["rows"] = []any{al.Inputs{"x": int64(0), "y": int64(0)}, al.Inputs{"x": int64(1), "y": int64(2)}, al.Inputs{"x": int64(2), "y": int64(4)}, al.Inputs{"x": int64(3), "y": int64(30)}, al.Inputs{"x": int64(4), "y": int64(8)}}
			case "metrics.replacement_contamination_quantile_bounds_int":
				in["values"] = []any{int64(2), int64(4), int64(6), int64(10), int64(20)}
				in["replacements"] = int64(1)
				in["numerator"] = int64(1)
				in["denominator"] = int64(2)
				in["support_lower"] = int64(0)
				in["support_upper"] = int64(30)
			case "metrics.cluster_randomization_pooled_mean_exact_int":
				in["clusters"] = []any{al.Inputs{"treated": true, "values": []any{int64(4), int64(6)}}, al.Inputs{"treated": false, "values": []any{int64(1)}}, al.Inputs{"treated": true, "values": []any{int64(8)}}, al.Inputs{"treated": false, "values": []any{int64(2), int64(3), int64(4)}}}
			case "metrics.cuped_covariate_adjusted_contrast_int":
				in["rows"] = []any{al.Inputs{"treated": false, "pre": int64(0), "post": int64(1)}, al.Inputs{"treated": false, "pre": int64(1), "post": int64(3)}, al.Inputs{"treated": true, "pre": int64(2), "post": int64(7)}, al.Inputs{"treated": true, "pre": int64(3), "post": int64(8)}}
			case "http.audit_saved_accept_patch_media_coverage":
				in["values"] = []any{"application/json-patch+json"}
				in["required"] = []any{"application/json-patch+json"}
			case "api.audit_saved_jsonapi_relationship_cardinality":
				in["text"] = `{"data":{"type":"fixture","id":"a","relationships":{"owner":{"data":null}}}}`
				in["rules"] = []any{al.Inputs{"relationship": "owner", "cardinality": "to_one"}}
			case "html.audit_authored_meta_charset_conflicts":
				in["html"] = "<meta charset=utf-8>"
			case "openapi.audit_named_read_write_observation_direction":
				in["text"] = `{"openapi":"3.1.0","components":{"schemas":{"Fixture":{"type":"object","properties":{"id":{"readOnly":true}},"required":["id"]}}}}`
				in["name"] = "Fixture"
				in["request"], in["response"] = al.Inputs{}, al.Inputs{"id": "fixture"}
			case "optimization.minimum_quadratic_facility_assignment_int":
				in["flows"] = []any{[]any{int64(0), int64(2)}, []any{int64(3), int64(0)}}
				in["distances"] = []any{[]any{int64(0), int64(4)}, []any{int64(1), int64(0)}}
			case "optimization.minimum_cost_battery_dispatch_int":
				in["demand"] = []any{int64(1), int64(2)}
				in["prices"] = []any{int64(1), int64(8)}
				in["capacity"], in["initial"], in["terminal"], in["max_change"] = int64(2), int64(0), int64(0), int64(2)
			case "optimization.minimum_capacity_incompatible_batches_int":
				in["weights"] = []any{int64(2), int64(1), int64(2)}
				in["capacity"] = int64(3)
				in["incompatibilities"] = []any{al.Inputs{"left": int64(0), "right": int64(1)}}
			case "optimization.minimum_mean_directed_cycle_int":
				in["node_count"] = int64(2)
				in["edges"] = []any{al.Inputs{"from": int64(0), "to": int64(1), "cost": int64(3)}, al.Inputs{"from": int64(1), "to": int64(0), "cost": int64(-1)}}
			case "records.group_source_pair_capture_agreement_int":
				in["rows"] = []any{}
			case "records.project_source_conflict_capture_runs_int":
				in["rows"] = []any{}
			case "records.audit_source_value_reversals_int":
				in["rows"] = []any{}
			case "records.project_source_transition_pair_overlaps_int":
				in["rows"] = []any{}
			case "file.decode_rfc2047_utf8_b_words":
				in["text"] = "=?UTF-8?B?0LTQvtC8?="
			case "file.encode_rfc2047_utf8_b_words":
				in["value"] = "дом"
			case "file.decode_openpgp_message_armor_crc24":
				in["text"] = "-----BEGIN PGP MESSAGE-----\n\nMTIzNDU2Nzg5\n=Ic8C\n-----END PGP MESSAGE-----\n"
			case "file.encode_openpgp_message_armor_crc24":
				in["data"] = "MTIzNDU2Nzg5"
			case "metrics.horvitz_thompson_total_variance_int":
				in["values"] = []any{int64(4), int64(-3)}
				in["joint_weights"] = []any{[]any{int64(4), int64(2)}, []any{int64(2), int64(6)}}
				in["scale"] = int64(8)
			case "metrics.gehan_wilcoxon_statistic_int":
				in["left"] = []any{al.Inputs{"time": int64(1), "event": true}, al.Inputs{"time": int64(3), "event": false}, al.Inputs{"time": int64(4), "event": true}}
				in["right"] = []any{al.Inputs{"time": int64(2), "event": false}, al.Inputs{"time": int64(3), "event": true}, al.Inputs{"time": int64(4), "event": false}}
			case "metrics.tukey_one_degree_nonadditivity_int":
				in["table"] = []any{[]any{int64(1), int64(2), int64(5)}, []any{int64(4), int64(8), int64(9)}, []any{int64(8), int64(12), int64(20)}}
			case "probability.markov_occupation_count_pmf_int":
				in["initial_weights"] = []any{int64(2), int64(1)}
				in["transition_weights"] = []any{[]any{int64(1), int64(3)}, []any{int64(2), int64(1)}}
				in["target_state"] = int64(1)
				in["steps"] = int64(3)
			case "http.audit_saved_set_cookie_name_repetitions":
				in["text"] = "{\"set_cookie\":[\"fixture=a; Path=/\",\"Fixture=b\",\"fixture=c; Secure\",\"other=d\",\"fixture=e; Path=/x\"]}"
			case "api.audit_saved_graphql_error_location_bounds":
				in["text"] = "{\"errors\":[{\"locations\":[{\"line\":1,\"column\":5},{\"line\":2,\"column\":4}]},{},{\"locations\":[{\"line\":3,\"column\":1}]}],\"max_columns\":[5,3]}"
			case "html.audit_authored_script_attribute_conflicts":
				in["html"] = "<script src='/fixture.js' async></script><script src='/other.js'></script><script src='/fixture.js' defer type=module></script><script src='/fixture.js' async></script><script src='/fixture.js' async nomodule></script>"
			case "openapi.audit_named_example_required_coverage":
				in["text"] = "{\"openapi\":\"3.1.0\",\"components\":{\"schemas\":{\"Fixture\":{\"type\":\"object\",\"required\":[\"zero\",\"absent\",\"null\",\"false\"],\"example\":{\"zero\":0,\"null\":null,\"false\":false}}}}}"
				in["name"] = "Fixture"
			case "optimization.minimum_cost_worker_shift_roster_int":
				in["costs"] = []any{[]any{int64(1), int64(4)}, []any{int64(1), int64(3)}, []any{int64(2), nil}}
				in["max_shifts"] = []any{int64(2), int64(2)}
			case "optimization.minimum_job_shop_makespan_int":
				in["jobs"] = []any{[]any{al.Inputs{"machine": int64(0), "duration": int64(3)}, al.Inputs{"machine": int64(1), "duration": int64(1)}}, []any{al.Inputs{"machine": int64(1), "duration": int64(2)}, al.Inputs{"machine": int64(0), "duration": int64(4)}}}
				in["machine_count"] = int64(2)
			case "optimization.minimum_capacitated_vehicle_routes_int":
				in["costs"] = []any{[]any{int64(0), int64(2), int64(4), int64(5)}, []any{int64(2), int64(0), int64(2), int64(7)}, []any{int64(4), int64(2), int64(0), int64(1)}, []any{int64(5), int64(7), int64(1), int64(0)}}
				in["demands"] = []any{int64(2), int64(2), int64(3)}
				in["capacity"] = int64(4)
				in["vehicle_count"] = int64(2)
			case "optimization.minimum_resource_constrained_project_makespan_int":
				in["tasks"] = []any{al.Inputs{"duration": int64(2), "demand": int64(1), "predecessors": []any{}}, al.Inputs{"duration": int64(2), "demand": int64(2), "predecessors": []any{}}, al.Inputs{"duration": int64(1), "demand": int64(1), "predecessors": []any{int64(0), int64(1)}}}
				in["capacity"] = int64(2)
				in["horizon"] = int64(6)
			case "optimization.minimum_capacitated_facility_location_int":
				in["costs"] = []any{[]any{int64(1), int64(4)}, []any{int64(1), int64(2)}, []any{nil, int64(3)}}
				in["demands"] = []any{int64(2), int64(1), int64(2)}
				in["capacities"] = []any{int64(3), int64(5)}
				in["opening_costs"] = []any{int64(3), int64(2)}
			case "optimization.maximum_dependency_reliable_project_selection_int":
				in["projects"] = []any{al.Inputs{"cost": int64(2), "reward": int64(3), "reliability_per_million": int64(950000), "prerequisites": []any{}}, al.Inputs{"cost": int64(3), "reward": int64(9), "reliability_per_million": int64(950000), "prerequisites": []any{int64(0)}}, al.Inputs{"cost": int64(3), "reward": int64(6), "reliability_per_million": int64(1000000), "prerequisites": []any{}}}
				in["budget"] = int64(5)
				in["minimum_reliability_per_million"] = int64(900000)
			case "records.project_sampled_state_transition_brackets_int":
				in["rows"] = []any{}
			case "records.project_sampled_state_run_bounds_int":
				in["rows"] = []any{}
			case "records.group_sampled_state_pair_gap_bounds_int":
				in["rows"] = []any{}
			case "records.audit_sampled_state_max_gap_int":
				in["rows"] = []any{}
				in["max_gap"] = int64(0)
			case "records.project_sampled_state_at_cutoff_int":
				in["rows"] = []any{}
				in["queries"] = []any{}
			case "records.group_sampled_state_observation_coverage_int":
				in["rows"] = []any{}
				in["windows"] = []any{}
			case "file.decode_rfc7468_textual_blocks":
				in["text"] = "-----BEGIN TEST OBJECT-----\nMAA=\n-----END TEST OBJECT-----\n"
			case "file.encode_rfc7468_textual_blocks":
				in["blocks"] = []any{al.Inputs{"label": "TEST OBJECT", "data_base64": "MAA="}}
			case "file.decode_rfc2397_base64_data_url":
				in["text"] = "data:application/octet-stream;base64,AAH/"
			case "file.encode_rfc2397_base64_data_url":
				in["document"] = al.Inputs{"media_type": "application/octet-stream", "data_base64": "AAH/"}
			case "file.decode_rfc8187_ext_value_utf8":
				in["text"] = "UTF-8'ru'%D0%B4%D0%BE%D0%BC.pdf"
			case "file.encode_rfc8187_ext_value_utf8":
				in["document"] = al.Inputs{"language": "ru", "value": "дом.pdf"}
			case "metrics.simple_linear_influence_int":
				in["rows"] = []any{al.Inputs{"x": int64(0), "y": int64(1)}, al.Inputs{"x": int64(1), "y": int64(0)}, al.Inputs{"x": int64(2), "y": int64(4)}, al.Inputs{"x": int64(3), "y": int64(2)}}
			case "metrics.decision_curve_net_benefit_int":
				in["rows"] = []any{al.Inputs{"score": int64(0), "event": false}, al.Inputs{"score": int64(2), "event": true}, al.Inputs{"score": int64(4), "event": false}, al.Inputs{"score": int64(4), "event": true}}
				in["threshold"] = int64(2)
				in["scale"] = int64(4)
			case "metrics.bland_altman_proportional_bias_int":
				in["pairs"] = []any{al.Inputs{"left": int64(1), "right": int64(2)}, al.Inputs{"left": int64(4), "right": int64(3)}, al.Inputs{"left": int64(8), "right": int64(11)}}
			case "metrics.binary_partial_roc_auc_int":
				in["rows"] = []any{al.Inputs{"score": int64(4), "event": true}, al.Inputs{"score": int64(4), "event": false}, al.Inputs{"score": int64(2), "event": true}, al.Inputs{"score": int64(0), "event": false}}
				in["fpr_numerator"] = int64(1)
				in["fpr_denominator"] = int64(4)
			case "metrics.one_sample_hotelling_t_squared_int":
				in["observations"] = []any{[]any{int64(0), int64(0)}, []any{int64(1), int64(0)}, []any{int64(0), int64(1)}, []any{int64(3), int64(2)}}
				in["null_mean"] = []any{int64(0), int64(0)}
			case "metrics.oaxaca_blinder_two_group_linear_int":
				in["rows"] = []any{al.Inputs{"group": int64(0), "x": int64(0), "y": int64(1)}, al.Inputs{"group": int64(0), "x": int64(1), "y": int64(3)}, al.Inputs{"group": int64(1), "x": int64(1), "y": int64(2)}, al.Inputs{"group": int64(1), "x": int64(3), "y": int64(8)}}
			case "http.audit_saved_cors_exposed_header_coverage":
				in["text"] = "{\"headers\":[{\"name\":\"Access-Control-Expose-Headers\",\"value\":\"X-Trace, Content-Type, Set-Cookie, *, x-trace\"},{\"name\":\"X-Trace\",\"value\":\"fixture\"},{\"name\":\"Content-Type\",\"value\":\"text/plain\"}]}"
			case "api.project_saved_graphql_error_extension_codes":
				in["text"] = "{\"errors\":[{\"extensions\":{\"code\":\"FIXTURE\"}},{},{\"extensions\":{}},{\"extensions\":{\"code\":\"FIXTURE\"}}]}"
			case "api.audit_saved_jsonapi_member_collisions":
				in["text"] = "{\"data\":{\"type\":\"book\",\"id\":\"fixture\",\"attributes\":{\"title\":\"abc\",\"id\":null,\"author\":\"x\"},\"relationships\":{\"author\":{\"data\":null},\"type\":{},\"other\":{}}}}"
			case "openapi.audit_named_required_property_declarations":
				in["text"] = "{\"openapi\":\"3.1.0\",\"components\":{\"schemas\":{\"Book\":{\"type\":\"object\",\"required\":[\"title\",\"other\"],\"properties\":{\"title\":{\"type\":\"string\"},\"extra\":{\"type\":\"boolean\"}}}}}}"
				in["name"] = "Book"
			case "html.audit_authored_accesskey_conflicts":
				in["html"] = "<button accesskey='A x'></button><a accesskey='a'></a><input accesskey='X z'>"
			case "xml.audit_selected_leaf_text_uniqueness":
				in["text"] = "<r><key>x</key><other>ignore</other><key> x</key><key>x</key><key/><key/></r>"
				in["name"] = al.Inputs{"namespace": "", "local": "key"}
			case "optimization.minimum_undirected_graph_bandwidth":
				in["node_count"] = int64(4)
				in["edges"] = []any{al.Inputs{"left": int64(0), "right": int64(3)}, al.Inputs{"left": int64(0), "right": int64(1)}, al.Inputs{"left": int64(0), "right": int64(2)}}
			case "optimization.maximum_weight_disjoint_set_packing_int":
				in["sets"] = []any{[]any{int64(0), int64(1)}, []any{int64(0)}, []any{int64(1)}, []any{int64(2)}}
				in["weights"] = []any{int64(5), int64(4), int64(4), int64(3)}
			case "optimization.minimum_worst_scenario_assignment_int":
				in["scenarios"] = []any{[]any{[]any{int64(0), int64(6)}, []any{int64(6), int64(0)}}, []any{[]any{int64(9), int64(3)}, []any{int64(3), int64(9)}}}
			case "optimization.maximum_fixed_cardinality_pair_dispersion_int":
				in["distances"] = []any{[]any{int64(0), int64(4), int64(8)}, []any{int64(4), int64(0), int64(6)}, []any{int64(8), int64(6), int64(0)}}
				in["count"] = int64(2)
			case "optimization.maximum_weight_degree_bounded_subgraph_int":
				in["degrees"] = []any{int64(2), int64(1), int64(1), int64(1)}
				in["edges"] = []any{al.Inputs{"left": int64(0), "right": int64(1), "weight": int64(5)}, al.Inputs{"left": int64(0), "right": int64(2), "weight": int64(6)}, al.Inputs{"left": int64(0), "right": int64(3), "weight": int64(7)}, al.Inputs{"left": int64(1), "right": int64(2), "weight": int64(8)}}
			case "optimization.minimum_unrelated_two_machine_weighted_completion_int":
				in["jobs"] = []any{al.Inputs{"duration_a": int64(2), "duration_b": int64(4), "weight": int64(5)}, al.Inputs{"duration_a": int64(6), "duration_b": int64(2), "weight": int64(4)}, al.Inputs{"duration_a": int64(1), "duration_b": int64(7), "weight": int64(2)}}
			case "records.project_multiclass_probability_decisions_int":
				in["rows"] = []any{}
				in["vocabulary"] = []any{"a", "b"}
			case "records.project_multiclass_actual_rank_bounds_int":
				in["rows"] = []any{}
				in["vocabulary"] = []any{"a", "b"}
			case "records.group_multiclass_top_confidence_calibration_int":
				in["rows"] = []any{}
				in["vocabulary"] = []any{"a", "b"}
				in["cuts"] = []any{int64(0)}
			case "records.group_multiclass_class_calibration_int":
				in["rows"] = []any{}
				in["vocabulary"] = []any{"a", "b"}
				in["cuts"] = []any{int64(0)}
			case "records.group_multiclass_pairwise_probability_margins_int":
				in["rows"] = []any{}
				in["vocabulary"] = []any{"a", "b"}
			case "records.audit_multiclass_selective_thresholds_int":
				in["rows"] = []any{}
				in["vocabulary"] = []any{"a", "b"}
				in["cuts"] = []any{int64(0)}
			case "file.decode_riff_form_chunks":
				in["data"] = "UklGRhAAAABURVNUSlVOSwMAAABhYmMA"
			case "file.encode_riff_form_chunks":
				in["document"] = al.Inputs{"form_type": "TEST", "chunks": []any{al.Inputs{"id": "JUNK", "data_base64": "YWJj"}}}
			case "file.decode_smpte_klv_triplets":
				in["data"] = "Bg4rNAEBAQENAQIBAQEAAANhYmM="
			case "file.encode_smpte_klv_triplets":
				in["triplets"] = []any{al.Inputs{"key_hex": "060e2b34010101010d01020101010000", "data_base64": "YWJj"}}
			case "file.decode_rfc4571_frames":
				in["data"] = "AAAADIAAAAEAAAAAAAAAAQ=="
			case "file.encode_rfc4571_frames":
				in["frames"] = []any{al.Inputs{"data_base64": ""}, al.Inputs{"data_base64": "gAAAAQAAAAAAAAAB"}}
			case "metrics.chao1_bias_corrected_richness_int":
				in["counts"] = []any{int64(1), int64(1), int64(2), int64(5)}
			case "metrics.moran_spatial_autocorrelation_int":
				in["values"] = []any{int64(0), int64(2), int64(5)}
				in["edges"] = []any{al.Inputs{"from": int64(0), "to": int64(1), "weight": int64(2)}, al.Inputs{"from": int64(1), "to": int64(2), "weight": int64(1)}}
			case "metrics.linear_lack_of_fit_int":
				in["rows"] = []any{al.Inputs{"x": int64(0), "y": int64(0)}, al.Inputs{"x": int64(0), "y": int64(2)}, al.Inputs{"x": int64(1), "y": int64(1)}, al.Inputs{"x": int64(2), "y": int64(4)}}
			case "metrics.blomqvist_median_quadrant_int":
				in["pairs"] = []any{al.Inputs{"x": int64(0), "y": int64(0)}, al.Inputs{"x": int64(1), "y": int64(2)}, al.Inputs{"x": int64(2), "y": int64(1)}, al.Inputs{"x": int64(3), "y": int64(3)}}
			case "probability.negative_binomial_failure_pmf_int":
				in["successes"] = int64(3)
				in["failures"] = int64(2)
				in["p_numerator"] = int64(1)
				in["p_denominator"] = int64(2)
			case "metrics.fano_dispersion_index_int":
				in["counts"] = []any{int64(0), int64(1), int64(4)}
			case "http.audit_saved_connection_option_coverage":
				in["text"] = "{\"headers\":[{\"name\":\"Connection\",\"value\":\"X-Trace, close, x-trace\"},{\"name\":\"X-Trace\",\"value\":\"a\"},{\"name\":\"x-trace\",\"value\":\"b\"}]}"
			case "api.project_saved_graphql_directive_argument_shapes":
				in["text"] = "{\"directives\":[{\"name\":\"fixture\",\"args\":[{\"name\":\"name\",\"type\":{\"kind\":\"SCALAR\"},\"defaultValue\":null},{\"name\":\"n\",\"type\":{\"kind\":\"NON_NULL\"},\"defaultValue\":\"3\"},{\"name\":\"list\",\"type\":{\"kind\":\"LIST\"}}]}]}"
			case "api.project_saved_jsonapi_pagination_link_shapes":
				in["text"] = "{\"links\":{\"first\":\"/fixture?page=1\",\"prev\":null,\"next\":{\"href\":\"/fixture?page=2\",\"meta\":{}},\"self\":\"ignored\"}}"
			case "openapi.project_named_numeric_bound_presence":
				in["text"] = "{\"openapi\":\"3.1.0\",\"components\":{\"schemas\":{\"Measure\":{\"type\":\"number\",\"minimum\":-5,\"exclusiveMaximum\":10,\"multipleOf\":2}}}}"
				in["name"] = "Measure"
			case "html.project_authored_aria_pressed_states":
				in["html"] = "<button aria-pressed=true></button><div role=button aria-pressed=mixed></div><span aria-pressed=undefined></span>"
			case "xml.project_selected_leaf_qname_shapes":
				in["text"] = "<r><kind> ns:Item </kind><other>ignore</other><kind>Root</kind></r>"
				in["name"] = al.Inputs{"namespace": "", "local": "kind"}
			case "optimization.minimum_weighted_feedback_arc_order_int":
				in["node_count"] = int64(3)
				in["arcs"] = []any{al.Inputs{"from": int64(0), "to": int64(1), "weight": int64(5)}, al.Inputs{"from": int64(1), "to": int64(2), "weight": int64(3)}, al.Inputs{"from": int64(2), "to": int64(0), "weight": int64(1)}}
			case "optimization.maximum_weight_capacity_interval_subset_int":
				in["intervals"] = []any{al.Inputs{"start": int64(0), "end": int64(4), "weight": int64(5)}, al.Inputs{"start": int64(1), "end": int64(3), "weight": int64(6)}, al.Inputs{"start": int64(2), "end": int64(5), "weight": int64(7)}, al.Inputs{"start": int64(3), "end": int64(6), "weight": int64(4)}}
				in["capacity"] = int64(2)
			case "sequence.shortest_contiguous_token_superstring_int":
				in["strings"] = []any{[]any{int64(1), int64(2), int64(3)}, []any{int64(3), int64(1)}, []any{int64(2), int64(3)}, []any{int64(1), int64(2), int64(1)}}
			case "optimization.minimum_setup_weighted_completion_int":
				in["jobs"] = []any{al.Inputs{"duration": int64(2), "weight": int64(4)}, al.Inputs{"duration": int64(1), "weight": int64(2)}, al.Inputs{"duration": int64(3), "weight": int64(1)}}
				in["initial_setup"] = []any{int64(4), int64(0), int64(1)}
				in["setup"] = []any{[]any{int64(0), int64(5), int64(1)}, []any{int64(2), int64(0), int64(4)}, []any{int64(4), int64(1), int64(0)}}
			case "optimization.minimum_graph_label_disagreement_int":
				in["unary"] = []any{[]any{int64(0), int64(3)}, []any{int64(2), int64(-1)}, []any{nil, int64(1)}}
				in["edges"] = []any{al.Inputs{"left": int64(0), "right": int64(1), "weight": int64(4)}, al.Inputs{"left": int64(1), "right": int64(2), "weight": int64(1)}, al.Inputs{"left": int64(2), "right": int64(0), "weight": int64(2)}}
			case "optimization.minimum_hamiltonian_path_cost_int":
				in["costs"] = []any{[]any{nil, int64(2), int64(1), nil}, []any{nil, nil, int64(2), int64(4)}, []any{nil, int64(1), nil, int64(2)}, []any{nil, nil, nil, nil}}
				in["start"] = int64(0)
				in["end"] = int64(3)
			case "records.compare_multilabel_prediction_rows_int", "records.group_multilabel_confusion_counts_int", "records.group_multilabel_error_patterns_int", "records.group_multilabel_cardinality_profiles_int", "records.group_multilabel_pair_cooccurrence_int":
				in["rows"] = []any{}
				in["vocabulary"] = []any{}
			case "records.audit_multilabel_exclusivity_constraints_int":
				in["rows"] = []any{}
				in["vocabulary"] = []any{}
				in["constraints"] = []any{}
			case "file.decode_appledouble_entries":
				in["data"] = "AAUWBwACAAAAAAAAAAAAAAAAAAAAAAAAAAEAAAACAAAAJgAAAANhYmM="
			case "file.encode_appledouble_entries":
				in["entries"] = []any{al.Inputs{"id": int64(2), "data_base64": "YWJj"}}
			case "file.decode_wasm_core_sections":
				in["data"] = "AGFzbQEAAAAAAgFhAQEA"
			case "file.encode_wasm_core_sections":
				in["sections"] = []any{al.Inputs{"id": int64(1), "data_base64": "AA=="}}
			case "file.decode_iff_form_chunks":
				in["data"] = "Rk9STQAAABBJTEJNQU5OTwAAAANhYmMA"
			case "file.encode_iff_form_chunks":
				in["document"] = al.Inputs{"form_type": "ILBM", "chunks": []any{al.Inputs{"id": "ANNO", "data_base64": "YWJj"}}}
			case "metrics.poisson_sampling_total_variance_int":
				in["sample"] = []any{al.Inputs{"value": int64(6), "p_numerator": int64(1), "p_denominator": int64(2)}, al.Inputs{"value": int64(-3), "p_numerator": int64(1), "p_denominator": int64(1)}}
			case "metrics.cox_null_breslow_score_information_int":
				in["rows"] = []any{al.Inputs{"time": int64(1), "covariate": int64(0), "event": true}, al.Inputs{"time": int64(1), "covariate": int64(2), "event": true}, al.Inputs{"time": int64(1), "covariate": int64(1), "event": false}, al.Inputs{"time": int64(3), "covariate": int64(3), "event": true}}
			case "probability.dirichlet_posterior_moments_int":
				in["prior"] = []any{int64(1), int64(2)}
				in["counts"] = []any{int64(2), int64(1)}
			case "metrics.gini_split_impurity_int":
				in["cells"] = []any{al.Inputs{"partition": int64(0), "class": int64(0), "count": int64(3)}, al.Inputs{"partition": int64(0), "class": int64(1), "count": int64(1)}, al.Inputs{"partition": int64(1), "class": int64(0), "count": int64(1)}, al.Inputs{"partition": int64(1), "class": int64(1), "count": int64(3)}}
			case "metrics.survival_ipcw_brier_int":
				in["observations"] = []any{al.Inputs{"time": int64(2), "event": true, "survival_numerator": int64(1), "survival_denominator": int64(2), "censor_numerator": int64(1), "censor_denominator": int64(2)}, al.Inputs{"time": int64(2), "event": false, "survival_numerator": int64(1), "survival_denominator": int64(2), "censor_numerator": int64(1), "censor_denominator": int64(2)}, al.Inputs{"time": int64(4), "event": false, "survival_numerator": int64(3), "survival_denominator": int64(4), "censor_numerator": int64(1), "censor_denominator": int64(2)}}
				in["horizon"] = int64(2)
			case "metrics.cluster_design_effect_unequal_int":
				in["sizes"] = []any{int64(2), int64(4)}
				in["rho_numerator"] = int64(1)
				in["rho_denominator"] = int64(2)
			case "http.audit_saved_http2_header_order":
				in["text"] = "{\"headers\":[{\"name\":\":method\",\"value\":\"GET\"},{\"name\":\"accept\",\"value\":\"application/json\"},{\"name\":\":path\",\"value\":\"/fixture\"},{\"name\":\":METHOD\",\"value\":\"GET\"},{\"name\":\":status\",\"value\":\"200\"},{\"name\":\":unknown\",\"value\":\"x\"}]}"
			case "api.project_saved_graphql_interface_edges":
				in["text"] = "{\"kind\":\"OBJECT\",\"name\":\"Book\",\"interfaces\":[{\"name\":\"Node\",\"kind\":\"INTERFACE\"},{\"name\":\"CatalogItem\"}]}"
			case "api.project_saved_jsonapi_error_sources":
				in["text"] = "{\"errors\":[{\"status\":\"422\",\"code\":\"fixture\",\"source\":{\"pointer\":\"/data/attributes/a~1b\"}},{\"source\":{\"parameter\":\"page\",\"header\":\"Accept\"}},{\"status\":\"503\"},{\"source\":{\"pointer\":\"\"}}]}"
			case "openapi.project_named_string_constraints":
				in["text"] = "{\"openapi\":\"3.1.0\",\"components\":{\"schemas\":{\"Name\":{\"type\":\"string\",\"minLength\":2,\"maxLength\":30,\"pattern\":\"^[A-Z]\",\"format\":\"fixture\"}}}}"
				in["name"] = "Name"
			case "html.project_authored_aria_disabled_states":
				in["html"] = "<button aria-disabled=true disabled></button><a aria-disabled=false></a><input disabled><div disabled></div>"
			case "xml.project_selected_leaf_booleans":
				in["text"] = "<r><flag> true </flag><other>yes</other><flag>0</flag><flag>1</flag><flag>false</flag></r>"
				in["name"] = al.Inputs{"namespace": "", "local": "flag"}
			case "optimization.minimum_synchronized_two_token_grid_steps":
				in["grid"] = []any{[]any{true, true, true}, []any{true, true, true}}
				in["start_a"] = []any{int64(0), int64(0)}
				in["start_b"] = []any{int64(0), int64(2)}
				in["goal_a"] = []any{int64(0), int64(2)}
				in["goal_b"] = []any{int64(0), int64(0)}
			case "optimization.minimum_precedence_weighted_completion_int":
				in["jobs"] = []any{al.Inputs{"duration": int64(2), "weight": int64(1)}, al.Inputs{"duration": int64(1), "weight": int64(8)}, al.Inputs{"duration": int64(3), "weight": int64(3)}}
				in["arcs"] = []any{al.Inputs{"from": int64(0), "to": int64(1)}}
			case "records.audit_conflict_serializability_int":
				in["observations"] = []any{al.Inputs{"transaction": int64(0), "key": int64(1), "kind": "write"}, al.Inputs{"transaction": int64(1), "key": int64(1), "kind": "read"}, al.Inputs{"transaction": int64(2), "key": int64(2), "kind": "write"}, al.Inputs{"transaction": int64(1), "key": int64(2), "kind": "read"}}
			case "optimization.audit_banker_safe_completion_int":
				in["available"] = []any{int64(1), int64(1)}
				in["claims"] = []any{al.Inputs{"allocated": []any{int64(1), int64(1)}, "maximum": []any{int64(2), int64(2)}}, al.Inputs{"allocated": []any{int64(1), int64(0)}, "maximum": []any{int64(3), int64(1)}}, al.Inputs{"allocated": []any{int64(0), int64(1)}, "maximum": []any{int64(1), int64(2)}}}
			case "optimization.minimum_binary_tree_leaf_order_cost_int":
				in["nodes"] = []any{al.Inputs{"parent": int64(-1), "leaf": int64(-1)}, al.Inputs{"parent": int64(0), "leaf": int64(-1)}, al.Inputs{"parent": int64(0), "leaf": int64(-1)}, al.Inputs{"parent": int64(1), "leaf": int64(0)}, al.Inputs{"parent": int64(1), "leaf": int64(1)}, al.Inputs{"parent": int64(2), "leaf": int64(2)}, al.Inputs{"parent": int64(2), "leaf": int64(3)}}
				in["costs"] = []any{[]any{nil, int64(2), int64(9), int64(4)}, []any{int64(5), nil, int64(1), int64(5)}, []any{int64(6), int64(4), nil, int64(2)}, []any{int64(1), int64(8), int64(4), nil}}
			case "optimization.minimum_undirected_closed_edge_coverage_int":
				in["node_count"] = int64(4)
				in["edges"] = []any{al.Inputs{"left": int64(0), "right": int64(1), "weight": int64(2)}, al.Inputs{"left": int64(1), "right": int64(2), "weight": int64(1)}, al.Inputs{"left": int64(2), "right": int64(3), "weight": int64(2)}, al.Inputs{"left": int64(3), "right": int64(0), "weight": int64(3)}, al.Inputs{"left": int64(0), "right": int64(2), "weight": int64(2)}}
			case "records.group_trace_service_occupancy_int", "records.group_trace_service_edge_profiles_int", "records.find_trace_sibling_overlaps_int", "records.materialize_trace_leaf_paths_int", "records.group_trace_operation_profiles_int", "records.compare_trace_service_overlap_int":
				in["spans"] = []any{}
			case "file.decode_tfrecord_frames":
				in["data"] = ""
			case "file.encode_tfrecord_frames":
				in["records"] = []any{al.Inputs{"data_base64": "QQ=="}}
			case "file.decode_glb_chunks":
				in["data"] = "Z2xURgIAAAAYAAAABAAAAEpTT057fSAg"
			case "file.encode_glb_chunks":
				in["document"] = al.Inputs{"json_chunk": "{}  ", "bin_base64": nil}
			case "file.decode_avro_object_container_blocks":
				in["data"] = "T2JqAQIWYXZyby5zY2hlbWEMIm51bGwiAAAAAAAAAAAAAAAAAAAAAAA="
			case "file.encode_avro_object_container_blocks":
				in["document"] = al.Inputs{"schema_json": "\"null\"", "codec_declared": false, "sync_base64": "AAAAAAAAAAAAAAAAAAAAAA==", "blocks": []any{}}
			case "metrics.augmented_inverse_probability_weighted_effect_int":
				in["rows"] = []any{al.Inputs{"treated": true, "outcome": int64(3), "mu0": int64(1), "mu1": int64(2), "propensity_numerator": int64(1), "propensity_denominator": int64(2)}, al.Inputs{"treated": false, "outcome": int64(1), "mu0": int64(1), "mu1": int64(2), "propensity_numerator": int64(1), "propensity_denominator": int64(2)}}
			case "metrics.rosenbaum_matched_sign_sensitivity_int":
				in["differences"], in["gamma_numerator"], in["gamma_denominator"] = []any{int64(1), int64(-1), int64(2)}, int64(2), int64(1)
			case "metrics.capture_recapture_chapman_int":
				in["first"], in["second"], in["overlap"] = int64(5), int64(4), int64(2)
			case "metrics.inverse_variance_meta_analysis_int":
				in["studies"] = []any{al.Inputs{"effect_numerator": int64(1), "effect_denominator": int64(1), "variance_numerator": int64(1), "variance_denominator": int64(1)}, al.Inputs{"effect_numerator": int64(3), "effect_denominator": int64(1), "variance_numerator": int64(1), "variance_denominator": int64(1)}}
			case "probability.beta_posterior_interval_mass_int":
				in["alpha"], in["beta"], in["successes"], in["failures"], in["lower_numerator"], in["lower_denominator"], in["upper_numerator"], in["upper_denominator"] = int64(1), int64(1), int64(1), int64(0), int64(0), int64(1), int64(1), int64(2)
			case "probability.k_of_n_component_importance_int":
				in["components"], in["required"] = []any{al.Inputs{"numerator": int64(1), "denominator": int64(2)}, al.Inputs{"numerator": int64(1), "denominator": int64(3)}}, int64(1)
			case "http.audit_saved_har_timing_total":
				in["text"] = "{\"log\":{\"version\":\"1.2\",\"entries\":[{\"time\":10,\"timings\":{\"blocked\":1,\"dns\":1,\"connect\":2,\"ssl\":1,\"send\":1,\"wait\":3,\"receive\":2}},{\"time\":8,\"timings\":{\"send\":1,\"wait\":2,\"receive\":3}}]}}"
			case "api.project_saved_graphql_argument_deprecations":
				in["text"] = "{\"kind\":\"OBJECT\",\"fields\":[{\"name\":\"f\",\"args\":[{\"name\":\"old\",\"isDeprecated\":true,\"deprecationReason\":\"sample\"},{\"name\":\"unknown\"}]},{\"name\":\"g\",\"args\":[{\"name\":\"new\",\"isDeprecated\":false,\"deprecationReason\":null}]}]}"
			case "openapi.project_saved_operation_callback_shapes":
				in["text"] = "{\"openapi\":\"3.1.0\",\"paths\":{\"/r\":{\"get\":{\"callbacks\":{\"completed\":{\"{$request.body#/callbackUrl}\":{\"post\":{},\"put\":{}}},\"other\":{\"{$request.query.url}\":{\"get\":{}}}}}}}}"
				in["method"] = "GET"
				in["path"] = "/r"
			case "html.project_authored_aria_expanded_bindings":
				in["html"] = "<button aria-expanded=true aria-controls=\"panel missing\"></button><div id=panel></div><p aria-expanded=false></p>"
			case "html.project_authored_form_method_profiles":
				in["html"] = "<form></form><form method=POST enctype=\"multipart/form-data\" action=\"/fixture\"></form><form method=get enctype=\"text/plain\"></form>"
			case "xml.project_selected_leaf_civil_dates":
				in["text"] = "<r><day> 2024-02-29 </day><other>ignored</other><day>0001-01-01</day></r>"
				in["name"] = al.Inputs{"namespace": "", "local": "day"}
			case "optimization.minimum_exact_hop_walk_int":
				in["node_count"] = int64(3)
				in["arcs"] = []any{al.Inputs{"from": int64(0), "to": int64(1), "cost": int64(3)}, al.Inputs{"from": int64(1), "to": int64(1), "cost": int64(-4)}, al.Inputs{"from": int64(1), "to": int64(2), "cost": int64(2)}, al.Inputs{"from": int64(0), "to": int64(2), "cost": int64(1)}}
				in["source"] = int64(0)
				in["target"] = int64(2)
				in["hops"] = int64(3)
			case "records.audit_two_phase_commit_observations":
				in["participants"] = int64(2)
				in["events"] = []any{al.Inputs{"transaction": int64(7), "participant": int64(0), "kind": "prepare"}, al.Inputs{"transaction": int64(7), "participant": int64(0), "kind": "vote_yes"}, al.Inputs{"transaction": int64(7), "participant": int64(-1), "kind": "commit"}, al.Inputs{"transaction": int64(7), "participant": int64(1), "kind": "prepare"}, al.Inputs{"transaction": int64(7), "participant": int64(1), "kind": "vote_yes"}, al.Inputs{"transaction": int64(7), "participant": int64(-1), "kind": "commit"}, al.Inputs{"transaction": int64(7), "participant": int64(0), "kind": "applied_commit"}, al.Inputs{"transaction": int64(8), "participant": int64(-1), "kind": "abort"}, al.Inputs{"transaction": int64(8), "participant": int64(1), "kind": "applied_abort"}}
			case "optimization.minimize_reachable_dfa":
				in["transitions"] = []any{[]any{int64(1), int64(2)}, []any{int64(1), int64(3)}, []any{int64(1), int64(3)}, []any{int64(3), int64(3)}, []any{int64(4), int64(4)}}
				in["accepting"] = []any{false, false, false, true, true}
				in["start"] = int64(0)
			case "optimization.minimum_cost_rooted_tree_labels_int":
				in["parents"] = []any{int64(-1), int64(0), int64(0), int64(1)}
				in["unary"] = []any{[]any{int64(2), int64(0)}, []any{int64(0), int64(2)}, []any{int64(1), nil}, []any{int64(2), int64(0)}}
				in["transitions"] = []any{[]any{int64(0), int64(2)}, []any{int64(2), int64(0)}}
			case "metrics.replay_per_job_quantum_round_robin_int":
				in["jobs"] = []any{al.Inputs{"arrival": int64(-2), "duration": int64(5), "quantum": int64(2)}, al.Inputs{"arrival": int64(-1), "duration": int64(2), "quantum": int64(1)}, al.Inputs{"arrival": int64(0), "duration": int64(2), "quantum": int64(2)}}
			case "optimization.count_cnf_satisfying_assignments":
				in["variable_count"] = int64(3)
				in["clauses"] = []any{[]any{int64(1), int64(-2)}, []any{int64(2), int64(3)}, []any{int64(-1), int64(3)}}
			case "records.compare_version_vector_pairs_int":
				in["pairs"] = []any{}
			case "records.merge_version_vectors_int":
				in["vectors"] = []any{}
			case "records.replay_vector_clock_events_int":
				in["events"] = []any{}
			case "records.select_causally_maximal_versions_int":
				in["rows"] = []any{}
			case "records.find_version_vector_delivery_gaps_int", "records.plan_causal_delivery_batches_int":
				in["frontier"], in["events"] = al.Inputs{}, []any{}
			case "file.decode_pcd_ascii_xyz_int":
				in["text"] = "VERSION .7\nFIELDS x y z\nSIZE 4 4 4\nTYPE I I I\nCOUNT 1 1 1\nWIDTH 1\nHEIGHT 1\nVIEWPOINT 0 0 0 1 0 0 0\nPOINTS 1\nDATA ascii\n1 2 3\n"
			case "file.encode_pcd_ascii_xyz_int":
				in["cloud"] = al.Inputs{"width": int64(1), "height": int64(1), "points": []any{al.Inputs{"x": int64(1), "y": int64(2), "z": int64(3)}}}
			case "file.decode_nifti1_integer_volume":
				b := make([]byte, 353)
				binary.LittleEndian.PutUint32(b, 348)
				for i, v := range map[int]uint16{40: 3, 42: 1, 44: 1, 46: 1, 48: 1, 50: 1, 52: 1, 54: 1, 70: 2, 72: 8} {
					binary.LittleEndian.PutUint16(b[i:], v)
				}
				binary.LittleEndian.PutUint32(b[108:], 0x43b00000)
				copy(b[344:], "n+1\x00")
				in["data"] = base64.StdEncoding.EncodeToString(b)
			case "file.encode_nifti1_integer_volume":
				in["volume"] = al.Inputs{"nx": int64(1), "ny": int64(1), "nz": int64(1), "datatype": int64(2), "values": []any{int64(0)}}
			case "image.decode_dds_rgba8":
				in["data"] = "RERTIHwAAAAPEAAAAQAAAAEAAAAEAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAACAAAABBAAAAAAAAACAAAAD/AAAAAP8AAAAA/wAAAAD/ABAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA"
			case "image.encode_dds_rgba8":
				in["image"] = al.Inputs{"width": int64(1), "height": int64(1), "rgba_base64": "AAAAAA=="}
			case "metrics.ratio_of_means_delta_variance_int":
				in["rows"] = []any{al.Inputs{"numerator": int64(2), "denominator": int64(1)}, al.Inputs{"numerator": int64(6), "denominator": int64(2)}}
			case "metrics.stratified_finite_population_mean_int":
				in["strata"] = []any{al.Inputs{"population": int64(4), "samples": []any{int64(1), int64(3)}}, al.Inputs{"population": int64(2), "samples": []any{int64(4), int64(6)}}}
			case "design.minimum_variance_stratified_allocation_int":
				in["strata"], in["budget"] = []any{al.Inputs{"population": int64(4), "variance_numerator": int64(1), "variance_denominator": int64(1), "min_sample": int64(1), "max_sample": int64(4)}, al.Inputs{"population": int64(2), "variance_numerator": int64(1), "variance_denominator": int64(1), "min_sample": int64(1), "max_sample": int64(2)}}, int64(3)
			case "metrics.split_conformal_symmetric_interval_int":
				in["calibration"], in["prediction"], in["alpha_numerator"], in["alpha_denominator"] = []any{al.Inputs{"observed": int64(2), "predicted": int64(1)}, al.Inputs{"observed": int64(4), "predicted": int64(2)}}, int64(5), int64(1), int64(3)
			case "design.audit_balanced_incomplete_block_int":
				in["treatments"], in["blocks"] = int64(3), []any{[]any{int64(0), int64(1)}, []any{int64(0), int64(2)}, []any{int64(1), int64(2)}}
			case "design.audit_weighted_contrast_orthogonality_int":
				in["contrasts"], in["weights"] = []any{[]any{int64(1), int64(-1), int64(0)}, []any{int64(1), int64(1), int64(-2)}}, []any{int64(1), int64(1), int64(1)}
			case "api.compare_saved_jsonapi_resource_identities":
				in["before"] = "{\"data\":[{\"type\":\"book\",\"id\":\"1\"},{\"type\":\"person\",\"id\":\"1\"}]}"
				in["after"] = "{\"data\":[{\"type\":\"person\",\"id\":\"1\"},{\"type\":\"book\",\"id\":\"2\"}]}"
			case "api.audit_saved_graphql_fragment_type_coverage":
				in["possible"] = []any{"A", "B", "C"}
				in["covered"] = []any{"C", "Other", "A"}
			case "html.project_authored_media_source_profiles":
				in["html"] = "<video src=\"fixture\"><source src=\"one\" type=\"video/webm\"><source src=\"two\" media=\"screen\"></video><audio><source type=\"audio/ogg\"></audio>"
			case "html.project_authored_role_token_inventory":
				in["html"] = "<div role=\"Article region\"></div><p role=\"note\"></p>"
			case "openapi.project_saved_array_parameter_profiles":
				in["text"] = "{\"openapi\":\"3.1.0\",\"paths\":{\"/r\":{\"parameters\":[{\"name\":\"ids\",\"in\":\"query\",\"schema\":{\"type\":\"array\",\"items\":{\"type\":\"integer\"}}},{\"name\":\"tags\",\"in\":\"header\",\"schema\":{\"type\":\"array\",\"items\":{\"type\":\"string\"}}}],\"get\":{\"parameters\":[{\"name\":\"ids\",\"in\":\"query\",\"schema\":{\"type\":\"array\",\"items\":{\"type\":\"integer\"}},\"style\":\"pipeDelimited\",\"explode\":false}]}}}}"
				in["method"] = "GET"
				in["path"] = "/r"
			case "xml.audit_selected_child_attribute_uniqueness":
				in["text"] = "<r><g><i key=\"a\"/><other/><i key=\"a\"/><i/><i key=\"\"/></g><g><i key=\"a\"/></g></r>"
				in["parent"] = al.Inputs{"namespace": "", "local": "g"}
				in["child"] = al.Inputs{"namespace": "", "local": "i"}
				in["attribute"] = al.Inputs{"namespace": "", "local": "key"}
			case "design.count_balanced_binary_allocations_int":
				in["rows"] = []any{al.Inputs{"a": int64(1), "b": int64(4)}, al.Inputs{"a": int64(2), "b": int64(1)}, al.Inputs{"a": int64(3), "b": int64(2)}, al.Inputs{"a": int64(4), "b": int64(5)}}
				in["treated"] = int64(2)
				in["bound_a"] = int64(4)
				in["bound_b"] = int64(4)
			case "metrics.audit_priority_inversion_overlap_int":
				in["waits"] = []any{al.Inputs{"start": int64(0), "end": int64(8), "owner_priority": int64(1), "waiter_priority": int64(5)}, al.Inputs{"start": int64(2), "end": int64(6), "owner_priority": int64(4), "waiter_priority": int64(3)}}
				in["running"] = []any{al.Inputs{"start": int64(-1), "end": int64(2), "priority": int64(2)}, al.Inputs{"start": int64(2), "end": int64(4), "priority": int64(5)}, al.Inputs{"start": int64(4), "end": int64(7), "priority": int64(3)}, al.Inputs{"start": int64(7), "end": int64(9), "priority": int64(1)}}
			case "optimization.replay_dynamic_undirected_connectivity":
				in["node_count"] = int64(4)
				in["events"] = []any{al.Inputs{"kind": "add", "left": int64(0), "right": int64(1)}, al.Inputs{"kind": "add", "left": int64(1), "right": int64(2)}, al.Inputs{"kind": "query", "left": int64(0), "right": int64(2)}, al.Inputs{"kind": "remove", "left": int64(1), "right": int64(2)}, al.Inputs{"kind": "query", "left": int64(0), "right": int64(2)}, al.Inputs{"kind": "query", "left": int64(3), "right": int64(3)}}
			case "optimization.minimum_weight_bipartite_vertex_cover_int":
				in["left_weights"] = []any{int64(3), int64(5), int64(0)}
				in["right_weights"] = []any{int64(2), int64(2), int64(4)}
				in["edges"] = []any{al.Inputs{"left": int64(0), "right": int64(0)}, al.Inputs{"left": int64(0), "right": int64(1)}, al.Inputs{"left": int64(1), "right": int64(1)}, al.Inputs{"left": int64(1), "right": int64(2)}, al.Inputs{"left": int64(2), "right": int64(2)}}
			case "records.compare_unordered_labeled_subtree_inventory_int":
				in["first"] = []any{al.Inputs{"parent": int64(-1), "label": int64(0)}, al.Inputs{"parent": int64(0), "label": int64(1)}, al.Inputs{"parent": int64(0), "label": int64(2)}, al.Inputs{"parent": int64(1), "label": int64(3)}, al.Inputs{"parent": int64(2), "label": int64(3)}}
				in["second"] = []any{al.Inputs{"parent": int64(-1), "label": int64(0)}, al.Inputs{"parent": int64(0), "label": int64(2)}, al.Inputs{"parent": int64(0), "label": int64(1)}, al.Inputs{"parent": int64(1), "label": int64(3)}, al.Inputs{"parent": int64(2), "label": int64(3)}}
			case "sequence.shortest_three_way_supersequence_int":
				in["first"] = []any{int64(2), int64(1), int64(2)}
				in["second"] = []any{int64(1), int64(2), int64(1)}
				in["third"] = []any{int64(2), int64(2), int64(1)}
			case "records.build_poststratification_weights_int":
				in["sample"], in["target"] = []any{}, []any{al.Inputs{"stratum": "s", "population": int64(1)}}
			case "records.standardize_stratum_group_means_int":
				in["rows"], in["target"] = []any{}, []any{al.Inputs{"stratum": "s", "population": int64(1)}}
			case "records.decompose_stratum_group_mean_gap_int":
				in["left"], in["right"] = []any{al.Inputs{"stratum": "s", "value": int64(1)}}, []any{al.Inputs{"stratum": "s", "value": int64(2)}}
			case "records.compute_weighted_effective_sample_size_int":
				in["rows"] = []any{}
			case "records.compare_weighted_category_balance_int":
				in["left"], in["right"] = []any{al.Inputs{"category": "s", "weight": int64(1)}}, []any{al.Inputs{"category": "s", "weight": int64(1)}}
			case "records.allocate_poststratified_integer_weights_int":
				in["sample"], in["target"] = []any{al.Inputs{"stratum": "s", "weight": int64(1)}}, []any{al.Inputs{"stratum": "s", "population": int64(1)}}
			case "file.decode_esri_ascii_grid_int":
				in["text"] = "ncols 1\nnrows 1\nxllcorner 0\nyllcorner 0\ncellsize 1\nNODATA_value -9999\n0\n"
			case "file.encode_esri_ascii_grid_int":
				in["grid"] = al.Inputs{"ncols": int64(1), "nrows": int64(1), "xllcorner": int64(0), "yllcorner": int64(0), "cellsize": int64(1), "nodata_value": int64(-9999), "values": []any{int64(0)}}
			case "file.decode_esri_shapefile_point_records":
				b := make([]byte, 100)
				binary.BigEndian.PutUint32(b, 9994)
				binary.BigEndian.PutUint32(b[24:], 50)
				binary.LittleEndian.PutUint32(b[28:], 1000)
				binary.LittleEndian.PutUint32(b[32:], 1)
				in["data"] = base64.StdEncoding.EncodeToString(b)
			case "file.encode_esri_shapefile_point_records":
				in["records"] = []any{al.Inputs{"x": int64(1), "y": int64(2)}}
			case "file.decode_mrc_integer_volume":
				b := make([]byte, 1025)
				for i, v := range map[int]uint32{0: 1, 4: 1, 8: 1, 28: 1, 32: 1, 36: 1, 64: 1, 68: 2, 72: 3, 88: 1, 108: 20140} {
					binary.LittleEndian.PutUint32(b[i:], v)
				}
				copy(b[208:], "MAP DA\x00\x00")
				in["data"] = base64.StdEncoding.EncodeToString(b)
			case "file.encode_mrc_integer_volume":
				in["volume"] = al.Inputs{"nx": int64(1), "ny": int64(1), "nz": int64(1), "mode": int64(0), "values": []any{int64(0)}}
			case "metrics.brunner_munzel_statistic_squared_int":
				in["left"], in["right"] = []any{int64(1), int64(2), int64(4)}, []any{int64(2), int64(3), int64(5)}
			case "metrics.kruskal_wallis_rank_statistic_int", "metrics.jonckheere_terpstra_ordered_int":
				in["groups"] = []any{[]any{int64(1), int64(2)}, []any{int64(2), int64(4)}, []any{int64(3), int64(5)}}
			case "metrics.fleiss_kappa_int":
				in["counts"] = []any{[]any{int64(2), int64(1)}, []any{int64(0), int64(3)}}
			case "metrics.page_ordered_rank_statistic_int", "metrics.quade_matched_rank_statistic_int":
				in["blocks"] = []any{[]any{int64(1), int64(2), int64(3)}, []any{int64(1), int64(3), int64(2)}}
			case "api.audit_saved_graphql_error_data_paths":
				in["text"] = "{\"data\":{\"items\":[{\"name\":null},null,{}]},\"errors\":[{\"message\":\"synthetic\",\"path\":[\"items\",0,\"name\"]},{\"message\":\"synthetic\",\"path\":[\"items\",1,\"name\"]},{\"message\":\"synthetic\",\"path\":[\"items\",2,\"name\"]},{\"message\":\"synthetic\",\"path\":[\"items\",\"bad\"]},{\"message\":\"no path\"}]}"
			case "api.project_saved_graphql_field_type_inventory":
				in["text"] = "{\"kind\":\"OBJECT\",\"fields\":[{\"name\":\"one\",\"type\":{\"kind\":\"NON_NULL\",\"name\":null,\"ofType\":{\"kind\":\"LIST\",\"name\":null,\"ofType\":{\"kind\":\"SCALAR\",\"name\":\"Int\",\"ofType\":null}}}},{\"name\":\"two\",\"type\":{\"kind\":\"OBJECT\",\"name\":\"Node\",\"ofType\":null}}]}"
			case "html.project_authored_aria_live_regions":
				in["html"] = "<div aria-live=polite aria-atomic=true aria-relevant=\"additions text\"></div><p aria-live=off aria-busy=false></p>"
			case "openapi.project_named_object_cardinality":
				in["text"] = "{\"openapi\":\"3.1.0\",\"components\":{\"schemas\":{\"Row\":{\"type\":\"object\",\"minProperties\":2,\"maxProperties\":9}}}}"
				in["name"] = "Row"
			case "http.compare_saved_content_disposition_metadata":
				in["before"] = []any{"attachment; filename=\"note.txt\""}
				in["after"] = []any{"inline; filename*=UTF-8''note.txt"}
			case "xml.project_selected_leaf_decimal_parts":
				in["text"] = "<r><p>-0.0030</p><p>12.00</p><p>0</p><p>123456789012345678901234567890.1</p></r>"
				in["name"] = al.Inputs{"namespace": "", "local": "p"}
			case "optimization.minimum_resource_budgeted_dag_path_int":
				in["node_count"] = int64(4)
				in["arcs"] = []any{al.Inputs{"from": int64(0), "to": int64(1), "units": int64(2), "cost": int64(2)}, al.Inputs{"from": int64(1), "to": int64(3), "units": int64(2), "cost": int64(-1)}, al.Inputs{"from": int64(0), "to": int64(2), "units": int64(1), "cost": int64(4)}, al.Inputs{"from": int64(2), "to": int64(3), "units": int64(1), "cost": int64(1)}, al.Inputs{"from": int64(0), "to": int64(3), "units": int64(3), "cost": int64(8)}}
				in["source"] = int64(0)
				in["target"] = int64(3)
				in["budget"] = int64(3)
			case "records.model_retained_block_copy_on_write":
				in["slot_count"] = int64(3)
				in["versions"] = []any{al.Inputs{"parent": int64(0), "slots": []any{int64(2), int64(0)}}, al.Inputs{"parent": int64(0), "slots": []any{int64(1)}}, al.Inputs{"parent": int64(1), "slots": []any{}}}
			case "optimization.minimum_parallel_dag_makespan_int":
				in["durations"] = []any{int64(2), int64(1), int64(3), int64(2)}
				in["arcs"] = []any{al.Inputs{"from": int64(0), "to": int64(2)}, al.Inputs{"from": int64(1), "to": int64(2)}}
				in["workers"] = int64(2)
			case "optimization.finite_horizon_controlled_reward_int":
				in["state_count"] = int64(2)
				in["actions"] = []any{al.Inputs{"state": int64(0), "reward": int64(0), "weights": []any{int64(1), int64(1)}}, al.Inputs{"state": int64(0), "reward": int64(1), "weights": []any{int64(2), int64(0)}}, al.Inputs{"state": int64(1), "reward": int64(3), "weights": []any{int64(0), int64(1)}}, al.Inputs{"state": int64(1), "reward": int64(4), "weights": []any{int64(1), int64(0)}}}
				in["horizon"] = int64(3)
			case "metrics.replay_count_or_timeout_batches_int":
				in["arrivals"] = []any{int64(-2), int64(-1), int64(0), int64(4), int64(7), int64(8)}
				in["batch_size"] = int64(3)
				in["timeout"] = int64(3)
				in["horizon"] = int64(10)
			case "metrics.audit_barrier_arrival_waits_int":
				in["participants"] = int64(2)
				in["arrivals"] = []any{al.Inputs{"barrier": int64(7), "participant": int64(1), "tick": int64(-3)}, al.Inputs{"barrier": int64(9), "participant": int64(0), "tick": int64(1)}, al.Inputs{"barrier": int64(7), "participant": int64(0), "tick": int64(-8)}}
			case "records.build_resource_tick_slack_int":
				in["slots"], in["uses"] = []any{}, []any{}
			case "records.find_joint_resource_tick_windows_int":
				in["slots"], in["needs"] = []any{}, []any{al.Inputs{"resource": "x", "amount": int64(1)}}
			case "records.plan_ordered_resource_tick_requests_int", "records.plan_divisible_resource_tick_work_int":
				in["slots"], in["requests"] = []any{}, []any{}
			case "records.admit_resource_tick_bundles_int":
				in["slots"], in["bundles"] = []any{}, []any{}
			case "records.allocate_max_min_integer_fair_int":
				in["capacity"], in["requests"] = int64(1), []any{}
			case "image.decode_bmp_indexed8":
				in["data"] = "Qk0+AAAAAAAAADoAAAAoAAAAAQAAAAEAAAABAAgAAAAAAAQAAAAAAAAAAAAAAAEAAAAAAAAAAAAAAAAAAAA="
			case "image.encode_bmp_indexed8":
				in["image"] = al.Inputs{"width": int64(1), "height": int64(1), "palette": []any{al.Inputs{"r": int64(0), "g": int64(0), "b": int64(0)}}, "indices": []any{int64(0)}}
			case "file.decode_wave_pcm8_samples":
				in["data"] = "UklGRiYAAABXQVZFZm10IBAAAAABAAEAQB8AAEAfAAABAAgAZGF0YQEAAACAAA=="
			case "file.encode_wave_pcm8_samples":
				in["audio"] = al.Inputs{"channels": int64(1), "sample_rate": int64(8000), "samples": []any{int64(128)}}
			case "file.decode_sourcemap_vlq_mappings":
				in["mappings"] = "AAAA;A"
			case "file.encode_sourcemap_vlq_mappings":
				in["document"] = al.Inputs{"line_count": int64(1), "records": []any{al.Inputs{"generated_line": int64(0), "generated_column": int64(0), "source": int64(0), "original_line": int64(0), "original_column": int64(0), "name": nil}}}
			case "metrics.partial_autocorrelation_sequence_int":
				in["samples"], in["max_lag"] = []any{int64(1), int64(2), int64(1), int64(3)}, int64(2)
			case "math.local_polynomial_derivative_weights_int":
				in["nodes"], in["at"], in["degree"], in["order"] = []any{int64(-1), int64(0), int64(1)}, int64(0), int64(1), int64(1)
			case "metrics.bowker_symmetry_statistic_int", "metrics.stuart_maxwell_marginal_homogeneity_int":
				in["counts"] = []any{[]any{int64(3), int64(2)}, []any{int64(1), int64(4)}}
			case "metrics.welch_one_way_anova_statistic_int", "metrics.brown_forsythe_dispersion_statistic_int":
				in["groups"] = []any{[]any{int64(1), int64(2), int64(4)}, []any{int64(3), int64(5), int64(8)}}
			case "api.project_saved_graphql_possible_types":
				in["text"] = "{\"kind\":\"UNION\",\"possibleTypes\":[{\"name\":\"Alpha\",\"kind\":\"OBJECT\"},{\"name\":\"Beta\",\"kind\":\"OBJECT\"}]}"
			case "api.project_saved_graphql_input_defaults":
				in["text"] = "{\"kind\":\"INPUT_OBJECT\",\"inputFields\":[{\"name\":\"one\",\"type\":{\"kind\":\"NON_NULL\"},\"defaultValue\":null},{\"name\":\"two\",\"type\":{\"kind\":\"NON_NULL\"},\"defaultValue\":\"5\"},{\"name\":\"three\",\"type\":{\"kind\":\"SCALAR\"},\"defaultValue\":null}]}"
			case "html.project_authored_select_selection":
				in["html"] = "<select id=s><option selected>one</option><option>two</option><optgroup label=x><option selected>three</option></optgroup></select>"
				in["select_id"] = "s"
			case "openapi.project_named_pattern_property_shapes":
				in["text"] = "{\"openapi\":\"3.1.0\",\"components\":{\"schemas\":{\"Map\":{\"type\":\"object\",\"patternProperties\":{\"^a\":{\"type\":\"integer\"},\"^b\":false,\"^c\":{}}}}}}"
				in["name"] = "Map"
			case "http.compare_saved_validator_profiles":
				in["before"] = al.Inputs{"etag": "W/\"key\"", "last_modified": "Sun, 06 Nov 1994 08:49:37 GMT"}
				in["after"] = al.Inputs{"etag": "\"key\"", "last_modified": nil}
			case "http.audit_saved_preference_application":
				in["requested"] = []any{al.Inputs{"name": "Return", "value": "minimal"}, al.Inputs{"name": "respond-async", "value": nil}, al.Inputs{"name": "wait", "value": "5"}}
				in["applied"] = []any{al.Inputs{"name": "WAIT", "value": "10"}, al.Inputs{"name": "return", "value": "minimal"}, al.Inputs{"name": "other", "value": nil}}
			case "optimization.minimum_weighted_graph_linear_arrangement_int":
				in["node_count"] = int64(4)
				in["edges"] = []any{al.Inputs{"left": int64(0), "right": int64(3), "weight": int64(4)}, al.Inputs{"left": int64(0), "right": int64(2), "weight": int64(2)}, al.Inputs{"left": int64(1), "right": int64(3), "weight": int64(5)}, al.Inputs{"left": int64(1), "right": int64(2), "weight": int64(1)}}
			case "optimization.minimum_length_limited_prefix_code_int":
				in["weights"] = []any{int64(8), int64(4), int64(3), int64(2), int64(1)}
				in["max_length"] = int64(3)
			case "optimization.minimum_budgeted_read_extents_int":
				in["ranges"] = []any{al.Inputs{"start": int64(0), "end": int64(3)}, al.Inputs{"start": int64(4), "end": int64(7)}, al.Inputs{"start": int64(7), "end": int64(9)}, al.Inputs{"start": int64(14), "end": int64(19)}, al.Inputs{"start": int64(21), "end": int64(23)}}
				in["extra_budget"] = int64(3)
			case "records.audit_reference_count_events_int":
				in["events"] = []any{al.Inputs{"key": int64(4), "delta": int64(-1)}, al.Inputs{"key": int64(4), "delta": int64(3)}, al.Inputs{"key": int64(2), "delta": int64(1)}, al.Inputs{"key": int64(4), "delta": int64(-2)}, al.Inputs{"key": int64(4), "delta": int64(-2)}, al.Inputs{"key": int64(4), "delta": int64(-1)}, al.Inputs{"key": int64(2), "delta": int64(5)}}
			case "optimization.directed_euler_edge_trail":
				in["node_count"] = int64(4)
				in["arcs"] = []any{al.Inputs{"from": int64(0), "to": int64(1)}, al.Inputs{"from": int64(1), "to": int64(0)}, al.Inputs{"from": int64(0), "to": int64(1)}, al.Inputs{"from": int64(1), "to": int64(1)}, al.Inputs{"from": int64(1), "to": int64(2)}}
			case "metrics.replay_finite_stock_clipping_int":
				in["deltas"] = []any{int64(-4), int64(10), int64(-3), int64(-9), int64(5)}
				in["capacity"] = int64(6)
				in["initial"] = int64(2)
			case "records.build_pairwise_preference_counts_int", "records.compute_preference_strong_paths_int", "records.aggregate_ranked_preference_elimination_int", "records.compute_preference_majority_components_int":
				in["candidates"], in["rankings"] = []any{"x"}, []any{al.Inputs{"ranking": []any{"x"}, "weight": int64(1)}}
			case "records.aggregate_ranked_preference_scores_int":
				in["candidates"], in["rankings"], in["scores"] = []any{"x"}, []any{al.Inputs{"ranking": []any{"x"}, "weight": int64(1)}}, []any{int64(1)}
			case "records.compute_ranked_preference_pairwise_agreement_int":
				in["candidates"], in["pairs"] = []any{"x"}, []any{}
			case "encoding.base45_encode_bytes":
				in["data"] = "QUI="
			case "encoding.base45_decode_bytes":
				in["text"] = "BB8"
			case "file.decode_cue_audio_sheet":
				in["text"] = "FILE \"a.wav\" WAVE\n  TRACK 01 AUDIO\n    INDEX 01 00:00:00\n"
			case "file.encode_cue_audio_sheet":
				in["sheet"] = al.Inputs{"filename": "a.wav", "file_type": "WAVE", "tracks": []any{al.Inputs{"track": int64(1), "start_frame": int64(0)}}}
			case "file.decode_y4m_420_frames":
				in["data"] = base64.StdEncoding.EncodeToString([]byte("YUV4MPEG2 W2 H2 F25:1 Ip A0:0 C420jpeg\nFRAME\n123456"))
			case "file.encode_y4m_420_frames":
				in["video"] = al.Inputs{"width": int64(2), "height": int64(2), "frame_rate_numerator": int64(25), "frame_rate_denominator": int64(1), "aspect_numerator": int64(0), "aspect_denominator": int64(0), "frames": []any{al.Inputs{"y_base64": "MTIzNA==", "u_base64": "NQ==", "v_base64": "Ng=="}}}
			case "math.polynomial_irreducible_mod_prime_int":
				in["coefficients"], in["prime"] = []any{int64(1), int64(1), int64(1)}, int64(2)
			case "math.polynomial_inverse_mod_prime_int":
				in["coefficients"], in["modulus"], in["prime"] = []any{int64(0), int64(1)}, []any{int64(1), int64(1), int64(1)}, int64(2)
			case "probability.hidden_markov_forward_backward_int":
				in["initial_weights"], in["transition_weights"], in["emission_weights"], in["observations"] = []any{int64(1), int64(1)}, []any{[]any{int64(1), int64(0)}, []any{int64(0), int64(1)}}, []any{[]any{int64(1), int64(1)}, []any{int64(1), int64(1)}}, []any{int64(0), int64(1)}
			case "probability.markov_strong_lumpability_int":
				in["transition_weights"], in["groups"] = []any{[]any{int64(1), int64(0)}, []any{int64(0), int64(1)}}, []any{int64(7), int64(7)}
			case "metrics.poisson_rate_conditional_exact_test_int":
				in["left_count"], in["right_count"], in["left_exposure"], in["right_exposure"] = int64(1), int64(3), int64(2), int64(2)
			case "metrics.cochran_armitage_trend_statistic_int":
				in["rows"] = []any{al.Inputs{"score": int64(0), "successes": int64(1), "total": int64(2)}, al.Inputs{"score": int64(1), "successes": int64(2), "total": int64(2)}}
			case "http.project_saved_har_size_accounting":
				in["text"] = "{\"request\":{\"headersSize\":10,\"bodySize\":-1},\"response\":{\"headersSize\":20,\"bodySize\":30,\"content\":{\"size\":50,\"compression\":19}}}"
			case "api.project_saved_graphql_field_deprecations":
				in["text"] = "{\"kind\":\"OBJECT\",\"fields\":[{\"name\":\"ready\",\"isDeprecated\":false,\"deprecationReason\":null,\"args\":[]},{\"name\":\"old\",\"isDeprecated\":true,\"deprecationReason\":\"sample reason\",\"args\":[{\"name\":\"x\"}]},{\"name\":\"unknown\",\"isDeprecated\":false,\"deprecationReason\":null}]}"
			case "api.audit_saved_graphql_page_overlap":
				in["before"] = []any{"a", "b", "c"}
				in["after"] = []any{"b", "d", "a"}
			case "html.project_authored_radio_groups":
				in["html"] = "<form id=f><input type=radio name=a checked required><input type=radio name=b><input type=radio name=a checked></form><input type=radio name=b form=f required><input type=radio name=a form=other checked>"
				in["form_id"] = "f"
			case "xml.project_selected_leaf_int64":
				in["text"] = "<r><tick> -9223372036854775808 </tick><other>ignored</other><tick>9223372036854775807</tick></r>"
				in["name"] = al.Inputs{"namespace": "", "local": "tick"}
			case "openapi.project_named_additional_properties_profile":
				in["text"] = "{\"openapi\":\"3.1.0\",\"components\":{\"schemas\":{\"Map\":{\"type\":\"object\",\"additionalProperties\":{\"type\":\"integer\"}}}}}"
				in["name"] = "Map"
			case "optimization.minimum_token_dictionary_segmentation_int":
				in["tokens"] = []any{int64(1), int64(2), int64(1), int64(2), int64(3)}
				in["dictionary"] = []any{al.Inputs{"tokens": []any{int64(1), int64(2)}, "cost": int64(4)}, al.Inputs{"tokens": []any{int64(1)}, "cost": int64(3)}, al.Inputs{"tokens": []any{int64(2), int64(3)}, "cost": int64(1)}, al.Inputs{"tokens": []any{int64(3)}, "cost": int64(8)}}
			case "optimization.minimum_pair_evidence_partition_int":
				in["node_count"] = int64(4)
				in["evidence"] = []any{al.Inputs{"left": int64(0), "right": int64(1), "together_cost": int64(0), "apart_cost": int64(5)}, al.Inputs{"left": int64(1), "right": int64(2), "together_cost": int64(2), "apart_cost": int64(1)}, al.Inputs{"left": int64(0), "right": int64(2), "together_cost": int64(8), "apart_cost": int64(0)}, al.Inputs{"left": int64(2), "right": int64(3), "together_cost": int64(0), "apart_cost": int64(4)}}
			case "optimization.maximum_weight_strict_coordinate_chain_int":
				in["points"] = []any{al.Inputs{"x": int64(2), "y": int64(2), "weight": int64(4)}, al.Inputs{"x": int64(0), "y": int64(0), "weight": int64(3)}, al.Inputs{"x": int64(1), "y": int64(2), "weight": int64(5)}, al.Inputs{"x": int64(3), "y": int64(3), "weight": int64(6)}, al.Inputs{"x": int64(2), "y": int64(0), "weight": int64(20)}}
			case "optimization.minimum_fixed_cardinality_undirected_cut_int":
				in["node_count"] = int64(4)
				in["left_count"] = int64(2)
				in["edges"] = []any{al.Inputs{"left": int64(0), "right": int64(1), "weight": int64(10)}, al.Inputs{"left": int64(0), "right": int64(2), "weight": int64(2)}, al.Inputs{"left": int64(1), "right": int64(3), "weight": int64(2)}, al.Inputs{"left": int64(2), "right": int64(3), "weight": int64(9)}}
			case "metrics.overlapping_step_signal_product_integral_int":
				in["first"] = []any{al.Inputs{"start": int64(-3), "end": int64(0), "value": int64(2)}, al.Inputs{"start": int64(1), "end": int64(5), "value": int64(-1)}}
				in["second"] = []any{al.Inputs{"start": int64(-1), "end": int64(2), "value": int64(3)}, al.Inputs{"start": int64(3), "end": int64(6), "value": int64(-2)}}
			case "sequence.count_distinct_shared_subsequences_int":
				in["first"] = []any{int64(1), int64(2), int64(1), int64(2)}
				in["second"] = []any{int64(2), int64(1), int64(2), int64(1)}
				in["length"] = int64(2)
			case "records.match_keyed_rectangle_points_int":
				in["rectangles"], in["points"] = []any{}, []any{}
			case "records.intersect_keyed_rectangles_int", "records.compare_keyed_rectangle_coverage_int":
				in["left"], in["right"] = []any{}, []any{}
			case "records.subtract_keyed_rectangles_int":
				in["subjects"], in["cutters"] = []any{}, []any{}
			case "records.materialize_keyed_rectangle_cells_int", "records.group_rectangle_depth_area_int":
				in["rectangles"] = []any{}
			case "encoding.z85_encode_bytes":
				in["data"] = "AAAAAA=="
			case "encoding.z85_decode_bytes":
				in["text"] = "00000"
			case "image.decode_netpbm_ascii_samples":
				in["data"] = base64.StdEncoding.EncodeToString([]byte("P2\n1 1\n255\n0\n"))
			case "image.encode_netpbm_ascii_samples":
				in["image"] = al.Inputs{"width": int64(1), "height": int64(1), "channels": int64(1), "max_sample": int64(255), "samples": []any{int64(0)}}
			case "file.decode_asn1_definite_tlv_records":
				in["data"] = "BAFB"
			case "file.encode_asn1_definite_tlv_records":
				in["records"] = []any{al.Inputs{"class": int64(0), "tag": int64(4), "constructed": false, "data_base64": "QQ=="}}
			case "math.affine_ode_rk4_steps_int":
				in["matrix"], in["offset"], in["initial"], in["numerator"], in["denominator"], in["steps"] = []any{[]any{int64(1)}}, []any{int64(0)}, []any{int64(1)}, int64(1), int64(2), int64(2)
			case "math.discrete_lyapunov_solve_int":
				in["matrix"], in["rhs"] = []any{[]any{int64(2)}}, []any{[]any{int64(3)}}
			case "metrics.repeated_measures_anova_statistic_int":
				in["blocks"] = []any{[]any{int64(1), int64(2)}, []any{int64(2), int64(4)}}
			case "probability.fisher_noncentral_hypergeometric_pmf_int":
				in["population"], in["successes"], in["draws"], in["odds_numerator"], in["odds_denominator"] = int64(4), int64(2), int64(2), int64(2), int64(1)
			case "probability.categorical_bayes_update_int":
				in["rows"] = []any{al.Inputs{"prior_weight": int64(1), "likelihood_numerator": int64(1), "likelihood_denominator": int64(2)}, al.Inputs{"prior_weight": int64(1), "likelihood_numerator": int64(1), "likelihood_denominator": int64(3)}}
			case "probability.hidden_markov_viterbi_int":
				in["initial_weights"], in["transition_weights"], in["emission_weights"], in["observations"] = []any{int64(1), int64(1)}, []any{[]any{int64(1), int64(0)}, []any{int64(0), int64(1)}}, []any{[]any{int64(1), int64(1)}, []any{int64(1), int64(1)}}, []any{int64(0), int64(1)}
			case "http.group_saved_vary_key_observations":
				in["names"] = []any{"Accept", "X-Mode"}
				in["observations"] = []any{al.Inputs{"accept": []any{"a"}, "x-mode": []any{}}, al.Inputs{"ACCEPT": []any{"a"}, "X-Mode": []any{}}, al.Inputs{"accept": []any{"a"}}, al.Inputs{"accept": []any{"b"}, "x-mode": []any{""}}}
			case "api.project_saved_graphql_root_types":
				in["text"] = "{\"queryType\":{\"name\":\"Query\"},\"mutationType\":{\"name\":\"Change\",\"kind\":\"OBJECT\"},\"subscriptionType\":null}"
			case "api.audit_saved_graphql_directive_locations":
				in["definitions"] = []any{al.Inputs{"name": "include", "locations": []any{"FIELD", "FRAGMENT_SPREAD"}}}
				in["uses"] = []any{al.Inputs{"name": "include", "location": "FIELD"}, al.Inputs{"name": "include", "location": "QUERY"}, al.Inputs{"name": "other", "location": "FIELD"}}
			case "html.project_authored_integrity_declarations":
				in["html"] = "<link integrity=\"sha384-s3MKKe9Y1hXTefIq0peS2mKUdvuX1Dqt53XjJ9RlzZBy1ONiO4CBrphjpgD4QVq5\"><script integrity=\"sha256-8W0F7GspJI0sYa2x6SY/eOT3us4blVAUotF4cs/kBk0=\"></script>"
			case "html.audit_authored_accesskey_collisions":
				in["html"] = "<button accesskey=\"x\"></button><div accesskey=\"Y x\"></div><a accesskey=\"y\"></a>"
			case "openapi.project_named_schema_read_write_fields":
				in["text"] = "{\"openapi\":\"3.1.0\",\"components\":{\"schemas\":{\"Row\":{\"type\":\"object\",\"properties\":{\"id\":{\"readOnly\":true},\"note\":{},\"secret\":{\"writeOnly\":true}},\"required\":[\"id\",\"secret\"]}}}}"
				in["name"] = "Row"
			case "optimization.minimum_node_cost_terminal_connector_int":
				in["weights"] = []any{int64(1), int64(4), int64(2), int64(4), int64(1)}
				in["edges"] = []any{al.Inputs{"left": int64(0), "right": int64(1)}, al.Inputs{"left": int64(1), "right": int64(4)}, al.Inputs{"left": int64(0), "right": int64(2)}, al.Inputs{"left": int64(2), "right": int64(3)}, al.Inputs{"left": int64(3), "right": int64(4)}}
				in["terminals"] = []any{int64(0), int64(4)}
			case "optimization.minimum_peak_prefix_partition_imbalance_int":
				in["weights"] = []any{int64(4), int64(1), int64(5), int64(2), int64(1)}
			case "metrics.audit_observed_precedence_gaps_int":
				in["nodes"] = []any{al.Inputs{"start": int64(1), "end": int64(4)}, al.Inputs{"start": int64(3), "end": int64(6)}, al.Inputs{"start": int64(6), "end": int64(7)}}
				in["arcs"] = []any{al.Inputs{"from": int64(0), "to": int64(1)}, al.Inputs{"from": int64(1), "to": int64(2)}, al.Inputs{"from": int64(0), "to": int64(2)}}
			case "metrics.discrete_hausdorff_witness_int":
				in["first"] = []any{int64(1), int64(5), int64(5), int64(11)}
				in["second"] = []any{int64(0), int64(6), int64(9)}
			case "optimization.maximum_weight_noncrossing_matching_int":
				in["node_count"] = int64(5)
				in["edges"] = []any{al.Inputs{"left": int64(0), "right": int64(2), "weight": int64(9)}, al.Inputs{"left": int64(1), "right": int64(3), "weight": int64(9)}, al.Inputs{"left": int64(0), "right": int64(4), "weight": int64(5)}, al.Inputs{"left": int64(1), "right": int64(2), "weight": int64(8)}}
			case "sequence.longest_well_nested_event_block_int":
				in["events"] = []any{al.Inputs{"kind": "close", "tag": int64(0)}, al.Inputs{"kind": "open", "tag": int64(1)}, al.Inputs{"kind": "open", "tag": int64(2)}, al.Inputs{"kind": "close", "tag": int64(2)}, al.Inputs{"kind": "close", "tag": int64(1)}, al.Inputs{"kind": "open", "tag": int64(3)}, al.Inputs{"kind": "close", "tag": int64(3)}, al.Inputs{"kind": "open", "tag": int64(4)}, al.Inputs{"kind": "close", "tag": int64(5)}}
			case "records.discover_group_ngrams":
				in["sequences"], in["width"] = []any{}, int64(2)
			case "records.discover_group_precedence_pairs":
				in["sequences"], in["max_distance"] = []any{}, int64(1)
			case "records.locate_disjoint_group_patterns", "records.profile_group_context_continuations":
				in["sequences"], in["pattern"] = []any{}, []any{"x"}
			case "records.build_sequence_prefix_trie":
				in["sequences"] = []any{}
			case "records.match_sequence_prefix_trie":
				in["trie"], in["queries"] = []any{al.Inputs{"prefix": []any{}, "count": int64(0), "terminal": int64(0)}}, []any{}
			case "file.decode_rfc7464_json_sequence":
				in["text"] = "\x1e{}\n"
			case "file.encode_rfc7464_json_sequence":
				in["records"] = []any{al.Inputs{"json": "{}"}}
			case "file.decode_sha256sum_manifest":
				in["text"] = "0000000000000000000000000000000000000000000000000000000000000000  example\n"
			case "file.encode_sha256sum_manifest":
				in["records"] = []any{al.Inputs{"sha256": "0000000000000000000000000000000000000000000000000000000000000000", "binary": false, "filename": "example"}}
			case "file.decode_java_properties_literal":
				in["text"] = "example=value\n"
			case "file.encode_java_properties_literal":
				in["records"] = []any{al.Inputs{"key": "example", "value": "value"}}
			case "math.matrix_moore_penrose_pseudoinverse_int":
				in["matrix"] = []any{[]any{int64(1), int64(2)}, []any{int64(2), int64(4)}}
			case "math.monic_orthogonal_polynomial_coefficients_int":
				in["moments"], in["degree"] = []any{int64(3), int64(0), int64(2), int64(0), int64(2)}, int64(2)
			case "math.multicombination_rank_int":
				in["alphabet_size"], in["selection"] = int64(3), []any{int64(0), int64(2)}
			case "math.multicombination_unrank_int":
				in["alphabet_size"], in["size"], in["rank"] = int64(3), int64(2), "2"
			case "metrics.variance_inflation_factors_int":
				in["matrix"] = []any{[]any{int64(1), int64(2)}, []any{int64(2), int64(4)}, []any{int64(3), int64(6)}}
			case "optimization.minimum_cost_exact_cover_int":
				in["universe_size"], in["options"] = int64(2), []any{al.Inputs{"items": []any{int64(0)}, "cost": int64(1)}, al.Inputs{"items": []any{int64(1)}, "cost": int64(2)}}
			case "html.project_select_optgroup_ranges":
				in["html"] = "<select id=s><option>A</option><optgroup label=One><option>B</option><option>C</option></optgroup><optgroup label=Two disabled><option>D</option></optgroup></select>"
				in["select_id"] = "s"
			case "html.project_authored_image_dimensions":
				in["html"] = "<img width=120 height=0><img height=44><img>"
			case "openapi.project_saved_parameter_serialization":
				in["text"] = "{\"openapi\":\"3.1.0\",\"paths\":{\"/r\":{\"parameters\":[{\"name\":\"a\",\"in\":\"query\"},{\"name\":\"h\",\"in\":\"header\"}],\"get\":{\"parameters\":[{\"name\":\"a\",\"in\":\"query\",\"style\":\"pipeDelimited\",\"explode\":false},{\"name\":\"id\",\"in\":\"path\"}]}}}}"
				in["method"] = "GET"
				in["path"] = "/r"
			case "openapi.project_named_scalar_enum":
				in["text"] = "{\"openapi\":\"3.1.0\",\"components\":{\"schemas\":{\"State\":{\"type\":\"integer\",\"enum\":[-2,0,9223372036854775807]}}}}"
				in["name"] = "State"
			case "http.project_saved_csp_directive_shape":
				in["values"] = []any{"default-src 'none'; img-src https://example.invalid; img-src 'self'", "sandbox"}
			case "http.audit_saved_age_progression":
				in["observations"] = []any{al.Inputs{"tick": int64(0), "age": int64(3)}, al.Inputs{"tick": int64(5), "age": int64(8)}, al.Inputs{"tick": int64(7), "age": int64(9)}, al.Inputs{"tick": int64(8), "age": int64(2)}, al.Inputs{"tick": int64(10), "age": int64(8)}}
			case "sequence.longest_repeated_nonoverlap_block_int":
				in["tokens"] = []any{int64(1), int64(2), int64(1), int64(2), int64(1), int64(2), int64(3)}
			case "optimization.minimum_run_limited_binary_penalty_int":
				in["costs"] = []any{al.Inputs{"zero": int64(0), "one": int64(3)}, al.Inputs{"zero": int64(8), "one": int64(0)}, al.Inputs{"zero": int64(1), "one": int64(2)}, al.Inputs{"zero": int64(5), "one": int64(0)}, al.Inputs{"zero": int64(0), "one": int64(6)}, al.Inputs{"zero": int64(0), "one": int64(5)}}
				in["min_run"] = int64(2)
				in["max_run"] = int64(3)
			case "optimization.maximum_label_distinct_dag_path_int":
				in["nodes"] = []any{al.Inputs{"label": int64(1), "weight": int64(6)}, al.Inputs{"label": int64(2), "weight": int64(4)}, al.Inputs{"label": int64(1), "weight": int64(8)}, al.Inputs{"label": int64(3), "weight": int64(3)}, al.Inputs{"label": int64(4), "weight": int64(-1)}}
				in["arcs"] = []any{al.Inputs{"from": int64(0), "to": int64(1)}, al.Inputs{"from": int64(1), "to": int64(2)}, al.Inputs{"from": int64(1), "to": int64(3)}, al.Inputs{"from": int64(2), "to": int64(3)}, al.Inputs{"from": int64(3), "to": int64(4)}}
			case "metrics.dominant_two_resource_shares_int":
				in["rows"] = []any{al.Inputs{"a": int64(2), "b": int64(3)}, al.Inputs{"a": int64(4), "b": int64(2)}, al.Inputs{"a": int64(0), "b": int64(0)}, al.Inputs{"a": int64(8), "b": int64(10)}}
				in["capacity_a"] = int64(4)
				in["capacity_b"] = int64(6)
			case "metrics.adjacent_likelihood_ratio_order_int":
				in["bins"] = []any{al.Inputs{"reference": int64(3), "observed": int64(1)}, al.Inputs{"reference": int64(2), "observed": int64(3)}, al.Inputs{"reference": int64(0), "observed": int64(4)}, al.Inputs{"reference": int64(0), "observed": int64(0)}, al.Inputs{"reference": int64(5), "observed": int64(2)}}
			case "optimization.minimum_monotone_grid_path_int":
				in["grid"] = []any{[]any{int64(1), int64(0), int64(2)}, []any{int64(0), nil, int64(0)}, []any{int64(2), int64(0), int64(1)}}
			case "records.discover_minimal_keys":
				in["rows"], in["fields"] = []any{al.Inputs{"x": int64(1)}}, []any{"x"}
			case "records.discover_minimal_determinants":
				in["rows"], in["fields"], in["target"] = []any{al.Inputs{"x": int64(1), "y": int64(2)}}, []any{"x"}, "y"
			case "records.audit_tuple_inclusion":
				in["left"], in["right"], in["left_fields"], in["right_fields"] = []any{}, []any{}, []any{"x"}, []any{"y"}
			case "records.decompose_binary_relation":
				in["rows"], in["left_fields"], in["right_fields"] = []any{}, []any{"x"}, []any{"y"}
			case "math.spatial_segment_plane_intersection_int":
				in["a"] = []any{int64(0), int64(0), int64(-1)}
				in["b"] = []any{int64(0), int64(0), int64(3)}
				in["normal"] = []any{int64(0), int64(0), int64(1)}
				in["offset"] = int64(0)
			case "math.spatial_segment_triangle_intersection_int":
				in["a"] = []any{int64(-1), int64(1), int64(0)}
				in["b"] = []any{int64(3), int64(1), int64(0)}
				in["triangle"] = []any{[]any{int64(0), int64(0), int64(0)}, []any{int64(2), int64(0), int64(0)}, []any{int64(0), int64(2), int64(0)}}
			case "math.spatial_closest_point_triangle_int":
				in["point"] = []any{int64(2), int64(2), int64(1)}
				in["triangle"] = []any{[]any{int64(0), int64(0), int64(0)}, []any{int64(2), int64(0), int64(0)}, []any{int64(0), int64(2), int64(0)}}
			case "math.spatial_closest_segment_pair_int":
				in["a"] = []any{int64(0), int64(0), int64(0)}
				in["b"] = []any{int64(2), int64(0), int64(0)}
				in["c"] = []any{int64(1), int64(-1), int64(1)}
				in["d"] = []any{int64(1), int64(1), int64(1)}
			case "math.spatial_axis_box_union_volume_int":
				in["boxes"] = []any{al.Inputs{"min": []any{int64(0), int64(0), int64(0)}, "max": []any{int64(2), int64(2), int64(2)}}, al.Inputs{"min": []any{int64(1), int64(1), int64(1)}, "max": []any{int64(3), int64(3), int64(3)}}}
			case "math.spatial_tetrahedron_uniform_second_moments_int":
				in["vertices"] = []any{[]any{int64(0), int64(0), int64(0)}, []any{int64(2), int64(0), int64(0)}, []any{int64(0), int64(2), int64(0)}, []any{int64(0), int64(0), int64(2)}}
			case "math.spatial_tetrahedron_plane_section_int":
				in["vertices"] = []any{[]any{int64(0), int64(0), int64(0)}, []any{int64(2), int64(0), int64(0)}, []any{int64(0), int64(2), int64(0)}, []any{int64(0), int64(0), int64(2)}}
				in["normal"] = []any{int64(1), int64(1), int64(1)}
				in["offset"] = int64(1)
			case "math.spatial_convex_hull_support_facets_int":
				in["points"] = []any{[]any{int64(0), int64(0), int64(0)}, []any{int64(2), int64(0), int64(0)}, []any{int64(0), int64(2), int64(0)}, []any{int64(0), int64(0), int64(2)}, []any{int64(1), int64(0), int64(0)}}
			case "math.spatial_minimum_enclosing_sphere_int":
				in["points"] = []any{[]any{int64(0), int64(0), int64(0)}, []any{int64(2), int64(0), int64(0)}, []any{int64(0), int64(2), int64(0)}, []any{int64(0), int64(0), int64(2)}}
			case "math.spatial_delaunay_tetrahedra_int":
				in["points"] = []any{[]any{int64(0), int64(0), int64(0)}, []any{int64(2), int64(0), int64(0)}, []any{int64(0), int64(2), int64(0)}, []any{int64(0), int64(0), int64(2)}, []any{int64(2), int64(2), int64(3)}}
			case "math.voxel_exterior_cavity_faces_int":
				in["dimensions"] = []any{int64(3), int64(3), int64(3)}
				in["occupied"] = []any{[]any{int64(0), int64(0), int64(0)}, []any{int64(0), int64(0), int64(1)}, []any{int64(0), int64(0), int64(2)}, []any{int64(0), int64(1), int64(0)}, []any{int64(0), int64(1), int64(1)}, []any{int64(0), int64(1), int64(2)}, []any{int64(0), int64(2), int64(0)}, []any{int64(0), int64(2), int64(1)}, []any{int64(0), int64(2), int64(2)}, []any{int64(1), int64(0), int64(0)}, []any{int64(1), int64(0), int64(1)}, []any{int64(1), int64(0), int64(2)}, []any{int64(1), int64(1), int64(0)}, []any{int64(1), int64(1), int64(2)}, []any{int64(1), int64(2), int64(0)}, []any{int64(1), int64(2), int64(1)}, []any{int64(1), int64(2), int64(2)}, []any{int64(2), int64(0), int64(0)}, []any{int64(2), int64(0), int64(1)}, []any{int64(2), int64(0), int64(2)}, []any{int64(2), int64(1), int64(0)}, []any{int64(2), int64(1), int64(1)}, []any{int64(2), int64(1), int64(2)}, []any{int64(2), int64(2), int64(0)}, []any{int64(2), int64(2), int64(1)}, []any{int64(2), int64(2), int64(2)}}
			case "math.upgma_average_linkage_dendrogram_int":
				in["distances"] = []any{[]any{int64(0), int64(2), int64(6), int64(6)}, []any{int64(2), int64(0), int64(6), int64(6)}, []any{int64(6), int64(6), int64(0), int64(2)}, []any{int64(6), int64(6), int64(2), int64(0)}}
			case "math.neighbor_joining_distance_tree_int":
				in["distances"] = []any{[]any{int64(0), int64(2), int64(6), int64(6)}, []any{int64(2), int64(0), int64(6), int64(6)}, []any{int64(6), int64(6), int64(0), int64(2)}, []any{int64(6), int64(6), int64(2), int64(0)}}
			case "math.additive_tree_metric_four_point_audit_int":
				in["distances"] = []any{[]any{int64(0), int64(2), int64(6), int64(6)}, []any{int64(2), int64(0), int64(6), int64(6)}, []any{int64(6), int64(6), int64(0), int64(2)}, []any{int64(6), int64(6), int64(2), int64(0)}}
			case "metrics.dendrogram_cophenetic_distortion_int":
				in["tree"] = al.Inputs{"parents": []any{int64(-1), int64(0), int64(0), int64(1), int64(1), int64(2), int64(2)}, "labels": []any{int64(-1), int64(-1), int64(-1), int64(0), int64(1), int64(2), int64(3)}}
				in["heights"] = []any{int64(3), int64(1), int64(1), int64(0), int64(0), int64(0), int64(0)}
				in["distances"] = []any{[]any{int64(0), int64(2), int64(6), int64(6)}, []any{int64(2), int64(0), int64(6), int64(6)}, []any{int64(6), int64(6), int64(0), int64(2)}, []any{int64(6), int64(6), int64(2), int64(0)}}
			case "metrics.rooted_tree_cluster_distance_int":
				in["left"] = al.Inputs{"parents": []any{int64(-1), int64(0), int64(0), int64(1), int64(1), int64(2), int64(2)}, "labels": []any{int64(-1), int64(-1), int64(-1), int64(0), int64(1), int64(2), int64(3)}}
				in["right"] = al.Inputs{"parents": []any{int64(-1), int64(0), int64(0), int64(1), int64(1), int64(2), int64(2)}, "labels": []any{int64(-1), int64(-1), int64(-1), int64(0), int64(2), int64(1), int64(3)}}
			case "metrics.unrooted_tree_quartet_agreement_int":
				in["left"] = al.Inputs{"parents": []any{int64(-1), int64(0), int64(0), int64(1), int64(1), int64(2), int64(2)}, "labels": []any{int64(-1), int64(-1), int64(-1), int64(0), int64(1), int64(2), int64(3)}}
				in["right"] = al.Inputs{"parents": []any{int64(-1), int64(0), int64(0), int64(1), int64(1), int64(2), int64(2)}, "labels": []any{int64(-1), int64(-1), int64(-1), int64(0), int64(2), int64(1), int64(3)}}
			case "math.rooted_tree_majority_consensus_clusters_int":
				in["trees"] = []any{al.Inputs{"parents": []any{int64(-1), int64(0), int64(0), int64(1), int64(1), int64(2), int64(2)}, "labels": []any{int64(-1), int64(-1), int64(-1), int64(0), int64(1), int64(2), int64(3)}}, al.Inputs{"parents": []any{int64(-1), int64(0), int64(0), int64(1), int64(1), int64(2), int64(2)}, "labels": []any{int64(-1), int64(-1), int64(-1), int64(0), int64(2), int64(1), int64(3)}}, al.Inputs{"parents": []any{int64(-1), int64(0), int64(0), int64(1), int64(1), int64(2), int64(2)}, "labels": []any{int64(-1), int64(-1), int64(-1), int64(0), int64(1), int64(2), int64(3)}}}
			case "math.rooted_tree_optimal_state_support_int":
				in["tree"] = al.Inputs{"parents": []any{int64(-1), int64(0), int64(0), int64(1), int64(1), int64(2), int64(2)}, "labels": []any{int64(-1), int64(-1), int64(-1), int64(0), int64(1), int64(2), int64(3)}}
				in["leaf_states"] = []any{int64(0), int64(1), int64(1), int64(0)}
				in["transition_costs"] = []any{[]any{int64(0), int64(1)}, []any{int64(1), int64(0)}}
			case "text.ordered_labeled_tree_edit_distance_int":
				in["left"] = al.Inputs{"parents": []any{int64(-1), int64(0), int64(0)}, "labels": []any{int64(7), int64(1), int64(2)}}
				in["right"] = al.Inputs{"parents": []any{int64(-1), int64(0), int64(1), int64(0)}, "labels": []any{int64(7), int64(8), int64(1), int64(2)}}
			case "math.rooted_tree_maximum_agreement_leaf_subset_int":
				in["left"] = al.Inputs{"parents": []any{int64(-1), int64(0), int64(0), int64(1), int64(1), int64(2), int64(2)}, "labels": []any{int64(-1), int64(-1), int64(-1), int64(0), int64(1), int64(2), int64(3)}}
				in["right"] = al.Inputs{"parents": []any{int64(-1), int64(0), int64(0), int64(1), int64(1), int64(2), int64(2)}, "labels": []any{int64(-1), int64(-1), int64(-1), int64(0), int64(2), int64(1), int64(3)}}
			case "math.rooted_binary_tree_reconciliation_int":
				in["lineage"] = al.Inputs{"parents": []any{int64(-1), int64(0), int64(0), int64(1), int64(1), int64(2), int64(2)}, "labels": []any{int64(-1), int64(-1), int64(-1), int64(0), int64(1), int64(2), int64(3)}}
				in["reference"] = al.Inputs{"parents": []any{int64(-1), int64(0), int64(0), int64(1), int64(1), int64(2), int64(2)}, "labels": []any{int64(-1), int64(-1), int64(-1), int64(0), int64(2), int64(1), int64(3)}}
				in["leaf_mapping"] = []any{int64(0), int64(1), int64(2), int64(3)}
			case "math.standard_young_tableau_count_int":
				in["shape"] = []any{int64(3), int64(2)}
			case "math.semistandard_young_tableau_count_int":
				in["shape"] = []any{int64(3), int64(2)}
				in["alphabet"] = int64(3)
			case "math.robinson_schensted_permutation_tableaux_int":
				in["permutation"] = []any{int64(3), int64(0), int64(2), int64(1)}
			case "math.multiset_inversion_distribution_int":
				in["multiset"] = []any{int64(1), int64(2), int64(1), int64(3)}
			case "math.forbidden_board_rook_polynomial_int":
				in["board"] = []any{[]any{int64(1), int64(0), int64(1)}, []any{int64(1), int64(1), int64(0)}, []any{int64(0), int64(1), int64(1)}}
			case "math.generated_permutation_group_orbits_int":
				in["degree"] = int64(4)
				in["generators"] = []any{[]any{int64(1), int64(2), int64(3), int64(0)}}
			case "math.generated_permutation_group_cycle_index_int":
				in["degree"] = int64(4)
				in["generators"] = []any{[]any{int64(1), int64(2), int64(3), int64(0)}}
			case "math.fixed_content_coloring_orbits_int":
				in["degree"] = int64(4)
				in["generators"] = []any{[]any{int64(1), int64(2), int64(3), int64(0)}}
				in["counts"] = []any{int64(2), int64(2)}
			case "math.matroid_base_family_axiom_rank_int":
				in["ground_size"] = int64(4)
				in["bases"] = []any{[]any{int64(0), int64(2)}, []any{int64(0), int64(3)}, []any{int64(1), int64(2)}, []any{int64(1), int64(3)}}
			case "optimization.matroid_maximum_weight_basis_int":
				in["ground_size"] = int64(4)
				in["bases"] = []any{[]any{int64(0), int64(2)}, []any{int64(0), int64(3)}, []any{int64(1), int64(2)}, []any{int64(1), int64(3)}}
				in["weights"] = []any{int64(5), int64(5), int64(-1), int64(-2)}
			case "optimization.matroid_maximum_common_independent_set_int":
				in["ground_size"] = int64(4)
				in["left_bases"] = []any{[]any{int64(0), int64(2)}, []any{int64(0), int64(3)}, []any{int64(1), int64(2)}, []any{int64(1), int64(3)}}
				in["right_bases"] = []any{[]any{int64(0), int64(1)}, []any{int64(0), int64(3)}, []any{int64(1), int64(2)}, []any{int64(2), int64(3)}}
			case "encoding.canonical_prefix_codebook_int":
				in["lengths"] = []any{int64(1), int64(2), int64(3), int64(3)}
			case "encoding.canonical_prefix_encode_bytes":
				in["lengths"] = []any{int64(1), int64(2), int64(3), int64(3)}
				in["data_base64"] = "AwABAwIA"
			case "encoding.canonical_prefix_decode_bytes":
				in["lengths"] = []any{int64(1), int64(2), int64(3), int64(3)}
				in["stream"] = al.Inputs{"payload_base64": "6+A=", "bit_count": int64(13), "count": int64(6)}
			case "encoding.signed_rice_encode_int":
				in["values"] = []any{int64(0), int64(-1), int64(1), int64(-4), int64(5)}
				in["remainder_bits"] = int64(2)
			case "encoding.signed_rice_decode_int":
				in["stream"] = al.Inputs{"payload_base64": "lzmA", "bit_count": int64(18), "count": int64(5)}
				in["remainder_bits"] = int64(2)
			case "encoding.lz77_greedy_tokenize_bytes":
				in["data_base64"] = "YWJjYWJjYWJjYWJjYWJjZGFiY2FiYw=="
				in["window"] = int64(16)
				in["maximum_match"] = int64(12)
			case "encoding.lz77_reconstruct_tokens_bytes":
				in["tokens"] = []any{al.Inputs{"literal": int64(97)}, al.Inputs{"literal": int64(98)}, al.Inputs{"literal": int64(99)}, al.Inputs{"distance": int64(3), "length": int64(12)}, al.Inputs{"literal": int64(100)}, al.Inputs{"distance": int64(7), "length": int64(6)}}
				in["expected_size"] = int64(22)
			case "encoding.signed_delta2_encode_int":
				in["values"] = []any{int64(-9223372036854775808), int64(9223372036854775807), int64(-9223372036854775808), int64(-9223372036854775807), int64(0), int64(0)}
			case "encoding.signed_delta2_decode_int":
				in["stream"] = al.Inputs{"payload_base64": "n//////////1//////////6//////////92AAAAAAAAAACf/////////5P/////////9", "bit_count": int64(408), "count": int64(6)}
			case "encoding.byte_move_to_front_encode":
				in["data_base64"] = "/wD/AwMA"
			case "encoding.byte_move_to_front_decode":
				in["indices_base64"] = "/wEBBAAC"
			case "math.simplicial_betti_mod2_int":
				in["simplices"] = []any{[]any{int64(0)}, []any{int64(1)}, []any{int64(2)}, []any{int64(0), int64(1)}, []any{int64(0), int64(2)}, []any{int64(1), int64(2)}}
			case "math.simplicial_homology_cycle_basis_mod2_int":
				in["simplices"] = []any{[]any{int64(0)}, []any{int64(1)}, []any{int64(2)}, []any{int64(0), int64(1)}, []any{int64(0), int64(2)}, []any{int64(1), int64(2)}}
				in["dimension"] = int64(1)
			case "math.simplicial_persistence_intervals_mod2_int":
				in["filtration"] = []any{al.Inputs{"simplex": []any{int64(0)}, "time": int64(0)}, al.Inputs{"simplex": []any{int64(1)}, "time": int64(0)}, al.Inputs{"simplex": []any{int64(2)}, "time": int64(0)}, al.Inputs{"simplex": []any{int64(0), int64(1)}, "time": int64(1)}, al.Inputs{"simplex": []any{int64(0), int64(2)}, "time": int64(1)}, al.Inputs{"simplex": []any{int64(1), int64(2)}, "time": int64(1)}, al.Inputs{"simplex": []any{int64(0), int64(1), int64(2)}, "time": int64(2)}}
			case "math.simplicial_relative_betti_mod2_int":
				in["simplices"] = []any{[]any{int64(0)}, []any{int64(1)}, []any{int64(2)}, []any{int64(0), int64(1)}, []any{int64(0), int64(2)}, []any{int64(1), int64(2)}, []any{int64(0), int64(1), int64(2)}}
				in["subcomplex"] = []any{[]any{int64(0)}, []any{int64(1)}, []any{int64(2)}, []any{int64(0), int64(1)}, []any{int64(0), int64(2)}, []any{int64(1), int64(2)}}
			case "math.simplicial_inclusion_homology_rank_mod2_int":
				in["simplices"] = []any{[]any{int64(0)}, []any{int64(1)}, []any{int64(2)}, []any{int64(0), int64(1)}, []any{int64(0), int64(2)}, []any{int64(1), int64(2)}, []any{int64(0), int64(1), int64(2)}}
				in["subcomplex"] = []any{[]any{int64(0)}, []any{int64(1)}, []any{int64(2)}, []any{int64(0), int64(1)}, []any{int64(0), int64(2)}, []any{int64(1), int64(2)}}
				in["dimension"] = int64(1)
			case "math.vietoris_rips_metric_filtration_int":
				in["distances"] = []any{[]any{int64(0), int64(1), int64(2)}, []any{int64(1), int64(0), int64(1)}, []any{int64(2), int64(1), int64(0)}}
				in["threshold"] = int64(2)
				in["max_dimension"] = int64(2)
			case "math.finite_cover_nerve_simplices_int":
				in["sets"] = []any{[]any{int64(1), int64(2)}, []any{int64(2), int64(3)}, []any{int64(1), int64(3)}}
				in["max_dimension"] = int64(2)
			case "math.simplicial_elementary_collapse_trace_int":
				in["simplices"] = []any{[]any{int64(0)}, []any{int64(1)}, []any{int64(2)}, []any{int64(0), int64(1)}, []any{int64(0), int64(2)}, []any{int64(1), int64(2)}, []any{int64(0), int64(1), int64(2)}}
			case "math.simplicial_hodge_harmonic_basis_int":
				in["simplices"] = []any{[]any{int64(0)}, []any{int64(1)}, []any{int64(2)}, []any{int64(0), int64(1)}, []any{int64(0), int64(2)}, []any{int64(1), int64(2)}}
				in["dimension"] = int64(1)
			case "metrics.persistence_diagram_bottleneck_int":
				in["left"] = []any{al.Inputs{"birth": int64(0), "death": int64(4)}, al.Inputs{"birth": int64(1), "death": int64(3)}}
				in["right"] = []any{al.Inputs{"birth": int64(0), "death": int64(3)}}
			case "metrics.persistence_landscape_rank_integrals_int":
				in["diagram"] = []any{al.Inputs{"birth": int64(0), "death": int64(2)}, al.Inputs{"birth": int64(1), "death": int64(3)}}
				in["ranks"] = int64(2)
			case "graph.undirected_shortest_path_betweenness_int":
				in["node_count"] = int64(3)
				in["edges"] = []any{al.Inputs{"from": int64(0), "to": int64(1)}, al.Inputs{"from": int64(1), "to": int64(2)}}
			case "graph.undirected_harmonic_distance_profile_int":
				in["node_count"] = int64(3)
				in["edges"] = []any{al.Inputs{"from": int64(0), "to": int64(1)}, al.Inputs{"from": int64(1), "to": int64(2)}}
			case "graph.undirected_katz_centrality_exact_int":
				in["node_count"] = int64(3)
				in["edges"] = []any{al.Inputs{"from": int64(0), "to": int64(1)}, al.Inputs{"from": int64(1), "to": int64(2)}}
				in["alpha_numerator"] = int64(1)
				in["alpha_denominator"] = int64(4)
			case "graph.directed_pagerank_exact_int":
				in["node_count"] = int64(3)
				in["edges"] = []any{al.Inputs{"from": int64(0), "to": int64(1)}, al.Inputs{"from": int64(1), "to": int64(2)}}
				in["damping_numerator"] = int64(1)
				in["damping_denominator"] = int64(2)
			case "graph.undirected_partition_modularity_int":
				in["node_count"] = int64(4)
				in["edges"] = []any{al.Inputs{"from": int64(0), "to": int64(1)}, al.Inputs{"from": int64(2), "to": int64(3)}}
				in["labels"] = []any{int64(0), int64(0), int64(1), int64(1)}
			case "graph.undirected_greedy_modularity_merge_int":
				in["node_count"] = int64(4)
				in["edges"] = []any{al.Inputs{"from": int64(0), "to": int64(1)}, al.Inputs{"from": int64(2), "to": int64(3)}}
			case "graph.undirected_minimum_normalized_cut_int":
				in["node_count"] = int64(4)
				in["edges"] = []any{al.Inputs{"from": int64(0), "to": int64(1)}, al.Inputs{"from": int64(2), "to": int64(3)}}
			case "graph.undirected_edge_truss_numbers_int":
				in["node_count"] = int64(3)
				in["edges"] = []any{al.Inputs{"from": int64(0), "to": int64(1)}, al.Inputs{"from": int64(1), "to": int64(2)}, al.Inputs{"from": int64(2), "to": int64(0)}}
			case "graph.directed_induced_triad_census_int":
				in["node_count"] = int64(3)
				in["edges"] = []any{al.Inputs{"from": int64(0), "to": int64(1)}, al.Inputs{"from": int64(1), "to": int64(2)}, al.Inputs{"from": int64(2), "to": int64(0)}}
			case "graph.undirected_burt_constraint_int":
				in["node_count"] = int64(3)
				in["edges"] = []any{al.Inputs{"from": int64(0), "to": int64(1)}, al.Inputs{"from": int64(1), "to": int64(2)}, al.Inputs{"from": int64(2), "to": int64(0)}}
			case "graph.undirected_degree_assortativity_int":
				in["node_count"] = int64(3)
				in["edges"] = []any{al.Inputs{"from": int64(0), "to": int64(1)}, al.Inputs{"from": int64(1), "to": int64(2)}}
			case "signal.fir_stream_chunk_int":
				in["samples"] = []any{int64(1), int64(2), int64(3)}
				in["coefficients"] = []any{int64(1), int64(1)}
				in["scale"] = int64(2)
				in["input_history"] = []any{int64(0)}
			case "signal.iir_stream_chunk_exact_int":
				in["samples"] = []any{int64(2), int64(4), int64(2)}
				in["numerator"] = []any{int64(1)}
				in["denominator"] = []any{int64(2), int64(-1)}
				in["input_history"] = []any{}
				in["output_history"] = []any{"0"}
			case "signal.polyphase_rational_resample_int":
				in["samples"] = []any{int64(1), int64(2)}
				in["coefficients"] = []any{int64(1), int64(2), int64(1)}
				in["scale"] = int64(2)
				in["up"] = int64(2)
				in["down"] = int64(1)
				in["phase"] = int64(0)
			case "signal.reversible_multilevel_cdf53_lifting_int":
				in["values"] = []any{int64(1), int64(4), int64(2), int64(6), int64(3)}
				in["inverse"] = false
				in["levels"] = int64(2)
			case "signal.lagged_overlap_correlation_squared_int":
				in["left"] = []any{int64(1), int64(2), int64(3)}
				in["right"] = []any{int64(2), int64(4), int64(6)}
				in["max_lag"] = int64(1)
			case "signal.fir_magnitude_squared_cosine_int":
				in["coefficients"] = []any{int64(1), int64(1)}
				in["scale"] = int64(1)
				in["cosine_numerator"] = int64(0)
				in["cosine_denominator"] = int64(1)
			case "signal.fir_group_delay_cosine_int":
				in["coefficients"] = []any{int64(1), int64(1)}
				in["cosine_numerator"] = int64(0)
				in["cosine_denominator"] = int64(1)
			case "signal.wiener_hopf_finite_filter_int":
				in["autocorrelation"] = []any{int64(4), int64(1)}
				in["crosscorrelation"] = []any{int64(2), int64(1)}
				in["target_variance"] = int64(3)
			case "signal.finite_convolution_deconvolution_int":
				in["observed"] = []any{int64(1), int64(3), int64(2)}
				in["kernel"] = []any{int64(1), int64(1)}
			case "signal.forward_backward_fir_reflection_int":
				in["samples"] = []any{int64(1), int64(2), int64(3)}
				in["coefficients"] = []any{int64(1), int64(1)}
				in["scale"] = int64(2)
			case "signal.error_feedback_scalar_quantization_int":
				in["samples"] = []any{int64(1), int64(1), int64(1), int64(-1)}
				in["step"] = int64(2)
				in["minimum"] = int64(-4)
				in["maximum"] = int64(4)
				in["initial_error"] = int64(0)
			case "probability.factor_variable_elimination_int":
				in["domains"] = []any{int64(2), int64(2)}
				in["factors"] = []any{al.Inputs{"scope": []any{int64(0), int64(1)}, "weights": []any{int64(1), int64(2), int64(3), int64(4)}}}
				in["evidence"] = []any{}
				in["eliminate"] = []any{int64(1)}
			case "probability.factor_min_fill_schedule_int":
				in["domains"] = []any{int64(2), int64(2), int64(2)}
				in["scopes"] = []any{[]any{int64(0), int64(1)}, []any{int64(1), int64(2)}}
			case "probability.factor_top_k_map_int":
				in["domains"] = []any{int64(2), int64(2)}
				in["factors"] = []any{al.Inputs{"scope": []any{int64(0), int64(1)}, "weights": []any{int64(1), int64(2), int64(3), int64(4)}}}
				in["evidence"] = []any{}
				in["count"] = int64(2)
			case "probability.factor_tree_sum_product_int":
				in["domains"] = []any{int64(2), int64(2)}
				in["factors"] = []any{al.Inputs{"scope": []any{int64(0), int64(1)}, "weights": []any{int64(1), int64(2), int64(3), int64(4)}}}
				in["evidence"] = []any{}
			case "probability.factor_loopy_belief_rounds_int":
				in["domains"] = []any{int64(2), int64(2)}
				in["factors"] = []any{al.Inputs{"scope": []any{int64(0), int64(1)}, "weights": []any{int64(1), int64(2), int64(3), int64(4)}}, al.Inputs{"scope": []any{int64(0), int64(1)}, "weights": []any{int64(2), int64(1), int64(1), int64(2)}}}
				in["evidence"] = []any{}
				in["rounds"] = int64(2)
			case "probability.factor_partition_cell_gradient_int":
				in["domains"] = []any{int64(2), int64(2)}
				in["factors"] = []any{al.Inputs{"scope": []any{int64(0), int64(1)}, "weights": []any{int64(1), int64(2), int64(3), int64(4)}}}
				in["evidence"] = []any{}
			case "probability.independent_bernoulli_weighted_cnf_int":
				in["true_weights"] = []any{int64(1), int64(1)}
				in["scale"] = int64(2)
				in["clauses"] = []any{[]any{int64(1), int64(2)}}
			case "probability.categorical_mixture_em_step_int":
				in["counts"] = []any{int64(2), int64(2)}
				in["component_weights"] = []any{int64(1), int64(1)}
				in["category_weights"] = []any{[]any{int64(3), int64(1)}, []any{int64(1), int64(3)}}
			case "probability.dempster_shafer_combine_int":
				in["frame_size"] = int64(2)
				in["left"] = []any{al.Inputs{"mask": int64(1), "weight": int64(1)}, al.Inputs{"mask": int64(3), "weight": int64(1)}}
				in["right"] = []any{al.Inputs{"mask": int64(2), "weight": int64(1)}, al.Inputs{"mask": int64(3), "weight": int64(1)}}
				in["queries"] = []any{int64(1), int64(2), int64(3)}
			case "probability.maximal_categorical_coupling_int":
				in["left"] = []any{int64(3), int64(1)}
				in["right"] = []any{int64(1), int64(3)}
			case "probability.independent_interval_prior_posterior_bounds_int":
				in["intervals"] = []any{al.Inputs{"lower": int64(1), "upper": int64(3)}}
				in["scale"] = int64(4)
				in["likelihood"] = []any{int64(2), int64(4)}
				in["event"] = []any{false, true}
			case "math.matrix_pivoted_plu_int":
				in["matrix"] = []any{[]any{int64(0), int64(2)}, []any{int64(1), int64(3)}}
			case "math.matrix_minimal_polynomial_int":
				in["matrix"] = []any{[]any{int64(1), int64(1)}, []any{int64(0), int64(1)}}
			case "math.matrix_integer_spectrum_jordan_blocks_int":
				in["matrix"] = []any{[]any{int64(1), int64(1), int64(0)}, []any{int64(0), int64(1), int64(0)}, []any{int64(0), int64(0), int64(2)}}
				in["eigenvalues"] = []any{int64(2), int64(1)}
			case "math.matrix_drazin_inverse_int":
				in["matrix"] = []any{[]any{int64(0), int64(1)}, []any{int64(0), int64(2)}}
			case "math.matrix_distinct_spectrum_projectors_int":
				in["matrix"] = []any{[]any{int64(1), int64(2)}, []any{int64(0), int64(3)}}
				in["eigenvalues"] = []any{int64(3), int64(1)}
			case "math.conjugate_gradient_exact_trace_int":
				in["matrix"] = []any{[]any{int64(4), int64(1)}, []any{int64(1), int64(3)}}
				in["rhs"] = []any{int64(1), int64(2)}
				in["initial"] = []any{int64(0), int64(0)}
				in["iterations"] = int64(2)
			case "math.sequential_sor_exact_trace_int":
				in["matrix"] = []any{[]any{int64(4), int64(1)}, []any{int64(1), int64(3)}}
				in["rhs"] = []any{int64(1), int64(2)}
				in["initial"] = []any{int64(0), int64(0)}
				in["iterations"] = int64(2)
				in["omega_numerator"] = int64(1)
				in["omega_denominator"] = int64(1)
			case "math.symmetric_lanczos_rational_basis_int":
				in["matrix"] = []any{[]any{int64(4), int64(1)}, []any{int64(1), int64(3)}}
				in["seed"] = []any{int64(1), int64(0)}
				in["iterations"] = int64(2)
			case "math.symmetric_gershgorin_interval_components_int":
				in["matrix"] = []any{[]any{int64(1), int64(1), int64(0)}, []any{int64(1), int64(3), int64(0)}, []any{int64(0), int64(0), int64(10)}}
			case "math.nilpotent_matrix_exponential_int":
				in["matrix"] = []any{[]any{int64(0), int64(1), int64(0)}, []any{int64(0), int64(0), int64(1)}, []any{int64(0), int64(0), int64(0)}}
			case "math.matrix_leading_block_schur_complement_int":
				in["matrix"] = []any{[]any{int64(2), int64(1)}, []any{int64(3), int64(4)}}
				in["split"] = int64(1)
			case "design.product_weight_fixed_size_inclusion_int":
				in["weights"] = []any{int64(1), int64(2), int64(3)}
				in["count"] = int64(2)
			case "design.systematic_pps_inclusion_int":
				in["sizes"] = []any{int64(1), int64(1), int64(2)}
				in["count"] = int64(2)
			case "design.two_stage_srs_total_int":
				in["population"] = []any{[]any{int64(1), int64(3)}, []any{int64(4), int64(6)}}
				in["draws"] = []any{[]any{int64(0), int64(0)}}
				in["units_per_cluster"] = int64(1)
			case "metrics.hansen_hurwitz_total_int":
				in["values"] = []any{int64(2), int64(6)}
				in["weights"] = []any{int64(1), int64(3)}
				in["draws"] = []any{int64(0), int64(1), int64(1)}
			case "metrics.srs_difference_total_int":
				in["sample"] = []any{al.Inputs{"y": int64(3), "x": int64(1)}, al.Inputs{"y": int64(7), "x": int64(3)}}
				in["population_size"] = int64(4)
				in["auxiliary_total"] = int64(10)
				in["coefficient_numerator"] = int64(2)
				in["coefficient_denominator"] = int64(1)
			case "design.linear_chi_square_calibration_int":
				in["features"] = []any{[]any{int64(1), int64(0)}, []any{int64(1), int64(1)}, []any{int64(1), int64(2)}}
				in["base_weights"] = []any{int64(1), int64(1), int64(1)}
				in["target"] = []any{int64(6), int64(6)}
				in["allow_negative"] = false
			case "metrics.binary_randomized_response_prevalence_int":
				in["positive_count"] = int64(7)
				in["sample_count"] = int64(10)
				in["yes_if_true"] = int64(8)
				in["yes_if_false"] = int64(2)
				in["scale"] = int64(10)
				in["true_prevalence"] = int64(5)
			case "design.a_optimal_subset_int":
				in["candidates"] = []any{[]any{int64(1), int64(0)}, []any{int64(1), int64(1)}, []any{int64(1), int64(2)}}
				in["count"] = int64(2)
			case "design.c_optimal_subset_int":
				in["candidates"] = []any{[]any{int64(1), int64(0)}, []any{int64(1), int64(1)}, []any{int64(1), int64(2)}}
				in["count"] = int64(2)
				in["contrast"] = []any{int64(0), int64(1)}
			case "design.latin_hypercube_centered_discrepancy_int":
				in["ranks"] = []any{[]any{int64(0)}, []any{int64(1)}}
			case "design.orthogonal_array_strength_audit_int":
				in["runs"] = []any{[]any{int64(0), int64(0)}, []any{int64(0), int64(1)}, []any{int64(1), int64(0)}, []any{int64(1), int64(1)}}
				in["levels"] = int64(2)
				in["strength"] = int64(2)
			case "metrics.sharp_interval_sample_variance_bounds_int":
				in["intervals"] = []any{al.Inputs{"lower": int64(0), "upper": int64(1)}, al.Inputs{"lower": int64(2), "upper": int64(3)}}
			case "metrics.sharp_interval_sample_covariance_bounds_int", "metrics.finite_interval_kendall_tau_a_bounds_int":
				in["pairs"] = []any{al.Inputs{"x_lower": int64(0), "x_upper": int64(1), "y_lower": int64(0), "y_upper": int64(1)}, al.Inputs{"x_lower": int64(2), "x_upper": int64(3), "y_lower": int64(1), "y_upper": int64(2)}}
			case "metrics.explicit_group_median_of_means_int":
				in["groups"] = []any{[]any{int64(0), int64(1)}, []any{int64(2), int64(3)}}
			case "metrics.unscaled_robust_pair_distance_scales_int":
				in["samples"] = []any{int64(0), int64(1), int64(3)}
			case "metrics.minimum_covariance_determinant_subset_int":
				in["points"], in["keep"] = []any{[]any{int64(0)}, []any{int64(1)}, []any{int64(3)}}, int64(2)
			case "metrics.least_trimmed_squares_line_int", "metrics.affine_quantile_regression_exact_int", "metrics.minimax_absolute_residual_line_int", "metrics.observed_pair_consensus_line_int":
				in["pairs"] = []any{al.Inputs{"x": int64(0), "y": int64(0)}, al.Inputs{"x": int64(1), "y": int64(1)}, al.Inputs{"x": int64(2), "y": int64(0)}}
				switch spec.Name {
				case "metrics.least_trimmed_squares_line_int":
					in["keep"] = int64(2)
				case "metrics.affine_quantile_regression_exact_int":
					in["tau_numerator"], in["tau_denominator"] = int64(1), int64(2)
				case "metrics.observed_pair_consensus_line_int":
					in["tolerance"] = int64(1)
				}
			case "metrics.delete_k_sample_variance_envelope_int":
				in["samples"], in["delete_count"] = []any{int64(0), int64(1), int64(3)}, int64(1)
			case "mining.formal_concept_lattice_int", "mining.canonical_pseudo_intent_basis_int":
				in["attribute_count"], in["objects"] = int64(2), []any{[]any{int64(0)}, []any{int64(0), int64(1)}}
			case "mining.frequent_gapped_subsequences_int", "mining.minimal_absent_token_words_int", "mining.maximal_equal_support_contiguous_motifs_int":
				in["alphabet_size"], in["sequences"], in["maximum_length"] = int64(2), []any{[]any{int64(0), int64(1)}, []any{int64(0), int64(1)}}, int64(2)
				if spec.Name != "mining.minimal_absent_token_words_int" {
					in["minimum_support"] = int64(2)
				}
				if spec.Name == "mining.frequent_gapped_subsequences_int" {
					in["maximum_gap"] = int64(1)
				}
			case "mining.categorical_subgroup_wracc_int":
				in["rows"], in["minimum_support"], in["maximum_terms"], in["limit"] = []any{al.Inputs{"features": []any{int64(0)}, "positive": true}, al.Inputs{"features": []any{int64(1)}, "positive": false}}, int64(1), int64(1), int64(2)
			case "mining.minimal_empirical_distinguishing_sets_int":
				in["query"], in["contrast"] = []any{int64(0)}, []any{[]any{int64(1)}}
			case "mining.dbscan_core_border_components_int":
				in["points"], in["radius_squared"], in["minimum_points"] = []any{[]any{int64(0)}, []any{int64(1)}}, int64(1), int64(2)
			case "mining.local_outlier_factor_squared_dissimilarity_int":
				in["points"], in["k"] = []any{[]any{int64(0)}, []any{int64(1)}}, int64(1)
			case "mining.induced_undirected_four_graphlet_census_int":
				in["node_count"], in["edges"] = int64(4), []any{al.Inputs{"from": int64(0), "to": int64(1)}}
			case "mining.planar_closed_halfspace_depth_int":
				in["points"], in["queries"] = []any{[]any{int64(0), int64(0)}, []any{int64(1), int64(1)}}, []any{[]any{int64(0), int64(0)}}
			case "science.galton_watson_population_pmf_int":
				in["initial"], in["offspring_weights"], in["generations"] = int64(1), []any{int64(1), int64(1)}, int64(2)
			case "science.neutral_wright_fisher_mutation_pmf_int":
				in["population"], in["initial_count"], in["mutation_forward"], in["mutation_backward"], in["scale"], in["generations"] = int64(2), int64(1), int64(0), int64(0), int64(1), int64(2)
			case "science.leslie_age_projection_int":
				in["initial"], in["fecundity"], in["survival"], in["scale"], in["terminal_retains"], in["steps"] = []any{int64(1), int64(1)}, []any{int64(0), int64(1)}, []any{int64(1), int64(0)}, int64(1), false, int64(1)
			case "science.density_consumer_resource_steps_int":
				in["resource"], in["consumer"], in["capacity"], in["steps"] = int64(4), int64(1), int64(8), int64(1)
				for _, key := range []string{"growth", "encounter", "conversion", "mortality"} {
					in[key] = al.Inputs{"numerator": int64(0), "denominator": int64(1)}
				}
			case "science.sir_mass_conserving_steps_int":
				in["susceptible"], in["infectious"], in["removed"], in["steps"] = int64(3), int64(1), int64(0), int64(1)
				in["contact"], in["removal"] = al.Inputs{"numerator": int64(1), "denominator": int64(2)}, al.Inputs{"numerator": int64(1), "denominator": int64(2)}
			case "science.conservative_graph_diffusion_steps_int":
				in["initial"], in["capacities"], in["scale"], in["steps"] = []any{int64(1), int64(0)}, []any{int64(1), int64(1)}, int64(1), int64(1)
				in["edges"] = []any{al.Inputs{"from": int64(0), "to": int64(1), "conductance": int64(1)}}
			case "science.crank_nicolson_heat_steps_int":
				in["initial"], in["ratio"], in["steps"] = []any{int64(0), int64(1), int64(0)}, al.Inputs{"numerator": int64(1), "denominator": int64(2)}, int64(1)
			case "science.periodic_upwind_transport_steps_int":
				in["initial"], in["courant"], in["steps"] = []any{int64(1), int64(0)}, al.Inputs{"numerator": int64(1), "denominator": int64(2)}, int64(1)
			case "science.audit_stoichiometric_extent_replay_int":
				in["initial"], in["changes"], in["conservation_vectors"], in["events"] = []any{int64(1), int64(0)}, []any{[]any{int64(-1), int64(1)}}, []any{[]any{int64(1), int64(1)}}, []any{al.Inputs{"reaction": int64(0), "extent": int64(1)}}
			case "science.elementary_cellular_ring_steps_int":
				in["initial"], in["rule"], in["steps"] = []any{int64(1), int64(0)}, int64(170), int64(2)
			case "science.harmonic_verlet_steps_int":
				in["position"], in["momentum"], in["stiffness"], in["step_size"], in["steps"] = int64(1), int64(0), al.Inputs{"numerator": int64(1), "denominator": int64(1)}, al.Inputs{"numerator": int64(1), "denominator": int64(1)}, int64(1)
			case "metrics.dominated_hypervolume_contributions_int":
				in["points"], in["reference_point"] = []any{[]any{int64(0), int64(1)}}, []any{int64(2), int64(2)}
			case "metrics.directed_additive_epsilon_indicator_int", "metrics.inverted_generational_distance_squared_int":
				in["approximation"], in["reference"] = []any{[]any{int64(1), int64(0)}}, []any{[]any{int64(0), int64(0)}}
			case "metrics.empirical_attainment_query_int":
				in["runs"], in["queries"] = []any{[]any{[]any{int64(0), int64(1)}}, []any{}}, []any{[]any{int64(1), int64(1)}}
			case "decision.weighted_chebyshev_compromise_int", "decision.topsis_vector_normalized_int", "decision.promethee_linear_net_flows_int", "decision.electre_concordance_veto_int":
				in["costs"], in["weights"] = []any{[]any{int64(0), int64(1)}, []any{int64(1), int64(0)}}, []any{int64(1), int64(1)}
				switch spec.Name {
				case "decision.weighted_chebyshev_compromise_int":
					in["ideal"] = []any{int64(0), int64(0)}
				case "decision.promethee_linear_net_flows_int":
					in["indifference"], in["preference"] = []any{int64(0), int64(0)}, []any{int64(1), int64(1)}
				case "decision.electre_concordance_veto_int":
					in["veto"], in["concordance_numerator"], in["concordance_denominator"] = []any{int64(1), int64(1)}, int64(1), int64(2)
				}
			case "decision.finite_weight_grid_winner_robustness_int":
				in["costs"], in["units"] = []any{[]any{int64(0), int64(1)}, []any{int64(1), int64(0)}}, int64(2)
			case "decision.expected_value_sample_information_int":
				in["payoffs"], in["prior_weights"], in["signal_weights"], in["scale"], in["information_cost"] = []any{[]any{int64(1), int64(0)}, []any{int64(0), int64(1)}}, []any{int64(1), int64(1)}, []any{[]any{int64(1), int64(0)}, []any{int64(0), int64(1)}}, int64(1), int64(0)
			case "metrics.dolan_more_performance_profiles_int":
				in["costs"], in["thresholds"] = []any{[]any{int64(1), int64(2)}, []any{nil, int64(1)}}, []any{al.Inputs{"numerator": int64(1), "denominator": int64(1)}}
			case "finance.boundary_time_weighted_return_int":
				in["periods"] = []any{al.Inputs{"begin": int64(100), "end": int64(110), "flow": int64(0)}}
			case "finance.modified_dietz_return_int":
				in["initial"], in["final"], in["horizon"], in["flows"] = int64(100), int64(110), int64(2), []any{}
			case "finance.brinson_fachler_attribution_int":
				in["scale"], in["rows"] = int64(10), []any{al.Inputs{"portfolio_weight": int64(10), "benchmark_weight": int64(10), "portfolio_return": int64(1), "benchmark_return": int64(2)}}
			case "finance.portfolio_variance_contributions_int", "finance.minimum_variance_weight_grid_int":
				in["returns"] = []any{[]any{int64(0), int64(2)}, []any{int64(2), int64(0)}}
				if spec.Name == "finance.portfolio_variance_contributions_int" {
					in["weights"], in["scale"] = []any{int64(1), int64(1)}, int64(2)
				} else {
					in["units"], in["minimum_mean"] = int64(2), int64(1)
				}
			case "finance.scenario_shortfall_contributions_int":
				in["losses"], in["weights"], in["tail_numerator"], in["tail_denominator"] = []any{[]any{int64(1), int64(2)}}, []any{int64(1)}, int64(1), int64(2)
			case "finance.active_tracking_risk_int":
				in["portfolio"], in["benchmark"] = []any{int64(1), int64(3)}, []any{int64(0), int64(1)}
			case "finance.target_partial_moments_int":
				in["samples"], in["target"] = []any{int64(-1), int64(1)}, int64(0)
			case "finance.periodic_cashflow_duration_convexity_int":
				in["cashflows"], in["yield_numerator"], in["yield_denominator"] = []any{al.Inputs{"tick": int64(1), "amount": int64(100)}}, int64(1), int64(10)
			case "finance.saved_execution_shortfall_int":
				in["side"], in["planned_quantity"], in["decision_price"], in["final_price"], in["fills"] = "buy", int64(1), int64(1), int64(2), []any{}
			case "finance.hypothetical_drift_turnover_int":
				in["weights"], in["gross_returns"], in["target_weights"], in["scale"], in["cost_numerator"], in["cost_denominator"] = []any{int64(1), int64(1)}, []any{int64(1), int64(2)}, []any{int64(1), int64(1)}, int64(2), int64(1), int64(100)
			case "ml.deterministic_lloyd_kmeans_int", "ml.exact_kmedoids_squared_int":
				in["points"] = []any{[]any{int64(0)}, []any{int64(1)}, []any{int64(4)}}
				if spec.Name == "ml.deterministic_lloyd_kmeans_int" {
					in["seeds"], in["iterations"] = []any{int64(0), int64(2)}, int64(3)
				} else {
					in["k"] = int64(2)
				}
			case "metrics.calinski_harabasz_cluster_scatter_int", "metrics.dunn_cluster_index_squared_int", "metrics.squared_dissimilarity_silhouette_int":
				in["points"], in["labels"] = []any{[]any{int64(0)}, []any{int64(1)}, []any{int64(4)}}, []any{int64(0), int64(0), int64(1)}
			case "metrics.bcubed_partition_agreement_int":
				in["rows"] = []any{al.Inputs{"reference": int64(0), "predicted": int64(0)}}
			case "ml.optimal_weighted_gini_stump_int":
				in["rows"] = []any{al.Inputs{"features": []any{int64(0)}, "label": int64(0), "weight": int64(1)}, al.Inputs{"features": []any{int64(1)}, "label": int64(1), "weight": int64(1)}}
			case "ml.bernoulli_naive_bayes_fit_predict_int":
				in["training"], in["queries"], in["pseudocount"] = []any{al.Inputs{"features": []any{int64(0)}, "label": int64(0)}, al.Inputs{"features": []any{int64(1)}, "label": int64(1)}}, []any{[]any{int64(0)}}, int64(1)
			case "ml.equal_prior_linear_discriminant_int":
				in["training"], in["queries"] = []any{al.Inputs{"features": []any{int64(0)}, "label": int64(0)}, al.Inputs{"features": []any{int64(1)}, "label": int64(0)}, al.Inputs{"features": []any{int64(4)}, "label": int64(1)}, al.Inputs{"features": []any{int64(5)}, "label": int64(1)}}, []any{[]any{int64(0)}}
			case "metrics.split_conformal_multiclass_set_int":
				in["calibration"], in["probabilities"], in["scale"], in["alpha_numerator"], in["alpha_denominator"] = []any{al.Inputs{"probabilities": []any{int64(1), int64(1)}, "actual": int64(0)}}, []any{int64(1), int64(1)}, int64(2), int64(1), int64(2)
			case "metrics.exact_linear_permutation_feature_importance_int":
				in["rows"], in["coefficients"], in["intercept"], in["features"] = []any{al.Inputs{"features": []any{int64(0)}, "target": int64(0)}, al.Inputs{"features": []any{int64(1)}, "target": int64(1)}}, []any{int64(1)}, int64(0), []any{int64(0)}
			case "metrics.banded_dynamic_time_warp_int", "metrics.banded_discrete_frechet_int":
				in["left"], in["right"], in["radius"] = []any{int64(0), int64(1)}, []any{int64(0), int64(2)}, int64(1)
			case "metrics.recurrence_quantification_int":
				in["samples"], in["tolerance"], in["theiler"], in["minimum_run"] = []any{int64(0), int64(0), int64(1)}, int64(0), int64(0), int64(2)
			case "metrics.overlapping_variance_ratio_profile_int":
				in["increments"], in["lags"] = []any{int64(0), int64(1), int64(2)}, []any{int64(2)}
			case "metrics.classical_additive_seasonal_decomposition_int":
				in["samples"], in["period"] = []any{int64(0), int64(1), int64(0), int64(1), int64(0), int64(1)}, int64(2)
			case "metrics.optimal_piecewise_constant_sse_int":
				in["samples"], in["segments"], in["minimum_size"] = []any{int64(0), int64(1)}, int64(1), int64(1)
			case "metrics.conditional_autoregression_ols_int":
				in["samples"], in["order"] = []any{int64(0), int64(1), int64(3), int64(7)}, int64(1)
			case "math.audit_ar_strict_schur_stability_int":
				in["coefficients"], in["denominator"] = []any{int64(1)}, int64(2)
			case "metrics.scalar_kalman_rts_smoothing_int":
				in["samples"], in["initial_mean"] = []any{int64(1), int64(2)}, int64(0)
				for _, key := range []string{"transition", "process_variance", "observation_variance", "initial_variance"} {
					in[key] = al.Inputs{"numerator": int64(1), "denominator": int64(1)}
				}
			case "metrics.hodrick_prescott_decomposition_int":
				in["samples"], in["lambda"] = []any{int64(0), int64(1), int64(0)}, al.Inputs{"numerator": int64(1), "denominator": int64(1)}
			case "metrics.detrended_fluctuation_squared_profile_int":
				in["samples"], in["scales"] = []any{int64(0), int64(1), int64(0), int64(1), int64(0), int64(1)}, []any{int64(3)}
			case "metrics.left_truncated_product_limit_int":
				in["observations"] = []any{al.Inputs{"entry": int64(0), "exit": int64(1), "event": true}}
			case "metrics.recurrent_event_mean_cumulative_int":
				in["subjects"] = []any{al.Inputs{"end": int64(1), "events": []any{int64(1)}}}
			case "metrics.multistate_aalen_johansen_int":
				in["state_count"], in["histories"] = int64(2), []any{al.Inputs{"start_state": int64(0), "end": int64(1), "transitions": []any{al.Inputs{"tick": int64(1), "to": int64(1)}}}}
			case "metrics.grouped_actuarial_life_table_int":
				in["initial"], in["intervals"] = int64(2), []any{al.Inputs{"end": int64(1), "events": int64(1), "censored": int64(1)}}
			case "metrics.laplace_repair_event_trend_int":
				in["ticks"], in["horizon"] = []any{int64(1)}, int64(2)
			case "probability.discrete_renewal_count_pmf_int", "optimization.minimum_age_replacement_cost_rate_int":
				in["lifetimes"] = []any{al.Inputs{"duration": int64(1), "weight": int64(1)}}
				if spec.Name == "probability.discrete_renewal_count_pmf_int" {
					in["horizon"] = int64(2)
				} else {
					in["ages"], in["preventive_cost"], in["failure_cost"] = []any{int64(1)}, int64(1), int64(2)
				}
			case "probability.common_cause_network_reliability_int":
				in["node_count"], in["source"], in["target"], in["scale"] = int64(2), int64(0), int64(1), int64(2)
				in["edges"], in["common_causes"] = []any{al.Inputs{"from": int64(0), "to": int64(1), "up_weight": int64(1)}}, []any{}
			case "metrics.local_moran_contributions_int", "metrics.geary_spatial_autocorrelation_int":
				in["values"], in["edges"] = []any{int64(0), int64(1)}, []any{al.Inputs{"from": int64(0), "to": int64(1), "weight": int64(1)}}
			case "metrics.spatial_binary_join_counts_int":
				in["labels"], in["edges"] = []any{int64(0), int64(1)}, []any{al.Inputs{"from": int64(0), "to": int64(1), "weight": int64(1)}}
			case "metrics.rectangular_quadrat_dispersion_int", "metrics.ripley_translation_k_int":
				in["points"] = []any{al.Inputs{"x": int64(0), "y": int64(0)}, al.Inputs{"x": int64(1), "y": int64(0)}}
				in["rectangle"] = al.Inputs{"xmin": int64(0), "ymin": int64(0), "xmax": int64(4), "ymax": int64(4)}
				if spec.Name == "metrics.rectangular_quadrat_dispersion_int" {
					in["columns"], in["rows"] = int64(2), int64(2)
				} else {
					in["upper_squared"] = []any{int64(1)}
				}
			case "metrics.planar_inverse_square_interpolation_int":
				in["stations"], in["queries"] = []any{al.Inputs{"x": int64(0), "y": int64(0), "value": int64(1)}}, []any{al.Inputs{"x": int64(1), "y": int64(0)}}
			case "metrics.mantel_label_permutation_exact_int":
				in["left"], in["right"] = []any{[]any{int64(0), int64(1), int64(2)}, []any{int64(1), int64(0), int64(3)}, []any{int64(2), int64(3), int64(0)}}, []any{[]any{int64(0), int64(3), int64(2)}, []any{int64(3), int64(0), int64(1)}, []any{int64(2), int64(1), int64(0)}}
			case "metrics.directional_spatial_semivariogram_int":
				in["points"] = []any{al.Inputs{"x": int64(0), "y": int64(0), "value": int64(0)}, al.Inputs{"x": int64(1), "y": int64(0), "value": int64(1)}}
				in["upper_squared"], in["direction"], in["tan_numerator"], in["tan_denominator"] = []any{int64(1)}, al.Inputs{"x": int64(1), "y": int64(0)}, int64(0), int64(1)
			case "causal.audit_d_separation":
				in["node_count"], in["arcs"], in["left"], in["right"], in["conditioned"] = int64(3), []any{}, []any{int64(0)}, []any{int64(1)}, []any{}
			case "causal.enumerate_minimal_backdoor_sets":
				in["node_count"], in["arcs"], in["exposure"], in["outcome"], in["candidates"] = int64(3), []any{}, int64(0), int64(1), []any{int64(2)}
			case "causal.audit_frontdoor_criterion":
				in["node_count"], in["arcs"], in["exposure"], in["outcome"], in["mediators"] = int64(3), []any{}, int64(0), int64(2), []any{int64(1)}
			case "causal.audit_dag_markov_equivalence":
				in["node_count"], in["arcs"], in["other_arcs"] = int64(2), []any{}, []any{}
			case "causal.audit_graphical_instrument_criterion":
				in["node_count"], in["arcs"], in["exposure"], in["outcome"], in["instrument"], in["conditioned"] = int64(3), []any{}, int64(1), int64(2), int64(0), []any{}
			case "probability.binary_bayesian_dag_query_int", "causal.binary_scm_counterfactual_int":
				in["node_count"], in["arcs"], in["scale"], in["evidence"], in["query"], in["intervention"] = int64(2), []any{}, int64(2), []any{}, []any{al.Inputs{"node": int64(0), "value": int64(1)}}, []any{}
				if spec.Name == "probability.binary_bayesian_dag_query_int" {
					in["tables"] = []any{[]any{int64(1)}, []any{int64(1)}}
				} else {
					in["mechanisms"], in["noise_weights"] = []any{[]any{int64(0), int64(1)}, []any{int64(0), int64(1)}}, []any{int64(1), int64(1)}
				}
			case "metrics.audit_empirical_conditional_independence_int":
				in["cells"] = []any{al.Inputs{"stratum": int64(0), "x": int64(0), "y": int64(0), "count": int64(1)}}
			case "metrics.crossed_gauge_random_effects_int", "metrics.nested_gauge_random_effects_int":
				in["measurements"] = []any{[]any{[]any{int64(1), int64(2)}, []any{int64(2), int64(3)}}, []any{[]any{int64(3), int64(4)}, []any{int64(4), int64(5)}}}
			case "metrics.linear_covariance_uncertainty_int":
				in["coefficients"], in["covariance"] = []any{int64(2)}, []any{[]any{int64(1)}}
			case "metrics.guarded_tolerance_decisions_int":
				in["rows"], in["lower"], in["upper"] = []any{al.Inputs{"value": int64(1), "uncertainty": int64(0)}}, int64(0), int64(2)
			case "metrics.process_capability_squared_int":
				in["samples"], in["lower"], in["upper"] = []any{int64(0), int64(1)}, int64(0), int64(2)
			case "metrics.mandel_interlaboratory_diagnostics_int", "metrics.cochran_variance_concentration_int":
				in["groups"] = []any{[]any{int64(1), int64(2)}, []any{int64(2), int64(3)}}
			case "metrics.deming_fit_algebraic_int":
				in["pairs"] = []any{al.Inputs{"x": int64(0), "y": int64(1)}, al.Inputs{"x": int64(1), "y": int64(2)}}
			case "schema.enumerate_candidate_keys_fd", "schema.audit_normal_forms_fd", "schema.decompose_bcnf_fd", "schema.synthesize_3nf_fd":
				in["fields"], in["rules"] = []any{"x"}, []any{}
			case "schema.project_fd_minimal_determinants":
				in["fields"], in["rules"], in["selected"] = []any{"x"}, []any{}, []any{"x"}
			case "schema.audit_lossless_fd_decomposition", "schema.audit_fd_dependency_preservation":
				in["fields"], in["rules"], in["components"] = []any{"x"}, []any{}, []any{[]any{"x"}}
			case "records.audit_multivalued_dependency":
				in["fields"], in["rows"], in["determinant"], in["dependent"] = []any{"x", "y"}, []any{}, []any{}, []any{"x"}
			case "records.audit_join_dependency":
				in["fields"], in["rows"], in["components"] = []any{"x"}, []any{}, []any{[]any{"x"}}
			case "records.compute_attribute_closure":
				in["fields"], in["rules"], in["seed"] = []any{"x"}, []any{}, []any{}
			case "records.minimize_functional_dependency_cover":
				in["fields"], in["rules"] = []any{"x"}, []any{}
			case "worksheet.encode_dbf_records":
				in["fields"] = []any{al.Inputs{"name": "x", "type": "C", "width": int64(2), "decimals": int64(0)}}
				in["records"] = []any{al.Inputs{"ordinal": int64(0), "deleted": false, "values": al.Inputs{"x": "A"}}}
				in["updated_date"] = "2026-01-01"
			case "worksheet.encode_sylk_cells":
				in["records"] = []any{al.Inputs{"row": int64(1), "column": int64(1), "value": "fixture"}}
			case "file.encode_rtf_plain":
				in["text"] = "fixture"
			case "file.encode_motorola_srec_segments":
				in["document"] = al.Inputs{"segments": []any{al.Inputs{"address": int64(0), "bytes": int64(1), "data_base64": "QQ=="}}, "entry_address": int64(0)}
			case "file.decode_sfnt_table_payloads":
				in["bytes_base64"] = "AAEAAAABABAAAAAAdGVzdEEAAAAAAAAcAAAAAUEAAAA="
			case "file.encode_sfnt_table_payloads":
				in["font"] = al.Inputs{"format": "truetype", "tables": []any{al.Inputs{"tag": "test", "data_base64": "QQ=="}}}
			case "math.planar_polygon_area_moments_int":
				in["points"] = []any{al.Inputs{"x": int64(0), "y": int64(0)}, al.Inputs{"x": int64(2), "y": int64(0)}, al.Inputs{"x": int64(2), "y": int64(2)}, al.Inputs{"x": int64(0), "y": int64(2)}}
			case "math.spatial_triangle_area_squared_int":
				in["vertices"] = []any{al.Inputs{"x": int64(0), "y": int64(0), "z": int64(0)}, al.Inputs{"x": int64(2), "y": int64(0), "z": int64(0)}, al.Inputs{"x": int64(0), "y": int64(2), "z": int64(0)}}
			case "math.hermite_interpolation_coefficients_int":
				in["points"] = []any{al.Inputs{"x": int64(0), "y": int64(0), "derivative": int64(0)}, al.Inputs{"x": int64(1), "y": int64(1), "derivative": int64(2)}}
			case "math.matrix_geometric_sum_int":
				in["matrix"], in["exponent"] = []any{[]any{int64(1), int64(1)}, []any{int64(0), int64(1)}}, int64(2)
			case "probability.bernoulli_conditional_success_marginals_int":
				in["trials"], in["successes"] = []any{al.Inputs{"numerator": int64(1), "denominator": int64(2)}, al.Inputs{"numerator": int64(1), "denominator": int64(3)}}, int64(1)
			case "metrics.empirical_copula_grid_int":
				in["rows"], in["bins"] = []any{al.Inputs{"x": int64(1), "y": int64(2)}, al.Inputs{"x": int64(2), "y": int64(1)}}, int64(2)
			case "http.project_saved_sse_id_trail":
				in["initial"] = "x"
				in["updates"] = []any{al.Inputs{"id": nil}, al.Inputs{"id": "x"}, al.Inputs{"id": ""}, al.Inputs{"id": "y"}}
			case "api.project_saved_graphql_enum_inventory":
				in["text"] = "{\"kind\":\"ENUM\",\"enumValues\":[{\"name\":\"READY\",\"isDeprecated\":false,\"deprecationReason\":null},{\"name\":\"OLD\",\"isDeprecated\":true,\"deprecationReason\":\"sample reason\"}]}"
			case "api.audit_saved_graphql_argument_requirements":
				in["definitions"] = []any{al.Inputs{"name": "unfilled", "non_null": true, "has_default": false}, al.Inputs{"name": "defaulted", "non_null": true, "has_default": true}, al.Inputs{"name": "optional", "non_null": false, "has_default": false}}
				in["supplied"] = []any{"optional", "unknown"}
			case "html.project_authored_language_scopes":
				in["html"] = "<main lang=en><p></p><span lang=\"\"><b></b></span></main>"
			case "html.project_authored_dialog_commands":
				in["html"] = "<button command=\"show-modal\" commandfor=\"d\"></button><dialog id=d open></dialog><button command=\"close\" commandfor=\"missing\"></button>"
			case "xml.project_leaf_whitespace_profiles":
				in["text"] = "<r><a> é </a><b>\t\n</b><c/><d>ignored<e>x</e></d></r>"
			case "optimization.minimum_terminal_vertex_separator_int":
				in["weights"] = []any{int64(0), int64(3), int64(2), int64(4), int64(0)}
				in["edges"] = []any{al.Inputs{"left": int64(0), "right": int64(1)}, al.Inputs{"left": int64(1), "right": int64(4)}, al.Inputs{"left": int64(0), "right": int64(2)}, al.Inputs{"left": int64(2), "right": int64(3)}, al.Inputs{"left": int64(3), "right": int64(4)}}
				in["left"] = []any{int64(0)}
				in["right"] = []any{int64(4)}
			case "optimization.minimum_fixed_lifetime_storage_layout_int":
				in["items"] = []any{al.Inputs{"start": int64(0), "end": int64(3), "units": int64(2)}, al.Inputs{"start": int64(1), "end": int64(2), "units": int64(3)}, al.Inputs{"start": int64(3), "end": int64(5), "units": int64(4)}, al.Inputs{"start": int64(2), "end": int64(4), "units": int64(1)}}
			case "metrics.audit_polling_outage_detection_int":
				in["transitions"] = []any{al.Inputs{"tick": int64(-1), "bad": false}, al.Inputs{"tick": int64(1), "bad": true}, al.Inputs{"tick": int64(4), "bad": false}, al.Inputs{"tick": int64(5), "bad": true}, al.Inputs{"tick": int64(6), "bad": false}, al.Inputs{"tick": int64(7), "bad": true}}
				in["polls"] = []any{int64(0), int64(2), int64(4), int64(6), int64(8)}
				in["horizon"] = int64(10)
			case "optimization.maximum_release_deadline_reward_int":
				in["jobs"] = []any{al.Inputs{"release": int64(0), "deadline": int64(4), "duration": int64(4), "reward": int64(5)}, al.Inputs{"release": int64(1), "deadline": int64(3), "duration": int64(2), "reward": int64(4)}, al.Inputs{"release": int64(3), "deadline": int64(5), "duration": int64(2), "reward": int64(7)}}
				in["start_tick"] = int64(0)
			case "optimization.fixed_cycle_initial_stock_bounds_int":
				in["actions"] = []any{al.Inputs{"consume": int64(3), "produce": int64(1)}, al.Inputs{"consume": int64(1), "produce": int64(5)}, al.Inputs{"consume": int64(4), "produce": int64(2)}}
				in["capacity"] = int64(7)
			case "records.audit_dag_completion_frontier":
				in["node_count"] = int64(4)
				in["arcs"] = []any{al.Inputs{"from": int64(0), "to": int64(2)}, al.Inputs{"from": int64(1), "to": int64(2)}, al.Inputs{"from": int64(2), "to": int64(3)}}
				in["events"] = []any{int64(2), int64(0), int64(2), int64(1), int64(2), int64(0)}
			case "records.reconcile_numeric_bounds_by_key_int", "records.group_interval_rank_bounds_int", "records.group_interval_dominance_pairs_int":
				in["rows"] = []any{}
			case "records.classify_interval_thresholds_int":
				in["rows"], in["thresholds"] = []any{}, []any{}
			case "records.multiply_interval_bounds_int", "records.divide_interval_bounds_int":
				in["pairs"] = []any{}
			case "file.decode_opml_outline_tree":
				in["text"] = "<opml version=\"2.0\"><head/><body><outline text=\"fixture\"/></body></opml>"
			case "file.encode_opml_outline_tree":
				in["document"] = al.Inputs{"version": "2.0", "head_title": nil, "outlines": []any{al.Inputs{"attributes": []any{al.Inputs{"name": "text", "value": "fixture"}}, "children": []any{}}}}
			case "file.decode_xspf_playlist":
				in["text"] = "<playlist xmlns=\"http://xspf.org/ns/0/\" version=\"1\"><trackList><track><location>literal:fixture</location></track></trackList></playlist>"
			case "file.encode_xspf_playlist":
				in["document"] = al.Inputs{"title": nil, "tracks": []any{al.Inputs{"locations": []any{"literal:fixture"}, "identifiers": []any{}}}}
			case "file.decode_kml_point_document":
				in["text"] = "<kml xmlns=\"http://www.opengis.net/kml/2.2\"><Document><Placemark><Point><coordinates>1,2</coordinates></Point></Placemark></Document></kml>"
			case "file.encode_kml_point_document":
				in["document"] = al.Inputs{"name": nil, "points": []any{al.Inputs{"longitude": "1", "latitude": "2"}}}
			case "math.natural_cubic_spline_coefficients_int":
				in["points"] = []any{al.Inputs{"x": int64(0), "y": int64(0)}, al.Inputs{"x": int64(1), "y": int64(1)}, al.Inputs{"x": int64(2), "y": int64(0)}}
			case "math.matrix_kronecker_product_int":
				in["left"], in["right"] = []any{[]any{int64(1), int64(2)}}, []any{[]any{int64(3)}, []any{int64(4)}}
			case "math.jacobi_linear_iteration_int":
				in["matrix"], in["rhs"], in["initial"], in["iterations"] = []any{[]any{int64(2), int64(1)}, []any{int64(1), int64(2)}}, []any{int64(3), int64(3)}, []any{int64(0), int64(0)}, int64(2)
			case "math.planar_circumcircle_int":
				in["points"] = []any{al.Inputs{"x": int64(0), "y": int64(0)}, al.Inputs{"x": int64(2), "y": int64(0)}, al.Inputs{"x": int64(0), "y": int64(2)}}
			case "math.spatial_tetrahedron_barycentric_int":
				in["vertices"], in["point"] = []any{al.Inputs{"x": int64(0), "y": int64(0), "z": int64(0)}, al.Inputs{"x": int64(2), "y": int64(0), "z": int64(0)}, al.Inputs{"x": int64(0), "y": int64(2), "z": int64(0)}, al.Inputs{"x": int64(0), "y": int64(0), "z": int64(2)}}, al.Inputs{"x": int64(1), "y": int64(0), "z": int64(0)}
			case "metrics.weighted_tail_mean_int":
				in["rows"], in["numerator"], in["denominator"], in["upper"] = []any{al.Inputs{"value": int64(1), "weight": int64(2)}, al.Inputs{"value": int64(5), "weight": int64(3)}}, int64(1), int64(2), false
			case "api.audit_saved_graphql_connection_edges":
				in["text"] = "{\"edges\":[{\"cursor\":\"a\",\"node\":{}},{\"cursor\":\"b\",\"node\":{}}],\"pageInfo\":{\"startCursor\":\"a\",\"endCursor\":\"c\",\"hasNextPage\":true,\"hasPreviousPage\":false}}"
			case "api.project_saved_graphql_type_wrappers":
				in["text"] = "{\"kind\":\"NON_NULL\",\"name\":null,\"ofType\":{\"kind\":\"LIST\",\"name\":null,\"ofType\":{\"kind\":\"NON_NULL\",\"name\":null,\"ofType\":{\"kind\":\"SCALAR\",\"name\":\"Int\",\"ofType\":null}}}}"
			case "http.audit_saved_strong_etag_lengths":
				in["observations"] = []any{al.Inputs{"variant": "x", "etag": "\"one\"", "body_bytes": int64(3)}, al.Inputs{"variant": "x", "etag": "\"one\"", "body_bytes": int64(4)}, al.Inputs{"variant": "y", "etag": "\"one\"", "body_bytes": int64(4)}, al.Inputs{"variant": "x", "etag": "W/\"one\"", "body_bytes": int64(99)}}
			case "openapi.project_named_array_constraints":
				in["text"] = "{\"openapi\":\"3.1.0\",\"components\":{\"schemas\":{\"Rows\":{\"type\":\"array\",\"items\":{\"type\":\"string\"},\"minItems\":1,\"maxItems\":4,\"uniqueItems\":true}}}}"
				in["name"] = "Rows"
			case "html.project_authored_tabindex_bands":
				in["html"] = "<button tabindex=2></button><div tabindex=\"-1\"></div><a tabindex=\"0\"></a>"
			case "xml.audit_selected_child_order":
				in["text"] = "<r><group><a/><c/></group><group><a/><b/><d/></group></r>"
				in["parent"] = al.Inputs{"namespace": "", "local": "group"}
				in["expected"] = []any{al.Inputs{"namespace": "", "local": "a"}, al.Inputs{"namespace": "", "local": "b"}}
			case "sequence.local_affine_gap_alignment_int":
				in["first"] = []any{int64(-3), int64(1), int64(2), int64(8), int64(3), int64(5), int64(-1)}
				in["second"] = []any{int64(-8), int64(1), int64(2), int64(3), int64(5), int64(-9)}
				in["match"] = int64(4)
				in["mismatch_penalty"] = int64(3)
				in["gap_open"] = int64(2)
				in["gap_extend"] = int64(1)
			case "optimization.maximum_weight_general_matching_int":
				in["node_count"] = int64(5)
				in["edges"] = []any{al.Inputs{"left": int64(0), "right": int64(1), "weight": int64(7)}, al.Inputs{"left": int64(0), "right": int64(2), "weight": int64(9)}, al.Inputs{"left": int64(1), "right": int64(2), "weight": int64(6)}, al.Inputs{"left": int64(2), "right": int64(3), "weight": int64(8)}, al.Inputs{"left": int64(1), "right": int64(4), "weight": int64(3)}, al.Inputs{"left": int64(3), "right": int64(4), "weight": int64(-2)}}
			case "optimization.minimum_undirected_global_cut_int":
				in["node_count"] = int64(5)
				in["edges"] = []any{al.Inputs{"left": int64(0), "right": int64(1), "weight": int64(2)}, al.Inputs{"left": int64(1), "right": int64(2), "weight": int64(3)}, al.Inputs{"left": int64(2), "right": int64(3), "weight": int64(2)}, al.Inputs{"left": int64(3), "right": int64(4), "weight": int64(5)}, al.Inputs{"left": int64(4), "right": int64(0), "weight": int64(1)}}
			case "optimization.symbolic_minimum_degree_fill":
				in["node_count"] = int64(5)
				in["edges"] = []any{al.Inputs{"left": int64(0), "right": int64(1)}, al.Inputs{"left": int64(1), "right": int64(2)}, al.Inputs{"left": int64(2), "right": int64(3)}, al.Inputs{"left": int64(3), "right": int64(0)}, al.Inputs{"left": int64(2), "right": int64(4)}}
			case "optimization.minimum_turn_grid_route":
				in["grid"] = []any{[]any{true, true, true, true}, []any{true, false, true, true}, []any{true, true, true, true}}
				in["start"] = []any{int64(0), int64(0)}
				in["goal"] = []any{int64(2), int64(3)}
			case "optimization.minimum_circular_interval_stabbing_int":
				in["period"] = int64(9)
				in["arcs"] = []any{al.Inputs{"start": int64(8), "end": int64(1)}, al.Inputs{"start": int64(0), "end": int64(2)}, al.Inputs{"start": int64(4), "end": int64(7)}, al.Inputs{"start": int64(5), "end": int64(5)}}
			case "records.evaluate_keyed_linear_curves_int", "records.invert_monotone_keyed_linear_curves_int":
				in["knots"], in["queries"] = []any{}, []any{}
			case "records.integrate_keyed_linear_curves_int", "records.keyed_linear_curve_window_extrema_int":
				in["knots"], in["windows"] = []any{}, []any{}
			case "records.keyed_linear_curve_slopes_int":
				in["knots"] = []any{}
			case "records.compare_keyed_linear_curves_int":
				in["left"], in["right"], in["windows"] = []any{}, []any{}, []any{}
			case "file.decode_toml_scalar_sections":
				in["text"] = "x = 1\n[section]\ny = true\n"
			case "file.encode_toml_scalar_sections":
				in["sections"] = []any{al.Inputs{"name": "", "entries": []any{al.Inputs{"key": "x", "value": int64(1)}}}}
			case "file.decode_markdown_pipe_table":
				in["text"] = "| A | B |\n| --- | :---: |\n| x | y |\n"
			case "file.encode_markdown_pipe_table":
				in["table"] = al.Inputs{"headers": []any{"A"}, "alignments": []any{"none"}, "rows": []any{[]any{"x"}}}
			case "file.decode_dot_directed_graph":
				in["text"] = "digraph demo { a; b; a -> b; }"
			case "file.encode_dot_directed_graph":
				in["graph"] = al.Inputs{"name": "demo", "nodes": []any{al.Inputs{"id": "a"}, al.Inputs{"id": "b"}}, "edges": []any{al.Inputs{"from": "a", "to": "b"}}}
			case "math.integer_haar_lifting_transform_int":
				in["values"], in["inverse"] = []any{int64(-1), int64(2), int64(3), int64(4)}, false
			case "math.newton_divided_difference_coefficients_int":
				in["points"] = []any{al.Inputs{"x": int64(0), "y": int64(1)}, al.Inputs{"x": int64(2), "y": int64(5)}}
			case "math.bezier_subdivide_rational_int":
				in["points"], in["numerator"], in["denominator"] = []any{al.Inputs{"x": int64(0), "y": int64(1)}, al.Inputs{"x": int64(2), "y": int64(5)}}, int64(1), int64(2)
			case "probability.markov_finite_horizon_reward_int":
				in["initial_weights"], in["transition_weights"], in["steps"], in["rewards"] = []any{int64(1), int64(0)}, []any{[]any{int64(1), int64(1)}, []any{int64(0), int64(1)}}, int64(2), []any{int64(0), int64(2)}
			case "metrics.expected_value_of_perfect_information_int":
				in["weights"], in["payoffs"] = []any{int64(1), int64(1)}, []any{[]any{int64(2), int64(0)}, []any{int64(0), int64(3)}}
			case "metrics.spatial_semivariogram_bins_int":
				in["points"], in["upper_squared"] = []any{al.Inputs{"x": int64(0), "y": int64(0), "value": int64(2)}, al.Inputs{"x": int64(1), "y": int64(0), "value": int64(4)}}, []any{int64(0), int64(2)}
			case "http.verify_saved_content_digest":
				in["data"] = "Zml4dHVyZQ=="
				in["values"] = []any{"sha-256=:8W0F7GspJI0sYa2x6SY/eOT3us4blVAUotF4cs/kBk0=:", "sha-512=:4lrDhF+MvhKAGi36WonUxV3EeQDztu3Jqe5ZDzwrkxL2ZdADnJOCi3tY8zlQvIF6CVWpxQAKjT4oBWnwh0XKaA==:"}
			case "api.project_saved_graphql_error_paths":
				in["text"] = "{\"errors\":[{\"message\":\"synthetic\",\"path\":[\"items\",2,\"name\"]},{\"message\":\"fixture\"}]}"
			case "api.audit_saved_jsonapi_sparse_fields":
				in["text"] = "{\"data\":[{\"type\":\"book\",\"attributes\":{\"name\":\"A\",\"extra\":0},\"relationships\":{\"author\":{}}},{\"type\":\"other\",\"attributes\":{\"unlisted\":1}}]}"
				in["fields"] = al.Inputs{"book": []any{"name", "author"}}
			case "html.project_form_submit_override_presence":
				in["html"] = "<button formaction=\"/fixture\" formnovalidate>One</button><input type=image form=f><button type=button>Skip</button>"
			case "xml.project_xlink_declaration_shapes":
				in["text"] = "<r xmlns:x=\"http://www.w3.org/1999/xlink\"><a x:type=\"simple\" x:href=\"fixture\"/><b x:type=\"arc\" x:from=\"a\" x:to=\"b\"/></r>"
			case "openapi.project_named_integer_constraints":
				in["text"] = "{\"openapi\":\"3.1.0\",\"components\":{\"schemas\":{\"Tick\":{\"type\":\"integer\",\"format\":\"int64\",\"minimum\":-5,\"exclusiveMaximum\":9,\"multipleOf\":2}}}}"
				in["name"] = "Tick"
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
				in["values"] = []any{"h3=\":443\";ma=42;persist=1", "h2=\"example.invalid:8443\""}
			case "html.project_authored_iframe_sandbox_profile":
				in["html"] = "<iframe sandbox=\"ALLOW-FORMS allow-scripts\" src=\"/synthetic\"></iframe><iframe srcdoc=\"private-fixture\"></iframe><iframe sandbox></iframe>"
			case "xml.project_base_declaration_trails":
				in["text"] = "<r xml:base=\"https://example.invalid/demo/\"><a><b xml:base=\"../v2/\"><c xml:base=\"\"/></b></a><d xml:base=\"//other.example.invalid/file\"/></r>"
			case "openapi.audit_saved_discriminator_mapping":
				in["text"] = "{\"openapi\":\"3.1.0\",\"components\":{\"schemas\":{\"Event\":{\"discriminator\":{\"propertyName\":\"type\",\"mapping\":{\"a\":\"#/components/schemas/Reading\",\"b\":\"Missing\",\"c\":\"Event\"}}},\"Reading\":{\"type\":\"object\"}}}}"
				in["name"] = "Event"
			case "http.audit_saved_etag_variants":
				in["observations"] = []any{al.Inputs{"variant": "a", "etag": "\"x\""}, al.Inputs{"variant": "b", "etag": "W/\"x\""}, al.Inputs{"variant": "a", "etag": "\"y\""}, al.Inputs{"variant": "b", "etag": "\"x\""}, al.Inputs{"variant": "a", "etag": "\"x\""}}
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
				in["nodes"], in["at"], in["order"] = []any{int64(-1), int64(0), int64(1)}, int64(0), int64(1)
			case "math.polynomial_series_reciprocal_int":
				in["coefficients"], in["terms"] = []any{int64(2), int64(1)}, int64(4)
			case "math.polynomial_series_reversion_int":
				in["coefficients"], in["terms"] = []any{int64(0), int64(1), int64(1)}, int64(4)
			case "metrics.cochran_q_statistic_int", "metrics.friedman_rank_statistic_int":
				in["blocks"] = []any{[]any{int64(0), int64(1), int64(0)}, []any{int64(0), int64(1), int64(1)}}
			case "metrics.cmh_score_statistic_int":
				in["strata"] = []any{al.Inputs{"a": int64(1), "b": int64(2), "c": int64(3), "d": int64(4)}}
			case "api.audit_saved_jsonapi_relationships":
				in["text"] = "{\"data\":{\"type\":\"book\",\"id\":\"fixture-book\",\"relationships\":{\"author\":{\"data\":{\"type\":\"person\",\"id\":\"fixture-author\"}},\"unknown\":{\"data\":[{\"type\":\"person\",\"id\":\"fixture-outside\"}]},\"related\":{\"links\":{}}}},\"included\":[{\"type\":\"person\",\"id\":\"fixture-author\"}]}"
			case "http.compare_saved_early_hint_preloads":
				in["hints"] = []any{al.Inputs{"target": "/style?v=demo", "relation": "preload", "as": "style"}, al.Inputs{"target": "/module", "relation": "modulepreload", "as": ""}}
				in["final"] = []any{al.Inputs{"target": "/extra", "relation": "preload", "as": "font"}, al.Inputs{"target": "/style?v=demo", "relation": "preload", "as": "style"}}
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
				in["pages"] = []any{al.Inputs{"offset": int64(6), "observed_count": int64(2)}, al.Inputs{"offset": int64(0), "observed_count": int64(3)}, al.Inputs{"offset": int64(2), "observed_count": int64(2)}, al.Inputs{"offset": int64(9), "observed_count": int64(0)}}
				in["total"] = int64(10)
			case "http.audit_saved_content_decode_stages":
				in["codings"] = []any{"gzip", "br"}
				in["stages"] = []any{al.Inputs{"coding": "BR", "input_bytes": int64(30), "output_bytes": int64(20)}, al.Inputs{"coding": "br", "input_bytes": int64(19), "output_bytes": int64(100)}}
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
				in["requested_headers"] = []any{"X-Count", "X-Note"}
				in["allowed_methods"] = []any{"GET", "PUT"}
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
				in["declared"] = []any{"x-summary, X-Count", "x-footer"}
				in["observed"] = []any{"X-Footer", "x-summary", "x-summary", "x-orphan"}
			case "openapi.project_saved_operation_tags":
				in["text"] = "{\"openapi\":\"3.1.0\",\"tags\":[{\"name\":\"global\"},{\"name\":\"selected\"}],\"paths\":{\"/a\":{\"get\":{\"tags\":[\"selected\",\"local\"]}}}}"
				in["method"] = "GET"
				in["path"] = "/a"
			case "optimization.minimum_weighted_tardiness_int":
				in["jobs"] = []any{al.Inputs{"duration": int64(3), "due": int64(3), "weight": int64(1)}, al.Inputs{"duration": int64(1), "due": int64(1), "weight": int64(3)}, al.Inputs{"duration": int64(2), "due": int64(4), "weight": int64(2)}}
			case "optimization.preemptive_deadline_feasibility_int":
				in["jobs"] = []any{al.Inputs{"release": int64(-2), "deadline": int64(4), "duration": int64(4)}, al.Inputs{"release": int64(0), "deadline": int64(1), "duration": int64(1)}}
			case "optimization.permutation_minimum_swaps_int":
				in["order"] = []any{int64(2), int64(0), int64(3), int64(1)}
			case "metrics.reference_reuse_distance_int":
				in["references"] = []any{int64(1), int64(-1), int64(1), int64(1), int64(2), int64(-1)}
			case "optimization.capped_integer_max_min_shares_int":
				in["demands"] = []any{int64(1), int64(9), int64(9), int64(0)}
				in["budget"] = int64(8)
			case "optimization.minimum_adjacent_merge_cost_int":
				in["weights"] = []any{int64(3), int64(1), int64(5), int64(2)}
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
				in["requests"] = []any{"one", "two", "last"}
				in["responses"] = []any{al.Inputs{"key": "two", "status": int64(103)}, al.Inputs{"key": "one", "status": int64(201)}, al.Inputs{"key": "two", "status": int64(200)}, al.Inputs{"key": "orphan", "status": int64(404)}}
			case "http.decode_saved_proxy_status_shape":
				in["values"] = []any{"\"fixture, internal\";error=connection_timeout;received-status=502;details=\"not emitted\", second;received-status=200"}
			case "openapi.compile_saved_scalar_query_rule":
				in["text"] = "{\"openapi\":\"3.1.0\",\"paths\":{\"/a\":{\"parameters\":[{\"in\":\"query\",\"name\":\"flag\",\"required\":true,\"schema\":{\"type\":\"boolean\"}}],\"get\":{\"parameters\":[{\"in\":\"query\",\"name\":\"flag\",\"schema\":{\"type\":\"boolean\"}},{\"in\":\"query\",\"name\":\"n\",\"required\":true,\"schema\":{\"type\":\"integer\",\"format\":\"int64\"}}]}}}}"
				in["method"] = "GET"
				in["path"] = "/a"
			case "html.project_selected_boolean_attributes":
				in["html"] = "<button disabled=\"false\">Authored attribute</button><button hidden>Second</button>"
				in["selector"] = "button"
				in["attributes"] = []any{"disabled", "hidden"}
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
				in["rows"] = []any{al.Inputs{"values": []any{"TEXT/plain;charset=UTF-8"}}, al.Inputs{"values": []any{}}, al.Inputs{"values": []any{"image/png"}}, al.Inputs{"values": []any{"text/plain"}}}
			case "openapi.audit_saved_operation_observations":
				in["text"] = "{\"openapi\":\"3.1.0\",\"paths\":{\"/a\":{\"get\":{\"responses\":{\"204\":{},\"2XX\":{}}}}}}"
				in["rows"] = []any{al.Inputs{"method": "GET", "path": "/a", "status": int64(204)}, al.Inputs{"method": "GET", "path": "/a", "status": int64(299)}, al.Inputs{"method": "GET", "path": "/a", "status": int64(400)}, al.Inputs{"method": "POST", "path": "/a", "status": int64(200)}}
			case "api.audit_saved_replay_outcomes":
				in["expected"] = []any{al.Inputs{"case": "one", "status": int64(200), "min_bytes": int64(0), "max_bytes": int64(0)}, al.Inputs{"case": "two", "status": int64(201), "min_bytes": int64(2), "max_bytes": int64(3)}, al.Inputs{"case": "three", "status": int64(204), "min_bytes": int64(0), "max_bytes": int64(0)}}
				in["observed"] = []any{al.Inputs{"case": "two", "status": int64(201), "body_bytes": int64(0)}, al.Inputs{"case": "one", "status": int64(200), "body_bytes": int64(0)}, al.Inputs{"case": "extra", "status": int64(200), "body_bytes": int64(1)}}
			case "html.project_saved_text_blocks":
				in["html"] = "<h1>Title</h1><blockquote><p>Quote</p></blockquote><template><p>Ignore</p></template><p>Last</p>"
			case "xml.project_qualified_path_attribute_presence":
				in["text"] = "<r><a flag=\"\"/><a/><a flag=\"private-marker\"/><b><a flag=\"ignored\"/></b></r>"
				in["path"] = []any{al.Inputs{"local": "r", "namespace": ""}, al.Inputs{"local": "a", "namespace": ""}}
				in["columns"] = []any{al.Inputs{"attribute": al.Inputs{"local": "flag", "namespace": ""}, "output": "marker"}}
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
				in["observations"] = []any{al.Inputs{"name": "X-COUNT", "value": "9223372036854775807"}, al.Inputs{"name": "x-extra", "value": "private-marker"}}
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
				in["values"] = []any{"u=0", "i=?0"}
			case "http.compare_saved_vary_dimensions":
				in["dimensions"], in["before"], in["after"] = []any{"X-One"}, al.Inputs{"X-One": []any{"v"}}, al.Inputs{"x-one": []any{"v"}}
			case "html.project_form_scalar_constraints":
				in["html"], in["form_id"] = `<form id="demo"><input type="number" min="-10" max="20" step="2"></form>`, "demo"
			case "html.project_authored_labelledby_text":
				in["html"], in["id"] = `<span id="one">First</span><div id="target" aria-labelledby="one"></div>`, "target"
			case "xml.project_inherited_language_records":
				in["text"], in["target"] = `<r xml:lang="en"><v/></r>`, al.Inputs{"namespace": "", "local": "v"}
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
				in["rows"] = []any{al.Inputs{"observed": int64(1), "reset": int64(9), "limit": int64(100), "remaining": int64(99)}}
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
				in["text"], in["element"], in["id"], in["refs"] = `<r><node id="0001" refs="0002"/><node id="0002"/></r>`, al.Inputs{"local": "node", "namespace": ""}, al.Inputs{"local": "id", "namespace": ""}, al.Inputs{"local": "refs", "namespace": ""}
			case "openapi.compile_saved_response_header_rules":
				in["text"], in["method"], in["path"], in["status_selector"] = `{"openapi":"3.1.0","paths":{"/a":{"get":{"responses":{"200":{"headers":{"X-Count":{"required":true,"schema":{"type":"integer","format":"int64"}}}}}}}}}`, "GET", "/a", "200"
			case "http.audit_saved_response_status_sequence":
				in["statuses"] = []any{int64(100), int64(103), int64(204)}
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
				in["text"], in["target"] = `<r><a><v>001</v></a></r>`, al.Inputs{"local": "v", "namespace": ""}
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
				in["before"], in["after"], in["element"], in["key"], in["attribute"] = `<r><i id="1"/></r>`, `<r><i id="1" v=""/></r>`, al.Inputs{"local": "i", "namespace": ""}, al.Inputs{"local": "id", "namespace": ""}, al.Inputs{"local": "v", "namespace": ""}
			case "openapi.compare_scalar_query_contracts":
				in["before"], in["after"] = []any{al.Inputs{"name": "id", "kind": "int64", "required": true}}, []any{al.Inputs{"name": "id", "kind": "int64", "required": false}}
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
				in["text"], in["method"], in["template"], in["path_values"], in["query_values"] = `{"openapi":"3.1.0","paths":{"/items/{id}":{"post":{"parameters":[{"name":"id","in":"path","required":true,"schema":{"type":"integer","format":"int64"}}]}}}}`, "POST", "/items/{id}", al.Inputs{"id": int64(1)}, al.Inputs{}
			case "openapi.bind_saved_json_request_body":
				in["text"], in["method"], in["path"], in["body"] = `{"openapi":"3.1.0","paths":{"/items":{"post":{"requestBody":{"content":{"application/json":{"schema":{"type":"object","additionalProperties":false,"properties":{"count":{"type":"integer","format":"int64"}},"required":["count"]}}}}}}}}`, "POST", "/items", `{"count":1}`
			case "html.project_svg_viewbox_records":
				in["html"] = `<svg viewBox="-1 0 24 48" aria-label="Synthetic"><path/></svg>`
			case "html.project_media_track_records":
				in["html"] = `<video><track kind="captions" src="/demo.vtt" srclang="en" default></video>`
			case "xml.project_repeated_child_values":
				in["text"], in["parent"], in["child"] = `<r><p><c>007</c><c/></p></r>`, al.Inputs{"local": "p", "namespace": ""}, al.Inputs{"local": "c", "namespace": ""}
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
				in["text"], in["parent"], in["key"], in["value"] = `<r><i><id>0001</id><value>A</value></i></r>`, al.Inputs{"local": "i", "namespace": ""}, al.Inputs{"local": "id", "namespace": ""}, al.Inputs{"local": "value", "namespace": ""}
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
				in["text"], in["element"], in["attribute"] = `<r xmlns:q="urn:q"><a q:group="0001">A</a></r>`, al.Inputs{"local": "a", "namespace": ""}, al.Inputs{"local": "group", "namespace": "urn:q"}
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
