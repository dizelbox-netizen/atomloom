package main

import (
	"context"
	"slices"
	"strings"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/apphost"
)

func openAPISchema(schema al.Inputs) al.Inputs {
	out := al.Inputs{}
	for k, v := range schema {
		if k == "$schema" {
			continue
		}
		if child, ok := v.(al.Inputs); ok {
			v = openAPISchema(child)
		}
		out[k] = v
	}
	switch kind := out["type"].(type) {
	case string:
		if kind == "integer" {
			out["format"] = "int64"
		}
	case []string:
		if len(kind) == 2 && kind[0] == "integer" && kind[1] == "null" {
			out["format"] = "int64"
		}
	}
	return out
}

// Bound the readable prefix; hash the full literal endpoint so aliases
// after slug normalization or truncation do not share the exported ID.
func appOpenAPIOperationID(method, path string) string {
	slug := strings.NewReplacer("/", "_", "-", "_").Replace(strings.TrimPrefix(path, "/"))
	if slug == "" {
		slug = "root"
	}
	slug = slug[:min(len(slug), 64-len(method)-2-32)]
	return strings.ToLower(method) + "_" + slug + "_" +
		appShadowSHA([]byte("atomloom/openapi-operation-id/v1\x00" + method + "\x00" + path))[:32]
}

func openAPIFromApp(c apphost.AppContract, withIDs bool) (al.Inputs, error) {
	paths := al.Inputs{}
	ids := map[string]bool{}
	for _, r := range c.Routes {
		if (r.Method != "GET" && r.Method != "POST") || !appLockPath(r.Path) ||
			(r.ResponseType != "application/json" && r.ResponseType != "text/html" && r.ResponseType != "text/plain") {
			return nil, al.Reject(al.Invalid)
		}
		method := strings.ToLower(r.Method)
		path, ok := paths[r.Path].(al.Inputs)
		if !ok {
			path = al.Inputs{}
			paths[r.Path] = path
		}
		if _, ok = path[method]; ok {
			return nil, al.Reject(al.Invalid)
		}
		operation := al.Inputs{"x-atomloom-plan-sha256": r.PlanHash, "responses": al.Inputs{
			"200": al.Inputs{"description": "Successful route result", "content": al.Inputs{r.ResponseType: al.Inputs{"schema": openAPISchema(r.OutputSchema)}}},
		}}
		if withIDs {
			id := appOpenAPIOperationID(r.Method, r.Path)
			if ids[id] {
				return nil, al.Reject(al.Conflict)
			}
			ids[id] = true
			operation["operationId"] = id
		}
		switch {
		case r.Method == "POST" && r.Request == "json_body":
			operation["requestBody"] = al.Inputs{"required": true, "content": al.Inputs{"application/json": al.Inputs{"schema": openAPISchema(r.InputSchema)}}}
		case r.Method == "GET" && r.Request == "query":
			props, ok := r.InputSchema["properties"].(al.Inputs)
			required, rok := r.InputSchema["required"].([]string)
			if !ok || !rok || len(required) != len(props) {
				return nil, al.Reject(al.Invalid)
			}
			params := make([]any, 0, len(required))
			order := slices.Clone(required)
			slices.Sort(order)
			for _, name := range order {
				field, ok := props[name].(al.Inputs)
				if !ok || (field["type"] != "string" && field["type"] != "boolean" && field["type"] != "integer") {
					return nil, al.Reject(al.Invalid)
				}
				params = append(params, al.Inputs{"name": name, "in": "query", "required": true, "schema": openAPISchema(field)})
			}
			if len(params) > 0 {
				operation["parameters"] = params
			}
		default:
			return nil, al.Reject(al.Invalid)
		}
		path[method] = operation
	}
	return al.Inputs{"openapi": "3.1.0", "info": al.Inputs{"title": c.Name, "version": "1"}, "paths": paths}, nil
}

func appOpenAPICommand(ctx context.Context, s al.Snapshot, args []string) (any, error) {
	fail := func(e error) (any, error) { return nil, al.Reject(al.CodeOf(e)) }
	if len(args) < 6 || !queueCLIPath(args[1]) || args[2] != "--lock" || !queueCLIPath(args[3]) ||
		args[4] != "--lock-sha256" || !formulaPin(args[5]) {
		return fail(al.Reject(al.Invalid))
	}
	flags := args[6:]
	withIDs := len(flags) > 0 && flags[0] == "--operation-ids"
	if withIDs {
		flags = flags[1:]
	}
	var schemaFile, schemaPin string
	if len(flags) > 0 && flags[0] == "--reviewed-input-schema" {
		if len(flags) < 3 || !queueCLIPath(flags[1]) || !formulaPin(flags[2]) {
			return fail(al.Reject(al.Invalid))
		}
		schemaFile, schemaPin = flags[1], flags[2]
		flags = flags[3:]
	}
	opts, e := parseAppCLIOptions("check-app", flags)
	if e != nil {
		return fail(e)
	}
	if len(opts.legacy) != 0 {
		return fail(al.Reject(al.Invalid))
	}
	if ctx.Err() != nil {
		return fail(al.Reject(al.Canceled))
	}
	raw, e := readHubFile(args[3], appLockMaxBytes)
	if e != nil {
		return fail(e)
	}
	if appShadowSHA(raw) != args[5] {
		return fail(al.Reject(al.Conflict))
	}
	lock, e := decodeAppLock(raw)
	if e != nil {
		return fail(e)
	}
	app, compiled, e := rebuildAppLock(ctx, s, args[1], opts)
	if e != nil {
		return fail(e)
	}
	if diffAppLocks(lock, compiled).Status != "unchanged" {
		return fail(al.Reject(al.Conflict))
	}
	if ctx.Err() != nil {
		return fail(al.Reject(al.Canceled))
	}
	contract := app.Contract()
	out, e := openAPIFromApp(contract, withIDs)
	if e != nil {
		return fail(e)
	}
	if schemaFile != "" {
		if e = addReviewedInputSchema(out, contract, schemaFile, schemaPin); e != nil {
			return fail(e)
		}
		if ctx.Err() != nil {
			return fail(al.Reject(al.Canceled))
		}
	}
	return out, nil
}
