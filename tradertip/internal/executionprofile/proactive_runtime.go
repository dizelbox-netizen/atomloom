package executionprofile

import (
	"bytes"
	"encoding/json"
	"fmt"
	"tradertip/internal/proactive"
)

func boundProactiveRuntime(configuration, raw []byte) (*proactive.RuntimeSnapshot, error) {
	state, e := proactive.ParseRuntime(raw)
	if e != nil {
		return nil, e
	}
	if e := boundProactiveConfig(configuration, state.Config()); e != nil {
		return nil, e
	}
	return state, nil
}
func boundProactiveRules(configuration, raw []byte) (*proactive.RuntimeRules, error) {
	r, e := proactive.ParseRuntimeRules(raw)
	if e != nil {
		return nil, e
	}
	if e := boundProactiveConfig(configuration, r.Config()); e != nil {
		return nil, e
	}
	return r, nil
}
func boundProactiveConfig(configuration []byte, cfg proactive.Cfg) error {
	var d map[string]json.RawMessage
	if json.Unmarshal(configuration, &d) != nil {
		return fmt.Errorf("proactive configuration missing")
	}
	var config map[string]json.RawMessage
	if json.Unmarshal(d["activeProactiveConfig"], &config) != nil || config == nil {
		return fmt.Errorf("active proactive configuration missing")
	}
	config["RegistryPath"] = json.RawMessage(`""`)
	actual, e := json.Marshal(config)
	if e != nil {
		return e
	}
	expected, e := proactive.RuntimeNativeConfigArtifact(cfg)
	if e != nil || !bytes.Equal(actual, expected) {
		return fmt.Errorf("proactive runtime parameters differ from configuration")
	}
	return nil
}
