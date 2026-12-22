package render

import (
	"bytes"
	"strings"
	"testing"

	"github.com/Jiarong-Song233/mtok/internal/store"
)

func TestRenderStatusline(t *testing.T) {
	var buf bytes.Buffer
	v := &View{
		Currency: "USD",
		Totals:   ModelRow{Input: 100_000, Output: 10_000, CacheRead: 900_000, CostUSD: 1.25},
		Quotas:   []Quota{{Provider: "codex", Detail: "5h73% 7d63%", Remaining: 63}},
		Budget:   &Budget{Daily: &BudgetPeriod{Exceeded: true}},
	}
	v.RenderStatusline(&buf)
	got := strings.TrimSpace(buf.String())
	for _, want := range []string{"$1.25", "1.01M tok", "hit 90%", "codex 5h73% 7d63%", "OVER"} {
		if !strings.Contains(got, want) {
			t.Errorf("statusline %q missing %q", got, want)
		}
	}
}

func TestExportCSVAndPrometheus(t *testing.T) {
	var csvBuf bytes.Buffer
	rows := []store.Row{
		{Day: "2026-12-22", Model: "GPT-6.2-Sol", Agent: "codex", Input: 1000, Output: 200, CacheRead: 500, Calls: 2},
	}
	if err := ExportCSV(&csvBuf, rows, func(string) (float64, float64, float64, float64, bool) {
		return 2, 10, 0.1, 2.5, true
	}); err != nil {
		t.Fatal(err)
	}
	out := csvBuf.String()
	if !strings.Contains(out, "day,model,agent,source,input,output,cache_read,cache_write,total,calls,cost_usd,priced") {
		t.Fatalf("missing csv header: %s", out)
	}
	if !strings.Contains(out, "2026-12-22,GPT-6.2-Sol,codex,local,1000,200,500,0,1700,2,") {
		t.Fatalf("unexpected csv row: %s", out)
	}

	var promBuf bytes.Buffer
	mrows := []ModelRow{{Name: "GPT-6.2-Sol", Agent: "codex", Input: 1000, Output: 200, CacheRead: 500, Calls: 2, CostUSD: 0.004, Priced: true}}
	if err := ExportPrometheus(&promBuf, mrows, []Quota{{Provider: "codex", Source: "codex", Remaining: 73}}); err != nil {
		t.Fatal(err)
	}
	pout := promBuf.String()
	for _, want := range []string{"mtok_tokens_total", "mtok_calls_total", "mtok_cost_usd_total", "mtok_quota_remaining_percent"} {
		if !strings.Contains(pout, want) {
			t.Errorf("prometheus output missing %q", want)
		}
	}
}
