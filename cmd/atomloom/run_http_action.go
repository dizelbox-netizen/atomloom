package main

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"sync"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/textdsl"
	"github.com/dizelbox-netizen/atomloom/webdata"
)

// The host checks the plan pin and permissions before accessing the store.
// Open it on first use so a rejected plan cannot create a directory.
type httpActionStore struct {
	dir   string
	once  sync.Once
	db    al.Store
	close func() error
	err   error
}

func (s *httpActionStore) open() error {
	s.once.Do(func() {
		if !eventStoreBuilt {
			s.err = al.Reject(al.Unavailable)
			return
		}
		// Never initialize over a missing ledger or lock. An existing directory
		// must already be a complete owner-private store.
		err := os.Mkdir(s.dir, 0700)
		switch {
		case err == nil:
			s.db, s.close, s.err = openWatchStore(s.dir)
			if s.err == nil {
				// FileStore syncs its own contents. Also persist the new
				// directory entry in its parent before allowing dispatch.
				parent, err := os.Open(filepath.Dir(filepath.Clean(s.dir)))
				if err != nil {
					s.err = al.Reject(al.Unavailable)
					return
				}
				defer parent.Close()
				if parent.Sync() != nil {
					s.err = al.Reject(al.Unavailable)
				}
			}
		case os.IsExist(err):
			s.db, s.close, s.err = openExistingEventStore(s.dir)
		default:
			s.err = al.Reject(al.Unavailable)
		}
	})
	return s.err
}

func (s *httpActionStore) View(fn func(al.State) error) error {
	if err := s.open(); err != nil {
		return err
	}
	return s.db.View(fn)
}

func (s *httpActionStore) Update(fn func(*al.State) error) error {
	if err := s.open(); err != nil {
		return err
	}
	return s.db.Update(fn)
}

func readHTTPActionObject(path string, limit int64) (al.Inputs, error) {
	raw, err := readHubFile(path, limit)
	if err != nil {
		return nil, err
	}
	value, err := al.Decode(raw)
	if err != nil {
		return nil, al.Reject(al.CodeOf(err))
	}
	doc, ok := value.(al.Inputs)
	if !ok {
		return nil, al.Reject(al.Invalid)
	}
	return doc, nil
}

func httpActionManifest(path string) (webdata.HTTPActionOptions, error) {
	var opts webdata.HTTPActionOptions
	doc, err := readHTTPActionObject(path, 128<<10)
	if err != nil {
		return opts, err
	}
	gets, _ := doc["gets"].([]any)
	post, _ := doc["post"].(al.Inputs)
	step, stepOK := post["step"].(string)
	url, urlOK := post["url"].(string)
	body, bodyOK := post["body"].(al.Inputs)
	if len(doc) != 3 || doc["schema"] != int64(1) || len(gets) < 2 ||
		len(post) != 3 || !stepOK || !urlOK || !bodyOK {
		return opts, al.Reject(al.Invalid)
	}
	if len(gets) > webdata.MaxHTTPGets {
		return opts, al.Reject(al.Limit)
	}
	for _, item := range gets {
		row, _ := item.(al.Inputs)
		id, hasID := row["step"].(string)
		target, hasURL := row["url"].(string)
		if len(row) != 2 || !hasID || !hasURL {
			return opts, al.Reject(al.Invalid)
		}
		opts.Gets = append(opts.Gets, webdata.HTTPGet{Step: id, URL: target})
	}
	opts.Post = webdata.HTTPPost{Step: step, URL: url, Body: body}
	return opts, nil
}

func runHTTPActionCommand(ctx context.Context, registry *al.Registry, args []string, stdin io.Reader) (any, error) {
	if len(args) < 7 || len(args) > 12 || !checkpointPath(args[0]) {
		return nil, al.Reject(al.Invalid)
	}
	flags := map[string]string{}
	bearer := false
	for i := 1; i < len(args); i++ {
		key := args[i]
		switch key {
		case "--bearer-stdin":
			if bearer {
				return nil, al.Reject(al.Invalid)
			}
			bearer = true
		case "--input", "--allow-action", "--replay", "--operation", "--store", "--plan-hash":
			if flags[key] != "" || i+1 == len(args) || !checkpointPath(args[i+1]) {
				return nil, al.Reject(al.Invalid)
			}
			i++
			flags[key] = args[i]
		default:
			return nil, al.Reject(al.Invalid)
		}
	}
	if flags["--input"] == "" || flags["--allow-action"] == "" {
		return nil, al.Reject(al.Invalid)
	}
	replay := flags["--replay"]
	if replay != "" {
		if len(flags) != 3 || bearer {
			return nil, al.Reject(al.Invalid)
		}
	} else if flags["--operation"] == "" || flags["--store"] == "" || !formulaPin(flags["--plan-hash"]) {
		return nil, al.Reject(al.Invalid)
	}

	formula, err := readHubFile(args[0], textdsl.MaxBytes)
	if err != nil {
		return nil, err
	}
	input, err := readHTTPActionObject(flags["--input"], al.MaxBytes)
	if err != nil {
		return nil, err
	}
	opts, err := httpActionManifest(flags["--allow-action"])
	if err != nil {
		return nil, err
	}
	if replay != "" {
		rows, err := httpSequenceRows(replay, "replies", "body", al.MaxBytes)
		if err != nil {
			return nil, err
		}
		opts.Replay = make([]webdata.HTTPReply, len(rows))
		for i, row := range rows {
			opts.Replay[i] = webdata.HTTPReply{Step: row["step"].(string), Body: row["body"].(string)}
		}
	} else {
		if bearer {
			opts.Bearer, err = readHTTPBearer(stdin)
			if err != nil {
				return nil, err
			}
		}
		store := &httpActionStore{dir: flags["--store"]}
		defer func() {
			if store.close != nil {
				store.close()
			}
		}()
		opts.Store, opts.Operation, opts.PlanHash = store, flags["--operation"], flags["--plan-hash"]
	}
	result, err := webdata.RunHTTPAction(ctx, registry, formula, input, opts)
	if err != nil {
		return nil, al.Reject(al.CodeOf(err))
	}
	return result, nil
}
