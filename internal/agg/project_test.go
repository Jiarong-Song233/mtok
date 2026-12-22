package agg

import (
	"testing"

	"github.com/Jiarong-Song233/mtok/internal/store"
)

func TestBuildProjectsAndSessions(t *testing.T) {
	sessions := []store.SessionRow{
		{Day: "2026-12-22", Model: "GPT-6.2-Sol", Agent: "codex", Project: `D:\Projects\mtok`, Session: "sess-1", Input: 1000, Output: 200, CacheRead: 9000, Calls: 2},
		{Day: "2026-12-22", Model: "GPT-6.2-Sol", Agent: "codex", Project: `D:\Projects\mtok`, Session: "sess-2", Input: 500, Output: 100, CacheRead: 500, Calls: 1},
		{Day: "2026-12-21", Model: "Claude-Opus-5.5", Agent: "claude", Project: `/home/u/app`, Session: "sess-3", Input: 1000, Output: 500, CacheRead: 4000, Calls: 1},
	}
	price := func(m string) (float64, float64, float64, float64, bool) {
		if m == "GPT-6.2-Sol" {
			return 2, 10, 0.1, 2.5, true
		}
		return 4, 20, 0.2, 5, true
	}
	opt := Options{Since: "2026-12-21", Until: "2026-12-22", Price: price}

	projs, tot := BuildProjects(sessions, opt)
	if len(projs) != 2 {
		t.Fatalf("got %d projects, want 2", len(projs))
	}
	if tot.Calls != 4 {
		t.Fatalf("got %d calls, want 4", tot.Calls)
	}
	var mtokFound bool
	for _, p := range projs {
		if p.Name == "mtok" {
			mtokFound = true
			if p.Total() != 11300 {
				t.Fatalf("mtok total = %d, want 11300", p.Total())
			}
			hit := p.CacheHitRate()
			if hit < 86 || hit > 87 {
				t.Fatalf("mtok cache hit = %.2f%%, want ~86.36%%", hit)
			}
		}
	}
	if !mtokFound {
		t.Fatal("project mtok not found")
	}

	sess, _ := BuildSessions(sessions, opt)
	if len(sess) != 3 {
		t.Fatalf("got %d sessions, want 3", len(sess))
	}
}
