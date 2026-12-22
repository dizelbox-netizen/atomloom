package main

import (
	"math"
	"regexp"
	"slices"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/apphost"
)

var reviewedInputName = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]{0,63}$`)

// A reviewed sidecar is descriptive, never an ingress validator.
func addReviewedInputSchema(out al.Inputs, contract apphost.AppContract, file, pin string) error {
	raw, e := readHubFile(file, 16<<10)
	if e != nil {
		return e
	}
	if appShadowSHA(raw) != pin {
		return al.Reject(al.Conflict)
	}
	value, e := al.Decode(raw)
	if e != nil {
		return e
	}
	doc, ok := value.(al.Inputs)
	method, _ := doc["method"].(string)
	path, _ := doc["path"].(string)
	plan, _ := doc["plan_sha256"].(string)
	ports, _ := doc["ports"].(al.Inputs)
	if !ok || len(doc) != 5 || doc["schema"] != int64(1) || method != "POST" ||
		!appLockPath(path) || !formulaPin(plan) || len(ports) < 1 || len(ports) > 8 {
		return al.Reject(al.Invalid)
	}
	projected := al.Inputs{}
	for name, entry := range ports {
		shape, _ := entry.(al.Inputs)
		fields, _ := shape["fields"].(al.Inputs)
		if !reviewedInputName.MatchString(name) || len(shape) != 1 || len(fields) < 1 || len(fields) > 16 {
			return al.Reject(al.Invalid)
		}
		props := al.Inputs{}
		required := make([]string, 0, len(fields))
		for field, kind := range fields {
			if !reviewedInputName.MatchString(field) {
				return al.Reject(al.Invalid)
			}
			switch kind {
			case "string":
				props[field] = al.Inputs{"type": "string"}
			case "bool":
				props[field] = al.Inputs{"type": "boolean"}
			case "int64":
				props[field] = al.Inputs{"type": "integer", "format": "int64", "minimum": int64(math.MinInt64), "maximum": int64(math.MaxInt64)}
			default:
				return al.Reject(al.Invalid)
			}
			required = append(required, field)
		}
		slices.Sort(required)
		projected[name] = al.Inputs{"type": "array", "items": al.Inputs{"type": "object", "properties": props, "required": required, "additionalProperties": false}}
	}
	for _, route := range contract.Routes {
		if route.Method != method || route.Path != path {
			continue
		}
		if route.PlanHash != plan || route.Request != "json_body" || route.ResponseType != "application/json" {
			return al.Reject(al.Conflict)
		}
		props, _ := route.InputSchema["properties"].(al.Inputs)
		required, _ := route.InputSchema["required"].([]string)
		for name := range projected {
			shape, _ := props[name].(al.Inputs)
			items, _ := shape["items"].(al.Inputs)
			if !slices.Contains(required, name) || len(shape) != 2 || shape["type"] != "array" || len(items) != 1 || items["type"] != "object" {
				return al.Reject(al.Conflict)
			}
		}
		op := out["paths"].(al.Inputs)[path].(al.Inputs)["post"].(al.Inputs)
		op["x-atomloom-reviewed-input-schema"] = al.Inputs{"schema_version": int64(1), "sidecar_sha256": pin, "ports": projected}
		return nil
	}
	return al.Reject(al.Conflict)
}
