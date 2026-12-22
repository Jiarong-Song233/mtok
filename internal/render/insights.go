package render

import (
	"encoding/json"
	"fmt"
	"io"
	"strings"
	"time"
)

// CacheRow represents cache efficiency for one model or low-hit session.
type CacheRow struct {
	Name         string  `json:"name"`
	Project      string  `json:"project,omitempty"`
	Agent        string  `json:"agent,omitempty"`
	Input        int64   `json:"input"`
	CacheRead    int64   `json:"cache_read"`
	CacheWrite   int64   `json:"cache_write"`
	Calls        int64   `json:"calls"`
	HitRate      float64 `json:"hit_rate"`
	SavedUSD     float64 `json:"saved_usd,omitempty"`
	PotentialUSD float64 `json:"potential_usd,omitempty"`
	Reason       string  `json:"reason,omitempty"`
	Priced       bool    `json:"priced"`
}

// CacheReport holds the complete `mtok cache` output.
type CacheReport struct {
	Input        int64      `json:"input"`
	CacheRead    int64      `json:"cache_read"`
	CacheWrite   int64      `json:"cache_write"`
	Calls        int64      `json:"calls"`
	HitRate      float64    `json:"hit_rate"`
	SavedUSD     float64    `json:"saved_usd"`
	PotentialUSD float64    `json:"potential_usd"`
	Models       []CacheRow `json:"models"`
	LowHit       []CacheRow `json:"low_hit_sessions,omitempty"`
}

// RenderCache prints the human-readable `mtok cache` analysis.
func (v *View) RenderCache(w io.Writer, rep CacheReport) {
	p := Painter{On: v.Color}
	width := v.Width
	if width < 48 {
		width = 48
	}
	inner := width - 2
	var lines []string
	add := func(s string) { lines = append(lines, s) }

	add("  " + p.title("mtok 缓存") + p.bold("  "+v.Label+" "+v.Span) + p.dim(fmt.Sprintf("  %dms", v.Elapsed.Milliseconds())))
	if v.Sync != "" {
		add("  " + p.dim(Clip(v.Sync, inner)))
	}
	sep := "  " + p.dim(strings.Repeat("─", inner))
	add(sep)
	sym := v.moneyLabel()
	add("  " + p.bold(fmt.Sprintf("总体命中率 %.1f%%", rep.HitRate)) +
		p.dim(" · 已省 ") + p.green(sym+FmtMoney(rep.SavedUSD*v.rate())) +
		p.dim(" · 提到90%可再省 ") + p.yellow(sym+FmtMoney(rep.PotentialUSD*v.rate())))
	add(sep)

	const (
		numW  = 7
		hitW  = 6
		costW = 7
	)
	wM := inner - 2*(numW+1) - (hitW + 1) - 2*(costW+1) - 2
	if wM < 12 {
		wM = 12
	}
	add("  " + p.bold(PadR("模型", wM)) + " " +
		p.dim(PadL("输入", numW)) + " " +
		p.dim(PadL("缓存读", numW)) + " " +
		p.dim(PadL("命中%", hitW)) + " " +
		p.dim(PadL("已省", costW)) + " " +
		p.dim(PadL("可再省", costW)))

	shown := rep.Models
	if v.Top > 0 && len(shown) > v.Top {
		shown = shown[:v.Top]
	}
	for _, r := range shown {
		saved, pot := "—", "—"
		if r.Priced {
			saved = FmtMoney(r.SavedUSD * v.rate())
			pot = FmtMoney(r.PotentialUSD * v.rate())
		}
		add("  " + p.model(PadR(Clip(r.Name, wM), wM)) + " " +
			p.green(PadL(FmtNum(r.Input), numW)) + " " +
			p.magenta(PadL(FmtNum(r.CacheRead), numW)) + " " +
			p.cyan(PadL(fmt.Sprintf("%.0f%%", r.HitRate), hitW)) + " " +
			p.green(PadL(saved, costW)) + " " +
			p.yellow(PadL(pot, costW)))
	}

	if len(rep.LowHit) > 0 {
		add(sep)
		add("  " + p.bold("低命中会话（未缓存输入 ≥ 50k 且命中 < 50%）"))
		maxLow := 5
		if len(rep.LowHit) < maxLow {
			maxLow = len(rep.LowHit)
		}
		for _, s := range rep.LowHit[:maxLow] {
			label := shortenID(s.Name)
			if s.Project != "" {
				label = s.Project + " · " + label
			}
			line := fmt.Sprintf("%s (%s) %.0f%% · 输入 %s · %s",
				label, s.Agent, s.HitRate, FmtNum(s.Input), s.Reason)
			add("  " + p.yellow(Clip(line, inner)))
		}
	}
	add("  " + p.dim(sym+" 为估算值，非账单；已省 = 缓存读 × (输入单价 - 缓存读单价)"))
	for _, l := range lines {
		if Width(stripAnsi(l)) > width {
			l = Clip(stripAnsi(l), width)
		}
		fmt.Fprintln(w, l)
	}
}

// RenderCacheJSON writes JSON for `mtok cache --json`.
func RenderCacheJSON(w io.Writer, v *View, rep CacheReport) error {
	out := struct {
		SchemaVersion string      `json:"schema_version"`
		Range         string      `json:"range"`
		Since         string      `json:"since"`
		Until         string      `json:"until"`
		Currency      string      `json:"currency"`
		Report        CacheReport `json:"cache"`
		Generated     string      `json:"generated"`
	}{
		SchemaVersion: JSONSchemaVersion,
		Range:         v.Label,
		Since:         v.Since,
		Until:         v.Until,
		Currency:      v.moneyLabel(),
		Report:        rep,
		Generated:     v.Now.Format(time.RFC3339),
	}
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	return enc.Encode(out)
}

// RateWindow summarizes rolling usage over one lookback period.
type RateWindow struct {
	Label       string  `json:"window"`
	Minutes     float64 `json:"minutes"`
	Tokens      int64   `json:"tokens"`
	Calls       int64   `json:"calls"`
	CostUSD     float64 `json:"cost_usd"`
	TokPerMin   float64 `json:"tok_per_min"`
	CostPerHour float64 `json:"cost_per_hour_usd"`
}

// QuotaETA estimates when a rate-limit window reaches 100% used.
type QuotaETA struct {
	Provider       string  `json:"provider"`
	Source         string  `json:"source,omitempty"`
	WindowLabel    string  `json:"window"`
	UsedPercent    float64 `json:"used_percent"`
	RemainingPct   float64 `json:"remaining_percent"`
	ETAMinutes     float64 `json:"eta_minutes"`
	ResetInMinutes float64 `json:"reset_in_minutes"`
	WillExhaust    bool    `json:"will_exhaust"`
}

// RateReport holds the complete `mtok rate` output.
type RateReport struct {
	Generated         time.Time    `json:"generated"`
	Windows           []RateWindow `json:"windows"`
	TodayUSD          float64      `json:"today_usd"`
	DayProjectedUSD   float64      `json:"day_projected_usd"`
	MonthUSD          float64      `json:"month_usd"`
	MonthProjectedUSD float64      `json:"month_projected_usd"`
	QuotaETAs         []QuotaETA   `json:"quota_etas,omitempty"`
}

// RenderRate prints the human-readable `mtok rate` output.
func (v *View) RenderRate(w io.Writer, rep RateReport) {
	p := Painter{On: v.Color}
	width := v.Width
	if width < 48 {
		width = 48
	}
	inner := width - 2
	sym := v.moneyLabel()
	var lines []string
	add := func(s string) { lines = append(lines, s) }

	add("  " + p.title("mtok 速率与预测") + p.dim("  "+v.Now.Format("01-02 15:04")))
	if v.Sync != "" {
		add("  " + p.dim(Clip(v.Sync, inner)))
	}
	sep := "  " + p.dim(strings.Repeat("─", inner))
	add(sep)
	add("  " + p.bold(PadR("窗口", 8)) + " " +
		p.dim(PadL("总Token", 9)) + " " +
		p.dim(PadL("tok/min", 9)) + " " +
		p.dim(PadL(sym+"/h", 9)) + " " +
		p.dim(PadL("调用", 7)))
	for _, rw := range rep.Windows {
		add("  " + p.model(PadR(rw.Label, 8)) + " " +
			p.green(PadL(FmtNum(rw.Tokens), 9)) + " " +
			p.cyan(PadL(FmtNum(int64(rw.TokPerMin)), 9)) + " " +
			p.yellow(PadL(FmtMoney(rw.CostPerHour*v.rate()), 9)) + " " +
			p.dim(PadL(fmt.Sprintf("%d", rw.Calls), 7)))
	}
	add(sep)
	add("  " + p.bold("费用预测") +
		p.dim("  今日 ") + p.yellow(sym+FmtMoney(rep.TodayUSD*v.rate())) +
		p.dim(" → 预计 ") + p.yellow(sym+FmtMoney(rep.DayProjectedUSD*v.rate())) +
		p.dim(" / 本月 ") + p.yellow(sym+FmtMoney(rep.MonthUSD*v.rate())) +
		p.dim(" → 预计 ") + p.yellow(sym+FmtMoney(rep.MonthProjectedUSD*v.rate())))
	if len(rep.QuotaETAs) > 0 {
		add(sep)
		add("  " + p.bold("额度耗尽预测（按当前窗口均速估算）"))
		for _, q := range rep.QuotaETAs {
			status := p.green("预计重置前够用")
			if q.WillExhaust {
				status = p.red(fmt.Sprintf("预计 %s 后耗尽", fmtDurationMin(q.ETAMinutes)))
			}
			line := fmt.Sprintf("%-10s %-4s 已用 %3.0f%% · %s · 重置 %s",
				q.Provider, q.WindowLabel, q.UsedPercent, status, fmtDurationMin(q.ResetInMinutes))
			add("  " + line)
		}
	}
	add("  " + p.dim(sym+" 为参考估算值，非账单；速率按最近 5 分钟桶统计"))
	for _, l := range lines {
		if Width(stripAnsi(l)) > width {
			l = Clip(stripAnsi(l), width)
		}
		fmt.Fprintln(w, l)
	}
}

// RenderRateJSON writes JSON for `mtok rate --json`.
func RenderRateJSON(w io.Writer, v *View, rep RateReport) error {
	out := struct {
		SchemaVersion string     `json:"schema_version"`
		Currency      string     `json:"currency"`
		Rate          RateReport `json:"rate"`
	}{
		SchemaVersion: JSONSchemaVersion,
		Currency:      v.moneyLabel(),
		Rate:          rep,
	}
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	return enc.Encode(out)
}

func fmtDurationMin(min float64) string {
	if min < 1 {
		return "<1m"
	}
	m := int(min + 0.5)
	if m < 60 {
		return fmt.Sprintf("%dm", m)
	}
	h := m / 60
	rem := m % 60
	if h < 24 {
		if rem == 0 {
			return fmt.Sprintf("%dh", h)
		}
		return fmt.Sprintf("%dh%dm", h, rem)
	}
	d := h / 24
	rh := h % 24
	if rh == 0 {
		return fmt.Sprintf("%dd", d)
	}
	return fmt.Sprintf("%dd%dh", d, rh)
}
