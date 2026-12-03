//go:build darwin || linux || freebsd || openbsd || netbsd || dragonfly

package runtimelease

import (
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

func fixture(t *testing.T) (string, Config) {
	t.Helper()
	root := t.TempDir()
	directory := filepath.Join(root, "account")
	if err := os.Mkdir(directory, 0700); err != nil {
		t.Fatal(err)
	}
	return filepath.Join(root, "registry"), Config{Broker: "tinkoff", Endpoint: "sandbox", Account: "SYNTHETIC-ACCOUNT", Directory: directory}
}

func anotherDirectory(t *testing.T) string {
	t.Helper()
	return t.TempDir()
}

func TestSameAccountAcrossDirectoriesAndCase(t *testing.T) {
	registry, cfg := fixture(t)
	first, err := acquireAt(registry, cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer first.Close()
	second := cfg
	second.Directory = anotherDirectory(t)
	second.Account = strings.ToLower(cfg.Account)
	if lease, err := acquireAt(registry, second); !errors.Is(err, ErrBusy) || lease != nil {
		t.Fatalf("second account owner admitted: %v", err)
	}
	if err := first.Close(); err != nil {
		t.Fatal(err)
	}
	recovered, err := acquireAt(registry, second)
	if err != nil {
		t.Fatal(err)
	}
	defer recovered.Close()
}

func TestDirectoryIdentityExcludesOtherAccountAndSymlinkAlias(t *testing.T) {
	registry, cfg := fixture(t)
	first, err := acquireAt(registry, cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer first.Close()
	alias := filepath.Join(t.TempDir(), "alias")
	if err := os.Symlink(cfg.Directory, alias); err != nil {
		t.Fatal(err)
	}
	for _, directory := range []string{cfg.Directory, alias} {
		other := cfg
		other.Account = "ANOTHER-SYNTHETIC-ACCOUNT"
		other.Directory = directory
		if lease, err := acquireAt(registry, other); !errors.Is(err, ErrBusy) || lease != nil {
			t.Fatalf("same storage admitted through %q: %v", directory, err)
		}
	}
}

func TestIndependentAccountsAndDirectoriesRemainAvailable(t *testing.T) {
	registry, cfg := fixture(t)
	first, err := acquireAt(registry, cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer first.Close()
	other := cfg
	other.Account = "INDEPENDENT-SYNTHETIC-ACCOUNT"
	other.Directory = anotherDirectory(t)
	second, err := acquireAt(registry, other)
	if err != nil {
		t.Fatal(err)
	}
	defer second.Close()
}

func TestEndpointIsolationUsesSeparateDirectory(t *testing.T) {
	registry, cfg := fixture(t)
	first, err := acquireAt(registry, cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer first.Close()
	other := cfg
	other.Endpoint = "production"
	other.Directory = anotherDirectory(t)
	second, err := acquireAt(registry, other)
	if err != nil {
		t.Fatal(err)
	}
	defer second.Close()
}

func TestSandboxAndProductionCanUseOneDataRoot(t *testing.T) {
	registry, sandbox := fixture(t)
	sharedData := filepath.Dir(sandbox.Directory)
	live := Config{Broker: "tinkoff", Endpoint: "production", Account: "LIVE-ACCOUNT", Directory: filepath.Join(sharedData, "live-account")}
	if err := os.Mkdir(live.Directory, 0700); err != nil {
		t.Fatal(err)
	}
	first, err := acquireAt(registry, sandbox)
	if err != nil {
		t.Fatal(err)
	}
	defer first.Close()
	second, err := acquireAt(registry, live)
	if err != nil {
		t.Fatalf("different account directories under the same data root must be available: %v", err)
	}
	defer second.Close()

	live.Directory = sandbox.Directory
	live.Account = "ANOTHER-LIVE-ACCOUNT"
	if got, err := acquireAt(registry, live); !errors.Is(err, ErrBusy) || got != nil {
		t.Fatalf("production acquired the Sandbox account directory: %v", err)
	}
}

func TestPartialAcquisitionDoesNotLeakOrUnlockAnotherOwner(t *testing.T) {
	registry, cfg := fixture(t)
	lease, err := acquireAt(registry, cfg)
	if err != nil {
		t.Fatal(err)
	}
	if err := lease.Close(); err != nil {
		t.Fatal(err)
	}
	names, err := filepath.Glob(filepath.Join(registry, "*.lock"))
	if err != nil || len(names) != 2 {
		t.Fatalf("expected two persistent lock names: %v", err)
	}
	sort.Strings(names)
	owner, err := os.OpenFile(names[1], os.O_RDWR, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer owner.Close()
	if err := syscall.Flock(int(owner.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		t.Fatal(err)
	}
	if failed, err := acquireAt(registry, cfg); !errors.Is(err, ErrBusy) || failed != nil {
		t.Fatalf("partial acquisition did not fail: %v", err)
	}
	for index, name := range names {
		check, err := os.OpenFile(name, os.O_RDWR, 0)
		if err != nil {
			t.Fatal(err)
		}
		err = syscall.Flock(int(check.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
		if index == 0 && err != nil {
			t.Fatal("earlier lock leaked after later acquisition failed")
		}
		if index == 1 && err == nil {
			t.Fatal("cleanup released the other owner's lock")
		}
		_ = check.Close()
	}
}

func TestUnsafeRegistryAndLockFilesFailClosed(t *testing.T) {
	for _, kind := range []string{"registry-link", "registry-public", "registry-file", "lock-link", "lock-directory", "lock-public", "lock-hardlink", "lock-fifo"} {
		t.Run(kind, func(t *testing.T) {
			registry, cfg := fixture(t)
			target := filepath.Join(filepath.Dir(registry), "target")
			if err := os.WriteFile(target, []byte("synthetic unchanged bytes"), 0600); err != nil {
				t.Fatal(err)
			}
			switch kind {
			case "registry-link":
				if err := os.Symlink(cfg.Directory, registry); err != nil {
					t.Fatal(err)
				}
			case "registry-file":
				if err := os.WriteFile(registry, nil, 0600); err != nil {
					t.Fatal(err)
				}
			default:
				if err := os.Mkdir(registry, 0700); err != nil {
					t.Fatal(err)
				}
				if kind == "registry-public" {
					if err := os.Chmod(registry, 0755); err != nil {
						t.Fatal(err)
					}
				} else {
					path := filepath.Join(registry, cfg.accountKey()+".lock")
					var err error
					switch kind {
					case "lock-link":
						err = os.Symlink(target, path)
					case "lock-directory":
						err = os.Mkdir(path, 0700)
					case "lock-public":
						err = os.WriteFile(path, nil, 0644)
						if err == nil {
							err = os.Chmod(path, 0644)
						}
					case "lock-hardlink":
						err = os.Link(target, path)
					case "lock-fifo":
						err = syscall.Mkfifo(path, 0600)
					}
					if err != nil {
						t.Fatal(err)
					}
				}
			}
			if lease, err := acquireAt(registry, cfg); err == nil || lease != nil {
				t.Fatal("unsafe process ownership admitted")
			}
			raw, err := os.ReadFile(target)
			if err != nil || string(raw) != "synthetic unchanged bytes" {
				t.Fatal("lock refusal changed unrelated bytes")
			}
		})
	}
}

func TestInvalidConfigurationAndUnavailableDirectory(t *testing.T) {
	registry, cfg := fixture(t)
	var cases []Config
	for _, field := range []string{"broker", "endpoint", "account", "directory"} {
		bad := cfg
		switch field {
		case "broker":
			bad.Broker = "unknown"
		case "endpoint":
			bad.Endpoint = "arbitrary-endpoint"
		case "account":
			bad.Account = "../not-an-account"
		case "directory":
			bad.Directory = ""
		}
		cases = append(cases, bad)
	}
	missing := cfg
	missing.Directory = filepath.Join(cfg.Directory, "missing")
	cases = append(cases, missing)
	for _, bad := range cases {
		if lease, err := acquireAt(registry, bad); err == nil || lease != nil {
			t.Fatal("invalid account ownership admitted")
		}
	}
	if _, err := os.Lstat(registry); !os.IsNotExist(err) {
		t.Fatal("invalid preflight created registry")
	}
}

func TestDefaultRegistryDoesNotDependOnTMPDIR(t *testing.T) {
	t.Setenv("TMPDIR", t.TempDir())
	first, err := defaultRegistry()
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("TMPDIR", t.TempDir())
	second, err := defaultRegistry()
	if err != nil || first != second {
		t.Fatal("TMPDIR bypassed the shared registry")
	}
	owner, err := user.LookupId(strconv.Itoa(os.Geteuid()))
	if err != nil {
		t.Fatal(err)
	}
	parent, err := filepath.EvalSymlinks(owner.HomeDir)
	if err != nil || first != filepath.Join(parent, ".tradertip-runtime-"+strconv.Itoa(os.Geteuid())) {
		t.Fatal("unexpected default ownership namespace")
	}
}

func TestCloseIsConcurrentIdempotentAndPreservesLockInodes(t *testing.T) {
	registry, cfg := fixture(t)
	lease, err := acquireAt(registry, cfg)
	if err != nil {
		t.Fatal(err)
	}
	names, _ := filepath.Glob(filepath.Join(registry, "*.lock"))
	if len(names) != 2 {
		t.Fatal("missing ownership resources")
	}
	before := make(map[string]os.FileInfo)
	for _, name := range names {
		before[name], err = os.Stat(name)
		if err != nil {
			t.Fatal(err)
		}
	}
	results := make(chan error, 16)
	for i := 0; i < cap(results); i++ {
		go func() { results <- lease.Close() }()
	}
	for i := 0; i < cap(results); i++ {
		if err := <-results; err != nil {
			t.Fatal(err)
		}
	}
	for _, name := range names {
		after, err := os.Stat(name)
		if err != nil || !os.SameFile(before[name], after) {
			t.Fatal("release replaced the shared lock inode")
		}
	}
	next, err := acquireAt(registry, cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer next.Close()
	var nilLease *Lease
	if err := nilLease.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestProcessDeathReleasesOwnership(t *testing.T) {
	if raw := os.Getenv("TRADERTIP_RUNTIME_LEASE_CHILD"); raw != "" {
		var input struct {
			Registry      string
			Configuration Config
			Ready         string
		}
		if err := json.Unmarshal([]byte(raw), &input); err != nil {
			t.Fatal(err)
		}
		lease, err := acquireAt(input.Registry, input.Configuration)
		if err != nil {
			t.Fatal(err)
		}
		defer lease.Close()
		if err := os.WriteFile(input.Ready, []byte("ready"), 0600); err != nil {
			t.Fatal(err)
		}
		select {}
	}
	registry, cfg := fixture(t)
	ready := filepath.Join(filepath.Dir(registry), "ready")
	input, _ := json.Marshal(struct {
		Registry      string
		Configuration Config
		Ready         string
	}{registry, cfg, ready})
	binary, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	command := exec.Command(binary, "-test.run=^TestProcessDeathReleasesOwnership$", "-test.timeout=30s")
	command.Env = []string{"PATH=/usr/bin:/bin", "TMPDIR=" + t.TempDir(), "TRADERTIP_RUNTIME_LEASE_CHILD=" + string(input)}
	if err := command.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() {
		if command.ProcessState == nil {
			_ = command.Process.Kill()
			_ = command.Wait()
		}
	}()
	deadline := time.Now().Add(10 * time.Second)
	for {
		if _, err := os.Stat(ready); err == nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("synthetic owner did not become ready")
		}
		time.Sleep(10 * time.Millisecond)
	}
	if contender, err := acquireAt(registry, cfg); !errors.Is(err, ErrBusy) || contender != nil {
		t.Fatalf("another process admitted while owner alive: %v", err)
	}
	if err := command.Process.Kill(); err != nil {
		t.Fatal(err)
	}
	_ = command.Wait()
	recovered, err := acquireAt(registry, cfg)
	if err != nil {
		t.Fatalf("kernel ownership did not recover: %v", err)
	}
	defer recovered.Close()
}
