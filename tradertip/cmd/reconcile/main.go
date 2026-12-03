// reconcile compares a normalized export offline. It has no broker client,
// credentials, trading flags, hold-reset operation or checkpoint writer.
package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"time"

	"tradertip/internal/reconciliation"
	"tradertip/internal/strictjson"
)

const maxExportBytes = 64 << 20

func run(args []string, stdout io.Writer) error {
	f := flag.NewFlagSet("reconcile", flag.ContinueOnError)
	f.SetOutput(io.Discard)
	input := f.String("input", "", "normalized export JSON, never a trading key")
	out := f.String("out", "", "new report JSON; existing file is never overwritten")
	capture := f.String("capture", "", "optional retained capture manifest; requires --bindings and --fills")
	bindingsPath := f.String("bindings", "", "exact operation references and explicit instrument aliases")
	fills := f.String("fills", "", "isolated copy of the native fill journal")
	if err := f.Parse(args); err != nil {
		return err
	}
	if *input == "" || *out == "" || len(f.Args()) != 0 {
		return fmt.Errorf("--input and --out are required")
	}
	withSources := *capture != "" || *bindingsPath != "" || *fills != ""
	if withSources && (*capture == "" || *bindingsPath == "" || *fills == "") {
		return fmt.Errorf("--capture, --bindings and --fills must be supplied together")
	}
	raw, err := readJSON(*input)
	if err != nil {
		return err
	}
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	var x reconciliation.Export
	if err := d.Decode(&x); err != nil {
		return fmt.Errorf("export does not match the documented schema")
	}
	var report reconciliation.Report
	var sourceCheck *reconciliation.SourceReport
	bindingsDigest := ""
	status, scope := "", "export_arithmetic_only"
	if withSources {
		bindingRaw, err := readJSON(*bindingsPath)
		if err != nil {
			return err
		}
		var bindings reconciliation.SourceBindings
		decoder := json.NewDecoder(bytes.NewReader(bindingRaw))
		decoder.DisallowUnknownFields()
		if decoder.Decode(&bindings) != nil {
			return fmt.Errorf("invalid source bindings schema")
		}
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		checked, err := reconciliation.CheckSources(ctx, x, *capture, *fills, bindings)
		if err != nil {
			return err
		}
		sourceCheck = &checked
		report, status, scope = checked.Arithmetic, checked.Status, "stored_source_and_native_fills"
		hash := sha256.Sum256(bindingRaw)
		bindingsDigest = hex.EncodeToString(hash[:])
	} else {
		report, err = reconciliation.Check(x)
		if err != nil {
			return err
		}
		status = report.Status
	}
	digest := sha256.Sum256(raw)
	result := struct {
		Version        int                          `json:"version"`
		InputSHA256    string                       `json:"inputSHA256"`
		Report         reconciliation.Report        `json:"report"`
		Status         string                       `json:"status"`
		Scope          string                       `json:"scope"`
		BindingsSHA256 string                       `json:"bindingsSHA256,omitempty"`
		SourceCheck    *reconciliation.SourceReport `json:"sourceCheck,omitempty"`
	}{1, hex.EncodeToString(digest[:]), report, status, scope, bindingsDigest, sourceCheck}
	encoded, err := json.MarshalIndent(result, "", "  ")
	if err != nil {
		return err
	}
	fh, err := os.OpenFile(*out, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return fmt.Errorf("report output must be a new writable file")
	}
	n, writeErr := fh.Write(append(encoded, '\n'))
	syncErr := fh.Sync()
	closeErr := fh.Close()
	if writeErr != nil || n != len(encoded)+1 || syncErr != nil || closeErr != nil {
		return fmt.Errorf("report write incomplete; retained for inspection")
	}
	differences, blockers := len(report.Differences), len(report.Blockers)
	if sourceCheck != nil {
		differences += len(sourceCheck.Differences)
		blockers = len(sourceCheck.Blockers)
	}
	_, err = fmt.Fprintf(stdout, "%s; scope=%s operations=%d differences=%d blockers=%d; read-only, holds unchanged\n", status, scope, report.Operations, differences, blockers)
	return err
}

func readJSON(path string) ([]byte, error) {
	stat, err := os.Lstat(path)
	if err != nil || !stat.Mode().IsRegular() || stat.Size() > maxExportBytes {
		return nil, fmt.Errorf("input must be a bounded regular JSON file")
	}
	file, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("cannot open input")
	}
	actual, err := file.Stat()
	if err != nil || !os.SameFile(stat, actual) {
		file.Close()
		return nil, fmt.Errorf("input changed while opening")
	}
	raw, err := io.ReadAll(io.LimitReader(file, maxExportBytes+1))
	closeErr := file.Close()
	if err != nil || closeErr != nil || len(raw) > maxExportBytes || !json.Valid(raw) {
		return nil, fmt.Errorf("invalid bounded JSON input")
	}
	if err := strictjson.Check(raw); err != nil {
		return nil, err
	}
	return raw, nil
}

func main() {
	if err := run(os.Args[1:], os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, "reconcile:", err)
		os.Exit(2)
	}
}
