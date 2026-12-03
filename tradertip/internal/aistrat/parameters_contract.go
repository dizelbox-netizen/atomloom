package aistrat

import (
	"bytes"
	"encoding/json"
	"fmt"
	"reflect"
	"strings"
	"tradertip/internal/strictjson"
)

// Every new field needs classification before it can enter a declared model.
// Caches, lifecycle, persistence and observations are excluded intentionally.
var parameterContracts = map[reflect.Type]string{
	reflect.TypeOf(AIStrategy{}):          "cfg rec anl mdl modelStorageID storageError forecastStoreID forecastStoreError log fnet fCalib sCalib shapes shapesLock shapeRefreshMu startupShapes shapeHistoryID shapeHistoryError shapeHistoryQuality forecastMu forecastEpoch forecastCacheMu forecastCache planCacheMu planCache planRefreshMu planRefreshing mu sandboxAdmissionMu sandboxAdmission sandboxRecommendations labelMu catchUpClassifier catchUpMu catchUpHistory lifecycleMu finalizationMu finalizationState last recs recommendationAudit accStore dataset eodRuns running stratSetVal",
	reflect.TypeOf(Config{}):              "CatchUpWork Finalization Timeframe DataDir AnalysisIntervalMin StrategyNames Labeling Model Storage Shape Reversal MinGate",
	reflect.TypeOf(FinalizationPolicy{}):  "Mode QuietSeconds SuccessfulPolls",
	reflect.TypeOf(WorkLimits{}):          "TimeoutSeconds MaxInputBytes MaxInputFiles MaxRows MaxDays MaxPendingRows MaxPendingBytes",
	reflect.TypeOf(Labeling{}):            "NoBuyRoundTripPct Mode MinProfitPct MaxDrawdownPct LookaheadBars LookbackBars PivotWindow MaxPointsPerDay MinPairProfitPct",
	reflect.TypeOf(ModelCfg{}):            "Algorithm RetrainWindowDays ValDays DecisionThreshold DecisionMargin ClassWeights Trees Depth LearnRate Subsample ForecastRetrainDays CatchUpOnStart CatchUpWindowDays",
	reflect.TypeOf(StorageCfg{}):          "Format Path",
	reflect.TypeOf(ShapeCfg{}):            "Days MinDays WeekMinDays Smooth MomentumStrength EMAStrength TailDF GarchLambda VolScale BiasStrength RecencyHalflife OutlierMult AnalogK AnalogWeight AnalogMode AnalogState Amplitude AmpByH NoiseScale PathEnabled PathSwing AnalogVolNorm PathHorizons PathLambda PathAmp PathValFrac PathMaxRows",
	reflect.TypeOf(ReversalCfg{}):         "Enabled LookbackBars DeclinePct BouncePct ChasePct LowWindowBars MinReturnPct StopBufferPct MinMinima",
	reflect.TypeOf(MinGateCfg{}):          "Enabled WindowBars MaxAboveMinPct MaxRangePos SellMirror",
	reflect.TypeOf(fnet{}):                "W1 B1 W2 B2 Fit",
	reflect.TypeOf(fCalibStore{}):         "Fit NetworkFit Basis Step Per",
	reflect.TypeOf(shapeProfile{}):        "ticker step nb nDays selectionThrough days mean sigma dow wMean wSigma cacheMu anaPath anaFeat pv",
	reflect.TypeOf(dayL{}):                "date dow closes mins ctx",
	reflect.TypeOf(pathModel{}):           "horizons mu sd meanY w band rows",
	reflect.TypeOf(TickerAccuracyStore{}): "mu persistMu stats path issue generation seen",
	reflect.TypeOf(TickerAccStat{}):       "Hits Total",
}

func checkParameterContracts() error {
	for typ, names := range parameterContracts {
		fields := strings.Fields(names)
		if typ.NumField() != len(fields) {
			return fmt.Errorf("AI parameter field contract incomplete: %s", typ.Name())
		}
		known := map[string]bool{}
		for _, name := range fields {
			known[name] = true
		}
		for i := 0; i < typ.NumField(); i++ {
			if !known[typ.Field(i).Name] {
				return fmt.Errorf("unclassified AI parameter field")
			}
		}
	}
	return nil
}

// Config is encoded with every field present, including omitted zero defaults.
// Only audited parameter structs are accepted; services are never traversed.
func parameterConfigJSON(cfg Config) ([]byte, error) {
	return parameterConfigurationJSON(cfg, true)
}

// Predictor receipts intentionally exclude runtime work policy. Ordinary user
// configuration continues to use the stricter source/configuration reader.
func ParsePredictiveConfiguration(raw []byte) (Config, error) {
	var cfg Config
	if len(raw) > ConfigMaxBytes || strictjson.Check(raw) != nil {
		return cfg, fmt.Errorf("invalid predictor configuration")
	}
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	if d.Decode(&cfg) != nil {
		return Config{}, fmt.Errorf("invalid predictor configuration")
	}
	canonical, err := parameterConfigJSON(cfg)
	if err != nil || !bytes.Equal(raw, canonical) {
		return Config{}, fmt.Errorf("incomplete/noncanonical predictor configuration")
	}
	return cfg, nil
}

func parameterConfigurationJSON(cfg Config, tags bool) ([]byte, error) {
	var encode func(reflect.Value) (any, error)
	encode = func(v reflect.Value) (any, error) {
		switch v.Kind() {
		case reflect.Struct:
			if _, ok := parameterContracts[v.Type()]; !ok {
				return nil, fmt.Errorf("unsupported parameter type")
			}
			m := map[string]any{}
			for i := 0; i < v.NumField(); i++ {
				field := v.Type().Field(i)
				// Work scheduling cannot change a previously captured predictor.
				if v.Type() == reflect.TypeOf(Config{}) && (field.Name == "CatchUpWork" || field.Name == "Finalization") {
					continue
				}
				name := strings.Split(field.Tag.Get("json"), ",")[0]
				if field.PkgPath != "" || name == "-" {
					return nil, fmt.Errorf("unclassified private parameter")
				}
				if name == "" {
					name = field.Name
				}
				if !tags {
					name = field.Name
				}
				value, err := encode(v.Field(i))
				if err != nil {
					return nil, err
				}
				m[name] = value
			}
			return m, nil
		case reflect.Slice:
			if v.IsNil() {
				return nil, nil
			}
			if v.Len() > 4096 {
				return nil, fmt.Errorf("AI parameter list too large")
			}
			items := make([]any, v.Len())
			for i := range items {
				value, err := encode(v.Index(i))
				if err != nil {
					return nil, err
				}
				items[i] = value
			}
			return items, nil
		case reflect.String, reflect.Bool, reflect.Int, reflect.Float64:
			return v.Interface(), nil
		default:
			return nil, fmt.Errorf("unsupported parameter value")
		}
	}
	v, err := encode(reflect.ValueOf(cfg))
	if err != nil {
		return nil, err
	}
	return json.Marshal(v)
}

// ConfigurationArtifact matches the full named-field configuration capture
// used by Engine. It contains no services and does not open stored paths.
func (s *ParametersSnapshot) ConfigurationArtifact() []byte {
	if s == nil {
		return nil
	}
	raw, err := parameterConfigurationJSON(s.config, false)
	if err != nil {
		return nil
	}
	return raw
}
