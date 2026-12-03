package main

import (
	"encoding/hex"
	"strings"
)

// Public process identity already used in position life references. The signer
// key is never exported; this identifier alone is not an execution capability.
func validPositionRunID(id string) bool {
	if len(id) != 32 || strings.ToLower(id) != id {
		return false
	}
	_, err := hex.DecodeString(id)
	return err == nil
}

func sameObservedRun(native bool, expected, current string) bool {
	if !native {
		return expected == "" && current == ""
	}
	return validPositionRunID(expected) && validPositionRunID(current) && expected == current
}
