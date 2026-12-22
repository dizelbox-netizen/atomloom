package studio

const kirovSnapshotSpanKey = "next_snapshot_span"

// kirovSnapshotSpan identifies exact UTF-8 bytes in the regular sole-run output.
// This is not an authenticity proof and carries no duplicate record values.
func kirovSnapshotSpan(source string, bundle bool, graph graphView, output []byte) ([2]int, bool) {
	if kirovLocalProfile(source, bundle, graph) == "" {
		return [2]int{}, false
	}
	field, ok := sourceField(output, "next_snapshot")
	if !ok || len(field.value) < 2 || len(field.value) > maxSampleTextFile ||
		field.value[0] != '[' || field.value[len(field.value)-1] != ']' {
		return [2]int{}, false
	}
	return [2]int{field.valueStart, field.valueStart + len(field.value)}, true
}
