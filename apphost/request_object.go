package apphost

import al "github.com/dizelbox-netizen/atomloom"

type requestObjectRule struct {
	port string
	rule responseObjectRule
}

func parseRequestObject(raw any) (requestObjectRule, error) {
	ports, ok := raw.(al.Inputs)
	if !ok || len(ports) != 1 {
		return requestObjectRule{}, al.Reject(al.Invalid)
	}
	for port, profile := range ports {
		if !requestRecordName.MatchString(port) {
			break
		}
		rule, err := parseResponseObject(profile)
		if err != nil {
			return requestObjectRule{}, err
		}
		return requestObjectRule{port, rule}, nil
	}
	return requestObjectRule{}, al.Reject(al.Invalid)
}
