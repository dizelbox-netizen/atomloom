package main

import (
	"encoding/base64"
	"strings"
	"testing"
)

func TestWorkbookEnvelope(t *testing.T) {
	good := base64.StdEncoding.EncodeToString([]byte("PK\x03\x04"))
	if data, e := workbook(good); e != nil || string(data) != "PK\x03\x04" {
		t.Fatal("valid ZIP envelope refused")
	}
	for _, bad := range []string{"", good + "\n", good[:len(good)-3] + "B==", "dGV4dA==", strings.Repeat("A", maxEncodedBytes+4)} {
		if data, e := workbook(bad); e == nil || data != nil {
			t.Fatal("invalid ZIP envelope accepted")
		}
	}
}
