package aistrat

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"tradertip/internal/durablefile"
)

// This is a parameter-storage transaction, not approval for trading. No fit
// provenance or economic validation is inferred from a successful write.
var ErrForecastStoreBusy = errors.New("forecast store busy")

type forecastManifest struct {
	Version            int    `json:"version"`
	Parent             string `json:"parent"`
	Interval           int    `json:"interval"`
	Network            string `json:"network"`
	NetworkCalibration string `json:"networkCalibration"`
	ShapeCalibration   string `json:"shapeCalibration"`
}

type forecastSnapshot struct {
	cfg                Config
	id                 string
	legacy             bool
	manifest           forecastManifest
	network            *fnet
	networkCalibration *fCalibStore
	shapeCalibration   *fCalibStore
}

func forecastRoot(cfg Config) string { return filepath.Join(cfg.BaseDir(), "forecast-store") }
func forecastObject(cfg Config, id string) string {
	return filepath.Join(forecastRoot(cfg), "objects", id[:2], id)
}

// Check even missing paths' existing ancestors before creating a writer lock.
func forecastSafeRoot(cfg Config) error {
	path, err := filepath.Abs(forecastRoot(cfg))
	if err != nil {
		return err
	}
	for {
		st, err := os.Lstat(path)
		if err != nil && !os.IsNotExist(err) {
			return err
		}
		if err == nil && (!st.IsDir() || st.Mode()&os.ModeSymlink != 0) {
			return fmt.Errorf("forecast directory contains a non-directory or link")
		}
		parent := filepath.Dir(path)
		if parent == path {
			return nil
		}
		path = parent
	}
}

func parseForecastNetwork(raw []byte) (*fnet, error) {
	var v struct {
		W1  [][]float64
		B1  []float64
		W2  []float64
		B2  *float64
		Fit *ForecastFitLineage `json:"fit,omitempty"`
	}
	if len(raw) > trainingMaxBytes || bytes.Contains(raw, []byte("null")) || trainingJSON(raw, &v) != nil || len(v.W1) != fnetHidden || !finiteVector(v.B1, fnetHidden, false) || !finiteVector(v.W2, fnetHidden, false) || v.B2 == nil || !coreFinite(*v.B2) {
		return nil, fmt.Errorf("invalid forecast network dimensions or numbers")
	}
	m := &fnet{B2: *v.B2}
	for i := range m.W1 {
		if !finiteVector(v.W1[i], fnetIn, false) {
			return nil, fmt.Errorf("invalid forecast network row")
		}
		copy(m.W1[i][:], v.W1[i])
		m.B1[i], m.W2[i] = v.B1[i], v.W2[i]
	}
	if err := v.Fit.validate(m); err != nil {
		return nil, err
	}
	m.Fit = v.Fit
	return m, nil
}

func parseForecastCalibration(raw []byte, step int) (*fCalibStore, error) {
	var c fCalibStore
	if len(raw) > trainingMaxBytes || bytes.Contains(raw, []byte("null")) || trainingJSON(raw, &c) != nil || c.Step != step || step <= 0 || step > 1440 || 1440%step != 0 || c.Per == nil || len(c.Per) > 10000 {
		return nil, fmt.Errorf("invalid forecast calibration schema or interval")
	}
	if c.Basis != "" && c.Basis != calibrationBasisNetwork && c.Basis != calibrationBasisShape {
		return nil, fmt.Errorf("unknown calibration target basis")
	}
	for ticker, values := range c.Per {
		if !trainingTicker(ticker) || !finiteVector(values[:], 24, false) {
			return nil, fmt.Errorf("invalid forecast calibration values")
		}
	}
	// Fixed-size arrays must not silently pad/truncate malformed JSON arrays.
	var wire struct {
		Fit        *ShapeCalibrationFit   `json:"fit,omitempty"`
		NetworkFit *NetworkCalibrationFit `json:"networkFit,omitempty"`
		Basis      string                 `json:"basis,omitempty"`
		Step       int                    `json:"step"`
		Per        map[string][]float64   `json:"per"`
	}
	if trainingJSON(raw, &wire) != nil {
		return nil, fmt.Errorf("invalid forecast calibration wire format")
	}
	for _, values := range wire.Per {
		if !finiteVector(values, 24, false) {
			return nil, fmt.Errorf("invalid forecast calibration dimensions")
		}
	}
	if err := shapeCalibrationWire(raw); err != nil {
		return nil, err
	}
	if err := c.Fit.validate(&c); err != nil {
		return nil, err
	}
	if err := networkCalibrationWire(raw); err != nil {
		return nil, err
	}
	if err := c.NetworkFit.validate(&c); err != nil {
		return nil, err
	}
	return &c, nil
}

func readForecastObject(cfg Config, id string) ([]byte, error) {
	return readForecastObjectContext(context.Background(), cfg, id)
}

func readForecastObjectContext(ctx context.Context, cfg Config, id string) ([]byte, error) {
	if !trainingDigest(id) {
		return nil, fmt.Errorf("invalid forecast object reference")
	}
	raw, err := trainingReadContext(ctx, forecastObject(cfg, id), trainingMaxBytes)
	if err != nil {
		return nil, err
	}
	if trainingHash(raw) != id {
		return nil, fmt.Errorf("forecast object checksum mismatch")
	}
	return raw, nil
}

func readForecastSnapshot(cfg Config) (*forecastSnapshot, error) {
	return readForecastSnapshotContext(context.Background(), cfg)
}

func readForecastSnapshotContext(ctx context.Context, cfg Config) (*forecastSnapshot, error) {
	if step := cfg.AnalysisIntervalMin; step <= 0 || step > 1440 || 1440%step != 0 {
		return nil, fmt.Errorf("invalid forecast store interval")
	}
	if err := forecastSafeRoot(cfg); err != nil {
		return nil, err
	}
	activated, err := forecastStoreActivatedContext(ctx, cfg)
	if err != nil {
		return nil, err
	}
	path := filepath.Join(forecastRoot(cfg), "current.json")
	raw, err := trainingReadContext(ctx, path, 4096)
	// The publisher replaces this pointer atomically. Retry only that race;
	// immutable objects and invalid heads keep the strict read contract.
	for retry := 0; retry < 3 && errors.Is(err, errTrainingFileReplaced); retry++ {
		raw, err = trainingReadContext(ctx, path, 4096)
	}
	if os.IsNotExist(err) {
		if activated {
			return nil, fmt.Errorf("activated forecast store lost its head; legacy fallback forbidden")
		}
		return readLegacyForecastContext(ctx, cfg)
	}
	if err != nil {
		return nil, err
	}
	var head trainingHead
	if trainingJSON(raw, &head) != nil || head.Version != 1 || !trainingDigest(head.Manifest) {
		return nil, fmt.Errorf("invalid forecast head; legacy fallback forbidden")
	}
	raw, err = readForecastObjectContext(ctx, cfg, head.Manifest)
	if err != nil {
		return nil, err
	}
	var m forecastManifest
	if trainingJSON(raw, &m) != nil || m.Version != 1 || m.Interval != cfg.AnalysisIntervalMin || !trainingDigest(strings.TrimPrefix(m.Parent, "legacy:")) {
		return nil, fmt.Errorf("invalid forecast manifest or configuration binding")
	}
	canonical, err := json.Marshal(m)
	if err != nil || !bytes.Equal(canonical, raw) {
		return nil, fmt.Errorf("incomplete or noncanonical forecast manifest")
	}
	state := &forecastSnapshot{cfg: cfg.Clone(), id: head.Manifest, manifest: m}
	if err := state.readComponents(func(id string) ([]byte, error) { return readForecastObjectContext(ctx, cfg, id) }); err != nil {
		return nil, err
	}
	return state, nil
}

// Written after the first complete head. Successful activation makes accidental
// removal of that head an error instead of a downgrade to stale legacy files.
func forecastStoreActivated(cfg Config) (bool, error) {
	return forecastStoreActivatedContext(context.Background(), cfg)
}

func forecastStoreActivatedContext(ctx context.Context, cfg Config) (bool, error) {
	raw, err := trainingReadContext(ctx, filepath.Join(forecastRoot(cfg), "activated.json"), 4096)
	if os.IsNotExist(err) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if !bytes.Equal(raw, []byte(`{"version":1}`)) {
		return false, fmt.Errorf("invalid forecast activation record")
	}
	return true, nil
}

func (v *forecastSnapshot) readComponents(read func(string) ([]byte, error)) error {
	for index, id := range []string{v.manifest.Network, v.manifest.NetworkCalibration, v.manifest.ShapeCalibration} {
		if id == "" {
			continue
		}
		raw, err := read(id)
		if err != nil {
			return err
		}
		if index == 0 {
			v.network, err = parseForecastNetwork(raw)
		} else {
			var c *fCalibStore
			c, err = parseForecastCalibration(raw, v.cfg.AnalysisIntervalMin)
			if err == nil {
				err = checkCalibrationFamily(c, index)
			}
			if index == 1 {
				v.networkCalibration = c
			} else {
				v.shapeCalibration = c
			}
		}
		if err != nil {
			return err
		}
	}
	return checkNetworkCalibrationPair(v.network, v.networkCalibration)
}

func readLegacyForecast(cfg Config) (*forecastSnapshot, error) {
	return readLegacyForecastContext(context.Background(), cfg)
}

func readLegacyForecastContext(ctx context.Context, cfg Config) (*forecastSnapshot, error) {
	m := forecastManifest{Version: 1, Interval: cfg.AnalysisIntervalMin}
	state := &forecastSnapshot{cfg: cfg.Clone(), legacy: true}
	objects := map[string][]byte{}
	for i, name := range []string{forecastModelFile, "forecast_calib.json", "shape_calib.json"} {
		raw, err := trainingReadContext(ctx, filepath.Join(cfg.BaseDir(), "models", name), trainingMaxBytes)
		if os.IsNotExist(err) {
			continue
		}
		if err != nil {
			return nil, err
		}
		id := trainingHash(raw)
		objects[id] = raw
		switch i {
		case 0:
			m.Network = id
		case 1:
			m.NetworkCalibration = id
		case 2:
			m.ShapeCalibration = id
		}
	}
	state.manifest = m
	if err := state.readComponents(func(id string) ([]byte, error) { return objects[id], nil }); err != nil {
		return nil, err
	}
	raw, err := json.Marshal(m)
	if err != nil {
		return nil, err
	}
	state.id = "legacy:" + trainingHash(raw)
	return state, nil
}

type forecastUpdate struct {
	s      *AIStrategy
	base   *forecastSnapshot
	unlock func()
	write  func(string, []byte, os.FileMode) error
}

func (s *AIStrategy) beginForecastUpdate() (*forecastUpdate, error) {
	return s.beginForecastUpdateContext(context.Background())
}

func (s *AIStrategy) beginForecastUpdateContext(ctx context.Context) (*forecastUpdate, error) {
	if err := workCheck(ctx); err != nil {
		return nil, err
	}
	if err := forecastSafeRoot(s.cfg); err != nil {
		if workCheck(ctx) == nil {
			s.forecastStoreFailure()
		}
		return nil, err
	}
	unlock, err := lockTrainingStore(forecastRoot(s.cfg))
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrForecastStoreBusy, err)
	}
	base, err := readForecastSnapshotContext(ctx, s.cfg)
	if err != nil {
		unlock()
		if workCheck(ctx) == nil {
			s.forecastStoreFailure()
		}
		return nil, err
	}
	return &forecastUpdate{s: s, base: base, unlock: unlock, write: durablefile.Write}, nil
}

func (u *forecastUpdate) close() {
	if u != nil && u.unlock != nil {
		u.unlock()
		u.unlock = nil
	}
}

func (u *forecastUpdate) put(raw []byte) (string, error) {
	return u.putContext(context.Background(), raw)
}

func (u *forecastUpdate) putContext(ctx context.Context, raw []byte) (string, error) {
	if err := workCheck(ctx); err != nil {
		return "", err
	}
	if len(raw) > trainingMaxBytes {
		return "", fmt.Errorf("forecast object exceeds byte budget")
	}
	id := trainingHash(raw)
	path := forecastObject(u.s.cfg, id)
	if _, err := os.Lstat(path); err == nil {
		_, err = readForecastObjectContext(ctx, u.s.cfg, id)
		return id, err
	} else if !os.IsNotExist(err) {
		return "", err
	}
	if err := trainingMkdir(filepath.Dir(path)); err != nil {
		return "", err
	}
	return id, u.write(path, raw, 0600)
}

func (u *forecastUpdate) commit(network *fnet, networkCal, shapeCal *fCalibStore) (*forecastSnapshot, error) {
	return u.commitContext(context.Background(), network, networkCal, shapeCal)
}

func (u *forecastUpdate) commitContext(ctx context.Context, network *fnet, networkCal, shapeCal *fCalibStore) (*forecastSnapshot, error) {
	if err := workCheck(ctx); err != nil {
		return nil, err
	}
	if u == nil || u.unlock == nil {
		return nil, fmt.Errorf("forecast transaction closed")
	}
	if err := checkNetworkCalibrationPair(network, networkCal); err != nil {
		return nil, err
	}
	current, err := readForecastSnapshotContext(ctx, u.s.cfg)
	if err != nil || current.id != u.base.id {
		if workCheck(ctx) == nil {
			u.s.forecastStoreFailure()
		}
		return nil, fmt.Errorf("forecast parent changed or unavailable")
	}
	m := forecastManifest{Version: 1, Parent: u.base.id, Interval: u.s.cfg.AnalysisIntervalMin}
	for i, value := range []any{network, networkCal, shapeCal} {
		if i == 0 && network == nil || i == 1 && networkCal == nil || i == 2 && shapeCal == nil {
			continue
		}
		raw, err := json.Marshal(value)
		if err != nil {
			return nil, err
		}
		if i == 0 {
			_, err = parseForecastNetwork(raw)
		} else {
			var c *fCalibStore
			c, err = parseForecastCalibration(raw, m.Interval)
			if err == nil {
				err = checkCalibrationFamily(c, i)
			}
		}
		if err != nil {
			return nil, err
		}
		id, err := u.putContext(ctx, raw)
		if err != nil {
			return nil, err
		}
		switch i {
		case 0:
			m.Network = id
		case 1:
			m.NetworkCalibration = id
		case 2:
			m.ShapeCalibration = id
		}
	}
	raw, err := json.Marshal(m)
	if err != nil {
		return nil, err
	}
	id, err := u.putContext(ctx, raw)
	if err != nil {
		return nil, err
	}
	head, _ := json.Marshal(trainingHead{Version: 1, Manifest: id})
	if err := workCheck(ctx); err != nil {
		return nil, err
	}
	if err := u.write(filepath.Join(forecastRoot(u.s.cfg), "current.json"), head, 0600); err != nil {
		// Rename may have succeeded before directory fsync failed. Do not
		// continue serving old parameters as if their publication were certain.
		if workCheck(ctx) == nil {
			u.s.forecastStoreFailure()
		}
		return nil, err
	}
	state, err := readForecastSnapshot(u.s.cfg)
	if err != nil || state.id != id {
		u.s.forecastStoreFailure()
		return nil, fmt.Errorf("forecast publication cannot be verified")
	}
	activated, err := forecastStoreActivated(u.s.cfg)
	if err != nil {
		u.s.forecastStoreFailure()
		return nil, err
	}
	if !activated {
		if err := u.write(filepath.Join(forecastRoot(u.s.cfg), "activated.json"), []byte(`{"version":1}`), 0600); err != nil {
			u.s.forecastStoreFailure()
			return nil, err
		}
	}
	u.s.applyForecastSnapshot(state)
	return state, nil
}

func (s *AIStrategy) applyForecastSnapshot(state *forecastSnapshot) {
	s.forecastMu.Lock()
	s.fnet, s.fCalib, s.sCalib = state.network, state.networkCalibration, state.shapeCalibration
	s.forecastStoreID, s.forecastStoreError = state.id, ""
	s.forecastEpoch.Add(1)
	s.forecastMu.Unlock()
}

func (s *AIStrategy) applyForecastSnapshotContext(ctx context.Context, state *forecastSnapshot) error {
	if err := catchUpLock(ctx, s.forecastMu.TryLock); err != nil {
		return err
	}
	defer s.forecastMu.Unlock()
	if err := workCheck(ctx); err != nil {
		return err
	}
	s.fnet, s.fCalib, s.sCalib = state.network, state.networkCalibration, state.shapeCalibration
	s.forecastStoreID, s.forecastStoreError = state.id, ""
	s.forecastEpoch.Add(1)
	return nil
}

func (s *AIStrategy) forecastStoreFailure() {
	s.forecastMu.Lock()
	s.fnet, s.fCalib, s.sCalib = nil, nil, nil
	s.forecastStoreID, s.forecastStoreError = "", "forecast_store_unavailable"
	s.forecastEpoch.Add(1)
	s.forecastMu.Unlock()
}

func (s *AIStrategy) loadForecastSnapshot() error {
	state, err := readForecastSnapshot(s.cfg)
	if err != nil {
		s.forecastStoreFailure()
		return err
	}
	s.applyForecastSnapshot(state)
	return nil
}

func (s *AIStrategy) forecastStoreAvailable() bool {
	s.forecastMu.RLock()
	defer s.forecastMu.RUnlock()
	return s.forecastStoreError == "" && s.shapeHistoryAvailable()
}

func (v *forecastSnapshot) path(id string) string {
	if v == nil || id == "" || v.legacy {
		return ""
	}
	return forecastObject(v.cfg, id)
}

// Old objects remain readable with unknown basis. A known target definition
// cannot be transplanted into the other estimator family.
func checkCalibrationFamily(c *fCalibStore, family int) error {
	if c == nil || c.Basis == "" {
		return nil
	}
	want := calibrationBasisNetwork
	if family == 2 {
		want = calibrationBasisShape
	}
	if (family != 1 && family != 2) || c.Basis != want {
		return fmt.Errorf("calibration basis does not match estimator family")
	}
	return nil
}
