package main

import (
	"context"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/lab"
)

func regressionRecordCommand(ctx context.Context, s al.Snapshot, args []string) (any, error) {
	switch {
	case len(args) == 7 && args[0] == "record-regression" && args[5] == "--out" && formulaOptionPath(args[6]):
		in, err := readDraftComparisonInput(args[1:5])
		if err != nil {
			return nil, err
		}
		record, err := lab.RecordDraftRegression(ctx, s, in.contract, in.incumbent, in.candidate, in.cases)
		if err != nil {
			return nil, al.Reject(al.CodeOf(err))
		}
		data, err := lab.MarshalRegressionRecord(record)
		if err != nil {
			return nil, al.Reject(al.CodeOf(err))
		}
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		if err = publishChain(args[6], data); err != nil {
			return nil, al.Reject(al.CodeOf(err))
		}
		return al.Inputs{"status": record.Disposition, "cases": record.Comparison.Cases, "suite_sha256": record.SuiteHash}, nil
	case len(args) == 3 && args[0] == "match-regression":
		cur, err := readRegressionRecord(args[1])
		if err != nil {
			return nil, err
		}
		old, err := readRegressionRecord(args[2])
		if err != nil {
			return nil, err
		}
		match, err := lab.MatchRegressionRejection(cur, old)
		if err != nil {
			return nil, al.Reject(al.CodeOf(err))
		}
		return al.Inputs{"status": match}, nil
	default:
		return nil, al.Reject(al.Invalid)
	}
}

func readRegressionRecord(path string) (lab.RegressionRecord, error) {
	data, err := readHubFile(path, lab.MaxRegressionRecordBytes)
	if err != nil {
		return lab.RegressionRecord{}, al.Reject(al.CodeOf(err))
	}
	record, err := lab.ParseRegressionRecord(data)
	if err != nil {
		return lab.RegressionRecord{}, al.Reject(al.CodeOf(err))
	}
	return record, nil
}
