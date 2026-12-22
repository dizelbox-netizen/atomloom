//go:build !darwin && !linux && !freebsd

package kirovhouses

import al "github.com/dizelbox-netizen/atomloom"

type unsupportedPublicationJournal struct{ al.Store }

func (*unsupportedPublicationJournal) Close() error { return nil }
func openPublicationJournal(string) (*unsupportedPublicationJournal, error) {
	return nil, al.Reject(al.Unavailable)
}
