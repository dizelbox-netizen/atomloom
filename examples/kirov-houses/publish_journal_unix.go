//go:build darwin || linux || freebsd

package kirovhouses

import al "github.com/dizelbox-netizen/atomloom"

func openPublicationJournal(path string) (*al.FileStore, error) {
	return al.OpenFileStore(path)
}
