package aistrat

import (
	"context"
	"fmt"
	"path/filepath"
	"time"
)

func (s *AIStrategy) calibrationRequest(rawRoot, mode string, days, warmup, window, block int) (calibrationResearchRequest, error) {
	root, err := filepath.Abs(rawRoot)
	if err != nil {
		return calibrationResearchRequest{}, err
	}
	configured, err := filepath.Abs(filepath.Join(s.cfg.BaseDir(), "raw"))
	if err != nil {
		return calibrationResearchRequest{}, err
	}
	kind := "declared_raw"
	if root == configured {
		kind = "configured_raw"
	}
	return calibrationResearchRequest{Schema: "calibration-research-request-v1", Mode: mode, RawRoot: root, RootKind: kind,
		AsOf: time.Now(), Days: days, WarmupDays: warmup, RetrainWindow: window, BlockDays: block}, nil
}

func (s *AIStrategy) WalkForwardForecastContext(parent context.Context, rawRoot string, days, warmup, window, block int) (out *ForecastWalkReport, cause error) {
	ctx, cancel, work, err := s.workerContext(parent)
	if err != nil {
		return nil, err
	}
	defer cancel()
	defer func() {
		if actual := workCheck(ctx); cause != nil && actual != nil {
			cause = actual
		}
	}()
	_, cause = s.runWorkerResearch(ctx, work, "calibration_network", func(ctx context.Context, report *CatchUpReport) error {
		request, err := s.calibrationRequest(rawRoot, "calibration_network", days, warmup, window, block)
		if err != nil {
			return err
		}
		if err := bindCalibrationRequestContext(ctx, s.cfg, request); err != nil {
			return err
		}
		if request.RootKind == "configured_raw" {
			if err := s.rawHistoryReadyContext(ctx); err != nil {
				return err
			}
		}
		update, err := s.beginForecastUpdateContext(ctx)
		if err != nil {
			return err
		}
		defer update.close()
		var model *fnet
		var calibration *fCalibStore
		out, model, calibration, err = s.networkCalibrationCandidateContext(ctx, request.RawRoot, days, warmup, window, block, request.AsOf)
		if err != nil {
			return err
		}
		if model == nil || model.Fit == nil {
			return fmt.Errorf("calibration candidate lacks actual model input lineage")
		}
		s.log("[aistrat] network calibration candidate ready; publication pending")
		if err := verifyHistoricalInputs(ctx, request.RawRoot, model.Fit.Inputs); err != nil {
			return err
		}
		stored, err := update.commitContext(ctx, model, calibration, update.base.shapeCalibration)
		if err != nil {
			return err
		}
		out.SavedModel, out.SavedCalib = stored.path(stored.manifest.Network), stored.path(stored.manifest.NetworkCalibration)
		report.ForecastRetrained, report.CalibrationPublished = true, "network"
		report.Phase = "network_calibration_committed"
		s.log("[aistrat] network calibration publication committed")
		report.WorkflowComplete = true
		return nil
	})
	return out, cause
}

func (s *AIStrategy) WalkForwardShapeContext(parent context.Context, rawRoot string, days, block int) (out *ShapeWalkReport, cause error) {
	ctx, cancel, work, err := s.workerContext(parent)
	if err != nil {
		return nil, err
	}
	defer cancel()
	defer func() {
		if actual := workCheck(ctx); cause != nil && actual != nil {
			cause = actual
		}
	}()
	_, cause = s.runWorkerResearch(ctx, work, "calibration_shape", func(ctx context.Context, report *CatchUpReport) error {
		request, err := s.calibrationRequest(rawRoot, "calibration_shape", days, 0, 0, block)
		if err != nil {
			return err
		}
		if err := bindCalibrationRequestContext(ctx, s.cfg, request); err != nil {
			return err
		}
		if request.RootKind == "configured_raw" {
			if err := s.rawHistoryReadyContext(ctx); err != nil {
				return err
			}
		}
		update, err := s.beginForecastUpdateContext(ctx)
		if err != nil {
			return err
		}
		defer update.close()
		var calibration *fCalibStore
		out, calibration, err = s.shapeCalibrationCandidateContext(ctx, request.RawRoot, days, block, request.AsOf)
		if err != nil {
			return err
		}
		if calibration == nil || calibration.Fit == nil {
			return fmt.Errorf("shape calibration lacks actual input lineage")
		}
		s.log("[aistrat] shape calibration candidate ready; publication pending")
		if err := verifyHistoricalInputs(ctx, request.RawRoot, calibration.Fit.Inputs); err != nil {
			return err
		}
		stored, err := update.commitContext(ctx, update.base.network, update.base.networkCalibration, calibration)
		if err != nil {
			return err
		}
		out.SavedCalib = stored.path(stored.manifest.ShapeCalibration)
		report.CalibrationPublished, report.Phase = "shape", "shape_calibration_committed"
		s.log("[aistrat] shape calibration publication committed")
		report.WorkflowComplete = true
		return nil
	})
	return out, cause
}
