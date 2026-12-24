package main

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"os/signal"
	"syscall"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/packs"
	"github.com/dizelbox-netizen/atomloom/std"
	"github.com/dizelbox-netizen/atomloom/textdsl"
	"github.com/dizelbox-netizen/atomloom/webdata"
)

func read(path string) ([]byte, error) {
	f, e := os.Open(path)
	if e != nil {
		return nil, al.Reject(al.Unavailable)
	}
	defer f.Close()
	b, e := io.ReadAll(io.LimitReader(f, al.MaxBytes+1))
	if e != nil {
		return nil, al.Reject(al.Unavailable)
	}
	return b, nil
}

func command(ctx context.Context, args []string) (any, error) {
	if len(args) > 0 && args[0] == "studio-assets" {
		return studioAssetsCommand(ctx, args)
	}
	if len(args) > 0 && args[0] == "kirov-houses" {
		return kirovHousesCommand(ctx, args)
	}
	if len(args) > 0 && args[0] == "worker-run" {
		return workerCommand(ctx, args)
	}
	r := std.Registry()
	if err := webdata.Register(r); err != nil {
		return nil, err
	}
	if len(args) > 0 && (args[0] == "action-sequence-plan" || args[0] == "replay-action-sequence") {
		return actionSequenceCommand(ctx, r, args)
	}
	if len(args) > 0 && (args[0] == "browser-plan" || args[0] == "run-browser" || args[0] == "browser-atoms") {
		return browserCommand(ctx, r, args)
	}
	if len(args) > 0 && args[0] == "run-http" {
		return runHTTPCommand(ctx, r, args[1:], os.Stdin)
	}
	if len(args) > 0 && args[0] == "run-http-sequence" {
		return runHTTPCommandProfile(ctx, r, args[1:], os.Stdin, true)
	}
	if len(args) > 0 && args[0] == "run-http-action" {
		return runHTTPActionCommand(ctx, r, args[1:], os.Stdin)
	}
	s := r.Snapshot()
	if len(args) > 0 && args[0] == "local-features" {
		return localFeatures(args[1:])
	}
	if len(args) > 0 && args[0] == "public-property-sync" {
		return publicPropertyCommand(ctx, args)
	}
	if len(args) > 0 && args[0] == "review-traces" {
		return referenceWorklistCommand(ctx, s, args)
	}
	if len(args) > 0 && args[0] == "infer-trace-draft" {
		return inferTraceCommand(ctx, s, args)
	}
	if len(args) > 0 && (args[0] == "freeze-reference-draft" || args[0] == "verify-reference-draft") {
		return referenceFreezeCommand(ctx, s, args)
	}
	if len(args) > 0 && (args[0] == "reference-procedure-prepare" || args[0] == "reference-procedure-inspect" || args[0] == "reference-procedure-workspace" || args[0] == "reference-procedure-run") {
		return referenceProcedureCommand(ctx, s, args)
	}
	if len(args) > 0 && args[0] == "reference-draft-workspace" {
		return referenceDraftWorkspaceCommand(ctx, s, args)
	}
	if len(args) > 0 && (args[0] == "record-regression" || args[0] == "match-regression") {
		return regressionRecordCommand(ctx, s, args)
	}
	if len(args) > 0 && args[0] == "benchmark-drafts" {
		return benchmarkDraftsCommand(ctx, s, args[1:])
	}
	if len(args) > 0 && args[0] == "verify-int-literal-tuning" {
		return verifyIntLiteralTuningCommand(ctx, s, args)
	}
	if len(args) > 0 && args[0] == "import-arazzo" {
		return importArazzoCommand(ctx, s, args)
	}
	if len(args) > 0 && args[0] == "structural-crossover" {
		return structuralCrossoverCommand(ctx, s, args)
	}
	if len(args) > 0 && args[0] == "int-literal-grid-candidates" {
		return intGridCandidatesCommand(ctx, s, args)
	}
	if len(args) > 0 && args[0] == "draft-int-literal-grid" {
		return draftIntLiteralGridCommand(ctx, s, args)
	}
	if len(args) > 0 && args[0] == "audit-int-literal-grid" {
		return auditIntLiteralGridCommand(ctx, s, args)
	}
	if len(args) > 0 && args[0] == "tune-int-literal" {
		return tuneIntLiteralCommand(ctx, s, args)
	}
	if len(args) > 0 && args[0] == "audit-draft-relations" {
		return auditDraftRelationsCommand(ctx, s, args)
	}
	if len(args) > 0 && (args[0] == "freeze-draft-shortlist" || args[0] == "confirm-frozen-draft-shortlist") {
		return freezeConfirmShortlistCommand(ctx, s, args)
	}
	if len(args) > 0 && args[0] == "replay-frozen-draft-windows" {
		return replayFrozenDraftWindowsCommand(ctx, s, args)
	}
	if len(args) > 0 && args[0] == "confirm-draft-shortlist" {
		return confirmDraftShortlistCommand(ctx, s, args)
	}
	if len(args) > 0 && args[0] == "reduce-validation-witness" {
		return reduceValidationWitnessCommand(ctx, s, args)
	}
	if len(args) > 0 && args[0] == "audit-validation-behavior" {
		return auditValidationBehaviorCommand(ctx, s, args)
	}
	if len(args) > 0 && args[0] == "review-draft-families" {
		return reviewDraftFamiliesCommand(ctx, s, args)
	}
	if len(args) > 0 && args[0] == "compare-drafts-split" {
		return compareDraftsSplitCommand(ctx, s, args)
	}
	if len(args) > 0 && args[0] == "compare-drafts" {
		return compareDraftsCommand(ctx, s, args)
	}
	if len(args) > 0 && args[0] == "verify-local-handoff" {
		return localHandoffCommand(ctx, s, args)
	}
	if len(args) > 0 && args[0] == "verify-case-materialization" {
		return verifyCaseMaterializationCommand(ctx, s, args)
	}
	if len(args) > 0 && args[0] == "replay-formula" {
		return replayFormulaCommand(ctx, s, args)
	}
	if len(args) > 0 && args[0] == "check-draft" {
		return draftCommand(ctx, s, args)
	}
	if len(args) > 0 && (args[0] == "contract" || args[0] == "contract-text") {
		return formulaContractCommand(s, args)
	}
	if len(args) > 0 && args[0] == "draft-cache-pair" {
		return cachePairDraftCommand(ctx, args, os.Stdin)
	}
	if len(args) > 0 && args[0] == "definition-import" {
		return definitionImportCommand(ctx, s, args)
	}
	if len(args) > 0 && args[0] == "definition-contract" {
		return definitionContractCommand(ctx, s, args)
	}
	if len(args) > 0 && args[0] == "definition-draft" {
		return definitionDraftCommand(ctx, s, args)
	}
	if len(args) > 0 && args[0] == "output-draft" {
		return outputDraftCommand(ctx, s, args)
	}
	if len(args) > 0 && args[0] == "draft-workspace" {
		return draftWorkspaceCommand(ctx, s, args)
	}
	if len(args) > 0 && args[0] == "workspace-next" {
		return workspaceNextCommand(ctx, s, args)
	}
	if len(args) > 0 && args[0] == "workspace-job" {
		return workspaceJobCommand(ctx, s, args)
	}
	if len(args) > 0 && args[0] == "workspace-app-pair" {
		return workspaceAppPairCommand(ctx, s, args)
	}
	if len(args) > 0 && args[0] == "workspace-app" {
		return workspaceAppCommand(ctx, s, args)
	}
	if len(args) > 0 && (args[0] == "check-workspace" || args[0] == "run-workspace") {
		return studioWorkspaceCommand(ctx, s, args)
	}
	if len(args) > 0 && args[0] == "render-text" {
		return renderTextCommand(s, args)
	}
	if len(args) > 0 && (args[0] == "compile-text" || args[0] == "run-text") {
		return textCommand(ctx, s, args)
	}
	if len(args) > 0 && args[0] == "pack-wrap" {
		return packWrapCommand(ctx, s, args)
	}
	if len(args) > 0 && (args[0] == "hub-lock" || args[0] == "verify-hub-lock") {
		return hubLockCommand(ctx, s, args)
	}
	if len(args) > 0 && args[0] == "verify-signed-hub-lock" {
		return hubSignedLockCommand(ctx, s, args)
	}
	if len(args) > 0 && args[0] == "compare-hub-pack-operation" {
		return compareHubPackOperationCommand(ctx, s, args)
	}
	if len(args) > 0 && args[0] == "compare-hub-pack-reviews" {
		return compareHubPackReviewsCommand(ctx, args)
	}
	if len(args) > 0 && args[0] == "hub-pack-review" {
		return hubPackReviewCommand(ctx, s, args)
	}
	if len(args) > 0 && args[0] == "hub-plan" {
		return hubPlanCommand(ctx, s, args)
	}
	if len(args) > 0 && (args[0] == "hub-search" || args[0] == "hub-search-typed" || args[0] == "hub-run" || args[0] == "hub-export") {
		return hubCommand(ctx, s, args)
	}
	if len(args) > 0 && args[0] == "mine-trace-motifs" {
		return motifsCommand(ctx, s, args)
	}
	if len(args) > 0 && (args[0] == "synthesize-fanout" || args[0] == "verify-fanout" || args[0] == "verify-fanout-receipt") {
		return fanoutCommand(ctx, s, args)
	}
	if len(args) > 0 && (args[0] == "synthesize-guarded-pair" || args[0] == "verify-guarded-pair") {
		return guardedPairCommand(ctx, s, args)
	}
	if len(args) > 0 && args[0] == "literal-expression-candidates" {
		return literalExpressionCandidatesCommand(ctx, s, args)
	}
	if len(args) > 0 && args[0] == "literal-chain-candidates" {
		return literalChainCandidatesCommand(ctx, s, args)
	}
	if len(args) > 0 && (args[0] == "synthesize-expression" || args[0] == "verify-expression" || args[0] == "verify-expression-receipt") {
		return expressionCommand(ctx, s, args)
	}
	if len(args) > 0 && (args[0] == "synthesize-pair" || args[0] == "verify-pair") {
		return pairCommand(ctx, s, args)
	}
	if len(args) > 0 && (args[0] == "synthesize-chain" || args[0] == "verify-chain") {
		return chainCommand(ctx, s, args)
	}
	if len(args) > 0 {
		switch args[0] {
		case "budgeted-scored-experiment-select", "budgeted-scored-experiment-verify":
			return budgetedScoredExperimentCommand(ctx, s, args)
		case "scored-experiment-select", "scored-experiment-verify", "scored-experiment-verify-groups":
			return scoredExperimentCommand(ctx, s, args)
		case "repair-atom":
			return repairAtomCommand(ctx, s, args)
		case "experiment-select", "experiment-verify":
			return experimentCommand(ctx, s, args)
		case "listing-html-profile":
			return listingHTMLProfileCommand(ctx, s, args)
		case "listing-recipe":
			return listingRecipeCommand(ctx, s, args)
		case "property-report":
			return propertyReportCommand(ctx, s, args)
		case "property-capacity":
			return propertyCapacityCommand(ctx, args)
		case "property-import", "property-status":
			return propertyRegistryCommand(ctx, s, args)
		case "review-availability-intent":
			return availabilityIntentCommand(ctx, s, args, os.Stdin)
		case "atom-search":
			return atomSearch(s, args[1:])
		case "worker-tls-once":
			return workerTLSOnce(ctx, args, runSelfWorker)
		case "app-openapi":
			return appOpenAPICommand(ctx, s, args)
		case "app-invoke", "app-check-request", "app-route-workspace":
			return appInvokeCommand(ctx, s, args, os.Stdin)
		case "invoke-prefix":
			return invokePrefixCommand(ctx, s, args[1:], os.Stdin)
		case "worker-run-job":
			return workerJobCommand(ctx, s, args, os.Stdin)
		case "queue-submit", "queue-run":
			return queueLifecycleCommand(ctx, s, args)
		case "queue-cancel":
			return queueCancelCommand(ctx, s, args)
		case "queue-result":
			return queueResultCommand(ctx, args)
		case "queue-result-pinned":
			return queueResultPinnedCommand(ctx, args)
		case "queue-check-job":
			return queueCheckJobCommand(ctx, s, args)
		case "queue-match-job":
			return queueMatchJobCommand(ctx, args)
		case "queue-job-status":
			return queueJobStatusCommand(ctx, args)
		case "queue-status":
			return queueStatusCommand(ctx, args)
		case "inspect-interval":
			return inspectIntervalCommand(args)
		case "checkpoint-task-review", "checkpoint-task-start", "checkpoint-task-advance", "checkpoint-task-status", "checkpoint-task-result":
			return checkpointTaskCommand(ctx, s, args)
		case "checkpoint-start", "checkpoint-advance", "checkpoint-status", "checkpoint-result", "checkpoint-result-pinned":
			return checkpointCommand(ctx, s, args)
		case "event-worker-review", "event-worker-arm", "event-worker-signal", "event-worker-advance", "event-worker-status", "event-worker-cancel", "event-worker-run":
			return eventWorkerRouteCommand(ctx, s, args)
		case "event-arm", "event-signal", "event-tick", "event-cancel", "event-status", "event-result":
			return eventCommand(ctx, s, args)
		}
	}
	if len(args) > 0 && args[0] == "run-stats" {
		return runStatsCommand(ctx, s, args)
	}
	compiler := al.Compiler{Atoms: s}
	if len(args) == 1 {
		switch args[0] {
		case "atoms":
			return s.Catalog(), nil
		case "catalog":
			return compiler.Catalog(), nil
		case "operators":
			return al.Operators(), nil
		case "schema":
			return al.Schema(), nil
		}
	}
	if len(args) >= 2 && args[0] == "check-pack" {
		library := packs.New(s)
		for _, path := range args[1:] {
			b, e := read(path)
			if e != nil {
				return nil, e
			}
			if e = library.Install(b); e != nil {
				return nil, e
			}
		}
		return library.Catalog(), nil
	}
	if len(args) >= 2 && (args[0] == "check-app" || args[0] == "serve" || args[0] == "app-contract") {
		return appCommand(ctx, s, args)
	}
	if len(args) >= 1 && (args[0] == "app-lock" || args[0] == "verify-app-lock") {
		return appLockCommand(ctx, s, args)
	}
	if len(args) >= 1 && args[0] == "compare-app-request-admission" {
		return appAdmissionCompareCommand(ctx, s, args[1:])
	}
	if len(args) >= 1 && args[0] == "compare-app-contracts" {
		return appContractCompareCommand(ctx, s, args[1:])
	}
	if len(args) >= 1 && args[0] == "compare-app-replay" {
		return appShadowCommand(ctx, s, args)
	}
	if len(args) >= 1 && args[0] == "replay-app" {
		return appReplayCommand(ctx, s, args)
	}
	if len(args) == 2 && args[0] == "atom" {
		spec, ok := s.Lookup(args[1])
		if !ok {
			return nil, al.Reject(al.Version)
		}
		return spec, nil
	}
	if len(args) < 2 || (args[0] != "run" && args[0] != "validate" && args[0] != "explain") {
		return nil, al.Reject(al.Invalid)
	}
	opts, e := parseFormulaOptions(args[2:], args[0] != "explain", args[0] == "run")
	if e != nil {
		return nil, e
	}
	compiler, e = opts.compiler(s)
	if e != nil {
		return nil, e
	}
	b, e := read(args[1])
	if e != nil {
		return nil, e
	}
	p, e := textdsl.CompileDocumentJSON(b, compiler)
	if e != nil {
		return nil, e
	}
	if args[0] == "explain" {
		return p.Explain(), nil
	}
	if opts.input == "" {
		return al.Inputs{"valid": true, "hash": p.Hash()}, nil
	}
	b, e = read(opts.input)
	if e != nil {
		return nil, e
	}
	v, e := al.Decode(b)
	if e != nil {
		return nil, e
	}
	in, ok := v.(al.Inputs)
	if !ok {
		return nil, al.Reject(al.Invalid)
	}
	if args[0] == "validate" {
		if e := p.ValidateInputs(in); e != nil {
			return nil, e
		}
		return al.Inputs{"valid": true, "hash": p.Hash(), "inputs_checked": true}, nil
	}
	return p.Run(ctx, in)
}

func encodeFailure(stderr io.Writer, e error) int {
	var detail *al.Error
	if !errors.As(e, &detail) {
		detail = &al.Error{Code: al.Failed, Message: "command failed"}
	}
	json.NewEncoder(stderr).Encode(detail)
	return 1
}

func execute(ctx context.Context, args []string, out, stderr io.Writer) int {
	if len(args) > 0 && args[0] == "app-serve-reducer" {
		if err := appServeReducer(ctx, args, out); err != nil {
			return encodeFailure(stderr, err)
		}
		return 0
	}
	if len(args) >= 2 && args[0] == "serve" {
		opts, err := parseAppCLIOptions("serve", args[2:])
		if err != nil {
			return encodeFailure(stderr, err)
		}
		if opts.announce {
			r := std.Registry()
			if err := webdata.Register(r); err != nil {
				return encodeFailure(stderr, err)
			}
			if err := serveAnnounced(ctx, r.Snapshot(), args[1], opts, out); err != nil {
				return encodeFailure(stderr, err)
			}
			return 0
		}
	}

	if len(args) > 0 && args[0] == "mcp-stdio-app" {
		r := std.Registry()
		if err := webdata.Register(r); err != nil {
			return encodeFailure(stderr, err)
		}
		if err := mcpStdioApp(ctx, r.Snapshot(), args, os.Stdin, out); err != nil {
			return encodeFailure(stderr, err)
		}
		return 0
	}
	if len(args) > 0 && args[0] == "fold-jsonl" {
		if e := foldJSONLCommand(ctx, args, os.Stdin, out); e != nil {
			return encodeFailure(stderr, e)
		}
		return 0
	}
	if len(args) > 0 && args[0] == "run-jsonl-file" {
		if e := runJSONLFileCommand(ctx, args, os.Stdin); e != nil {
			return encodeFailure(stderr, e)
		}
		return 0
	}
	if len(args) > 0 && args[0] == "run-jsonl" {
		if e := runJSONLCommand(ctx, args, os.Stdin, out); e != nil {
			return encodeFailure(stderr, e)
		}
		return 0
	}
	if len(args) > 0 && args[0] == "queue-tls-serve" {
		if err := queueTLSServe(ctx, args, out); err != nil {
			return encodeFailure(stderr, err)
		}
		return 0
	}
	if len(args) > 0 && args[0] == "property-photo-preview" {
		if err := propertyPhotoPreview(ctx, args, out); err != nil {
			return encodeFailure(stderr, err)
		}
		return 0
	}
	if len(args) > 0 && args[0] == "property-serve" {
		r := std.Registry()
		if err := webdata.Register(r); err != nil {
			return encodeFailure(stderr, err)
		}
		if err := propertyServe(ctx, r.Snapshot(), args, out); err != nil {
			return encodeFailure(stderr, err)
		}
		return 0
	}
	if len(args) > 0 && args[0] == "studio" {
		if err := studioCommand(ctx, args, out); err != nil {
			return encodeFailure(stderr, err)
		}
		return 0
	}
	if len(args) > 0 && (args[0] == "watch-worker-service-check" || args[0] == "watch-worker-service-package" || args[0] == "watch-worker-service-status") {
		if err := workerServicePackageCommand(ctx, args, out); err != nil {
			return encodeFailure(stderr, err)
		}
		return 0
	}
	if len(args) > 0 && args[0] == "watch-worker-service" {
		if err := watchWorkerService(ctx, args, out); err != nil {
			return encodeFailure(stderr, err)
		}
		return 0
	}
	if len(args) > 0 && args[0] == "watch" {
		if err := watch(ctx, args, out); err != nil {
			return encodeFailure(stderr, err)
		}
		return 0
	}
	v, e := command(ctx, args)
	if e != nil {
		// A verification failure can occur after a guarded click. Leave
		// stdout empty and preserve only the transport state on stderr.
		if result, ok := v.(webdata.BrowserResult); ok && result.Mode == "live" && (result.Delivery != "" || result.Recheck) {
			json.NewEncoder(stderr).Encode(al.Inputs{"code": al.CodeOf(e), "message": "Browser verification incomplete",
				"delivery": result.Delivery, "recheck": result.Recheck})
			return 1
		}
		return encodeFailure(stderr, e)
	}
	if source, ok := v.(renderedText); ok {
		if n, err := out.Write(source); err != nil || n != len(source) {
			return 1
		}
		return 0
	}
	if json.NewEncoder(out).Encode(v) != nil {
		return 1
	}
	return 0
}

func main() {
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	var code int
	if len(os.Args) == 2 && os.Args[1] == "invoke" {
		code = invoke(ctx, os.Stdin, os.Stdout, os.Stderr)
	} else {
		code = execute(ctx, os.Args[1:], os.Stdout, os.Stderr)
	}
	cancel()
	os.Exit(code)
}
