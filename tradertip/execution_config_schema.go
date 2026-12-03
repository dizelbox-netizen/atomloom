package main

import (
	"reflect"
	"tradertip/internal/aistrat"
	"tradertip/internal/behavior"
	"tradertip/internal/execution"
	"tradertip/internal/intraday"
	"tradertip/internal/proactive"
	"tradertip/internal/risk"
)

// Explicit field inventory. New or renamed fields require an audited update.
var configurationContracts = map[reflect.Type]map[string]configFieldRole{
	reflect.TypeOf(EngineConfig{}):            parameterFields(`ProactiveRules Behavior Proactive ProactiveCfg ProactivePlanSoftMul ProactBranches ProactExits StepMins ProactiveScaled ProactivePeak BehaviorPriors TakeProfit Cooldown MaxEntryAttemptsDay MinEntryInterval MaxShare Trailing MinStopPct Manual TrendBars VWAPFilter KellyCap Short Leverage TimeStop RebalanceQuiet LivePrice MaxOrderErrors OrderErrorCooldown ExitRejectHalt GuardExitProfit MinExitProfit EarlyExitLoss ScaleOut ScaleFirst ManageWinners ManageWinPct ProfitLockAfterHour HTFBars H1Bars H1Mode H1ConfirmRvol MTFBreakout SignalTPPct SignalSLPct SignalHorizon RVOLMin WeakRvol WeakComposite KnifePct PeakPct MaxVol RegimeSizeScale AIMinComposite AIMinRvol AIMaxVol AdvTrialScore AdvTrialSize NoteReject AIEarlyEntry AIEarlyRevVeto AIEarlyMinRvol AIEarlyConflictHard AIEarlyConflictN ExitSignalStrong ExitSignalProfit AIEarlyRelaxSize RevMinRvol RevMinComp RevMinCompPos RevMinBias NearPeakPct NearPeakRun NearPeakComp AIEntryStop AIGateVeto GateVetoWindow AvoidSideways RangeGuard RangeFactor RangeMinScore SidewaysTrendVeto LastEntryMinute NoEntryFirstMin MinEntryPrice MinTurnover MaxOrderShare GrindPct GrindMins PanicStopPct StopVetoComp StopVetoDepth QuoteJumpPct MaxEntriesDay MaxDailyLosers MinPositionValue AfterLossCooldown LossRecoverPct MinAIConfirm ExecConfirm ExecHold MinEntryScore ContradictThr CompositeGate BounceRelaxGate RvolCompGate RvolCompRvol RvolCompComp HotKnifeRvol HotKnifeDropPct HotKnifeVolPct MomentumGate BreadthMin MaxPositions ActiveLongOrders BlockedTickers MaxShorts ActiveShortOrders Rebalance TrimThresh InverseVol ProtectTake ProtectPct ProtectScale ContrarianMinComp TrendPilotSize TrendPilotMaxDay TrendPilotNanoSize TrendPilotSoftFloor TrendPilotNanoFloor SidePilotSize SidePilotMaxDay AIPilotConfirmSize AIPilotConfirmMaxDay AIPilotConfirmMinAI AIPilotConfirmMinProg ShortPilotSize ShortPilotMaxDay ShortPilotMinComp AICascade CompositeGateBreadth CompositeBreadthMin CellPilotQuota BypassMinRR AIEarlyMinComp BypassResistATR BypassStackMax AIEarlyMinAcc AIAccMinSamples TakeAnchor DayCloseEntry`),
	reflect.TypeOf(risk.Config{}):             parameterFields(`MaxPosShare PerTradeRisk UseVolStop StopPct TakePct MaxDailyLoss MaxDrawdown TradeOnGap Blackouts MaxShortShare ShortLeverage`),
	reflect.TypeOf(execution.CostModel{}):     parameterFields(`CommissionPct SpreadPct SlippagePct`),
	reflect.TypeOf(intraday.Config{}):         parameterFields(`Enabled EntryCutoff ProfitExitBefore ExitBefore HoldOvernight`),
	reflect.TypeOf(proactive.Cfg{}):           parameterFields(`Enabled BranchCap HoldBars VolMult MaxDistATR SoftMode SoftSizeMul BreakoutSizeMul AIConfirm AIAgainstMul PullLook PullMinATR NodeBins NodeMult MCSim MCMaxPStop MCScale StopATR TakeATR TrailATR BreakEvenFrac FlatMins VolSpikeMult MaxTradesPerDay NarrowLossPct NarrowSizeMul NarrowTopN Forbidden BranchIdleSessions RegistryPath`),
	reflect.TypeOf(proactive.ForbiddenWin{}):  parameterFields(`From To Reason`),
	reflect.TypeOf(proactive.RulesSnapshot{}): parameterFields(`Schema Rules Note Enabled`),
	reflect.TypeOf(proactive.Rule{}):          parameterFields(`Name State Action ScalePct Horizon Enabled`),
	reflect.TypeOf(behavior.StockBehavior{}):  parameterFields(`Ticker Days First Last RangeMed VolMed ADR Gaps StreakUp StreakDn Drawdowns Week Momentum Character`),
	reflect.TypeOf(behavior.GapStat{}):        parameterFields(`Lo Hi N UpClose Mean Stable`),
	reflect.TypeOf(behavior.StreakStat{}):     parameterFields(`K N Continue Mean Stable`),
	reflect.TypeOf(behavior.DDStat{}):         parameterFields(`Bucket N Up5 Mean5 RecMed Stable`),
	reflect.TypeOf(behavior.WeekStat{}):       parameterFields(`Wd N Mean Up`),
	reflect.TypeOf(aistrat.Config{}):          parameterFields(`CatchUpWork Finalization Timeframe DataDir AnalysisIntervalMin StrategyNames Labeling Model Storage Shape Reversal MinGate`),
	reflect.TypeOf(aistrat.Labeling{}):        parameterFields(`NoBuyRoundTripPct Mode MinProfitPct MaxDrawdownPct LookaheadBars LookbackBars PivotWindow MaxPointsPerDay MinPairProfitPct`),
	reflect.TypeOf(aistrat.ModelCfg{}):        parameterFields(`Algorithm RetrainWindowDays ValDays DecisionThreshold DecisionMargin ClassWeights Trees Depth LearnRate Subsample ForecastRetrainDays CatchUpOnStart CatchUpWindowDays`),
	reflect.TypeOf(aistrat.StorageCfg{}):      parameterFields(`Format Path`),
	reflect.TypeOf(aistrat.ShapeCfg{}):        parameterFields(`Days MinDays WeekMinDays Smooth MomentumStrength EMAStrength TailDF GarchLambda VolScale BiasStrength RecencyHalflife OutlierMult AnalogK AnalogWeight AnalogMode AnalogState Amplitude AmpByH NoiseScale PathEnabled PathSwing AnalogVolNorm PathHorizons PathLambda PathAmp PathValFrac PathMaxRows`),
	reflect.TypeOf(aistrat.ReversalCfg{}):     parameterFields(`Enabled LookbackBars DeclinePct BouncePct ChasePct LowWindowBars MinReturnPct StopBufferPct MinMinima`),
	reflect.TypeOf(aistrat.MinGateCfg{}):      parameterFields(`Enabled WindowBars MaxAboveMinPct MaxRangePos SellMirror`),
}

func init() {
	// Background work policy cannot change the predictor/execution definition.
	configurationContracts[reflect.TypeOf(aistrat.Config{})]["CatchUpWork"] = configRuntime
	configurationContracts[reflect.TypeOf(aistrat.Config{})]["Finalization"] = configRuntime
	roles := configurationContracts[reflect.TypeOf(EngineConfig{})]
	for _, name := range []string{"ProactBranches", "ProactExits", "ProactiveScaled", "ProactivePeak", "BehaviorPriors", "ActiveLongOrders", "ActiveShortOrders", "BlockedTickers"} {
		roles[name] = configRuntime
	}
	for _, name := range []string{"ProactiveRules", "Behavior", "Proactive", "ProactiveCfg"} {
		roles[name] = configDependency
	}
	roles["NoteReject"] = configObserver
}
