// Package std supplies explicitly registered, deterministic data operations.
package std

import (
	"cmp"
	"context"
	"reflect"
	"sort"
	"strings"

	al "github.com/dizelbox-netizen/atomloom"
)

type handler func(al.Inputs) (any, error)

func add(r *al.Registry, name string, ports al.Ports, out al.Kind, fn handler) error {
	return r.Register(al.Func{Descriptor: al.Spec{Name: name, Version: "1.0.0", Inputs: ports, Output: out, Effect: al.Pure}, Apply: func(_ context.Context, i al.Inputs) (any, error) { return fn(i) }})
}

func Registry() *al.Registry {
	r := new(al.Registry)
	if err := Register(r); err != nil {
		panic(err)
	}
	return r
}

func Register(r *al.Registry) error {
	if err := registerSurveyWave147(r); err != nil {
		return err
	}
	if err := registerLatticeWave141(r); err != nil {
		return err
	}
	if err := registerExpressionWave142(r); err != nil {
		return err
	}
	if err := registerPlanarWave143(r); err != nil {
		return err
	}
	if err := registerDecisionWave144(r); err != nil {
		return err
	}
	if err := registerOptCertWave137(r); err != nil {
		return err
	}
	if err := registerProcessWave138(r); err != nil {
		return err
	}
	if err := registerCFGWave139(r); err != nil {
		return err
	}
	if err := registerDiscretizationWave140(r); err != nil {
		return err
	}
	if err := registerTerrainWave133(r); err != nil {
		return err
	}
	if err := registerExperimentWave134(r); err != nil {
		return err
	}
	if err := registerMediaWave135(r); err != nil {
		return err
	}
	if err := registerRelationalTestingWave136(r); err != nil {
		return err
	}
	if err := registerEditorWave129(r); err != nil {
		return err
	}
	if err := registerSynthesisWave130(r); err != nil {
		return err
	}
	if err := registerBibliographyWave131(r); err != nil {
		return err
	}
	if err := registerReproducibilityWave132(r); err != nil {
		return err
	}
	if err := registerIdentityWave125(r); err != nil {
		return err
	}
	if err := registerAPIWireWave126(r); err != nil {
		return err
	}
	if err := registerObservationalWave127(r); err != nil {
		return err
	}
	if err := registerMeasurementWave128(r); err != nil {
		return err
	}
	if err := registerResearchWave121(r); err != nil {
		return err
	}
	if err := registerNumericalWave122(r); err != nil {
		return err
	}
	if err := registerMessagingWave123(r); err != nil {
		return err
	}
	if err := registerRelationalWave124(r); err != nil {
		return err
	}
	if err := registerPolicyWave117(r); err != nil {
		return err
	}
	if err := registerWorkflowWave118(r); err != nil {
		return err
	}
	if err := registerLedgerWave119(r); err != nil {
		return err
	}
	if err := registerAstronomyWave120(r); err != nil {
		return err
	}
	if err := registerCorpusWave109(r); err != nil {
		return err
	}
	if err := registerKnowledgeWave110(r); err != nil {
		return err
	}
	if err := registerQueueModelWave111(r); err != nil {
		return err
	}
	if err := registerTimeseriesWave112(r); err != nil {
		return err
	}
	if err := registerPlanningWave105(r); err != nil {
		return err
	}
	if err := registerDOMWave106(r); err != nil {
		return err
	}
	if err := registerSynthesisWave107(r); err != nil {
		return err
	}
	if err := registerObservabilityWave108(r); err != nil {
		return err
	}
	if err := registerPrivacyWave101(r); err != nil {
		return err
	}
	if err := registerFormalWave102(r); err != nil {
		return err
	}
	if err := registerExperimentWave103(r); err != nil {
		return err
	}
	if err := registerIngestionWave104(r); err != nil {
		return err
	}
	if err := registerStorageWave99(r); err != nil {
		return err
	}
	if err := registerCollectiveWave97(r); err != nil {
		return err
	}
	if err := registerQuantumWave95(r); err != nil {
		return err
	}
	if err := registerInspectionWave93(r); err != nil {
		return err
	}
	if err := registerEnergyWave91(r); err != nil {
		return err
	}
	if err := registerLayoutWave89(r); err != nil {
		return err
	}
	if err := registerQueueingWave87(r); err != nil {
		return err
	}
	if err := registerTensorWave85(r); err != nil {
		return err
	}
	if err := registerTestEngineeringWave83(r); err != nil {
		return err
	}
	if err := registerPackageWave81(r); err != nil {
		return err
	}
	if err := registerLogisticsWave79(r); err != nil {
		return err
	}
	if err := registerWorksheetWave77(r); err != nil {
		return err
	}
	if err := registerRasterScienceWave75(r); err != nil {
		return err
	}
	if err := registerConsistencyWave73(r); err != nil {
		return err
	}
	if err := registerTextWave71(r); err != nil {
		return err
	}
	if err := registerGeometryWave69(r); err != nil {
		return err
	}
	if err := registerConstraintWave67(r); err != nil {
		return err
	}
	if err := registerFiniteModelWave65(r); err != nil {
		return err
	}
	if err := registerFiniteGameWave63(r); err != nil {
		return err
	}
	if err := registerSystemsReplayWave61(r); err != nil {
		return err
	}
	if err := registerTransferIntegrityWave59(r); err != nil {
		return err
	}
	if err := registerSpatialCADWave100(r); err != nil {
		return err
	}
	if err := registerHierarchyWave98(r); err != nil {
		return err
	}
	if err := registerCombinatorialWave96(r); err != nil {
		return err
	}
	if err := registerCodecWave94(r); err != nil {
		return err
	}
	if err := registerTopologyWave92(r); err != nil {
		return err
	}
	if err := registerNetworkWave90(r); err != nil {
		return err
	}
	if err := registerDSPWave88(r); err != nil {
		return err
	}
	if err := registerFactorWave86(r); err != nil {
		return err
	}
	if err := registerSpectralWave84(r); err != nil {
		return err
	}
	if err := registerSamplingWave82(r); err != nil {
		return err
	}
	if err := registerRobustWave80(r); err != nil {
		return err
	}
	if err := registerMiningWave78(r); err != nil {
		return err
	}
	if err := registerScienceWave76(r); err != nil {
		return err
	}
	if err := registerDecisionWave74(r); err != nil {
		return err
	}
	if err := registerFinanceWave72(r); err != nil {
		return err
	}
	if err := registerMLWave70(r); err != nil {
		return err
	}
	if err := registerTimeSeriesWave68(r); err != nil {
		return err
	}
	if err := registerReliabilityWave66(r); err != nil {
		return err
	}
	if err := registerSpatialWave64(r); err != nil {
		return err
	}
	if err := registerCausalWave62(r); err != nil {
		return err
	}
	if err := registerMeasurementWave60(r); err != nil {
		return err
	}
	if err := registerRelationalSchemaWave58(r); err != nil {
		return err
	}
	if err := registerPlanningWave57(r); err != nil {
		return err
	}
	if err := registerStreamObservabilityWave56(r); err != nil {
		return err
	}
	if err := registerWebContractWave55(r); err != nil {
		return err
	}
	if err := registerRasterMaskWave54(r); err != nil {
		return err
	}
	if err := registerFiniteProtocolWave53(r); err != nil {
		return err
	}
	if err := registerExactResearchWave52(r); err != nil {
		return err
	}
	if err := registerDocumentRetrievalWave51(r); err != nil {
		return err
	}
	if err := registerGraphDiagnosticsWave50(r); err != nil {
		return err
	}
	if err := registerSavedFormatsWave48(r); err != nil {
		return err
	}
	if err := registerDataTransformWave48(r); err != nil {
		return err
	}
	if err := registerExactResearchWave48(r); err != nil {
		return err
	}
	if e := registerExactOperationalWave48(r); e != nil {
		return e
	}
	if err := registerSavedFormatsWave49(r); err != nil {
		return err
	}
	if err := registerDataTransformWave49(r); err != nil {
		return err
	}
	if err := registerExactResearchWave49(r); err != nil {
		return err
	}
	if e := registerExactOperationalWave47(r); e != nil {
		return e
	}
	if err := registerDataTransformWave47(r); err != nil {
		return err
	}
	if err := registerSavedFormatsWave47(r); err != nil {
		return err
	}
	if err := registerExactResearchWave47(r); err != nil {
		return err
	}
	if e := registerExactOperationalWave46(r); e != nil {
		return e
	}
	if err := registerDataTransformWave46(r); err != nil {
		return err
	}
	if err := registerSavedFormatsWave46(r); err != nil {
		return err
	}
	if err := registerExactResearchWave46(r); err != nil {
		return err
	}
	if e := registerExactOperationalWave45(r); e != nil {
		return e
	}
	if err := registerDataTransformWave45(r); err != nil {
		return err
	}
	if err := registerSavedFormatsWave45(r); err != nil {
		return err
	}
	if err := registerExactResearchWave45(r); err != nil {
		return err
	}
	if e := registerExactOperationalWave44(r); e != nil {
		return e
	}
	if err := registerDataTransformWave44(r); err != nil {
		return err
	}
	if err := registerSavedFormatsWave44(r); err != nil {
		return err
	}
	if err := registerExactResearchWave44(r); err != nil {
		return err
	}
	if e := registerExactCoordinationModels(r); e != nil {
		return e
	}
	if err := registerDataTransformWave43(r); err != nil {
		return err
	}
	if err := registerSavedTFRecordGLBAvro(r); err != nil {
		return err
	}
	if err := registerExactCausalReliability(r); err != nil {
		return err
	}
	if e := registerExactOperationalProtocols(r); e != nil {
		return e
	}
	if err := registerDataTransformWave42(r); err != nil {
		return err
	}
	if err := registerSavedPCDNiftiDDS(r); err != nil {
		return err
	}
	if err := registerExactCalibrationDesign(r); err != nil {
		return err
	}
	if e := registerExactOperationalDiagnostics(r); e != nil {
		return e
	}
	if err := registerDataTransformWave41(r); err != nil {
		return err
	}
	if err := registerSavedGISVolume(r); err != nil {
		return err
	}
	if err := registerExactRankEvidence(r); err != nil {
		return err
	}
	if e := registerExactOperationalRuntimeModels(r); e != nil {
		return e
	}
	if err := registerDataTransformWave40(r); err != nil {
		return err
	}
	if err := registerSavedIndexedWaveMap(r); err != nil {
		return err
	}
	if err := registerExactStatisticalDesign(r); err != nil {
		return err
	}
	if e := registerExactOperationalCosts(r); e != nil {
		return e
	}
	if err := registerDataTransformWave39(r); err != nil {
		return err
	}
	if err := registerSavedCUEY4M(r); err != nil {
		return err
	}
	if err := registerExactFiniteModel(r); err != nil {
		return err
	}
	if e := registerExactOperationalModels(r); e != nil {
		return e
	}
	if err := registerDataTransformWave38(r); err != nil {
		return err
	}
	if err := registerSavedASCIIASN1(r); err != nil {
		return err
	}
	if err := registerExactModelInference(r); err != nil {
		return err
	}
	if e := registerExactOperationalComposition(r); e != nil {
		return e
	}
	if err := registerDataTransformWave37(r); err != nil {
		return err
	}
	if err := registerSavedLineInterchange(r); err != nil {
		return err
	}
	if err := registerExactInverseDesign(r); err != nil {
		return err
	}
	if e := registerExactOperationalPatterns(r); e != nil {
		return e
	}
	if err := registerDataTransformWave36(r); err != nil {
		return err
	}
	if err := registerSavedLegacyWriters(r); err != nil {
		return err
	}
	if err := registerExactMomentsHermite(r); err != nil {
		return err
	}
	if e := registerExactOperationsAudit(r); e != nil {
		return e
	}
	if err := registerDataTransformWave35(r); err != nil {
		return err
	}
	if err := registerSavedXMLInterchange(r); err != nil {
		return err
	}
	if err := registerExactScientificModel(r); err != nil {
		return err
	}
	if e := registerExactStructurePlans(r); e != nil {
		return e
	}
	if err := registerDataTransformWave34(r); err != nil {
		return err
	}
	if err := registerSavedTextProfiles(r); err != nil {
		return err
	}
	if err := registerExactModelComposition(r); err != nil {
		return err
	}
	if e := registerExactOperationalStructures(r); e != nil {
		return e
	}
	if err := registerDataTransformWave33(r); err != nil {
		return err
	}
	if err := registerSavedRasterProfiles(r); err != nil {
		return err
	}
	if err := registerExactTransformsSurvival(r); err != nil {
		return err
	}
	if e := registerExactDecisionPlans(r); e != nil {
		return e
	}
	if err := registerDataTransformWave32(r); err != nil {
		return err
	}
	if err := registerSavedCompressionArmor(r); err != nil {
		return err
	}
	if err := registerExactStencilsMatched(r); err != nil {
		return err
	}
	if e := registerExactOperationalDesigns(r); e != nil {
		return e
	}
	if err := registerDataTransformWave31(r); err != nil {
		return err
	}
	if err := registerSavedCompressionTags(r); err != nil {
		return err
	}
	if err := registerExactStudyDiagnostics(r); err != nil {
		return err
	}
	if e := registerExactOperationalTraces(r); e != nil {
		return e
	}
	if err := registerDataTransformWave30(r); err != nil {
		return err
	}
	if err := registerSavedArchiveCodec(r); err != nil {
		return err
	}
	if err := registerExactAgreementSurvival(r); err != nil {
		return err
	}
	if e := registerExactResourceWitnesses(r); e != nil {
		return e
	}
	if err := registerDataTransformWave29(r); err != nil {
		return err
	}
	if err := registerSavedPacketIcon(r); err != nil {
		return err
	}
	if err := registerExactDiscreteTransforms(r); err != nil {
		return err
	}
	if e := registerExactWorkPlanning(r); e != nil {
		return e
	}
	if err := registerDataTransformWave28(r); err != nil {
		return err
	}
	if err := registerSavedScientificFrames(r); err != nil {
		return err
	}
	if err := registerExactProbabilityEventPlanning(r); err != nil {
		return err
	}
	if e := registerExactOperationalFeasibility(r); e != nil {
		return e
	}
	if err := registerDataTransformWave27(r); err != nil {
		return err
	}
	if err := registerSavedRasterAudio(r); err != nil {
		return err
	}
	if err := registerExactAdvancedLinearAlgebra(r); err != nil {
		return err
	}
	if e := registerExactOperationalLedgers(r); e != nil {
		return e
	}
	if err := registerDataTransformWave26(r); err != nil {
		return err
	}
	if err := registerSavedContainerWriters(r); err != nil {
		return err
	}
	if err := registerExactRationalApproximation(r); err != nil {
		return err
	}
	if e := registerExactOperationalBounds(r); e != nil {
		return e
	}
	if err := registerDataTransformWave25(r); err != nil {
		return err
	}
	if err := registerSavedGeometryWriters(r); err != nil {
		return err
	}
	if err := registerExactAlgebraAnalysis(r); err != nil {
		return err
	}
	if e := registerExactDesignDiagnostics(r); e != nil {
		return e
	}
	if err := registerDataTransformWave24(r); err != nil {
		return err
	}
	if err := registerSavedSampleWriters(r); err != nil {
		return err
	}
	if err := registerExactGraphOptimization(r); err != nil {
		return err
	}
	if e := registerExactResearchEvidence(r); e != nil {
		return e
	}
	if err := registerDataTransformWave23(r); err != nil {
		return err
	}
	if err := registerSavedBusinessWriters(r); err != nil {
		return err
	}
	if err := registerExactCombinatorialPlanning(r); err != nil {
		return err
	}
	if e := registerExactOperationalCurves(r); e != nil {
		return e
	}
	if err := registerDataTransformWave22(r); err != nil {
		return err
	}
	if err := registerSavedFramedBatch(r); err != nil {
		return err
	}
	if err := registerExactGeometryOptimization(r); err != nil {
		return err
	}
	if e := registerRobustOperationsEvidence(r); e != nil {
		return e
	}
	if err := registerDataTransformWave21(r); err != nil {
		return err
	}
	if err := registerSavedRDFFontBatch(r); err != nil {
		return err
	}
	if err := registerExactSignalSegmentation(r); err != nil {
		return err
	}
	if e := registerExactOpsAttribution(r); e != nil {
		return e
	}
	if err := registerDataTransformWave20(r); err != nil {
		return err
	}
	if err := registerSavedStructuredBatch(r); err != nil {
		return err
	}
	if err := registerExactProbabilityMatching(r); err != nil {
		return err
	}
	if e := registerExactOperationalDecisions(r); e != nil {
		return e
	}
	if err := registerDataTransformWave19(r); err != nil {
		return err
	}
	if err := registerSavedInteropBatch(r); err != nil {
		return err
	}
	if err := registerExactCorrelationDecisions(r); err != nil {
		return err
	}
	if err := registerExactMonitoringEvidence(r); err != nil {
		return err
	}
	if err := registerDataTransformWave18(r); err != nil {
		return err
	}
	if err := registerSavedBibliographicWriters(r); err != nil {
		return err
	}
	if err := registerExactDesignPlanning(r); err != nil {
		return err
	}
	if err := registerExactOperationsMetrics(r); err != nil {
		return err
	}
	if err := registerDataTransformWave17(r); err != nil {
		return err
	}
	if err := registerSavedBibliographicBatch(r); err != nil {
		return err
	}
	if err := registerExactExperimentOptimization(r); err != nil {
		return err
	}
	if err := registerSavedCIMeasurements(r); err != nil {
		return err
	}
	if err := registerDataTransformWave16(r); err != nil {
		return err
	}
	if err := registerSavedBusinessBatch(r); err != nil {
		return err
	}
	if err := registerExactRandomizationOptimization(r); err != nil {
		return err
	}
	if err := registerSavedLinuxCapacity(r); err != nil {
		return err
	}
	if err := registerDataTransformWave15(r); err != nil {
		return err
	}
	if err := registerSavedWireWriterBatch(r); err != nil {
		return err
	}
	if err := registerExactProbabilitySeries(r); err != nil {
		return err
	}
	if err := registerSavedLinuxRuntime(r); err != nil {
		return err
	}
	if err := registerDataTransformWave14(r); err != nil {
		return err
	}
	if err := registerSavedRecordBatch(r); err != nil {
		return err
	}
	if err := registerExactNumberTheory(r); err != nil {
		return err
	}
	if err := registerExactPlanarGeometryExtended(r); err != nil {
		return err
	}
	if err := registerSavedToolMeasurements(r); err != nil {
		return err
	}
	if err := registerDataTransformWave13(r); err != nil {
		return err
	}
	if err := registerSavedFormatsBatch(r); err != nil {
		return err
	}
	if err := registerExactPlanarGeometry(r); err != nil {
		return err
	}
	if err := registerSavedLinuxResource(r); err != nil {
		return err
	}
	if err := registerDataTransformWave12(r); err != nil {
		return err
	}
	if err := registerSavedSampleBatch(r); err != nil {
		return err
	}
	if err := registerExactOptimizationModels(r); err != nil {
		return err
	}
	if e := registerSavedDeveloperProfiles(r); e != nil {
		return e
	}
	if err := registerDataTransformWave11(r); err != nil {
		return err
	}
	if err := registerSavedRadixBatch(r); err != nil {
		return err
	}
	if err := registerExactSeriesDiagnostics(r); err != nil {
		return err
	}
	if err := registerSavedEncodingWriters(r); err != nil {
		return err
	}
	if err := registerDataTransformWave10(r); err != nil {
		return err
	}
	if err := registerSavedScienceBatch(r); err != nil {
		return err
	}
	if err := registerExactCombinatorics(r); err != nil {
		return err
	}
	if err := registerSavedByteTransforms(r); err != nil {
		return err
	}
	if err := registerDataTransformWave9(r); err != nil {
		return err
	}
	if err := registerSavedInterchangeBatch(r); err != nil {
		return err
	}
	if err := registerExactSequenceComputation(r); err != nil {
		return err
	}
	if err := registerSavedArtifactRows(r); err != nil {
		return err
	}
	if err := registerDataTransformWave8(r); err != nil {
		return err
	}
	if err := registerSavedMeshBatch(r); err != nil {
		return err
	}
	if err := registerExactComputationExtended(r); err != nil {
		return err
	}
	if e := registerSavedConfigAudits(r); e != nil {
		return e
	}
	if err := registerDataTransformWave7(r); err != nil {
		return err
	}
	if err := registerSavedCodecBatch(r); err != nil {
		return err
	}
	if err := registerExactAlgebra(r); err != nil {
		return err
	}
	if e := registerSavedByteTools(r); e != nil {
		return e
	}
	if err := registerDataTransformWave6(r); err != nil {
		return err
	}
	if err := registerSavedBinaryBatch(r); err != nil {
		return err
	}
	if err := registerExactComputation(r); err != nil {
		return err
	}
	if e := registerDeveloperTransforms(r); e != nil {
		return e
	}
	if err := registerDataTransformWave5(r); err != nil {
		return err
	}
	if err := registerSavedTransformBatch(r); err != nil {
		return err
	}
	if err := registerResearchInference(r); err != nil {
		return err
	}
	if e := registerSavedDeveloperDiagnostics(r); e != nil {
		return e
	}
	if err := registerDataTemporalWave4(r); err != nil {
		return err
	}
	if err := registerSavedMetadataBatch(r); err != nil {
		return err
	}
	if err := registerResearchComparison(r); err != nil {
		return err
	}
	if e := registerSavedDeveloperArtifacts(r); e != nil {
		return e
	}
	if err := registerDataTemporalWave3(r); err != nil {
		return err
	}
	if err := registerSavedContainerBatch(r); err != nil {
		return err
	}
	if err := registerResearchExtended(r); err != nil {
		return err
	}
	if e := registerSavedDeveloperFormats(r); e != nil {
		return e
	}
	if err := registerDataTemporalWave2(r); err != nil {
		return err
	}
	if err := registerSavedFormatBatch(r); err != nil {
		return err
	}
	if err := registerResearchExactMetrics(r); err != nil {
		return err
	}
	if e := registerSavedObservability(r); e != nil {
		return e
	}
	if err := registerDataTemporalBatch(r); err != nil {
		return err
	}
	if err := registerSavedDocumentBatch(r); err != nil {
		return err
	}
	if e := registerSVGBar(r); e != nil {
		return e
	}
	if e := registerWordMLTextDOCX(r); e != nil {
		return e
	}
	if e := registerMailReportEML(r); e != nil {
		return e
	}
	if e := registerXLSXText(r); e != nil {
		return e
	}
	if e := registerWAVPCM16MonoSummary(r); e != nil {
		return e
	}
	if e := registerWAVPCM16StereoBalance(r); e != nil {
		return e
	}
	if e := registerWAVPCM16Quiet(r); e != nil {
		return e
	}
	if e := registerWAVPCM16Levels(r); e != nil {
		return e
	}
	if e := registerWAVPCM16(r); e != nil {
		return e
	}
	if e := registerGeoAreas(r); e != nil {
		return e
	}
	if e := registerODFText(r); e != nil {
		return e
	}
	if e := registerWordML(r); e != nil {
		return e
	}
	if e := registerCivilWallMinutes(r); e != nil {
		return e
	}
	if e := registerCivilRecurrence(r); e != nil {
		return e
	}
	if e := registerPrometheusText(r); e != nil {
		return e
	}
	if e := registerSQLiteIndexProjection(r); e != nil {
		return e
	}
	if e := registerSQLiteForeignKeyProjection(r); e != nil {
		return e
	}
	if e := registerSQLiteSchemaProjection(r); e != nil {
		return e
	}
	if e := registerSQLiteQueryPlanProjection(r); e != nil {
		return e
	}
	if e := registerSQLitePlans(r); e != nil {
		return e
	}
	if e := registerRecordFrontier(r); e != nil {
		return e
	}
	if e := registerWorkCalendar(r); e != nil {
		return e
	}
	if e := registerIntegerSeries(r); e != nil {
		return e
	}
	if e := registerCPIONewc(r); e != nil {
		return e
	}
	if e := registerTAR(r); e != nil {
		return e
	}
	if e := registerTextNormalize(r); e != nil {
		return e
	}
	if e := registerGeoProximity(r); e != nil {
		return e
	}
	if err := registerKeyedValidity(r); err != nil {
		return err
	}
	if err := registerResolveFieldsBySource(r); err != nil {
		return err
	}
	if err := registerSourceAgreement(r); err != nil {
		return err
	}
	if err := registerScopedPresence(r); err != nil {
		return err
	}
	if err := registerMetricsFreshness(r); err != nil {
		return err
	}
	if err := registerCapacitySchedule(r); err != nil {
		return err
	}
	if err := registerArrayMatrix(r); err != nil {
		return err
	}
	if err := registerArraySequence(r); err != nil {
		return err
	}
	if err := registerRecordPivot(r); err != nil {
		return err
	}
	if err := registerSparsePivot(r); err != nil {
		return err
	}
	if err := registerGraphCycleImpact(r); err != nil {
		return err
	}
	if err := registerGraphComponents(r); err != nil {
		return err
	}
	if err := registerBipartiteMinCost(r); err != nil {
		return err
	}
	if err := registerBipartiteMatch(r); err != nil {
		return err
	}
	if err := registerGraphPathDiagnostics(r); err != nil {
		return err
	}
	if err := registerGraphCheckSchedule(r); err != nil {
		return err
	}
	if err := registerGraphListSchedule(r); err != nil {
		return err
	}
	if err := registerDependencyGraph(r); err != nil {
		return err
	}
	if err := registerObservedSchema(r); err != nil {
		return err
	}
	if err := registerRecordOrder(r); err != nil {
		return err
	}
	if err := registerRecordShape(r); err != nil {
		return err
	}
	if err := registerHistogram(r); err != nil {
		return err
	}
	if err := registerLatestRecords(r); err != nil {
		return err
	}
	if err := registerGroupBuckets(r); err != nil {
		return err
	}
	if err := registerDistinctGroups(r); err != nil {
		return err
	}
	if err := registerRecordGroupStats(r); err != nil {
		return err
	}
	if err := registerRecordContractAudit(r); err != nil {
		return err
	}
	if err := registerCompoundReferenceAudit(r); err != nil {
		return err
	}
	if err := registerPurgeWindows(r); err != nil {
		return err
	}
	if err := registerCursorWalkAudit(r); err != nil {
		return err
	}
	if err := registerKeyedIntervalAudit(r); err != nil {
		return err
	}
	if err := registerSessionBucketAudit(r); err != nil {
		return err
	}
	if err := registerBipartiteCandidateAudit(r); err != nil {
		return err
	}
	if err := registerPartitionIsolationAudit(r); err != nil {
		return err
	}
	if err := registerFunctionalDependency(r); err != nil {
		return err
	}
	if err := registerSequenceFrontier(r); err != nil {
		return err
	}
	if err := registerSequenceReconciliation(r); err != nil {
		return err
	}
	if err := registerRollforward(r); err != nil {
		return err
	}
	if err := registerPortablePathAudit(r); err != nil {
		return err
	}
	if err := registerJoinPreflight(r); err != nil {
		return err
	}
	if err := registerTagOverlap(r); err != nil {
		return err
	}
	if err := registerRecordsJoins(r); err != nil {
		return err
	}
	if err := registerReleaseDeadlines(r); err != nil {
		return err
	}
	if err := registerObservationRevisions(r); err != nil {
		return err
	}
	if err := registerRecordsKnownAsOf(r); err != nil {
		return err
	}
	if err := registerRecordsAsOf(r); err != nil {
		return err
	}
	if err := registerHistory(r); err != nil {
		return err
	}
	if err := registerScalarExtract(r); err != nil {
		return err
	}
	if err := registerRecordPointerStrings(r); err != nil {
		return err
	}
	if err := registerRecordAlignment(r); err != nil {
		return err
	}
	if err := registerSnapshotDiff(r); err != nil {
		return err
	}
	if err := registerSnapshotFieldChanges(r); err != nil {
		return err
	}
	if err := registerSnapshotFieldSummary(r); err != nil {
		return err
	}
	if err := registerObservationHistory(r); err != nil {
		return err
	}
	if err := registerUTF16Decode(r); err != nil {
		return err
	}
	if err := registerWindows1251Decode(r); err != nil {
		return err
	}
	if err := registerUTF16Encode(r); err != nil {
		return err
	}
	if err := registerGeoPointsJSON(r); err != nil {
		return err
	}
	if err := registerGeoPolygonJSON(r); err != nil {
		return err
	}
	if err := registerINI(r); err != nil {
		return err
	}
	if err := registerCalendarICS(r); err != nil {
		return err
	}
	if err := registerVCard(r); err != nil {
		return err
	}
	if err := registerXMLImport(r); err != nil {
		return err
	}
	if err := registerXMLExport(r); err != nil {
		return err
	}
	if err := registerSnapshotApply(r); err != nil {
		return err
	}
	if err := registerJSONPathProfile(r); err != nil {
		return err
	}
	if err := registerJSONIntake(r); err != nil {
		return err
	}
	if err := registerJSONSeq(r); err != nil {
		return err
	}
	if err := registerJSONLinesEncode(r); err != nil {
		return err
	}
	if err := registerJSONStructureValidation(r); err != nil {
		return err
	}
	if err := registerJSONStructureComparison(r); err != nil {
		return err
	}
	if err := registerJSONLAudit(r); err != nil {
		return err
	}
	if err := registerMailHeaders(r); err != nil {
		return err
	}
	if err := registerMailMultipartInventory(r); err != nil {
		return err
	}
	if err := registerMailPlainBody(r); err != nil {
		return err
	}
	if err := registerJSONLeafEdits(r); err != nil {
		return err
	}
	if err := registerRecordsThreeWayMerge(r); err != nil {
		return err
	}
	if err := registerJSONThreeWayMerge(r); err != nil {
		return err
	}
	if err := registerJSONPaths(r); err != nil {
		return err
	}
	if err := registerJSONLeafPaths(r); err != nil {
		return err
	}
	if err := registerZIPChanges(r); err != nil {
		return err
	}
	if err := registerZIP(r); err != nil {
		return err
	}
	if err := registerZIPContentManifest(r); err != nil {
		return err
	}
	if err := registerZIPCreate(r); err != nil {
		return err
	}
	if err := registerGZIP(r); err != nil {
		return err
	}
	if err := moneyArithmetic(r); err != nil {
		return err
	}
	if err := moneyAllocation(r); err != nil {
		return err
	}
	if err := metricSamples(r); err != nil {
		return err
	}
	if err := registerRecordCoalesce(r); err != nil {
		return err
	}
	if err := registerAliasChains(r); err != nil {
		return err
	}
	if err := registerValueAliases(r); err != nil {
		return err
	}
	if err := registerIntervalPairing(r); err != nil {
		return err
	}
	if e := registerIntervalOverlapCount(r); e != nil {
		return e
	}
	if err := registerIntervalAllPairing(r); err != nil {
		return err
	}
	if err := registerCompoundCount(r); err != nil {
		return err
	}
	if err := registerRecordMultisetDiff(r); err != nil {
		return err
	}
	if err := registerRecordPointers(r); err != nil {
		return err
	}
	if err := registerTextLineRecords(r); err != nil {
		return err
	}
	if err := registerGroupLag(r); err != nil {
		return err
	}
	if err := registerGroupRollingSum(r); err != nil {
		return err
	}
	if err := registerGroupRunningSum(r); err != nil {
		return err
	}
	if err := registerGroupedWeightedMean(r); err != nil {
		return err
	}
	if err := registerLocalDecimal(r); err != nil {
		return err
	}
	if err := registerDeclaredFieldChanges(r); err != nil {
		return err
	}
	if err := registerRecordsForwardFill(r); err != nil {
		return err
	}
	if err := registerDependencyReadyAfter(r); err != nil {
		return err
	}
	if err := registerImageDimensions(r); err != nil {
		return err
	}
	if err := registerNetpbmPNG(r); err != nil {
		return err
	}
	if err := registerResizePNG(r); err != nil {
		return err
	}
	if err := registerPNGDiff(r); err != nil {
		return err
	}
	if err := registerPNGAlphaPad(r); err != nil {
		return err
	}
	if err := registerCropPNG(r); err != nil {
		return err
	}
	if err := registerRotatePNG(r); err != nil {
		return err
	}
	if err := registerTilePNG(r); err != nil {
		return err
	}
	if err := registerJPEGOrientation(r); err != nil {
		return err
	}
	if err := registerRasterHeader(r); err != nil {
		return err
	}
	if err := registerColumnTextProfile(r); err != nil {
		return err
	}
	if err := trailingTimeMetrics(r); err != nil {
		return err
	}
	if err := timeSessions(r); err != nil {
		return err
	}
	if err := registerEventTickMatching(r); err != nil {
		return err
	}
	if err := metricSeries(r); err != nil {
		return err
	}
	if err := registerParcel(r); err != nil {
		return err
	}
	if err := registerUnitConversion(r); err != nil {
		return err
	}
	if err := registerBivariateInt(r); err != nil {
		return err
	}
	if err := registerKaplanMeier(r); err != nil {
		return err
	}
	if err := registerMetricsHysteresis(r); err != nil {
		return err
	}
	if err := registerPairedOrder(r); err != nil {
		return err
	}
	if err := registerPairedSignTest(r); err != nil {
		return err
	}
	if err := registerBinaryScoreMetrics(r); err != nil {
		return err
	}
	if err := registerPairedResample(r); err != nil {
		return err
	}
	if err := registerPValueAdjustment(r); err != nil {
		return err
	}
	if err := registerDistributionCompare(r); err != nil {
		return err
	}
	if err := registerProbabilityCalibration(r); err != nil {
		return err
	}
	if err := registerKnapsack(r); err != nil {
		return err
	}
	if err := registerClassificationConfusion(r); err != nil {
		return err
	}
	if err := registerPairedClassificationTransitions(r); err != nil {
		return err
	}
	if err := registerMetricsCUSUM(r); err != nil {
		return err
	}
	if err := registerRobustMetrics(r); err != nil {
		return err
	}
	if err := registerFreshBandRuns(r); err != nil {
		return err
	}
	if err := registerTimeWeightedQuantiles(r); err != nil {
		return err
	}
	if err := registerStepSeries(r); err != nil {
		return err
	}
	if err := registerMetricReconciliation(r); err != nil {
		return err
	}
	if err := registerTimeBuckets(r); err != nil {
		return err
	}
	if err := registerRegularBuckets(r); err != nil {
		return err
	}
	if err := registerWeightedRank(r); err != nil {
		return err
	}
	if err := registerTraceContext(r); err != nil {
		return err
	}
	if err := registerSSE(r); err != nil {
		return err
	}
	if err := registerSyslog(r); err != nil {
		return err
	}
	if err := registerTimeAvailability(r); err != nil {
		return err
	}
	if err := registerWeightedCapacity(r); err != nil {
		return err
	}
	if err := registerSequenceAudit(r); err != nil {
		return err
	}
	if err := registerStateTransitions(r); err != nil {
		return err
	}
	if err := registerStateCompare(r); err != nil {
		return err
	}
	if err := registerInternalIntervalGaps(r); err != nil {
		return err
	}
	if err := registerWalkForward(r); err != nil {
		return err
	}
	if err := registerIntervalTime(r); err != nil {
		return err
	}
	if err := registerCivilInterop(r); err != nil {
		return err
	}
	if err := registerCivil(r); err != nil {
		return err
	}
	if err := registerPlainMarkdown(r); err != nil {
		return err
	}
	if err := registerSRT(r); err != nil {
		return err
	}
	if err := registerVTT(r); err != nil {
		return err
	}
	if err := registerCSVEscapeLocations(r); err != nil {
		return err
	}
	if err := registerCSVSchema(r); err != nil {
		return err
	}
	if err := registerTableHeaderAlignment(r); err != nil {
		return err
	}
	if err := registerWordText(r); err != nil {
		return err
	}
	if err := registerLineDiff(r); err != nil {
		return err
	}
	if err := registerPropertyCardsRows(r); err != nil {
		return err
	}
	if err := registerPropertyHouses(r); err != nil {
		return err
	}
	if err := registerPropertyScanRows(r); err != nil {
		return err
	}
	if err := registerPropertyReconciliation(r); err != nil {
		return err
	}
	if err := registerMRReference(r); err != nil {
		return err
	}
	if err := registerMRPolicy(r); err != nil {
		return err
	}
	if err := registerFixedWidth(r); err != nil {
		return err
	}
	if err := registerTextRedaction(r); err != nil {
		return err
	}
	if err := registerEditDistance(r); err != nil {
		return err
	}
	if err := registerGitNumstat(r); err != nil {
		return err
	}
	if err := registerGitStatus(r); err != nil {
		return err
	}
	if err := registerTextQuality(r); err != nil {
		return err
	}
	if err := dataQuality(r); err != nil {
		return err
	}
	if err := collections(r); err != nil {
		return err
	}
	if err := utilities(r); err != nil {
		return err
	}
	if err := registerDigestBase64(r); err != nil {
		return err
	}
	if e := transforms(r); e != nil {
		return e
	}
	if e := dataOps(r); e != nil {
		return e
	}
	if e := logic(r); e != nil {
		return e
	}
	for _, x := range []struct {
		name string
		p    al.Ports
		k    al.Kind
		run  handler
	}{
		{"text.trim", al.Ports{"text": al.String}, al.String, func(i al.Inputs) (any, error) { return strings.TrimSpace(i["text"].(string)), nil }},
		{"text.contains", al.Ports{"text": al.String, "part": al.String}, al.Bool, func(i al.Inputs) (any, error) { return strings.Contains(i["text"].(string), i["part"].(string)), nil }},
		{"json.decode", al.Ports{"text": al.String}, al.Object, func(i al.Inputs) (any, error) { return al.Decode([]byte(i["text"].(string))) }},
		{"records.count", al.Ports{"rows": al.Records}, al.Int, func(i al.Inputs) (any, error) { return int64(len(rows(i))), nil }},
		{"records.where_equal", al.Ports{"rows": al.Records, "field": al.String, "equals": al.String}, al.Records, where},
		{"records.where_bool", al.Ports{"rows": al.Records, "field": al.String, "equals": al.Bool}, al.Records, whereBool},
		{"records.difference_by", al.Ports{"rows": al.Records, "exclude": al.Records, "key": al.String}, al.Records, difference},
		{"records.unique_by", al.Ports{"rows": al.Records, "key": al.String, "policy": al.String}, al.Records, unique},
		{"records.group_count", al.Ports{"rows": al.Records, "key": al.String}, al.Object, group},
		{"records.sort_by", al.Ports{"rows": al.Records, "key": al.String}, al.Records, sortBy},
	} {
		if e := add(r, x.name, x.p, x.k, x.run); e != nil {
			return e
		}
	}
	return nil
}

func rows(i al.Inputs) []any { return i["rows"].([]any) }
func bad() (any, error)      { return nil, al.Reject(al.Invalid) }
func where(i al.Inputs) (any, error) {
	out := []any{}
	for _, row := range rows(i) {
		v, ok := row.(al.Inputs)[i["field"].(string)].(string)
		if !ok {
			return bad()
		}
		if v == i["equals"] {
			out = append(out, row)
		}
	}
	return out, nil
}

func whereBool(in al.Inputs) (any, error) {
	field, expected := in["field"].(string), in["equals"].(bool)
	if field == "" {
		return bad()
	}
	out := []any{}
	for _, raw := range rows(in) {
		value, ok := raw.(al.Inputs)[field].(bool)
		if !ok {
			return bad()
		}
		if value == expected {
			out = append(out, raw)
		}
	}
	return out, nil
}

func keys(a []any, k string) ([]any, error) {
	out := make([]any, len(a))
	var kind al.Kind
	for j, x := range a {
		v := x.(al.Inputs)[k]
		n := al.KindOf(v)
		if n != al.Int && n != al.String || kind != "" && kind != n {
			return nil, al.Reject(al.Invalid)
		}
		kind = n
		out[j] = v
	}
	return out, nil
}

func index(a []any, k string, policy string) (map[any]int, error) {
	if policy != "first" && policy != "last" && policy != "error" {
		return nil, al.Reject(al.Invalid)
	}
	xs, e := keys(a, k)
	if e != nil {
		return nil, e
	}
	idx := map[any]int{}
	for j, v := range xs {
		if _, dup := idx[v]; dup {
			if policy == "error" {
				return nil, al.Reject(al.Conflict)
			}
			if policy == "first" {
				continue
			}
		}
		idx[v] = j
	}
	return idx, nil
}

func difference(i al.Inputs) (any, error) {
	k := i["key"].(string)
	a := rows(i)
	b := i["exclude"].([]any)
	seen, e := index(b, k, "error")
	if e != nil {
		return nil, e
	}
	if _, e = index(a, k, "error"); e != nil {
		return nil, e
	}
	if len(a) > 0 && len(b) > 0 && reflect.TypeOf(a[0].(al.Inputs)[k]) != reflect.TypeOf(b[0].(al.Inputs)[k]) {
		return bad()
	}
	out := []any{}
	for _, x := range a {
		if _, ok := seen[x.(al.Inputs)[k]]; !ok {
			out = append(out, x)
		}
	}
	return out, nil
}

func unique(i al.Inputs) (any, error) {
	k := i["key"].(string)
	idx, e := index(rows(i), k, i["policy"].(string))
	if e != nil {
		return nil, e
	}
	out := []any{}
	for j, x := range rows(i) {
		if idx[x.(al.Inputs)[k]] == j {
			out = append(out, x)
		}
	}
	return out, nil
}

func group(i al.Inputs) (any, error) {
	counts := map[string]int64{}
	for _, x := range rows(i) {
		k, ok := x.(al.Inputs)[i["key"].(string)].(string)
		if !ok {
			return bad()
		}
		counts[k]++
	}
	return counts, nil
}

func sortBy(i al.Inputs) (any, error) {
	k := i["key"].(string)
	a := rows(i)
	if _, e := keys(a, k); e != nil {
		return nil, e
	}
	sort.SliceStable(a, func(x, y int) bool {
		l, r := a[x].(al.Inputs)[k], a[y].(al.Inputs)[k]
		if s, ok := l.(string); ok {
			return cmp.Less(s, r.(string))
		}
		return l.(int64) < r.(int64)
	})
	return a, nil
}
