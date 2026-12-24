package studio

import (
	"net/http"
	"regexp"
	"strconv"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/protocol"
)

var authorID = regexp.MustCompile(`^[a-zA-Z][a-zA-Z0-9_-]{0,63}$`)

type authorAtom struct {
	Key    string   `json:"key"`
	Inputs al.Ports `json:"inputs"`
	Output al.Kind  `json:"output"`
}

func authorPure(s al.Spec) bool {
	return s.Effect == al.Pure && len(s.Capabilities) == 0
}

func (wb *local) authoring(w http.ResponseWriter, r *http.Request, m al.Inputs) {
	switch action, _ := m["action"].(string); action {
	case "sample_load_text", "sample_load_png", "sample_load_tiles", "sample_load_json", "sample_load_utf16":
		wb.sampleLoadText(w, r, m)
		return
	case "gallery_list_v1", "gallery_item_v1":
		serveManagedGalleryV1(w, r, m, managedGallery)
		return
	case "builtin_example":
		wb.builtinExample(w, r, m)
		return
	case "kirov_replay_stage":
		wb.kirovReplayStage(w, r, m)
		return
	case "kirov_replay_workspace":
		wb.kirovLocalReplay(w, r, m)
		return
	case "lab_replay_stock":
		wb.labReplayStock(w, r, m)
		return
	case "lab_preflight_historical_windows", "lab_run_historical_windows":
		wb.labHistoricalWindows(w, r, m, action == "lab_run_historical_windows")
		return
	case "lab_structural_crossover_inspect", "lab_structural_crossover_prepare":
		wb.labStructuralCrossover(w, r, m, action)
		return
	case "event_worker_review":
		wb.eventWorkerReview(w, r, m)
		return
	case "reference_procedure_inspect":
		wb.inspectReferenceProcedure(w, r, m)
		return
	case "lab_project_list", "lab_project_register", "lab_project_register_dataset", "lab_project_open", "lab_project_inspect", "lab_project_select", "lab_project_status", "lab_project_cancel", "lab_project_download", "lab_project_verify":
		wb.projectLabAuthoring(w, r, m, action)
		return
	case "lab_budgeted_experiment_select", "lab_budgeted_experiment_freeze", "lab_budgeted_experiment_reopen", "lab_budgeted_experiment_verify":
		wb.labBudgetedExperiment(w, r, m, action)
		return
	case "lab_int_grid_experiment_select", "lab_literal_experiment_select", "lab_literal_expression_experiment_select", "lab_literal_experiment_freeze", "lab_literal_experiment_verify":
		wb.labLiteralExperiment(w, r, m, action)
		return
	case "lab_int_grid_slots", "lab_int_grid_candidates":
		wb.labGridCandidates(w, r, m, action)
		return
	case "lab_literal_chain_candidates", "lab_literal_expression_candidates":
		wb.labLiteralChainCandidates(w, r, m)
		return
	case "lab_verify_case_materialization":
		wb.labVerifyCaseMaterialization(w, r, m)
		return
	case "lab_replay_formula":
		wb.labReplayFormula(w, r, m)
		return
	case "lab_tune_int":
		wb.labTuneInt(w, r, m)
		return
	case "atom_detail":
		wb.atomDetail(w, r, m)
		return
	case "atom_search":
		query, ok := m["query"].(al.Inputs)
		if len(m) != 2 || !ok {
			respondError(w, http.StatusBadRequest, al.Reject(al.Invalid))
			return
		}
		opts, e := protocol.DecodeAtomSearchPayload(query)
		if e != nil {
			respondError(w, http.StatusBadRequest, e)
			return
		}
		page, e := wb.snapshot.Search(opts)
		if e != nil {
			respondError(w, http.StatusUnprocessableEntity, e)
			return
		}
		respondJSON(w, al.Inputs{"page": page})
		return
	case "check_pure_checkpoint_start":
		wb.checkpointPreflight(w, r, m)
		return
	case "check_locked_app_request":
		wb.checkLockedAppRequest(w, r, m)
		return
	case "inspect_locked_app_route":
		wb.inspectLockedAppRoute(w, r, m)
		return
	case "export_local_app_pair":
		wb.exportLocalAppPair(w, r, m)
		return
	case "export_local_app", "export_local_bundle_app":
		wb.exportLocalApp(w, r, m)
		return
	case "prepare_durable_reducer":
		wb.prepareDurableReducer(w, r, m)
		return
	case "prepare_worker_service":
		wb.prepareWorkerService(w, r, m)
		return
	case "prepare_workspace_job":
		wb.prepareWorkspaceJob(w, r, m)
		return
	case "carry_workspace_input":
		wb.carryWorkspaceInput(w, r, m)
		return
	case "inspect_definition_import_bundle":
		wb.inspectDefinitionImportBundle(w, r, m)
		return
	case "prepare_definition_import", "prepare_definition_import_bundle":
		wb.prepareDefinitionImport(w, r, m)
		return
	case "visual_add_unused_output", "visual_add_unused_input":
		wb.visualAddUnusedPort(w, r, m)
		return
	case "visual_create_definition":
		wb.visualCreateDefinition(w, r, m)
		return
	case "visual_rename_called_input":
		wb.visualRenameCalledInput(w, r, m)
		return
	case "visual_remove_unused_input", "visual_rename_uncalled_input", "visual_remove_uncalled_output", "visual_rename_uncalled_output":
		wb.visualEditUncalledPort(w, r, m)
		return
	case "visual_remove_unused_definition":
		wb.visualRemoveUnusedDefinition(w, r, m)
		return
	case "derive_definition_draft":
		wb.deriveDefinitionDraft(w, r, m)
		return
	case "derive_output_draft":
		wb.deriveOutputDraft(w, r, m)
		return
	case "visual_rename_sample_key":
		wb.visualRenameSampleKey(w, r, m)
		return
	case "visual_set_iterate_limit":
		wb.visualSetIterateLimit(w, r, m)
		return
	case "visual_rewire_transform_items":
		wb.visualRewireTransformItems(w, r, m)
		return
	case "visual_switch_local_call":
		wb.visualSwitchLocalCall(w, r, m)
		return
	case "visual_rewire_argument":
		wb.visualRewireArgument(w, r, m)
		return
	case "visual_rewire_output":
		wb.visualRewireOutput(w, r, m)
		return
	case "visual_duplicate_step":
		wb.visualDuplicateStep(w, r, m)
		return
	case "visual_insert_named_atom", "visual_insert_local_call":
		wb.visualInsertNamedAtom(w, r, m)
		return
	case "visual_remove_step":
		wb.visualRemoveStep(w, r, m)
		return
	case "visual_edit_named_scalar":
		wb.visualEditNamedScalar(w, r, m)
		return
	case "visual_rename_named_step":
		wb.visualRenameNamedStep(w, r, m)
		return
	case "visual_rename_step":
		wb.visualRenameStep(w, r, m)
		return
	case "visual_rename_input":
		wb.visualRenameInput(w, r, m)
		return
	case "inspect_portable_bundle_section", "inspect_portable_bundle_step_expression":
		wb.inspectPortableBundleSection(w, r, m)
		return
	case "visual_inventory":
		wb.visualInventory(w, r, m)
		return
	case "visual_describe", "visual_edit", "visual_convert", "visual_detach_kirov", "visual_detach_m2_card":
		wb.visualFormula(w, m, action)
		return
	case "listing_recipe":
		wb.reviewListingRecipe(w, r, m)
		return
	case "inspect_guarded_pair", "inspect_fanout", "inspect_expression":
		wb.inspectDraftReceipt(w, m, action)
		return
	}
	if action, ok := m["action"].(string); ok && action == "starter" {
		wb.starter(w, m)
		return
	}
	var (
		action, hasAction      = m["action"].(string)
		document, hasDocument  = m["formula"].(string)
		op, hasOp              = m["operation"].(string)
		id, hasID              = m["step"].(string)
		output, hasOutput      = m["output"].(string)
		source, hasSource      = m["source"].(string)
		bindings, hasBindings  = m["bindings"].(al.Inputs)
		timeoutRaw, hasTimeout = m["timeout_ms"]
		timeoutMS              int
	)
	invalid := func() { respondError(w, 400, al.Reject(al.Invalid)) }
	switch {
	case !hasAction || !hasDocument:
		invalid()
		return
	case action == "describe" && len(m) == 2:
	case action == "map_output" && len(m) == 4 && hasOutput && hasSource:
		if !authorID.MatchString(output) {
			invalid()
			return
		}
	case action == "append" && hasOp && hasID && hasOutput && hasBindings &&
		((len(m) == 6 && !hasTimeout) || (len(m) == 7 && hasTimeout)):
		if !authorID.MatchString(id) || !authorID.MatchString(output) || !al.ValidOperationKey(op) || len(bindings) > 128 {
			invalid()
			return
		}
		if hasTimeout {
			var e error
			timeoutMS, e = authorStepTimeout(timeoutRaw)
			if e != nil {
				respondError(w, 422, e)
				return
			}
		}
	default:
		invalid()
		return
	}
	if len(document) > maxFormula {
		respondError(w, 413, al.Reject(al.Limit))
		return
	}
	fail := func(e error) { respondError(w, 422, e) }
	f, e := al.Parse([]byte(document))
	if e != nil {
		fail(e)
		return
	}
	if len(f.Steps) > maxSteps {
		fail(al.Reject(al.Limit))
		return
	}
	plan, e := al.Compile(wb.snapshot, f)
	if e != nil {
		fail(e)
		return
	}
	sources := make(al.Ports, len(f.Inputs)+len(f.Steps))
	outputSources := make(al.Ports, len(f.Inputs)+len(f.Steps))
	view := plan.Explain()
	consumed := make(map[string]bool, len(f.Steps))
	for _, node := range view.Nodes {
		for _, dependency := range node.Dependencies {
			consumed[dependency] = true
		}
	}
	for name, kind := range plan.Inputs() {
		sources["inputs."+name] = kind
		outputSources["inputs."+name] = kind
	}
	for _, node := range view.Nodes {
		for _, target := range node.Targets {
			if !authorPure(target) {
				fail(al.Reject(al.Denied))
				return
			}
		}
		sources["steps."+node.ID] = node.Atom.Output
		if !consumed[node.ID] {
			outputSources["steps."+node.ID] = node.Atom.Output
		}
	}
	if action == "describe" {
		atoms := make([]authorAtom, 0)
		for _, s := range wb.snapshot.Catalog() {
			if authorPure(s) {
				atoms = append(atoms, authorAtom{s.Key(), s.Inputs, s.Output})
			}
		}
		respondJSON(w, al.Inputs{"atoms": atoms, "sources": sources, "output_sources": outputSources, "outputs": view.Outputs})
		return
	}
	if len(f.Outputs) >= 128 || (action == "append" && len(f.Steps) == maxSteps) {
		fail(al.Reject(al.Limit))
		return
	}
	if _, exists := f.Outputs[output]; exists {
		fail(al.Reject(al.Conflict))
		return
	}
	if action == "map_output" {
		if _, exists := outputSources[source]; !exists {
			fail(al.Reject(al.Invalid))
			return
		}
		f.Outputs[output] = al.Ref(source)
		wb.authorEdited(w, f)
		return
	}
	if _, exists := sources["steps."+id]; exists {
		fail(al.Reject(al.Conflict))
		return
	}
	spec, ok := wb.snapshot.Lookup(op)
	if !ok {
		fail(al.Reject(al.Version))
		return
	}
	if !authorPure(spec) {
		fail(al.Reject(al.Denied))
		return
	}
	if len(bindings) != len(spec.Inputs) {
		fail(al.Reject(al.Invalid))
		return
	}
	args := make(al.Args, len(bindings))
	for port, kind := range spec.Inputs {
		if ref, ok := bindings[port].(string); ok {
			if _, exists := sources[ref]; !exists {
				fail(al.Reject(al.Invalid))
				return
			}
			args[port] = al.Ref(ref)
			continue
		}
		literal, e := authorLiteral(bindings[port], kind)
		if e != nil {
			fail(e)
			return
		}
		args[port] = literal
	}
	if hasTimeout {
		f.Outputs[output] = f.Block(id, op, args, al.Control{Op: "timeout", TimeoutMS: timeoutMS})
	} else {
		f.Outputs[output] = f.Add(id, op, args)
	}
	wb.authorEdited(w, f)
}

func authorStepTimeout(v any) (int, error) {
	s, ok := v.(string)
	if !ok || s == "" || (len(s) > 1 && s[0] == '0') {
		return 0, al.Reject(al.Invalid)
	}
	for _, c := range s {
		if c < '0' || c > '9' {
			return 0, al.Reject(al.Invalid)
		}
	}
	n, e := strconv.ParseUint(s, 10, 32)
	if e != nil || n < 1 || n > al.MaxStepTimeoutMS {
		return 0, al.Reject(al.Limit)
	}
	return int(n), nil
}

const authorLiteralMaxBytes = 8 << 10

func authorLiteral(binding any, kind al.Kind) (al.Expr, error) {
	switch kind {
	case al.String, al.Int, al.Bool, al.Null:
	default:
		return al.Expr{}, al.Reject(al.Invalid)
	}
	m, ok := binding.(al.Inputs)
	raw, hasLiteral := m["literal"].(string)
	if !ok || len(m) != 1 || !hasLiteral {
		return al.Expr{}, al.Reject(al.Invalid)
	}
	if len(raw) > authorLiteralMaxBytes {
		return al.Expr{}, al.Reject(al.Limit)
	}
	v, e := al.Decode([]byte(raw))
	if e != nil {
		return al.Expr{}, al.Reject(al.CodeOf(e))
	}
	if !al.Matches(kind, v) {
		return al.Expr{}, al.Reject(al.Invalid)
	}
	return al.Value(v), nil
}

func (wb *local) authorEdited(w http.ResponseWriter, f al.Formula) {
	fail := func(e error) { respondError(w, 422, e) }
	next, e := al.Compile(wb.snapshot, f)
	if e != nil {
		fail(e)
		return
	}
	canonical := next.Canonical()
	if len(canonical) > maxFormula {
		fail(al.Reject(al.Limit))
		return
	}
	respondJSON(w, al.Inputs{"formula": string(canonical)})
}
