//go:build !atomloom_experimental_no_property_demo

package studio

import (
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"time"

	al "github.com/dizelbox-netizen/atomloom"
	baltimore "github.com/dizelbox-netizen/atomloom/examples/baltimore-public-property"
)

func makePropertyReceipt(start, end time.Time, err error) propertyReceipt {
	r := propertyReceipt{FinishedAt: end.UnixMilli(), ElapsedMS: end.Sub(start).Milliseconds(), Outcome: "saved"}
	if err != nil {
		r.Outcome, r.Code, r.Diagnostic = "failed", al.CodeOf(err), baltimore.Diagnostic(err)
	}
	return r
}

func propertyReceiptPath() (string, error) {
	path, err := publicPropertyPath()
	if err != nil {
		return "", err
	}
	return path + ".last-run.json", nil
}

func loadPropertyReceipt() (*propertyReceipt, error) {
	path, err := propertyReceiptPath()
	if err != nil {
		return nil, err
	}
	return readPropertyReceipt(path)
}

func readPropertyReceipt(path string) (*propertyReceipt, error) {
	info, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil || !info.Mode().IsRegular() || info.Size() > 4096 {
		return nil, al.Reject(al.Invalid)
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, al.Reject(al.Unavailable)
	}
	defer f.Close()
	if stat, err := f.Stat(); err != nil || !stat.Mode().IsRegular() {
		return nil, al.Reject(al.Invalid)
	}
	d := json.NewDecoder(io.LimitReader(f, 4096))
	d.DisallowUnknownFields()
	var receipt propertyReceipt
	if err := d.Decode(&receipt); err != nil || receipt.FinishedAt <= 0 || receipt.ElapsedMS < 0 ||
		(receipt.Outcome != "saved" && receipt.Outcome != "failed") {
		return nil, al.Reject(al.Invalid)
	}
	if _, err := d.Token(); err != io.EOF {
		return nil, al.Reject(al.Invalid)
	}
	return &receipt, nil
}

func savePropertyReceipt(receipt propertyReceipt) error {
	path, err := propertyReceiptPath()
	if err != nil {
		return err
	}
	return writePropertyReceipt(path, receipt)
}

func writePropertyReceipt(path string, receipt propertyReceipt) error {
	f, err := os.CreateTemp(filepath.Dir(path), ".atomloom-run-")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	w := json.NewEncoder(f).Encode(receipt)
	c := f.Close()
	if w != nil {
		return w
	}
	if c != nil {
		return c
	}
	return os.Rename(f.Name(), path)
}
