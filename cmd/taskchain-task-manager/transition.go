package main

import (
	"errors"
	"flag"
	"fmt"
	"github.com/Gizzahub/taskchain-task-manager/internal/outputformat"
	"github.com/Gizzahub/taskchain-task-manager/internal/taskstore"
	"io"
	"strings"
)

func readClaimInput(in io.Reader) (string, error) {
	raw, err := io.ReadAll(io.LimitReader(in, 35))
	token := strings.TrimSuffix(strings.TrimSuffix(string(raw), "\n"), "\r")
	if err != nil || len(raw) > 34 || len(token) != 32 || strings.Trim(token, "0123456789abcdef") != "" {
		return "", errors.New("expected one claim token on stdin")
	}
	return token, nil
}

func runTransition(args []string, in io.Reader, out, errOut io.Writer) int {
	flags := flag.NewFlagSet(args[0], flag.ContinueOnError)
	flags.SetOutput(errOut)
	dir := flags.String("dir", "tasks", "task board directory")
	id := flags.String("id", "", "canonical task ID")
	owner := flags.String("owner", "", "claim owner")
	token := flags.String("token", "", "held claim token")
	var fromInput bool
	if args[0] == "recover" {
		flags.BoolVar(&fromInput, "token-stdin", false, "read the original claim token from standard input instead of --token")
	}
	requestID := flags.String("request-id", "", "unique transition retry identifier (32 lowercase hex)")
	from := flags.String("from", "", "expected source workflow zone")
	to := flags.String("to", "", "target workflow zone")
	asJSON := flags.Bool("json", false, "write JSON")
	if err := flags.Parse(args[1:]); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	if fromInput {
		supplied := false
		flags.Visit(func(f *flag.Flag) {
			if f.Name == "token" {
				supplied = true
			}
		})
		if supplied {
			fmt.Fprintln(errOut, "--token and --token-stdin cannot be combined")
			return 2
		}
		value, err := readClaimInput(in)
		if err != nil {
			fmt.Fprintln(errOut, err)
			return 2
		}
		*token = value
	}
	if flags.NArg() != 0 || !*asJSON || *dir == "" || *id == "" || *owner == "" || *token == "" || *requestID == "" || *from == "" || *to == "" {
		fmt.Fprintln(errOut, "expected --dir <board> --id TASK-N --owner <owner> --token <claim token> --request-id <32 lowercase hex> --from <zone> --to <zone> --json")
		return 2
	}
	req := taskstore.TransitionRequest{ID: *id, Owner: *owner, Token: *token, RequestID: *requestID, From: *from, To: *to}
	var result taskstore.TransitionResult
	var err error
	if args[0] == "recover" {
		result, err = taskstore.Recover(*dir, req)
	} else {
		result, err = taskstore.Transition(*dir, req)
	}
	if err != nil {
		fmt.Fprintln(errOut, args[0]+":", err)
		return 1
	}
	if err := outputformat.Encode(out, result); err != nil {
		fmt.Fprintln(errOut, "write result (retry with exactly the same request-id and arguments):", err)
		return 1
	}
	return 0
}
