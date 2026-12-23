//go:build !atomloom_experimental_minimal_managed_gallery

package studio

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
	fixture "github.com/dizelbox-netizen/atomloom/examples/session-bucket-audit"
	"github.com/dizelbox-netizen/atomloom/std"
)

func TestStudioSessionBucketAuditManagedFixture(t *testing.T) {
	const id = "session-bucket-audit"
	const plan = "26086eff1e70042299454647dad898b56f382529cebd651576508a89b4c66f8e"
	source, inputs := fixture.Fixture()
	if fmt.Sprintf("%x", sha256.Sum256([]byte(source))) != "dbd8c846b6472525c84962687ed4c79b4f40937d4c8e031127bbb8d62441823b" ||
		fmt.Sprintf("%x", sha256.Sum256([]byte(inputs))) != "03fbfcb4bc7a45af6f3389d828361551573889fc7e7d12a16166fad031a6df45" {
		t.Fatal("fixture bytes differ from the verified CLI example")
	}
	post := func(wb local, path string, body al.Inputs) al.Inputs {
		t.Helper()
		raw, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		req := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:7071"+path, bytes.NewReader(raw))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Origin", "http://127.0.0.1:7071")
		req.Header.Set("Sec-Fetch-Site", "same-origin")
		w := httptest.NewRecorder()
		wb.ServeHTTP(w, req)
		reply, err := al.Decode(w.Body.Bytes())
		if w.Code != 200 || err != nil {
			t.Fatal(w.Code, err)
		}
		return reply.(al.Inputs)
	}
	inert := local{slots: make(chan struct{}, 1)}
	listed := post(inert, "/api/authoring", al.Inputs{"action": "gallery_list_v1", "q": id})
	wantMeta := al.Inputs{"id": id, "label": "Проверить полноту временных интервалов", "kind": "Контроль данных · текст .loom",
		"description": "Различает смешанный, полный и пустой интервалы на заданной сетке наблюдений.", "format": "loom"}
	if !reflect.DeepEqual(listed, al.Inputs{"items": []any{wantMeta}, "next_cursor": nil}) {
		t.Fatal("metadata list must be closed and inert")
	}
	loaded := post(inert, "/api/authoring", al.Inputs{"action": "gallery_item_v1", "id": id})
	if len(loaded) != 4 || loaded["id"] != id || loaded["formula"] != source || loaded["inputs"] != inputs ||
		loaded["meta"].(al.Inputs)["format"] != "loom" {
		t.Fatal("hydration returned wrong fixture")
	}
	running := local{snapshot: std.Registry().Snapshot(), slots: make(chan struct{}, 1)}
	req := al.Inputs{"formula": source, "inputs": inputs, "execute": false}
	check := post(running, "/api/preview", req)
	if check["outputs"] != nil || check["hash"] != plan {
		t.Fatal("Inspect should return the expected plan without execution outputs")
	}
	graph := check["graph"].(al.Inputs)["steps"].([]any)
	if len(graph) != 1 || graph[0].(al.Inputs)["operation"] != "quality.audit_session_buckets_int@1.0.0" ||
		graph[0].(al.Inputs)["effect"] != "pure" || graph[0].(al.Inputs)["id"] != "checked" {
		t.Fatal("expected just the inspectable pure native atom")
	}
	req["execute"] = true
	run := func() al.Inputs {
		t.Helper()
		reply := post(running, "/api/preview", req)
		wire, ok := reply["outputs"].(string)
		if !ok || reply["hash"] != plan {
			t.Fatal("wrong preview binding")
		}
		v, err := al.Decode([]byte(wire))
		if err != nil {
			t.Fatal(err)
		}
		return v.(al.Inputs)
	}
	// Independent oracle: a mixed 15-slot bucket, a complete bucket, and a wholly absent bucket.
	const golden = `{"audit":[{"start":1737960300,"end":1737961200,"expected":15,"observed":15,"matched":10,"missing":0,"mismatched":5,"inside_session":false,"complete":false},{"start":1737961200,"end":1737962100,"expected":15,"observed":15,"matched":15,"missing":0,"mismatched":0,"inside_session":true,"complete":true},{"start":1737962100,"end":1737963000,"expected":15,"observed":0,"matched":0,"missing":15,"mismatched":0,"inside_session":true,"complete":false}]}`
	want, err := al.Decode([]byte(golden))
	if err != nil || !reflect.DeepEqual(run(), want) {
		t.Fatal("wrong exact preview oracle")
	}
	// Editing input JSON removes the last observed minute of the complete bucket.
	editable, err := al.Decode([]byte(inputs))
	if err != nil {
		t.Fatal(err)
	}
	modified := editable.(al.Inputs)
	rows := modified["rows"].([]any)
	if rows[0].(al.Inputs)["time"] != int64(1737962040) {
		t.Fatal("wrong deletion fixture")
	}
	modified["rows"] = rows[1:]
	edited, err := json.Marshal(modified)
	if err != nil {
		t.Fatal(err)
	}
	req["inputs"] = string(edited)
	second := want.(al.Inputs)["audit"].([]any)[1].(al.Inputs)
	second["observed"], second["matched"], second["missing"], second["complete"] = int64(14), int64(14), int64(1), false
	if !reflect.DeepEqual(run(), want) {
		t.Fatal("edited input should affect only the second bucket")
	}
	if original, unchanged := fixture.Fixture(); original != source || unchanged != inputs {
		t.Fatal("Gallery fixture was changed by editing")
	}
}
