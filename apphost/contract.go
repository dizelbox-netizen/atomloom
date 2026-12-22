package apphost

import al "github.com/dizelbox-netizen/atomloom"

// AppContract describes the structural HTTP boundary of an already compiled
// pure application. It does not expose formula source or authorize serving.
type AppContract struct {
	Version int             `json:"contract_version"`
	Name    string          `json:"name"`
	Routes  []RouteContract `json:"routes"`
}

type RouteContract struct {
	Method       string    `json:"method"`
	Path         string    `json:"path"`
	Request      string    `json:"request_encoding"`
	ResponseType string    `json:"response_media_type"`
	PlanHash     string    `json:"plan_hash"`
	InputSchema  al.Inputs `json:"input_schema"`
	OutputSchema al.Inputs `json:"output_schema"`
}

// Contract does not execute route plans. The returned schemas are independent
// from the application. Query inputs are described after scalar decoding.
func (a *Application) Contract() AppContract {
	result := AppContract{Version: 1, Name: a.report.Name, Routes: make([]RouteContract, 0, len(a.report.Routes))}
	for _, route := range a.report.Routes {
		compiled := a.routes[route.Path][route.Method]
		source := compiled.plan.Contract()
		for _, rule := range compiled.requestRecords {
			source.Inputs["properties"].(al.Inputs)[rule.port] = closedRecordSchema(rule.recordRule)
		}
		if rule := compiled.requestObject; rule != nil {
			source.Inputs["properties"].(al.Inputs)[rule.port] = rule.rule.schema()
		}
		output := source.Outputs["properties"].(al.Inputs)[route.Output].(al.Inputs)
		if compiled.responseRecords != nil {
			output = closedRecordSchema(*compiled.responseRecords)
		} else if compiled.responseObject != nil {
			output = compiled.responseObject.schema()
		}
		request, response := "json_body", "application/json"
		if route.Method == "GET" {
			request = "query"
		}
		switch route.Format {
		case "text":
			response = "text/plain"
		case "html":
			response = "text/html"
		}
		result.Routes = append(result.Routes, RouteContract{Method: route.Method, Path: route.Path,
			Request: request, ResponseType: response, PlanHash: route.Plan,
			InputSchema: source.Inputs, OutputSchema: output})
	}
	return result
}
