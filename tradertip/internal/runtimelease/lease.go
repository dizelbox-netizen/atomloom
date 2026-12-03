// Package runtimelease excludes concurrent local account writers before broker
// construction. Ownership is independent of trading strategies and risk limits.
package runtimelease

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"sync"
)

var ErrBusy = errors.New("runtime account or storage is already owned by another process")

type Config struct {
	Broker    string
	Endpoint  string // sandbox or production; never a caller-selected lock namespace
	Account   string
	Directory string
}

type Lease struct {
	once    sync.Once
	release func() error
	err     error
}

var accountPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.:-]{0,127}$`)

func (c Config) validate() error {
	if c.Broker != "tinkoff" || c.Endpoint != "sandbox" && c.Endpoint != "production" ||
		!accountPattern.MatchString(c.Account) || c.Directory == "" {
		return fmt.Errorf("invalid runtime account ownership configuration")
	}
	return nil
}

func digest(value string) string {
	sum := sha256.Sum256([]byte(value))
	return hex.EncodeToString(sum[:])
}

func (c Config) accountKey() string {
	// UUID spelling/case and data-directory changes cannot create a new owner
	// namespace. Conservatively sharing a key for case variants is intentional.
	return digest("account-v1\x00" + c.Broker + "\x00" + c.Endpoint + "\x00" + strings.ToLower(c.Account))
}

// Acquire has no environment variable or CLI override for its registry. It
// covers cooperating processes on this host under the same OS user. Older
// binaries, other users and other machines require a controlled handover.
func Acquire(c Config) (*Lease, error) {
	if err := c.validate(); err != nil {
		return nil, err
	}
	registry, err := defaultRegistry()
	if err != nil {
		return nil, err
	}
	return acquireAt(registry, c)
}

// Close is idempotent. Kernel ownership also ends after an ungraceful process
// death; the persistent empty filename is never interpreted as a stale lease.
func (l *Lease) Close() error {
	if l == nil {
		return nil
	}
	l.once.Do(func() {
		if l.release != nil {
			l.err = l.release()
		}
	})
	return l.err
}
