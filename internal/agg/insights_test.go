package agg

import (
	"testing"
	"time"

	"github.com/Jiarong-Song233/mtok/internal/store"
)

func TestBuildCache(t *testing.T) {
	rows := []store.Row{
		{Day: "2026-12-22", Model: "GPT-6.2-Sol", Agent: "codex", Input: 1_000_000, CacheRead: 9_000_000, Calls: 10},
	}
	sessions := []store.SessionRow{
		{Day: "2026-12-22", Model: "GPT-6.2-Sol", Agent: "codex", Project: `D:\Projects\mtok`, Session: "low-hit", Input: 100_000, CacheRead: 10_000, Calls: 4},
	}
	price := func(string) (float64, float64, float64, float64, bool) {
		return 2, 10, 0.1, 2.5, true
	}
	rep := BuildCache(rows, sessions, Options{Since: "2026-12-22", Until: "2026-12-22", Price: price})
	if rep.HitRate < 89.9 || rep.HitRate > 90.1 {
		t.Fatalf("hit rate = %.2f, want 90", rep.HitRate)
	}
	if rep.SavedUSD <= 17.0 || rep.SavedUSD >= 17.2 {
		t.Fatalf("saved = %.4f, want ~17.10", rep.SavedUSD)
	}
	if len(rep.LowHit) != 1 || rep.LowHit[0].Name != "low-hit" {
		t.Fatalf("expected low-hit session diagnosis, got %+v", rep.LowHit)
	}
}

func TestBuildRate(t *testing.T) {
	now := time.Date(2026, 12, 22, 12, 0, 0, 0, time.UTC)
	buckets := []store.Bucket{
		{TS: now.Add(-10 * time.Minute).Unix(), Model: "GPT-6.2-Sol", Agent: "codex", Input: 100_000, Output: 50_000, Calls: 5},
		{TS: now.Add(-40 * time.Minute).Unix(), Model: "GPT-6.2-Sol", Agent: "codex", Input: 200_000, Calls: 5},
	}
	rows := []store.Row{
		{Day: "2026-12-22", Model: "GPT-6.2-Sol", Agent: "codex", Input: 300_000, Output: 50_000, Calls: 10},
	}
	price := func(string) (float64, float64, float64, float64, bool) {
		return 2, 10, 0.1, 2.5, true
	}
	rep := BuildRate(buckets, rows, nil, now, false, price)
	if rep.Windows[0].Tokens != 150_000 {
		t.Fatalf("15m tokens = %d, want 150000", rep.Windows[0].Tokens)
	}
	if rep.Windows[1].Tokens != 350_000 {
		t.Fatalf("1h tokens = %d, want 350000", rep.Windows[1].Tokens)
	}
	if rep.DayProjectedUSD <= rep.TodayUSD {
		t.Fatalf("day projected %.2f should exceed today %.2f at noon", rep.DayProjectedUSD, rep.TodayUSD)
	}
}
