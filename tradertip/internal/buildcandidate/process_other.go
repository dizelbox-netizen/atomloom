//go:build !darwin && !linux

package buildcandidate

import (
	"fmt"
	"os/exec"
)

func configureCommand(*exec.Cmd) error {
	return fmt.Errorf("isolated build process cancellation requires a supported Darwin/Linux host")
}
