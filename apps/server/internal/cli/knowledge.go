package cli

import (
	"context"
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"docmind/server/internal/bootstrap"
	"docmind/server/internal/domain"
	"docmind/server/internal/ports"
	"docmind/server/internal/usecase"
)

// tenantCommand runs fn with the runtime and the tenant of DOCMIND_API_KEY.
func tenantCommand(ctx context.Context, e *Env, fn func(rt *bootstrap.Runtime, tc domain.TenantContext) error) error {
	return withRuntime(ctx, e, func(rt *bootstrap.Runtime) error {
		tc, err := tenantContext(ctx, e, rt, domain.InterfaceCLI)
		if err != nil {
			return err
		}
		return fn(rt, tc)
	})
}

func loadConfigFile(path string) (map[string]any, error) {
	if path == "" {
		return nil, nil
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var cfg map[string]any
	if err := json.Unmarshal(data, &cfg); err != nil || cfg == nil {
		return nil, usagef("the configuration file must contain a JSON object")
	}
	return cfg, nil
}

func cmdKB(ctx context.Context, e *Env, args []string) error {
	if len(args) == 0 {
		return usagef("usage: docmind kb create <slug> [--name N] [--config file.json] | kb list | kb rename <slug> <name> | kb delete <slug> [--yes]")
	}
	switch args[0] {
	case "create":
		fs := newFlags(e, "kb create", "kb create <slug> [--name N] [--config file.json]")
		name := fs.String("name", "", "display name (default: the slug)")
		cfgPath := fs.String("config", "", "JSON file with a (partial) configuration")
		pos, err := parse(fs, args[1:])
		if err != nil {
			return err
		}
		if len(pos) != 1 {
			return usagef("give one knowledge base slug")
		}
		cfg, err := loadConfigFile(*cfgPath)
		if err != nil {
			return err
		}
		if *name == "" {
			*name = pos[0]
		}
		return tenantCommand(ctx, e, func(rt *bootstrap.Runtime, tc domain.TenantContext) error {
			kb, err := rt.UseCases.KnowledgeBases.Create(ctx, tc, pos[0], *name, cfg)
			if err != nil {
				return err
			}
			fmt.Fprintf(e.Stdout, "Knowledge base '%s' created: %s\n", kb.Slug, kb.ID)
			return nil
		})
	case "list":
		return tenantCommand(ctx, e, func(rt *bootstrap.Runtime, tc domain.TenantContext) error {
			items, err := rt.UseCases.KnowledgeBases.List(ctx, tc)
			if err != nil {
				return err
			}
			for _, s := range items {
				fmt.Fprintf(e.Stdout, "%s\t%d documents\t%s\n", s.KnowledgeBase.Slug, s.DocumentCount, s.KnowledgeBase.Name)
			}
			return nil
		})
	case "rename":
		if len(args) != 3 {
			return usagef("usage: docmind kb rename <slug> <name>")
		}
		return tenantCommand(ctx, e, func(rt *bootstrap.Runtime, tc domain.TenantContext) error {
			s, err := rt.UseCases.KnowledgeBases.Rename(ctx, tc, args[1], args[2])
			if err != nil {
				return err
			}
			fmt.Fprintf(e.Stdout, "Knowledge base '%s' renamed to '%s'.\n", s.KnowledgeBase.Slug, s.KnowledgeBase.Name)
			return nil
		})
	case "delete":
		fs := newFlags(e, "kb delete", "kb delete <slug> [--yes]")
		yes := fs.Bool("yes", false, "delete; without it only shows what would be deleted")
		pos, err := parse(fs, args[1:])
		if err != nil {
			return err
		}
		if len(pos) != 1 {
			return usagef("give one knowledge base slug")
		}
		return tenantCommand(ctx, e, func(rt *bootstrap.Runtime, tc domain.TenantContext) error {
			r, err := rt.UseCases.KnowledgeBases.Delete(ctx, tc, pos[0], *yes)
			if err != nil {
				return err
			}
			verb := "Would delete"
			if r.Executed {
				verb = "Deleted"
			}
			fmt.Fprintf(e.Stdout, "%s '%s': %d documents, %d versions, %d chunks, %d vectors.\n", verb, pos[0], r.Documents, r.Versions, r.Chunks, r.Embeddings)
			if !r.Executed {
				fmt.Fprintln(e.Stdout, "Run again with --yes to delete.")
			}
			return nil
		})
	}
	return usagef("unknown subcommand %q", args[0])
}

// collect expands folders into the supported files they contain, sorted.
func collect(e *Env, paths []string) []string {
	var files []string
	for _, p := range paths {
		info, err := os.Stat(p)
		switch {
		case err != nil:
			fmt.Fprintf(e.Stderr, "Not found: %s\n", p)
		case info.IsDir():
			_ = filepath.WalkDir(p, func(path string, d fs.DirEntry, err error) error {
				if err == nil && !d.IsDir() {
					if _, ok := domain.MimeByExtension[strings.ToLower(filepath.Ext(path))]; ok {
						files = append(files, path)
					}
				}
				return nil
			})
		default:
			files = append(files, p)
		}
	}
	sort.Strings(files)
	return files
}

func cmdIngest(ctx context.Context, e *Env, args []string) error {
	fs := newFlags(e, "ingest", "ingest <kb> <path>... [--wait] [--metadata '{...}']")
	wait := fs.Bool("wait", false, "run the pending jobs in this process and wait")
	metadata := fs.String("metadata", "{}", "JSON metadata for every document")
	pos, err := parse(fs, args)
	if err != nil {
		return err
	}
	if len(pos) < 2 {
		return usagef("give a knowledge base and at least one file or folder")
	}
	var meta map[string]any
	if err := json.Unmarshal([]byte(*metadata), &meta); err != nil || meta == nil {
		return usagef("--metadata must be a JSON object")
	}
	files := collect(e, pos[1:])
	if len(files) == 0 {
		return usagef("no supported files found")
	}
	return tenantCommand(ctx, e, func(rt *bootstrap.Runtime, tc domain.TenantContext) error {
		submitted, skipped, jobs := 0, 0, 0
		for _, path := range files {
			data, err := os.ReadFile(path)
			if err != nil {
				fmt.Fprintf(e.Stderr, "Skipped %s: %v\n", path, err)
				continue
			}
			uri := filepath.ToSlash(path)
			res, err := rt.UseCases.Ingestion.Submit(ctx, tc, usecase.SubmitInput{
				KnowledgeBase: pos[0], ExternalID: uri,
				Raw: domain.RawDocument{Filename: filepath.Base(path), Data: data, SourceType: domain.SourceFile, SourceURI: uri, Metadata: meta},
			})
			if err != nil {
				if de, ok := domain.AsError(err); ok {
					fmt.Fprintf(e.Stderr, "Skipped %s: %s\n", path, de.Message)
					continue
				}
				return err
			}
			jobs++
			if res.Skipped {
				skipped++
			} else {
				submitted++
			}
		}
		if *wait {
			if _, err := newWorker(rt, "cli").RunUntilIdle(ctx); err != nil {
				return err
			}
		}
		fmt.Fprintf(e.Stdout, "Submitted %d documents (%d unchanged). Jobs: %d.\n", submitted, skipped, jobs)
		return nil
	})
}

func cmdSearch(ctx context.Context, e *Env, args []string) error {
	fs := newFlags(e, "search", "search <kb> <query> [--top-k 8] [--json]")
	topK := fs.Int("top-k", 8, "number of results")
	asJSON := fs.Bool("json", false, "print JSON")
	pos, err := parse(fs, args)
	if err != nil {
		return err
	}
	if len(pos) != 2 {
		return usagef("give a knowledge base and a query")
	}
	return tenantCommand(ctx, e, func(rt *bootstrap.Runtime, tc domain.TenantContext) error {
		res, err := rt.UseCases.Search.Execute(ctx, tc, usecase.SearchInput{KnowledgeBase: pos[0], Text: pos[1], TopK: *topK})
		if err != nil {
			return err
		}
		if *asJSON {
			out := make([]map[string]any, len(res.Results))
			for i, r := range res.Results {
				out[i] = map[string]any{"rank": i + 1, "score": r.Score, "document": r.Chunk.DocumentTitle, "page": r.Chunk.Page, "section": r.Chunk.Section, "text": r.Chunk.Text}
			}
			return printJSON(e.Stdout, out)
		}
		for i, r := range res.Results {
			where := ""
			if r.Chunk.Page != nil {
				where = fmt.Sprintf(" p.%d", *r.Chunk.Page)
			}
			text := []rune(strings.ReplaceAll(r.Chunk.Text, "\n", " "))
			if len(text) > 300 {
				text = text[:300]
			}
			fmt.Fprintf(e.Stdout, "[%d] %s%s (%.4f)\n    %s\n", i+1, r.Chunk.DocumentTitle, where, r.Score, string(text))
		}
		return nil
	})
}

func cmdQuery(ctx context.Context, e *Env, args []string) error {
	fs := newFlags(e, "query", "query <kb> <question> [--stream] [--json]")
	stream := fs.Bool("stream", false, "print the answer while it is generated")
	asJSON := fs.Bool("json", false, "print JSON")
	pos, err := parse(fs, args)
	if err != nil {
		return err
	}
	if len(pos) != 2 {
		return usagef("give a knowledge base and a question")
	}
	return tenantCommand(ctx, e, func(rt *bootstrap.Runtime, tc domain.TenantContext) error {
		in := usecase.QueryInput{KnowledgeBase: pos[0], Question: pos[1]}
		var answer domain.Answer
		if *stream {
			err := rt.UseCases.Answer.Stream(ctx, tc, in, func(ev usecase.AnswerEvent) error {
				if ev.Final == nil {
					_, err := fmt.Fprint(e.Stdout, ev.Delta)
					return err
				}
				answer = *ev.Final
				if ev.Replaced {
					fmt.Fprint(e.Stdout, "\n"+answer.Text)
				}
				return nil
			})
			if err != nil {
				return err
			}
			fmt.Fprintln(e.Stdout)
		} else if answer, err = rt.UseCases.Answer.Execute(ctx, tc, in); err != nil {
			return err
		}
		if *asJSON {
			cites := make([]map[string]any, len(answer.Citations))
			for i, c := range answer.Citations {
				cites[i] = map[string]any{"index": c.Index, "document": c.DocumentTitle, "page": c.Page}
			}
			return printJSON(e.Stdout, map[string]any{"answer": answer.Text, "grounded": answer.Grounded, "citations": cites})
		}
		if !*stream {
			fmt.Fprintln(e.Stdout, answer.Text)
		}
		for _, c := range answer.Citations {
			where := ""
			if c.Page != nil {
				where = fmt.Sprintf(", p.%d", *c.Page)
			}
			fmt.Fprintf(e.Stdout, "  [%d] %s%s\n", c.Index, c.DocumentTitle, where)
		}
		return nil
	})
}

func cmdJob(ctx context.Context, e *Env, args []string) error {
	if len(args) != 1 {
		return usagef("usage: docmind job <job-id>")
	}
	id, err := domain.ParseID(args[0], "job_id")
	if err != nil {
		return err
	}
	return tenantCommand(ctx, e, func(rt *bootstrap.Runtime, tc domain.TenantContext) error {
		j, err := rt.UseCases.Ingestion.Status(ctx, tc, id)
		if err != nil {
			return err
		}
		steps := make([][2]string, len(j.Steps))
		for i, s := range j.Steps {
			steps[i] = [2]string{s.Name, string(s.Status)}
		}
		return printJSON(e.Stdout, map[string]any{"id": j.ID, "status": j.Status, "result": j.Result, "error": j.Error, "steps": steps})
	})
}

func cmdUsage(ctx context.Context, e *Env, args []string) error {
	fs := newFlags(e, "usage", "usage [--json]")
	asJSON := fs.Bool("json", false, "print JSON")
	if _, err := parse(fs, args); err != nil {
		return err
	}
	return tenantCommand(ctx, e, func(rt *bootstrap.Runtime, tc domain.TenantContext) error {
		v, err := rt.UseCases.Admin.Usage(ctx, tc)
		if err != nil {
			return err
		}
		q := v.Quotas
		if *asJSON {
			return printJSON(e.Stdout, map[string]any{
				"documents": v.Usage.Documents, "bytes": v.Usage.Bytes, "requests_today": v.Usage.RequestsToday,
				"quotas": map[string]any{"documents": q.Documents, "bytes": q.Bytes, "requests_per_day": q.RequestsPerDay},
			})
		}
		fmt.Fprintf(e.Stdout, "documents: %d / %s\nbytes: %d / %s\nrequests today: %d / %s\n",
			v.Usage.Documents, limitText(q.Documents), v.Usage.Bytes, limitText(q.Bytes), v.Usage.RequestsToday, limitText(q.RequestsPerDay))
		return nil
	})
}

func cmdAudit(ctx context.Context, e *Env, args []string) error {
	if len(args) == 0 || args[0] != "list" {
		return usagef("usage: docmind audit list [--action A] [--outcome O] [--limit 50] [--json]")
	}
	fs := newFlags(e, "audit list", "audit list [--action A] [--outcome O] [--limit 50] [--json]")
	action := fs.String("action", "", "filter by action, for example document.ingest")
	outcome := fs.String("outcome", "", "filter by outcome: success, denied, error")
	limit := fs.Int("limit", 50, "maximum events (1 to 1000)")
	asJSON := fs.Bool("json", false, "print JSON")
	if _, err := parse(fs, args[1:]); err != nil {
		return err
	}
	if *limit < 1 || *limit > 1000 {
		return usagef("--limit must be between 1 and 1000")
	}
	return tenantCommand(ctx, e, func(rt *bootstrap.Runtime, tc domain.TenantContext) error {
		events, err := rt.UseCases.Admin.AuditEvents(ctx, tc, ports.AuditFilter{Action: *action, Outcome: *outcome, Limit: *limit})
		if err != nil {
			return err
		}
		if *asJSON {
			out := make([]map[string]any, len(events))
			for i, ev := range events {
				var resource any
				if ev.ResourceType != "" {
					resource = ev.ResourceType + ":" + ev.ResourceID
				}
				out[i] = map[string]any{"created_at": ev.CreatedAt, "action": ev.Action, "outcome": ev.Outcome, "interface": ev.Interface, "resource": resource, "details": ev.Details}
			}
			return printJSON(e.Stdout, out)
		}
		for _, ev := range events {
			when := "-"
			if ev.CreatedAt != nil {
				when = ev.CreatedAt.Format("2006-01-02T15:04:05Z07:00")
			}
			fmt.Fprintf(e.Stdout, "%s\t%s\t%s\t%s\t%s\n", when, ev.Outcome, ev.Interface, ev.Action, ev.ResourceID)
		}
		return nil
	})
}
