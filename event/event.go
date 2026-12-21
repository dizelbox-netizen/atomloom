// Package event validates a small CloudEvents 1.0 JSON profile for formula inputs.
// The envelope describes data. Authorization and delivery belong to the host.
package event

import (
	"encoding/json"
	"net/url"
	"strings"
	"time"

	al "github.com/dizelbox-netizen/atomloom"
)

// Envelope is an application event with object data and an explicit time.
// Source and ID together identify a delivery across retries.
type Envelope struct {
	SpecVersion string    `json:"specversion"`
	ID          string    `json:"id"`
	Source      string    `json:"source"`
	Type        string    `json:"type"`
	Time        string    `json:"time"`
	Data        al.Inputs `json:"data"`
}

// Parse checks a decoded event. It accepts CloudEvents extension attributes
// but only exposes the listed fields. Data aliases the input object.
func Parse(v al.Inputs) (Envelope, error) {
	str := func(k string) string { s, _ := v[k].(string); return s }
	data, _ := v["data"].(al.Inputs)
	e := Envelope{str("specversion"), str("id"), str("source"), str("type"), str("time"), data}
	u, err := url.Parse(e.Source)
	_, dateErr := time.Parse(time.RFC3339Nano, e.Time)
	if e.SpecVersion != "1.0" || strings.TrimSpace(e.ID) == "" || strings.TrimSpace(e.Type) == "" ||
		err != nil || !u.IsAbs() || dateErr != nil || data == nil {
		return Envelope{}, al.Reject(al.Invalid)
	}
	return e, nil
}

// Object returns an independent JSON value ready for an object input port.
func (e Envelope) Object() (al.Inputs, error) {
	b, err := json.Marshal(e)
	if err != nil {
		return nil, al.Reject(al.Invalid)
	}
	v, err := al.Decode(b)
	if err != nil {
		return nil, err
	}
	obj := v.(al.Inputs)
	if _, err = Parse(obj); err != nil {
		return nil, err
	}
	return obj, nil
}
