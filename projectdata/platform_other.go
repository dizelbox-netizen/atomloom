//go:build !darwin && !linux && !freebsd

package projectdata

import al "github.com/dizelbox-netizen/atomloom"

// Supported reports native durable FileStore availability. No Windows fallback
// to memory, unsafe files, or weaker receipt semantics.
func Supported() bool { return false }

type Project struct{}

func Open(string, bool) (*Project, error) { return nil, al.Reject(al.Unavailable) }
