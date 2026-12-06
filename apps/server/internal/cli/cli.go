// Package cli is the docmind command line: servers, worker, administration and queries.
package cli

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"os"
	"sort"
	"strings"

	"docmind/server/internal/bootstrap"
	"docmind/server/internal/domain"
	"docmind/server/internal/platform/config"
	"docmind/server/internal/platform/logging"
)

// Version is the program version. The build sets it with -ldflags.
var Version = "dev"

// Exit codes.
const (
	exitOK    = 0
	exitError = 1
	exitUsage = 2
)

// Env is what a command can use. Tests replace the streams and the environment.
type Env struct {
	Stdin  io.Reader
	Stdout io.Writer
	Stderr io.Writer
	Lookup func(string) (string, bool)
}

type command struct {
	name    string
	summary string
	run     func(ctx context.Context, e *Env, args []string) error
}

func commands() []command {
	return []command{
		{"serve", "Run the REST API (and the web client endpoints, MCP at /mcp)", cmdServe},
		{"worker", "Run the ingestion worker", cmdWorker},
		{"mcp", "MCP server: mcp serve [--transport stdio|http]", cmdMCP},
		{"db", "Database: db upgrade", cmdDB},
		{"tenant", "Tenants: tenant create | tenant quota", cmdTenant},
		{"key", "API keys: key create | key list | key revoke", cmdKey},
		{"kb", "Knowledge bases: kb create | list | rename | delete", cmdKB},
		{"ingest", "Ingest files or folders into a knowledge base", cmdIngest},
		{"search", "Search chunks", cmdSearch},
		{"query", "Ask a question and print the answer with citations", cmdQuery},
		{"job", "Show an ingestion job", cmdJob},
		{"usage", "Show the quotas and usage of the tenant", cmdUsage},
		{"audit", "Audit events: audit list", cmdAudit},
		{"version", "Print the version and the text engine backend", cmdVersion},
	}
}

// usageError is printed with the usage of the command and exits with 2.
type usageError struct{ msg string }

func (e usageError) Error() string { return e.msg }

func usagef(format string, args ...any) error { return usageError{fmt.Sprintf(format, args...)} }

// Run executes the command line and returns the exit code.
func Run(ctx context.Context, e *Env, args []string) int {
	if len(args) == 0 || args[0] == "-h" || args[0] == "--help" || args[0] == "help" {
		printHelp(e.Stdout)
		return exitOK
	}
	for _, c := range commands() {
		if c.name != args[0] {
			continue
		}
		err := c.run(ctx, e, args[1:])
		if err == nil || errors.Is(err, flag.ErrHelp) {
			return exitOK
		}
		var ue usageError
		if errors.As(err, &ue) {
			fmt.Fprintf(e.Stderr, "docmind %s: %s\n", c.name, ue.msg)
			return exitUsage
		}
		var de *domain.Error
		if errors.As(err, &de) {
			fmt.Fprintf(e.Stderr, "Error (%s): %s\n", de.Code, de.Message)
			return exitUsage
		}
		fmt.Fprintf(e.Stderr, "Error: %s\n", logging.Redact(err.Error()))
		return exitError
	}
	fmt.Fprintf(e.Stderr, "docmind: unknown command %q. Run 'docmind help'.\n", args[0])
	return exitUsage
}

func printHelp(w io.Writer) {
	fmt.Fprintln(w, "DocMind: knowledge bases with hybrid search and answers with citations.")
	fmt.Fprintln(w, "\nUsage: docmind <command> [options]\n\nCommands:")
	for _, c := range commands() {
		fmt.Fprintf(w, "  %-9s %s\n", c.name, c.summary)
	}
	fmt.Fprintln(w, "\nConfiguration comes from DOCMIND_* environment variables (see .env.example).")
	fmt.Fprintln(w, "Tenant commands (kb, ingest, search, query, job, usage, audit) read DOCMIND_API_KEY.")
}

// newFlags returns a flag set that writes its usage to stderr.
func newFlags(e *Env, name, usage string) *flag.FlagSet {
	fs := flag.NewFlagSet("docmind "+name, flag.ContinueOnError)
	fs.SetOutput(e.Stderr)
	fs.Usage = func() {
		fmt.Fprintf(e.Stderr, "Usage: docmind %s\n", usage)
		fs.PrintDefaults()
	}
	return fs
}

// parse parses flags that may come before or after the positional arguments.
func parse(fs *flag.FlagSet, args []string) ([]string, error) {
	var positional []string
	for {
		if err := fs.Parse(args); err != nil {
			return nil, err
		}
		args = fs.Args()
		if len(args) == 0 {
			return positional, nil
		}
		positional = append(positional, args[0])
		args = args[1:]
	}
}

func (e *Env) config() (config.Config, error) { return config.LoadFrom(e.Lookup) }

func (e *Env) logger(cfg config.Config) *slog.Logger { return logging.New(e.Stderr, cfg.LogLevel) }

// withRuntime builds the runtime, runs fn and closes the runtime.
func withRuntime(ctx context.Context, e *Env, fn func(rt *bootstrap.Runtime) error) error {
	cfg, err := e.config()
	if err != nil {
		return err
	}
	rt, err := bootstrap.Build(ctx, cfg, e.logger(cfg))
	if err != nil {
		return err
	}
	defer rt.Close()
	return fn(rt)
}

// tenantContext authenticates DOCMIND_API_KEY.
func tenantContext(ctx context.Context, e *Env, rt *bootstrap.Runtime, iface domain.Interface) (domain.TenantContext, error) {
	key, _ := e.Lookup("DOCMIND_API_KEY")
	if strings.TrimSpace(key) == "" {
		return domain.TenantContext{}, usagef("set DOCMIND_API_KEY with a key from 'docmind key create'")
	}
	return rt.Tenants.Authenticate(ctx, strings.TrimSpace(key), iface)
}

func printJSON(w io.Writer, v any) error {
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	enc.SetEscapeHTML(false)
	return enc.Encode(v)
}

func limitText(v *int64) string {
	if v == nil {
		return "unlimited"
	}
	return fmt.Sprint(*v)
}

func roleNames(roles []domain.Role) string {
	names := make([]string, len(roles))
	for i, r := range roles {
		names[i] = string(r)
	}
	sort.Strings(names)
	return strings.Join(names, ",")
}

// DefaultEnv is the environment of the real process.
func DefaultEnv() *Env {
	return &Env{Stdin: os.Stdin, Stdout: os.Stdout, Stderr: os.Stderr, Lookup: os.LookupEnv}
}
