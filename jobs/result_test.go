package jobs

import (
	"context"
	"encoding/json"
	"math"
	"testing"
	"time"

	al "github.com/dizelbox-netizen/atomloom"
)

func TestCommittedResultFailsClosedAfterFailedSlot(t *testing.T) {
	ctx := context.Background()
	db := new(al.Memory)
	calls := 0
	runner, c, f, spec := setup(t, db, func(_ context.Context, in al.Inputs) (any, error) {
		calls++
		if in["tick"] == int64(2) {
			return nil, al.Reject(al.Temporary)
		}
		return al.Inputs{"count": int64(math.MaxInt64)}, nil
	})
	if _, ran, e := runner.Tick(ctx, time.Unix(20, 0)); e != nil || !ran {
		t.Fatal(ran, e)
	}
	if e := db.View(func(s al.State) error {
		got, e := runner.CommittedResult(s, 20, 1)
		if e != nil || got.Slot != 20 || got.Tick != 1 || got.Result.(al.Inputs)["count"] != int64(math.MaxInt64) {
			t.Fatal(got, e)
		}
		other := spec
		other.Config = al.Inputs{"changed": true}
		changed, e := New(db, c, f, other)
		if e != nil {
			t.Fatal(e)
		}
		if x, e := changed.CommittedResult(s, 20, 1); !al.Is(e, al.Conflict) || x.Result != nil {
			t.Fatal(x, e)
		}
		return nil
	}); e != nil {
		t.Fatal(e)
	}
	if record, ran, e := runner.Tick(ctx, time.Unix(21, 0)); e != nil || !ran || record.Error != al.Temporary || record.LastResult.(al.Inputs)["count"] != int64(math.MaxInt64) {
		t.Fatal(record, ran, e)
	}
	if e := db.View(func(s al.State) error {
		if x, e := runner.CommittedResult(s, 21, 2); !al.Is(e, al.Unavailable) || x.Result != nil {
			t.Fatal(x, e)
		}
		if x, e := runner.CommittedResult(s, 20, 1); !al.Is(e, al.Conflict) || x.Result != nil {
			t.Fatal(x, e)
		}
		return nil
	}); e != nil || calls != 2 {
		t.Fatal(e, calls)
	}
}

func TestCommittedResultMissingVersusExplicitNull(t *testing.T) {
	ctx := context.Background()
	_, c, f, spec := setup(t, new(al.Memory), increment)
	for _, declared := range []bool{true, false} {
		db := new(al.Memory)
		if declared {
			f.Outputs["result"] = al.Value(nil)
		} else {
			delete(f.Outputs, "result")
		}
		runner, e := New(db, c, f, spec)
		if e != nil {
			t.Fatal(e)
		}
		if _, ran, e := runner.Tick(ctx, time.Unix(20, 0)); e != nil || !ran {
			t.Fatal(ran, e)
		}
		if e := db.View(func(s al.State) error {
			got, e := runner.CommittedResult(s, 20, 1)
			if declared {
				b, j := json.Marshal(got)
				if e != nil || j != nil || string(b) != `{"slot":20,"tick":1,"result":null}` {
					t.Fatal(got, e, j)
				}
			} else if !al.Is(e, al.Unavailable) {
				t.Fatal(got, e)
			}
			raw := s.Data["jobs/v1/counter"]
			v, e := al.Decode(raw)
			if e != nil {
				t.Fatal(e)
			}
			record := v.(al.Inputs)
			delete(record, "last_result")
			raw, e = json.Marshal(record)
			if e != nil {
				t.Fatal(e)
			}
			if x, e := runner.CommittedResult(al.State{Data: map[string]json.RawMessage{"jobs/v1/counter": raw}}, 20, 1); !al.Is(e, al.Conflict) || x.Result != nil {
				t.Fatal(x, e)
			}
			return nil
		}); e != nil {
			t.Fatal(e)
		}
	}
}
