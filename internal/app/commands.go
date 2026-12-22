package app

import (
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/Jiarong-Song233/mtok/internal/agg"
	"github.com/Jiarong-Song233/mtok/internal/render"
	"github.com/Jiarong-Song233/mtok/internal/store"
)

func (e *env) runScope(o options, bySession bool) int {
	now := time.Now()
	sp, err := resolveSpan(o, now)
	if err != nil {
		fmt.Fprintln(e.args.Stderr, "mtok: "+err.Error())
		return 2
	}
	start := time.Now()
	if !o.noSync {
		if err := e.syncNow(o); err != nil {
			fmt.Fprintln(e.args.Stderr, "mtok: 采集失败: "+err.Error())
		}
	}
	aggOpt := agg.Options{
		Since:         sp.since,
		Until:         sp.until,
		ExcludeMagpie: o.noMagpie || !e.set.Magpie,
		Price:         e.priceFn(),
	}
	sessions := e.store.Sessions()
	var rows []render.ScopeRow
	var totals render.ScopeRow
	title, kind := "项目", "projects"
	if bySession {
		title, kind = "会话", "sessions"
		rows, totals = agg.BuildSessions(sessions, aggOpt)
	} else {
		rows, totals = agg.BuildProjects(sessions, aggOpt)
	}
	width := e.set.Width
	if o.width > 0 {
		width = o.width
	}
	top := e.set.Top
	if o.top > 0 {
		top = o.top
	}
	cur := e.set.Currency
	if cur == "" {
		cur = "USD"
	}
	if o.usd {
		cur = "USD"
	}
	view := &render.View{
		Label:    sp.label,
		Span:     spanLabel(sp, e.store.Rows()),
		Since:    sp.since,
		Until:    sp.until,
		Elapsed:  time.Since(start),
		Now:      now,
		Rate:     e.set.Rate,
		Currency: cur,
		Width:    width,
		Top:      top,
		Sync:     e.syncLine(o),
		Color:    !o.noColor && e.args.IsTTY && os.Getenv("NO_COLOR") == "",
	}
	if o.json {
		if err := render.RenderScopeJSON(e.args.Stdout, kind, view, rows, totals); err != nil {
			fmt.Fprintln(e.args.Stderr, "mtok: "+err.Error())
			return 1
		}
		return 0
	}
	view.RenderScope(e.args.Stdout, title, rows, totals)
	return 0
}

func (e *env) runStatusline(o options) int {
	now := time.Now()
	sp, err := resolveSpan(o, now)
	if err != nil {
		fmt.Fprintln(e.args.Stderr, "mtok: "+err.Error())
		return 2
	}
	if !o.noSync {
		if err := e.syncNow(o); err != nil {
			fmt.Fprintln(e.args.Stderr, "mtok: 采集失败: "+err.Error())
		}
	}
	view := e.buildView(o, sp, now)
	view.Quotas, _ = collectQuotas(e.paths, e.set, o.noMagpie)
	view.Budget = e.budgetStatus(o, now)
	if o.usd {
		view.Currency = "USD"
	}
	view.RenderStatusline(e.args.Stdout)
	return exitFor(o, view)
}

func (e *env) runExport(o options) int {
	now := time.Now()
	sp, err := resolveSpan(o, now)
	if err != nil {
		fmt.Fprintln(e.args.Stderr, "mtok: "+err.Error())
		return 2
	}
	if !o.noSync {
		if err := e.syncNow(o); err != nil {
			fmt.Fprintln(e.args.Stderr, "mtok: 采集失败: "+err.Error())
		}
	}
	format := strings.ToLower(strings.TrimSpace(o.format))
	if format == "" {
		if o.csv {
			format = "csv"
		} else if o.prometheus {
			format = "prometheus"
		} else {
			format = "csv"
		}
	}
	switch format {
	case "csv":
		rows := filterExportRows(e.store.Rows(), sp, o.noMagpie || !e.set.Magpie)
		if err := render.ExportCSV(e.args.Stdout, rows, e.priceFn()); err != nil {
			fmt.Fprintln(e.args.Stderr, "mtok: "+err.Error())
			return 1
		}
		return 0
	case "prometheus", "prom", "openmetrics":
		view := e.buildView(o, sp, now)
		quotas, _ := collectQuotas(e.paths, e.set, o.noMagpie)
		if err := render.ExportPrometheus(e.args.Stdout, view.Rows, quotas); err != nil {
			fmt.Fprintln(e.args.Stderr, "mtok: "+err.Error())
			return 1
		}
		return 0
	default:
		fmt.Fprintf(e.args.Stderr, "mtok: unknown export format %q (expected csv or prometheus)\n", format)
		return 2
	}
}

func filterExportRows(rows []store.Row, sp span, excludeMagpie bool) []store.Row {
	covered := make(map[string]bool, 64)
	if !excludeMagpie {
		for _, r := range rows {
			if r.FromMagpie() {
				covered[store.CoverageKey(r.Day, r.Agent)] = true
			}
		}
	}
	out := make([]store.Row, 0, len(rows))
	for _, r := range rows {
		if r.Day < sp.since || r.Day > sp.until {
			continue
		}
		if r.FromMagpie() && excludeMagpie {
			continue
		}
		if r.Routed && covered[store.CoverageKey(r.Day, r.Agent)] {
			continue
		}
		out = append(out, r)
	}
	return out
}

func (e *env) runCache(o options) int {
	now := time.Now()
	sp, err := resolveSpan(o, now)
	if err != nil {
		fmt.Fprintln(e.args.Stderr, "mtok: "+err.Error())
		return 2
	}
	start := time.Now()
	if !o.noSync {
		if err := e.syncNow(o); err != nil {
			fmt.Fprintln(e.args.Stderr, "mtok: 采集失败: "+err.Error())
		}
	}
	aggOpt := agg.Options{
		Since:         sp.since,
		Until:         sp.until,
		ExcludeMagpie: o.noMagpie || !e.set.Magpie,
		Price:         e.priceFn(),
	}
	rep := agg.BuildCache(e.store.Rows(), e.store.Sessions(), aggOpt)
	width := e.set.Width
	if o.width > 0 {
		width = o.width
	}
	top := e.set.Top
	if o.top > 0 {
		top = o.top
	}
	cur := e.set.Currency
	if cur == "" || o.usd {
		cur = "USD"
	}
	view := &render.View{
		Label:    sp.label,
		Span:     spanLabel(sp, e.store.Rows()),
		Since:    sp.since,
		Until:    sp.until,
		Elapsed:  time.Since(start),
		Now:      now,
		Rate:     e.set.Rate,
		Currency: cur,
		Width:    width,
		Top:      top,
		Sync:     e.syncLine(o),
		Color:    !o.noColor && e.args.IsTTY && os.Getenv("NO_COLOR") == "",
	}
	if o.json {
		if err := render.RenderCacheJSON(e.args.Stdout, view, rep); err != nil {
			fmt.Fprintln(e.args.Stderr, "mtok: "+err.Error())
			return 1
		}
		return 0
	}
	view.RenderCache(e.args.Stdout, rep)
	return 0
}

func (e *env) runRate(o options) int {
	now := time.Now()
	if !o.noSync {
		if err := e.syncNow(o); err != nil {
			fmt.Fprintln(e.args.Stderr, "mtok: 采集失败: "+err.Error())
		}
	}
	quotas, _ := collectQuotas(e.paths, e.set, o.noMagpie)
	rep := agg.BuildRate(e.store.Buckets(), e.store.Rows(), quotas, now, o.noMagpie || !e.set.Magpie, e.priceFn())
	width := e.set.Width
	if o.width > 0 {
		width = o.width
	}
	cur := e.set.Currency
	if cur == "" || o.usd {
		cur = "USD"
	}
	view := &render.View{
		Now:      now,
		Rate:     e.set.Rate,
		Currency: cur,
		Width:    width,
		Sync:     e.syncLine(o),
		Color:    !o.noColor && e.args.IsTTY && os.Getenv("NO_COLOR") == "",
	}
	if o.json {
		if err := render.RenderRateJSON(e.args.Stdout, view, rep); err != nil {
			fmt.Fprintln(e.args.Stderr, "mtok: "+err.Error())
			return 1
		}
		return 0
	}
	view.RenderRate(e.args.Stdout, rep)
	return 0
}
