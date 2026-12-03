package main

// A local handle alone cannot identify the broker order observed by a browser:
// legacy versions reused ordinals after terminal rows left their checkpoint.
type orderCancelObservation struct {
	BrokerID string
	Revision string
}

func (o orderCancelObservation) matches(p *PendingOrder) bool {
	if p == nil {
		return false
	}
	if p.Status == statusProposed {
		return o.BrokerID == "" && o.Revision != "" && o.Revision == proposalRevision(p)
	}
	return o.Revision == "" && o.BrokerID != "" && o.BrokerID == p.OrderID
}
