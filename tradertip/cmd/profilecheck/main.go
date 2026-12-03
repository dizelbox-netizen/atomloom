// profilecheck composes or inspects captured offline components. It has no
// broker setup, credentials, publisher or runtime configuration writes.
// Explicit calibration verification can rebuild deterministic research models.
package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"time"

	"tradertip/internal/aistrat"
	"tradertip/internal/executionprofile"
)

func readRegular(path string, limit int64) ([]byte, error) {
	st, err := os.Lstat(path)
	if err != nil || !st.Mode().IsRegular() || st.Size() <= 0 || st.Size() > limit {
		return nil, fmt.Errorf("input unavailable or outside byte budget")
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("input unavailable")
	}
	defer f.Close()
	opened, err := f.Stat()
	if err != nil || !opened.Mode().IsRegular() || !os.SameFile(st, opened) {
		return nil, fmt.Errorf("input changed while opening")
	}
	raw, err := io.ReadAll(io.LimitReader(f, limit+1))
	after, statErr := f.Stat()
	if err != nil || int64(len(raw)) > limit || statErr != nil || int64(len(raw)) != opened.Size() || after.Size() != opened.Size() || !after.ModTime().Equal(opened.ModTime()) {
		return nil, fmt.Errorf("input changed while reading or exceeds budget")
	}
	return raw, nil
}

func run(args []string, out, errs io.Writer) error {
	f := flag.NewFlagSet("profilecheck", flag.ContinueOnError)
	f.SetOutput(errs)
	compose := f.Bool("compose", false, "compose a research candidate; exact artifact JSON on stdout, no automatic release")
	configuration := f.String("configuration", "", "captured configuration bytes")
	experience := f.String("experience-model", "", "optional frozen model artifact; never a mutable checkpoint")
	tuning := f.String("tuning-policy", "", "optional frozen execution policy artifact")
	adaptive := f.String("adaptive-state", "", "optional detached adaptive feedback artifact")
	ai := f.String("ai-parameters", "", "optional complete AI parameter artifact; no broker publication")
	profile := f.String("profile", "", "exact candidate artifact to inspect")
	expected := f.String("expected-profile-sha256", "", "independently expected exact candidate identity")
	forecast := f.String("forecast-network", "", "exact saved forecast network with fit receipt; offline only")
	forecastRaw := f.String("forecast-raw-root", "", "explicit offline source root for exact byte/numeric reconstruction")
	forecastExpected := f.String("expected-forecast-sha256", "", "independently expected exact forecast file identity")
	forecastReplay := f.Bool("replay-forecast-fit", false, "repeat forecast training on the verified offline inputs and compare exact weights")
	shapeCalibration := f.String("shape-calibration", "", "exact shape-calibration artifact; explicit read-only model/error reconstruction")
	shapeRaw := f.String("shape-calibration-raw-root", "", "offline source root for shape-calibration reconstruction")
	shapeExpected := f.String("expected-shape-calibration-sha256", "", "independently expected exact shape-calibration file identity")
	networkCalibration := f.String("network-calibration", "", "exact network-calibration artifact; explicit offline rolling-model/error reconstruction")
	calibrationRaw := f.String("calibration-raw-root", "", "offline raw root for network-calibration reconstruction")
	calibrationExpected := f.String("expected-calibration-sha256", "", "independently expected exact network-calibration identity")
	var modes artifactModes
	f.BoolVar(&modes.ComposeDefinition, "compose-definition", false, "project an independently pinned source profile into immutable parameters")
	f.BoolVar(&modes.ComposeObservation, "compose-observation", false, "capture component state at an explicit historical time")
	f.StringVar(&modes.Strategy, "strategy-definition", "", "exact supported strategy parameter artifact")
	f.StringVar(&modes.Pipeline, "pipeline", "", "explicit pipeline JSON with universe, interval, history and buffers")
	f.StringVar(&modes.At, "observed-at", "", "explicit RFC3339Nano availability time for component observation")
	f.StringVar(&modes.Definition, "definition", "", "exact immutable definition artifact to inspect")
	f.StringVar(&modes.ExpectedDefinition, "expected-definition-sha256", "", "independently expected definition identity")
	f.StringVar(&modes.Observation, "observation", "", "exact component observation artifact to inspect")
	f.StringVar(&modes.ExpectedObservation, "expected-observation-sha256", "", "independently expected observation identity")
	if err := f.Parse(args); err != nil {
		return err
	}
	if f.NArg() != 0 {
		return fmt.Errorf("unexpected positional arguments")
	}
	if *networkCalibration != "" || *calibrationRaw != "" || *calibrationExpected != "" {
		if *networkCalibration == "" || *calibrationRaw == "" || *calibrationExpected == "" || *shapeCalibration != "" || *shapeRaw != "" || *shapeExpected != "" || *forecast != "" || *forecastRaw != "" || *forecastExpected != "" || *forecastReplay || modes.used() || *compose || *configuration != "" || *experience != "" || *tuning != "" || *adaptive != "" || *ai != "" || *profile != "" || *expected != "" {
			return fmt.Errorf("network calibration verification requires only artifact, raw root and expected identity")
		}
		raw, err := readRegular(*networkCalibration, aistrat.ParametersMaxBytes)
		if err != nil {
			return err
		}
		h := sha256.Sum256(raw)
		if hex.EncodeToString(h[:]) != *calibrationExpected {
			return fmt.Errorf("network calibration differs from independently expected identity")
		}
		if err := aistrat.VerifyNetworkCalibrationInputs(raw, *calibrationRaw); err != nil {
			return err
		}
		var wire struct {
			NetworkFit struct {
				Targets          int       `json:"targets"`
				AvailableThrough time.Time `json:"availableThrough"`
				FinalModel       struct {
					Fit struct {
						InputsSHA256  string `json:"inputsSHA256"`
						WeightsSHA256 string `json:"weightsSHA256"`
					} `json:"fit"`
				} `json:"finalModel"`
			} `json:"networkFit"`
		}
		if err := json.Unmarshal(raw, &wire); err != nil {
			return err
		}
		return json.NewEncoder(out).Encode(struct {
			Status                    string    `json:"status"`
			ReadOnly                  bool      `json:"readOnly"`
			CalibrationSHA256         string    `json:"calibrationSHA256"`
			Scope                     string    `json:"scope"`
			InputsSHA256              string    `json:"inputsSHA256"`
			WeightsSHA256             string    `json:"weightsSHA256"`
			Targets                   int       `json:"targets"`
			AvailableThrough          time.Time `json:"availableThrough"`
			IndependentImplementation bool      `json:"independentImplementation"`
			FullProfileReady          bool      `json:"fullProfileReady"`
			ExecutionAuthorized       bool      `json:"executionAuthorized"`
			LiveAuthorized            bool      `json:"liveAuthorized"`
		}{Status: "VERIFIED_NETWORK_CALIBRATION_BINDING", ReadOnly: true, CalibrationSHA256: *calibrationExpected, Scope: "rolling_models_raw_errors_and_final_refit", InputsSHA256: wire.NetworkFit.FinalModel.Fit.InputsSHA256, WeightsSHA256: wire.NetworkFit.FinalModel.Fit.WeightsSHA256, Targets: wire.NetworkFit.Targets, AvailableThrough: wire.NetworkFit.AvailableThrough})
	}
	if *shapeCalibration != "" || *shapeRaw != "" || *shapeExpected != "" {
		if *shapeCalibration == "" || *shapeRaw == "" || *shapeExpected == "" || *forecast != "" || *forecastRaw != "" || *forecastExpected != "" || *forecastReplay || modes.used() || *compose || *configuration != "" || *experience != "" || *tuning != "" || *adaptive != "" || *ai != "" || *profile != "" || *expected != "" {
			return fmt.Errorf("shape calibration verification requires only artifact, raw root and expected identity")
		}
		raw, err := readRegular(*shapeCalibration, aistrat.ParametersMaxBytes)
		if err != nil {
			return err
		}
		h := sha256.Sum256(raw)
		if hex.EncodeToString(h[:]) != *shapeExpected {
			return fmt.Errorf("shape calibration differs from independently expected identity")
		}
		if err := aistrat.VerifyShapeCalibrationInputs(raw, *shapeRaw); err != nil {
			return err
		}
		var wire struct {
			Fit struct {
				Targets          int       `json:"targets"`
				AvailableThrough time.Time `json:"availableThrough"`
				InputsSHA256     string    `json:"inputsSHA256"`
			} `json:"fit"`
		}
		if err := json.Unmarshal(raw, &wire); err != nil {
			return err
		}
		return json.NewEncoder(out).Encode(struct {
			Status                    string    `json:"status"`
			ReadOnly                  bool      `json:"readOnly"`
			CalibrationSHA256         string    `json:"calibrationSHA256"`
			Scope                     string    `json:"scope"`
			InputsSHA256              string    `json:"inputsSHA256"`
			Targets                   int       `json:"targets"`
			AvailableThrough          time.Time `json:"availableThrough"`
			IndependentImplementation bool      `json:"independentImplementation"`
			FullProfileReady          bool      `json:"fullProfileReady"`
			ExecutionAuthorized       bool      `json:"executionAuthorized"`
			LiveAuthorized            bool      `json:"liveAuthorized"`
		}{Status: "VERIFIED_SHAPE_CALIBRATION_BINDING", ReadOnly: true, CalibrationSHA256: *shapeExpected, Scope: "raw_inputs_models_and_raw_errors", InputsSHA256: wire.Fit.InputsSHA256, Targets: wire.Fit.Targets, AvailableThrough: wire.Fit.AvailableThrough})
	}
	if *forecast != "" || *forecastRaw != "" || *forecastExpected != "" || *forecastReplay {
		if *forecast == "" || *forecastRaw == "" || *forecastExpected == "" || modes.used() || *compose || *configuration != "" || *experience != "" || *tuning != "" || *adaptive != "" || *ai != "" || *profile != "" || *expected != "" {
			return fmt.Errorf("forecast input verification requires only network, source root and expected identity")
		}
		raw, err := readRegular(*forecast, aistrat.ParametersMaxBytes)
		if err != nil {
			return err
		}
		h := sha256.Sum256(raw)
		if hex.EncodeToString(h[:]) != *forecastExpected {
			return fmt.Errorf("forecast differs from independently expected identity")
		}
		verify := aistrat.VerifyForecastFitInputs
		status, scope := "VERIFIED_FORECAST_INPUT_BINDING", "raw_and_numeric_training_inputs"
		if *forecastReplay {
			verify = aistrat.VerifyForecastFitReproduction
			status, scope = "VERIFIED_FORECAST_FIT_REPRODUCTION", "raw_training_inputs_and_recomputed_weights"
		}
		if err := verify(raw, *forecastRaw); err != nil {
			return err
		}
		return json.NewEncoder(out).Encode(struct {
			Status              string `json:"status"`
			ReadOnly            bool   `json:"readOnly"`
			NetworkSHA256       string `json:"networkSHA256"`
			Scope               string `json:"scope"`
			FullProfileReady    bool   `json:"fullProfileReady"`
			ExecutionAuthorized bool   `json:"executionAuthorized"`
			LiveAuthorized      bool   `json:"liveAuthorized"`
		}{Status: status, ReadOnly: true, NetworkSHA256: *forecastExpected, Scope: scope})
	}
	if modes.used() {
		if *compose || *configuration != "" || *experience != "" || *tuning != "" || *adaptive != "" || *ai != "" {
			return fmt.Errorf("definition modes cannot mix composition inputs")
		}
		return runArtifactMode(modes, *profile, *expected, out)
	}
	if *compose {
		if *configuration == "" || *profile != "" || *expected != "" {
			return fmt.Errorf("compose requires configuration and no inspection arguments")
		}
		input := executionprofile.Input{Artifacts: map[string][]byte{}}
		for _, item := range []struct{ name, path string }{{"configuration", *configuration}, {"experienceModel", *experience}, {"tuning", *tuning}, {"adaptive", *adaptive}, {"ai", *ai}} {
			if item.path == "" {
				continue
			}
			limit := int64(8 << 20)
			if item.name == "ai" {
				limit = aistrat.ParametersMaxBytes
			}
			raw, err := readRegular(item.path, limit)
			if err != nil {
				return err
			}
			input.Artifacts[item.name] = raw
		}
		s, err := executionprofile.Build(input)
		if err != nil {
			return err
		}
		n, err := out.Write(s.Artifact())
		if err != nil {
			return err
		}
		if n != len(s.Artifact()) {
			return io.ErrShortWrite
		}
		return nil
	}
	if *profile == "" || *expected == "" || *configuration != "" || *experience != "" || *tuning != "" || *adaptive != "" || *ai != "" {
		return fmt.Errorf("inspection requires profile and independently expected identity")
	}
	raw, err := readRegular(*profile, executionprofile.MaxBytes)
	if err != nil {
		return err
	}
	s, err := executionprofile.Parse(raw)
	if err != nil {
		return err
	}
	if s.Info().ID != *expected {
		return fmt.Errorf("candidate differs from independently expected identity")
	}
	return json.NewEncoder(out).Encode(struct {
		Status   string `json:"status"`
		ReadOnly bool   `json:"readOnly"`
		executionprofile.Info
	}{Status: "VERIFIED_CAPTURED_COMPONENTS", ReadOnly: true, Info: s.Info()})
}

func main() {
	if err := run(os.Args[1:], os.Stdout, os.Stderr); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
