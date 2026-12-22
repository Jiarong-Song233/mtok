package render

import (
	"encoding/csv"
	"encoding/json"
	"fmt"
	"io"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/Jiarong-Song233/mtok/internal/store"
)

// ScopeRow is one aggregated project or session line.
type ScopeRow struct {
	Name       string  `json:"name"`
	Project    string  `json:"project,omitempty"`
	Agent      string  `json:"agent,omitempty"`
	LastDay    string  `json:"last_day,omitempty"`
	Input      int64   `json:"input"`
	Output     int64   `json:"output"`
	CacheRead  int64   `json:"cache_read"`
	CacheWrite int64   `json:"cache_write"`
	Calls      int64   `json:"calls"`
	CostUSD    float64 `json:"cost_usd"`
	Priced     bool    `json:"priced"`
}

// Total returns all tokens of the row.
func (s ScopeRow) Total() int64 { return s.Input + s.Output + s.CacheRead + s.CacheWrite }

// CacheHitRate returns cache read share of prompt tokens as 0..100.
func (s ScopeRow) CacheHitRate() float64 {
	denom := s.Input + s.CacheRead
	if denom <= 0 {
		return 0
	}
	return float64(s.CacheRead) / float64(denom) * 100
}

// RenderScope writes the projects or sessions table.
func (v *View) RenderScope(w io.Writer, title string, rows []ScopeRow, totals ScopeRow) {
	p := Painter{On: v.Color}
	width := v.Width
	if width < 44 {
		width = 44
	}
	inner := width - 2
	if inner < 36 {
		inner = 36
	}
	var lines []string
	add := func(s string) { lines = append(lines, s) }

	head := "  " + p.title("mtok "+title) + p.bold("  "+v.Label+" "+v.Span)
	if v.Elapsed > 0 {
		head += p.dim(fmt.Sprintf("  %dms", v.Elapsed.Milliseconds()))
	}
	add(head)
	if v.Sync != "" {
		add("  " + p.dim(Clip(v.Sync, inner)))
	}
	sep := "  " + p.dim(strings.Repeat("─", inner))
	add(sep)

	const (
		agentW = 10
		totW   = 7
		hitW   = 6
		costW  = 7
	)
	wN := inner - (agentW + 1) - (totW + 1) - (hitW + 1) - (costW + 1) - 2
	if wN < 12 {
		wN = 12
	}
	add("  " + p.bold(PadR(title, wN)) + " " +
		p.dim(PadR("来源", agentW)) + " " +
		p.dim(PadL("总和", totW)) + " " +
		p.dim(PadL("命中%", hitW)) + " " +
		p.dim(PadL(v.moneyLabel(), costW)))

	if len(rows) == 0 {
		add("  " + p.dim("(该时间段无项目/会话记录)"))
	} else {
		shown := rows
		rest := ""
		if v.Top > 0 && len(rows) > v.Top {
			var tok int64
			for _, r := range rows[v.Top:] {
				tok += r.Total()
			}
			rest = fmt.Sprintf("…另有 %d 项  %s tok", len(rows)-v.Top, FmtNum(tok))
			shown = rows[:v.Top]
		}
		for _, r := range shown {
			cost := "—"
			if r.Priced {
				cost = FmtMoney(r.CostUSD * v.rate())
			} else if r.CostUSD > 0 {
				cost = FmtMoney(r.CostUSD*v.rate()) + "*"
			}
			name := r.Name
			if title == "会话" && r.Project != "" {
				name = r.Project + " · " + shortenID(r.Name)
			}
			add("  " + p.model(PadR(Clip(name, wN), wN)) + " " +
				p.dim(PadR(Clip(r.Agent, agentW), agentW)) + " " +
				p.green(PadL(FmtNum(r.Total()), totW)) + " " +
				p.magenta(PadL(fmt.Sprintf("%.0f%%", r.CacheHitRate()), hitW)) + " " +
				p.yellow(PadL(cost, costW)))
		}
		if rest != "" {
			add("  " + p.dim(rest))
		}
	}
	add(sep)
	add("  " + p.bold(PadR("合计", wN)) + " " +
		p.dim(PadR("", agentW)) + " " +
		p.green(PadL(FmtNum(totals.Total()), totW)) + " " +
		p.magenta(PadL(fmt.Sprintf("%.0f%%", totals.CacheHitRate()), hitW)) + " " +
		p.yellow(PadL(FmtMoney(totals.CostUSD*v.rate()), costW)))

	sym := v.Currency
	if sym == "" {
		sym = "$"
	}
	add("  " + p.dim(sym+" 为估算值，非账单；仅统计含 cwd/session 的本地日志"))
	for _, l := range lines {
		if Width(stripAnsi(l)) > width {
			l = Clip(stripAnsi(l), width)
		}
		fmt.Fprintln(w, l)
	}
}

// RenderScopeJSON writes JSON for `mtok projects --json` / `mtok sessions --json`.
func RenderScopeJSON(w io.Writer, kind string, v *View, rows []ScopeRow, totals ScopeRow) error {
	if rows == nil {
		rows = []ScopeRow{}
	}
	out := struct {
		SchemaVersion string     `json:"schema_version"`
		Kind          string     `json:"kind"`
		Range         string     `json:"range"`
		Since         string     `json:"since"`
		Until         string     `json:"until"`
		Currency      string     `json:"currency"`
		Totals        ScopeRow   `json:"totals"`
		Rows          []ScopeRow `json:"rows"`
		Generated     string     `json:"generated"`
	}{
		SchemaVersion: JSONSchemaVersion,
		Kind:          kind,
		Range:         v.Label,
		Since:         v.Since,
		Until:         v.Until,
		Currency:      v.moneyLabel(),
		Totals:        totals,
		Rows:          rows,
		Generated:     v.Now.Format(time.RFC3339),
	}
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	return enc.Encode(out)
}

func shortenID(id string) string {
	id = strings.TrimPrefix(id, "rollout-")
	if len(id) <= 12 {
		return id
	}
	return id[:8] + "…"
}

// RenderStatusline emits one compact line suitable for shell prompts, tmux, or
// starship modules.
func (v *View) RenderStatusline(w io.Writer) {
	t := v.Totals
	parts := []string{
		v.moneyLabel() + FmtMoney(t.CostUSD*v.rate()),
		FmtNum(t.Total()) + " tok",
	}
	if denom := t.Input + t.CacheRead; denom > 0 {
		parts = append(parts, fmt.Sprintf("hit %.0f%%", float64(t.CacheRead)/float64(denom)*100))
	}
	if q := primaryQuota(v.Quotas); q != "" {
		parts = append(parts, q)
	}
	if v.Budget != nil && v.Budget.Exceeded() {
		parts = append(parts, "OVER")
	}
	fmt.Fprintln(w, strings.Join(parts, " · "))
}

func primaryQuota(quotas []Quota) string {
	// Prefer local codex 5h reading, otherwise the lowest remaining reading.
	var best *Quota
	for i := range quotas {
		q := &quotas[i]
		if q.Provider == "codex" && q.Detail != "" {
			return "codex " + q.Detail
		}
		if best == nil || q.Remaining < best.Remaining {
			best = q
		}
	}
	if best == nil {
		return ""
	}
	return fmt.Sprintf("%s %.0f%%", best.Provider, best.Remaining)
}

// ExportCSV writes RFC4180 CSV rows for the selected window.
func ExportCSV(w io.Writer, rows []store.Row, priceFn func(string) (float64, float64, float64, float64, bool)) error {
	cw := csv.NewWriter(w)
	if err := cw.Write([]string{
		"day", "model", "agent", "source", "input", "output",
		"cache_read", "cache_write", "total", "calls", "cost_usd", "priced",
	}); err != nil {
		return err
	}
	for _, r := range rows {
		var cost float64
		priced := false
		if priceFn != nil {
			if in, out, cr, cwr, ok := priceFn(r.Model); ok {
				priced = true
				cost = float64(r.Input)/1e6*in + float64(r.Output)/1e6*out +
					float64(r.CacheRead)/1e6*cr + float64(r.CacheWrite)/1e6*cwr
			}
		}
		src := r.Source
		if src == "" {
			src = "local"
		}
		if err := cw.Write([]string{
			r.Day, r.Model, r.Agent, src,
			strconv.FormatInt(r.Input, 10),
			strconv.FormatInt(r.Output, 10),
			strconv.FormatInt(r.CacheRead, 10),
			strconv.FormatInt(r.CacheWrite, 10),
			strconv.FormatInt(r.Total(), 10),
			strconv.FormatInt(r.Calls, 10),
			fmt.Sprintf("%.6f", cost),
			strconv.FormatBool(priced),
		}); err != nil {
			return err
		}
	}
	cw.Flush()
	return cw.Error()
}

// ExportPrometheus writes OpenMetrics/Prometheus exposition text for the
// selected window.
func ExportPrometheus(w io.Writer, rows []ModelRow, quotas []Quota) error {
	fmt.Fprintln(w, "# HELP mtok_tokens_total Token usage by model and kind.")
	fmt.Fprintln(w, "# TYPE mtok_tokens_total counter")
	for _, r := range rows {
		m := promLabel(r.Name)
		a := promLabel(r.Agent)
		fmt.Fprintf(w, "mtok_tokens_total{model=%q,agent=%q,kind=\"input\"} %d\n", m, a, r.Input)
		fmt.Fprintf(w, "mtok_tokens_total{model=%q,agent=%q,kind=\"output\"} %d\n", m, a, r.Output)
		fmt.Fprintf(w, "mtok_tokens_total{model=%q,agent=%q,kind=\"cache_read\"} %d\n", m, a, r.CacheRead)
		fmt.Fprintf(w, "mtok_tokens_total{model=%q,agent=%q,kind=\"cache_write\"} %d\n", m, a, r.CacheWrite)
	}
	fmt.Fprintln(w, "# HELP mtok_calls_total Request count by model.")
	fmt.Fprintln(w, "# TYPE mtok_calls_total counter")
	for _, r := range rows {
		fmt.Fprintf(w, "mtok_calls_total{model=%q,agent=%q} %d\n", promLabel(r.Name), promLabel(r.Agent), r.Calls)
	}
	fmt.Fprintln(w, "# HELP mtok_cost_usd_total Estimated reference cost in USD.")
	fmt.Fprintln(w, "# TYPE mtok_cost_usd_total counter")
	for _, r := range rows {
		if !r.Priced && r.CostUSD == 0 {
			continue
		}
		fmt.Fprintf(w, "mtok_cost_usd_total{model=%q,agent=%q} %.6f\n", promLabel(r.Name), promLabel(r.Agent), r.CostUSD)
	}
	if len(quotas) > 0 {
		qs := append([]Quota{}, quotas...)
		sort.Slice(qs, func(i, j int) bool { return qs[i].Provider < qs[j].Provider })
		fmt.Fprintln(w, "# HELP mtok_quota_remaining_percent Remaining quota percentage.")
		fmt.Fprintln(w, "# TYPE mtok_quota_remaining_percent gauge")
		for _, q := range qs {
			fmt.Fprintf(w, "mtok_quota_remaining_percent{provider=%q,source=%q} %.2f\n",
				promLabel(q.Provider), promLabel(q.Source), q.Remaining)
		}
	}
	return nil
}

func promLabel(s string) string {
	return strings.ReplaceAll(strings.TrimSpace(s), "\n", " ")
}
