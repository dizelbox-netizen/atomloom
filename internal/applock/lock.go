// Package applock shares the exact local-app-v1 manifest lock codec.
package applock

import (
	"bytes"
	"cmp"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"maps"
	"reflect"
	"slices"
	"strings"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/apphost"
)

const (
	maxPackPins          = 32
	MaxBytes             = 256 << 10
	appLockProfile       = "local-app-v1"
	appLockMaxRoutes     = 64
	appLockMaxOperations = 160 // 96 declared app operations + 64 distinct route targets.
)

type Route struct {
	Method     string   `json:"method"`
	Path       string   `json:"path"`
	Format     string   `json:"format"`
	Output     string   `json:"output"`
	Inputs     al.Ports `json:"inputs"`
	PlanSHA256 string   `json:"plan_sha256"`
}

type Lock struct {
	Schema         int               `json:"schema"`
	Profile        string            `json:"profile"`
	ManifestSHA256 string            `json:"manifest_sha256"`
	PackSHA256     []string          `json:"pack_sha256"`
	Operations     map[string]string `json:"operations"`
	Routes         []Route           `json:"routes"`
}

type Comparison struct {
	Status  string   `json:"status"`
	Changed []string `json:"changed"`
}

func compareAppLockRoutes(a, b Route) int {
	if n := cmp.Compare(a.Method, b.Method); n != 0 {
		return n
	}
	return cmp.Compare(a.Path, b.Path)
}

func FromReport(raw []byte, packPins []string, report apphost.Report) (Lock, error) {
	sum := sha256.Sum256(raw)
	lock := Lock{Schema: 1, Profile: appLockProfile, ManifestSHA256: hex.EncodeToString(sum[:]),
		PackSHA256: make([]string, 0, len(packPins)), Operations: report.Operations, Routes: make([]Route, 0, len(report.Routes))}
	lock.PackSHA256 = append(lock.PackSHA256, packPins...)
	for _, r := range report.Routes {
		lock.Routes = append(lock.Routes, Route{r.Method, r.Path, r.Format, r.Output, r.Inputs, r.Plan})
	}
	slices.SortFunc(lock.Routes, compareAppLockRoutes)
	if e := validateAppLock(lock); e != nil {
		return Lock{}, e
	}
	return lock, nil
}

func ValidPort(name string) bool {
	return len(name) <= 64 && !strings.Contains(name, ".") && al.ValidOperationKey(name+"@1.0.0")
}

func ValidPath(path string) bool {
	if len(path) == 0 || len(path) > 200 || path[0] != '/' {
		return false
	}
	if path == "/" {
		return true
	}
	if strings.HasSuffix(path, "/") {
		return false
	}
	for _, segment := range strings.Split(path[1:], "/") {
		if segment == "" {
			return false
		}
		for _, c := range segment {
			if !(c >= 'A' && c <= 'Z' || c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '_' || c == '-') {
				return false
			}
		}
	}
	return true
}

func validateAppLock(lock Lock) error {
	if len(lock.PackSHA256) > maxPackPins || len(lock.Operations) > appLockMaxOperations || len(lock.Routes) > appLockMaxRoutes {
		return al.Reject(al.Limit)
	}
	if lock.Schema != 1 || lock.Profile != appLockProfile || !ValidPin(lock.ManifestSHA256) ||
		lock.PackSHA256 == nil || len(lock.Operations) == 0 || len(lock.Routes) == 0 {
		return al.Reject(al.Invalid)
	}
	pins := map[string]bool{}
	for _, pin := range lock.PackSHA256 {
		if !ValidPin(pin) || pins[pin] {
			return al.Reject(al.Invalid)
		}
		pins[pin] = true
	}
	plans := make(map[string]bool, len(lock.Operations))
	for operation, pin := range lock.Operations {
		if !al.ValidOperationKey(operation) || !ValidPin(pin) {
			return al.Reject(al.Invalid)
		}
		plans[pin] = true
	}
	for i, r := range lock.Routes {
		if (r.Method != "GET" && r.Method != "POST") || !ValidPath(r.Path) || !ValidPort(r.Output) ||
			(r.Format != "json" && r.Format != "text" && r.Format != "html") || !plans[r.PlanSHA256] ||
			r.Inputs == nil || len(r.Inputs) > 128 || i > 0 && compareAppLockRoutes(lock.Routes[i-1], r) >= 0 {
			return al.Reject(al.Invalid)
		}
		for port, kind := range r.Inputs {
			if !ValidPort(port) {
				return al.Reject(al.Invalid)
			}
			if r.Method == "GET" && kind != al.String && kind != al.Int && kind != al.Bool {
				return al.Reject(al.Invalid)
			}
			switch kind {
			case al.Bool, al.String, al.Int, al.Object, al.Array, al.Records, al.Money, al.Null:
			default:
				return al.Reject(al.Invalid)
			}
		}
	}
	raw, e := json.Marshal(lock)
	if e != nil {
		return al.Reject(al.Invalid)
	}
	if len(raw)+1 > MaxBytes {
		return al.Reject(al.Limit)
	}
	return nil
}

func Decode(raw []byte) (Lock, error) {
	var lock Lock
	if len(raw) > MaxBytes {
		return lock, al.Reject(al.Limit)
	}
	strict, e := al.Decode(raw)
	if e != nil {
		return lock, al.Reject(al.CodeOf(e))
	}
	root, ok := strict.(al.Inputs)
	if !ok || len(root) != 6 || !fieldsOnly(root, "schema", "profile", "manifest_sha256", "pack_sha256", "operations", "routes") {
		return lock, al.Reject(al.Invalid)
	}
	routes, ok := root["routes"].([]any)
	if !ok {
		return lock, al.Reject(al.Invalid)
	}
	for _, row := range routes {
		r, ok := row.(al.Inputs)
		if !ok || len(r) != 6 || !fieldsOnly(r, "method", "path", "format", "output", "inputs", "plan_sha256") {
			return lock, al.Reject(al.Invalid)
		}
	}
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	if e = d.Decode(&lock); e != nil {
		return Lock{}, al.Reject(al.Invalid)
	}
	if e = validateAppLock(lock); e != nil {
		return Lock{}, e
	}
	return lock, nil
}

func Compare(expected, actual Lock) Comparison {
	out := Comparison{Status: "unchanged", Changed: []string{}}
	if expected.ManifestSHA256 != actual.ManifestSHA256 {
		out.Changed = append(out.Changed, "manifest")
	}
	if !slices.Equal(expected.PackSHA256, actual.PackSHA256) {
		out.Changed = append(out.Changed, "packs")
	}
	if !maps.Equal(expected.Operations, actual.Operations) {
		out.Changed = append(out.Changed, "operations")
	}
	if !reflect.DeepEqual(expected.Routes, actual.Routes) {
		out.Changed = append(out.Changed, "routes")
	}
	if len(out.Changed) > 0 {
		out.Status = "changed"
	}
	return out
}

func ValidPin(s string) bool {
	if len(s) != 64 {
		return false
	}
	for _, c := range s {
		if !(c >= '0' && c <= '9' || c >= 'a' && c <= 'f') {
			return false
		}
	}
	return true
}

func fieldsOnly(in al.Inputs, allowed ...string) bool {
	for k := range in {
		if !slices.Contains(allowed, k) {
			return false
		}
	}
	return true
}
