package buildcandidate

import (
	"bytes"
	"context"
	"fmt"
	"os/exec"
	"time"
)

const commandMaxBytes = 32 << 20

type invocation struct {
	Executable, Directory string
	Args, Env             []string
}

type executor func(context.Context, invocation) ([]byte, []byte, error)

type boundedBuffer struct {
	bytes.Buffer
	overflow bool
}

func (b *boundedBuffer) Write(raw []byte) (int, error) {
	n := len(raw)
	remaining := commandMaxBytes - b.Len()
	if n > remaining {
		b.overflow = true
		raw = raw[:remaining]
	}
	_, _ = b.Buffer.Write(raw)
	return n, nil
}

func execute(ctx context.Context, call invocation) ([]byte, []byte, error) {
	cmd := exec.CommandContext(ctx, call.Executable, call.Args...)
	cmd.Dir, cmd.Env = call.Directory, append([]string(nil), call.Env...)
	cmd.WaitDelay = 2 * time.Second
	if err := configureCommand(cmd); err != nil {
		return nil, nil, err
	}
	var out, errs boundedBuffer
	cmd.Stdout, cmd.Stderr = &out, &errs
	err := cmd.Run()
	if out.overflow || errs.overflow {
		err = fmt.Errorf("command output exceeded its byte budget")
	}
	return out.Bytes(), errs.Bytes(), err
}
