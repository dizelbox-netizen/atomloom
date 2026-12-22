package main

import (
	"fmt"
	"os"

	batch "github.com/dizelbox-netizen/atomloom/examples/kirov-saved-card-batch"
)

func main() {
	document, err := batch.Bundle()
	if err != nil {
		fmt.Fprintln(os.Stderr, "Could not materialize local formula")
		os.Exit(1)
	}
	if n, err := os.Stdout.WriteString(document); err != nil || n != len(document) {
		os.Exit(1)
	}
}
