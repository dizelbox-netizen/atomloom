package main

import (
	"bytes"
	"context"
	"io"
	"os"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/textdsl"
	"github.com/dizelbox-netizen/atomloom/webdata"
)

func readHTTPBearer(stdin io.Reader) (string, error) {
	if stdin == nil {
		return "", al.Reject(al.Invalid)
	}
	if file, ok := stdin.(*os.File); ok {
		info, err := file.Stat()
		if err != nil || info.Mode()&os.ModeCharDevice != 0 {
			return "", al.Reject(al.Denied)
		}
	}
	data, err := io.ReadAll(io.LimitReader(stdin, webdata.MaxHTTPBearerBytes+3))
	defer clear(data)
	if err != nil {
		return "", al.Reject(al.Unavailable)
	}
	// Accept a single token, optionally terminated by one LF or CRLF.
	token := bytes.TrimSuffix(data, []byte("\n"))
	if len(token) < len(data) {
		token = bytes.TrimSuffix(token, []byte("\r"))
	}
	if len(token) == 0 || len(token) > webdata.MaxHTTPBearerBytes {
		return "", al.Reject(al.Invalid)
	}
	return string(token), nil
}

func runHTTPCommand(ctx context.Context, registry *al.Registry, args []string, stdin io.Reader) (any, error) {
	return runHTTPCommandProfile(ctx, registry, args, stdin, false)
}

func runHTTPCommandProfile(ctx context.Context, registry *al.Registry, args []string, stdin io.Reader, sequence bool) (any, error) {
	allowFlag := "--allow-get"
	if sequence {
		allowFlag = "--allow-gets"
	}
	if len(args) < 5 || len(args) > 7 {
		return nil, al.Reject(al.Invalid)
	}
	var input, replay, permission string
	var bearer bool
	var token string
	for i := 1; i < len(args); i++ {
		if args[i] == "--bearer-stdin" && !bearer {
			bearer = true
			continue
		}
		if i+1 >= len(args) || args[i+1] == "" {
			return nil, al.Reject(al.Invalid)
		}
		switch args[i] {
		case "--input":
			if input != "" {
				return nil, al.Reject(al.Invalid)
			}
			input = args[i+1]
		case allowFlag:
			if permission != "" {
				return nil, al.Reject(al.Invalid)
			}
			permission = args[i+1]
		case "--replay":
			if replay != "" {
				return nil, al.Reject(al.Invalid)
			}
			replay = args[i+1]
		default:
			return nil, al.Reject(al.Invalid)
		}
		i++
	}
	if input == "" || permission == "" || replay != "" && bearer {
		return nil, al.Reject(al.Invalid)
	}
	formula, err := readHubFile(args[0], textdsl.MaxBytes)
	if err != nil {
		return nil, err
	}
	raw, err := readHubFile(input, al.MaxBytes)
	if err != nil {
		return nil, err
	}
	value, err := al.Decode(raw)
	if err != nil {
		return nil, al.Reject(al.CodeOf(err))
	}
	in, ok := value.(al.Inputs)
	if !ok {
		return nil, al.Reject(al.Invalid)
	}
	if bearer {
		token, err = readHTTPBearer(stdin)
		if err != nil {
			return nil, err
		}
	}
	if sequence {
		return runHTTPSequenceCommand(ctx, registry, formula, in, permission, token, replay)
	}
	opts := webdata.HTTPOptions{AllowGET: permission, Bearer: token}
	if replay != "" {
		opts.Replay, err = readHubFile(replay, 1<<20)
		if err != nil {
			return nil, err
		}
		// Even an empty file selects offline replay.
		if opts.Replay == nil {
			opts.Replay = []byte{}
		}
	}
	result, err := webdata.RunHTTP(ctx, registry, formula, in, opts)
	if err != nil {
		return nil, err
	}
	return result.Outputs, nil
}
