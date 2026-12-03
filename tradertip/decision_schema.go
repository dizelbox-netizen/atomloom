package main

import (
	"encoding/json"
	"fmt"
	"io"
	"reflect"
)

// Pure metadata, usable before broker/configuration initialization. It exposes
// no machine paths, account state, runtime models, credentials or permissions.
func describeDecisionSchema(args []string, out io.Writer) error {
	if len(args) != 0 {
		return fmt.Errorf("decision-schema accepts no trading or positional arguments")
	}
	return json.NewEncoder(out).Encode(struct {
		Version     string `json:"version"`
		SchemaID    string `json:"schemaID"`
		RootPackage string `json:"rootPackage"`
		ReadOnly    bool   `json:"readOnly"`
	}{decisionEnvelopeVersion, decisionSchemaID(), reflect.TypeOf(EngineConfig{}).PkgPath(), true})
}
