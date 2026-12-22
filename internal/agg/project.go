package agg

import (
	"path/filepath"
	"sort"
	"strings"

	"github.com/Jiarong-Song233/mtok/internal/render"
	"github.com/Jiarong-Song233/mtok/internal/store"
)

// BuildProjects aggregates session rows by project (cwd basename with fallback
// to agent when a log does not record cwd).
func BuildProjects(sessions []store.SessionRow, opt Options) ([]render.ScopeRow, render.ScopeRow) {
	return buildScope(sessions, opt, false)
}

// BuildSessions aggregates session rows by (agent, session).
func BuildSessions(sessions []store.SessionRow, opt Options) ([]render.ScopeRow, render.ScopeRow) {
	return buildScope(sessions, opt, true)
}

func buildScope(sessions []store.SessionRow, opt Options, bySession bool) ([]render.ScopeRow, render.ScopeRow) {
	buckets := map[string]*render.ScopeRow{}
	for _, s := range sessions {
		if s.Day < opt.Since || s.Day > opt.Until {
			continue
		}
		var key, name, project string
		if bySession {
			sid := s.Session
			if sid == "" {
				continue
			}
			key = s.Agent + "\x1f" + sid
			name = sid
			project = shortProject(s.Project)
		} else {
			project = shortProject(s.Project)
			if project == "" {
				project = "(未知项目/" + DisplayAgent(s.Agent) + ")"
			}
			key = project
			name = project
		}
		b, ok := buckets[key]
		if !ok {
			b = &render.ScopeRow{
				Name:    name,
				Project: project,
				Agent:   DisplayAgent(s.Agent),
				LastDay: s.Day,
				Priced:  true,
			}
			buckets[key] = b
		}
		if s.Day > b.LastDay {
			b.LastDay = s.Day
		}
		if bySession && b.Project == "" && project != "" {
			b.Project = project
		}
		if !bySession && !strings.Contains(b.Agent, DisplayAgent(s.Agent)) {
			b.Agent += "," + DisplayAgent(s.Agent)
		}
		b.Input += s.Input
		b.Output += s.Output
		b.CacheRead += s.CacheRead
		b.CacheWrite += s.CacheWrite
		b.Calls += s.Calls
		if opt.Price != nil {
			if in, out, cr, cw, priced := opt.Price(s.Model); priced {
				b.CostUSD += float64(s.Input)/1e6*in + float64(s.Output)/1e6*out +
					float64(s.CacheRead)/1e6*cr + float64(s.CacheWrite)/1e6*cw
			} else {
				b.Priced = false
			}
		}
	}

	out := make([]render.ScopeRow, 0, len(buckets))
	totals := render.ScopeRow{Name: "合计", Priced: true}
	for _, b := range buckets {
		out = append(out, *b)
		totals.Input += b.Input
		totals.Output += b.Output
		totals.CacheRead += b.CacheRead
		totals.CacheWrite += b.CacheWrite
		totals.Calls += b.Calls
		totals.CostUSD += b.CostUSD
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].CostUSD != out[j].CostUSD {
			return out[i].CostUSD > out[j].CostUSD
		}
		if out[i].Total() != out[j].Total() {
			return out[i].Total() > out[j].Total()
		}
		return out[i].Name < out[j].Name
	})
	return out, totals
}

// shortProject turns a full cwd path into a readable project label.
func shortProject(cwd string) string {
	cwd = strings.TrimSpace(cwd)
	if cwd == "" {
		return ""
	}
	cleaned := strings.TrimRight(cwd, `/\`)
	if cleaned == "" {
		return cwd
	}
	base := filepath.Base(filepath.FromSlash(cleaned))
	if base == "" || base == "." || base == string(filepath.Separator) {
		return cwd
	}
	return base
}
