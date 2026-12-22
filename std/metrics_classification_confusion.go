package std

import (
	"context"
	"strings"
	"unicode"
	"unicode/utf8"

	al "github.com/dizelbox-netizen/atomloom"
)

const (
	confusionMaxClasses    = 16
	confusionMaxLabelBytes = 64
	confusionMaxRows       = 4096
)

func registerClassificationConfusion(r *al.Registry) error {
	return r.Register(al.Func{
		Descriptor: al.Spec{Name: "metrics.classification_confusion", Version: "1.0.0",
			Inputs: al.Ports{"classes": al.Array, "rows": al.Records}, Output: al.Object, Effect: al.Pure},
		Apply: classificationConfusion,
	})
}

func confusionRate(numerator, denominator int64) any {
	if denominator == 0 {
		return nil
	}
	a, b := numerator, denominator
	for b != 0 {
		a, b = b, a%b
	}
	return al.Inputs{"numerator": numerator / a, "denominator": denominator / a}
}

func classificationConfusion(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	classes, rows := in["classes"].([]any), in["rows"].([]any)
	n := len(classes)
	if n > confusionMaxClasses || len(rows) > confusionMaxRows {
		return nil, al.Reject(al.Limit)
	}
	if n == 0 {
		return bad()
	}
	names := make([]string, n)
	index := make(map[string]int, n)
	for i, v := range classes {
		label, ok := v.(string)
		if !ok || len(label) == 0 || len(label) > confusionMaxLabelBytes || !utf8.ValidString(label) ||
			strings.TrimSpace(label) == "" || strings.IndexFunc(label, unicode.IsControl) >= 0 {
			return bad()
		}
		if _, seen := index[label]; seen {
			return bad()
		}
		names[i], index[label] = label, i
	}
	count := make([]int64, n*n)
	support, predicted := make([]int64, n), make([]int64, n)
	var correct int64
	for _, v := range rows {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		row := v.(al.Inputs)
		a, aOK := row["actual"].(string)
		p, pOK := row["predicted"].(string)
		i, knownA := index[a]
		j, knownP := index[p]
		if len(row) != 2 || !aOK || !pOK || !knownA || !knownP {
			return bad()
		}
		count[i*n+j]++
		support[i]++
		predicted[j]++
		if i == j {
			correct++
		}
	}
	cells, perClass := make([]any, 0, n*n), make([]any, 0, n)
	for i, a := range names {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		for j, p := range names {
			cells = append(cells, al.Inputs{"actual": a, "predicted": p, "count": count[i*n+j]})
		}
		tp := count[i*n+i]
		perClass = append(perClass, al.Inputs{"class": a, "support": support[i], "predicted": predicted[i], "true_positive": tp,
			"false_positive": predicted[i] - tp, "false_negative": support[i] - tp,
			"precision": confusionRate(tp, predicted[i]), "recall": confusionRate(tp, support[i])})
	}
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	return al.Inputs{"total": int64(len(rows)), "correct": correct, "cells": cells, "per_class": perClass}, nil
}
