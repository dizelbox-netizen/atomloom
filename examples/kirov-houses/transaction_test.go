package kirovhouses

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

func TestOneAuthoredTransactionFromReadToCommit(t *testing.T) {
	// Wire every external operation to controlled input or a temporary file.
	source := WorkflowFormula()
	_, specs, e := workflowParts(source)
	if e != nil {
		t.Fatal(e)
	}
	program, e := combinedSource(source)
	if e != nil {
		t.Fatal(e)
	}
	stages, e := transactionStages(source)
	if e != nil || len(stages) == 0 {
		t.Fatal(e, stages)
	}
	m2 := func(_ context.Context, p string) ([]byte, error) {
		switch p {
		case district:
			return []byte(sampleIndex), nil
		case bootstrapCard:
			return []byte(sampleCard), nil
		}
		return nil, al.Reject(al.Denied)
	}
	mir := func(_ context.Context, p string) ([]byte, error) {
		switch p {
		case mirPage(1):
			return []byte(`<h1>Дома в Юрьянском районе</h1><article><a href="https://dom.mirkvartir.ru/900000101/">Дом</a><a>Гирсово</a></article>`), nil
		case "/900000101/":
			return []byte(mirFixture), nil
		}
		return nil, al.Reject(al.Denied)
	}
	var completed []string
	path := filepath.Join(t.TempDir(), "registry.json")
	result, e := executeTransaction(context.Background(), path, specs, program, stages, m2, mir,
		func(context.Context) error { return nil }, nil, func(id string, _, _ int) { completed = append(completed, id) }, int64(2000))
	if e != nil {
		t.Fatal(e)
	}
	expected, e := Saved(path)
	if e != nil || !reflect.DeepEqual(result, expected) || len(result["listings"].([]any)) != 2 {
		t.Fatal(e, result)
	}
	if len(completed) < 10 || completed[0] != "old" || completed[len(completed)-1] != "publication" {
		t.Fatal(completed)
	}
	off := func(context.Context, string) ([]byte, error) { return nil, al.Reject(al.Unavailable) }
	partialPath := filepath.Join(t.TempDir(), "partial.json")
	partial, e := executeTransaction(context.Background(), partialPath, specs, program, stages, m2, off, func(context.Context) error { return nil }, nil, nil, 3000)
	if e != nil || len(partial["listings"].([]any)) != 1 {
		t.Fatal(partial, e)
	}
	observation := partial["observation"].(al.Inputs)
	if observation["coverage_limited"] != true || observation["sources"].(al.Inputs)["mirkvartir"].(al.Inputs)["status"] != "unavailable" {
		t.Fatal(observation)
	}
	blockedPath := filepath.Join(t.TempDir(), "blocked.json")
	if _, e = executeTransaction(context.Background(), blockedPath, specs, program, stages, off, off, func(context.Context) error { return nil }, nil, nil, 4000); !al.Is(e, al.Unavailable) {
		t.Fatal(e)
	}
	if _, e = os.Stat(blockedPath); !os.IsNotExist(e) {
		t.Fatal("wrote unobserved registry", e)
	}
	stages[transactionKey] = strings.Replace(stages[transactionKey], "then kirov.parallel_sources@1.0.0()", "then kirov.read_registry@1.0.0()", 1)
	if _, e = executeTransaction(context.Background(), blockedPath, specs, program, stages, off, off, func(context.Context) error { return nil }, nil, nil, 5000); !al.Is(e, al.Denied) {
		t.Fatal(e)
	}

}
