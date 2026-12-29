// Command agentctl manages virtual keys on the LLM gateway.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"math"
	"os"
	"os/signal"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/likelymichael/agent-platform/internal/litellm"
)

const usage = `Usage:
  agentctl key create --name NAME --models A,B --budget USD --period 1d [--out FILE]
  agentctl spend --key-name NAME

Environment:
  LITELLM_MASTER_KEY  gateway admin key (required)
  GATEWAY_URL         default http://127.0.0.1:$GATEWAY_PORT, port 4000 if unset
`

// Names become file names, so they can't contain path separators.
var validName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]*$`)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	err := run(ctx, os.Args[1:], os.Getenv, os.Stdout)
	switch {
	case errors.Is(err, flag.ErrHelp):
		fmt.Print(usage)
	case err != nil:
		fmt.Fprintln(os.Stderr, "agentctl:", err)
		os.Exit(1)
	}
}

func run(ctx context.Context, args []string, getenv func(string) string, out io.Writer) error {
	switch {
	case len(args) == 0, args[0] == "help", args[0] == "-h", args[0] == "--help":
		return flag.ErrHelp
	case len(args) >= 2 && args[0] == "key" && args[1] == "create":
		return keyCreate(ctx, args[2:], getenv, out)
	case args[0] == "spend":
		return spend(ctx, args[1:], getenv, out)
	}
	return fmt.Errorf("unknown command %q; run agentctl help", strings.Join(args, " "))
}

func keyCreate(ctx context.Context, args []string, getenv func(string) string, out io.Writer) error {
	fs := newFlagSet("key create")
	name := fs.String("name", "", "")
	models := fs.String("models", "", "")
	budget := fs.Float64("budget", 0, "")
	period := fs.String("period", "", "")
	path := fs.String("out", "", "")
	if err := parse(fs, args); err != nil {
		return err
	}
	if !validName.MatchString(*name) {
		return errors.New("--name is required: letters, digits, '.', '_' and '-' only")
	}
	list := splitModels(*models)
	if len(list) == 0 {
		return errors.New("--models is required, for example scoring,drafting")
	}
	if !(*budget > 0) || math.IsInf(*budget, 0) {
		return errors.New("--budget must be a positive amount in USD")
	}
	if *period == "" {
		return errors.New("--period is required, for example 1d")
	}
	if *path == "" {
		*path = filepath.Join(".keys", *name)
	}
	client, err := newClient(getenv)
	if err != nil {
		return err
	}

	// The gateway shows a key only once, so make sure it can be saved first.
	if err := os.MkdirAll(filepath.Dir(*path), 0o700); err != nil {
		return err
	}
	f, err := os.OpenFile(*path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return fmt.Errorf("reserve key file: %w", err)
	}
	defer f.Close()

	key, err := client.CreateKey(ctx, litellm.KeyRequest{Name: *name, Models: list, Budget: *budget, Period: *period})
	if err != nil {
		os.Remove(*path)
		return err
	}
	if _, err := fmt.Fprintln(f, key); err != nil {
		return fmt.Errorf("key %q was created but could not be saved: %w", *name, err)
	}
	if err := f.Close(); err != nil {
		return fmt.Errorf("key %q was created but could not be saved: %w", *name, err)
	}
	fmt.Fprintf(out, "Created key %q for %s, limited to $%g per %s.\nSaved to %s\n",
		*name, strings.Join(list, ", "), *budget, *period, *path)
	return nil
}

func spend(ctx context.Context, args []string, getenv func(string) string, out io.Writer) error {
	fs := newFlagSet("spend")
	name := fs.String("key-name", "", "")
	if err := parse(fs, args); err != nil {
		return err
	}
	if *name == "" {
		return errors.New("--key-name is required")
	}
	client, err := newClient(getenv)
	if err != nil {
		return err
	}
	s, err := client.SpendByName(ctx, *name)
	if err != nil {
		return err
	}
	fmt.Fprintf(out, "Key:       %s\nModels:    %s\n", s.Name, strings.Join(s.Models, ", "))
	if s.MaxBudget != nil {
		fmt.Fprintf(out, "Spend:     $%.6f of $%g per %s\n", s.Spend, *s.MaxBudget, s.Period)
	} else {
		fmt.Fprintf(out, "Spend:     $%.6f, no budget\n", s.Spend)
	}
	fmt.Fprintf(out, "All time:  $%.6f\n", s.TotalSpend)
	if s.BudgetResetAt != nil {
		fmt.Fprintf(out, "Resets:    %s\n", s.BudgetResetAt.UTC().Format(time.RFC3339))
	}
	return nil
}

func newFlagSet(name string) *flag.FlagSet {
	fs := flag.NewFlagSet(name, flag.ContinueOnError)
	fs.SetOutput(io.Discard) // main prints errors and usage
	return fs
}

func parse(fs *flag.FlagSet, args []string) error {
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() > 0 {
		return fmt.Errorf("unexpected argument %q", fs.Arg(0))
	}
	return nil
}

func splitModels(s string) []string {
	var out []string
	for _, m := range strings.Split(s, ",") {
		if m = strings.TrimSpace(m); m != "" {
			out = append(out, m)
		}
	}
	return out
}

func newClient(getenv func(string) string) (*litellm.Client, error) {
	key := getenv("LITELLM_MASTER_KEY")
	if key == "" {
		return nil, errors.New("LITELLM_MASTER_KEY is not set; load it with: set -a; . ./.env; set +a")
	}
	base := getenv("GATEWAY_URL")
	if base == "" {
		port := getenv("GATEWAY_PORT")
		if port == "" {
			port = "4000"
		}
		base = "http://127.0.0.1:" + port
	}
	return litellm.New(base, key), nil
}
