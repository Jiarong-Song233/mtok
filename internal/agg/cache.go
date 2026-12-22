package agg

import (
	"sort"

	"github.com/Jiarong-Song233/mtok/internal/render"
	"github.com/Jiarong-Song233/mtok/internal/store"
)

// TargetCacheHitRate is the reference benchmark used to estimate additional
// savings when prompt caching is improved.
const TargetCacheHitRate = 0.90

// BuildCache computes cache hit rates, realized USD savings, potential savings
// at a 90% hit rate, and flags high-input low-hit sessions.
func BuildCache(rows []store.Row, sessions []store.SessionRow, opt Options) render.CacheReport {
	covered := make(map[string]bool, 64)
	if !opt.ExcludeMagpie {
		for _, r := range rows {
			if r.FromMagpie() {
				covered[store.CoverageKey(r.Day, r.Agent)] = true
			}
		}
	}

	var rep render.CacheReport
	byModel := map[string]*render.CacheRow{}
	for _, r := range rows {
		if r.Day < opt.Since || r.Day > opt.Until {
			continue
		}
		if r.FromMagpie() && opt.ExcludeMagpie {
			continue
		}
		if r.Routed && covered[store.CoverageKey(r.Day, r.Agent)] {
			continue
		}
		b, ok := byModel[r.Model]
		if !ok {
			b = &render.CacheRow{Name: r.Model, Priced: true}
			byModel[r.Model] = b
		}
		b.Input += r.Input
		b.CacheRead += r.CacheRead
		b.CacheWrite += r.CacheWrite
		b.Calls += r.Calls
		if opt.Price != nil {
			if in, _, cr, _, priced := opt.Price(r.Model); priced && in > cr {
				saved := float64(r.CacheRead) / 1e6 * (in - cr)
				b.SavedUSD += saved
				rep.SavedUSD += saved
				prompt := float64(r.Input + r.CacheRead)
				targetRead := prompt * TargetCacheHitRate
				if targetRead > float64(r.CacheRead) {
					pot := (targetRead - float64(r.CacheRead)) / 1e6 * (in - cr)
					b.PotentialUSD += pot
					rep.PotentialUSD += pot
				}
			} else {
				b.Priced = false
			}
		}
		rep.Input += r.Input
		rep.CacheRead += r.CacheRead
		rep.CacheWrite += r.CacheWrite
		rep.Calls += r.Calls
	}

	rep.HitRate = hitPct(rep.Input, rep.CacheRead)
	rep.Models = make([]render.CacheRow, 0, len(byModel))
	for _, b := range byModel {
		b.HitRate = hitPct(b.Input, b.CacheRead)
		rep.Models = append(rep.Models, *b)
	}
	sort.Slice(rep.Models, func(i, j int) bool {
		if rep.Models[i].SavedUSD != rep.Models[j].SavedUSD {
			return rep.Models[i].SavedUSD > rep.Models[j].SavedUSD
		}
		return (rep.Models[i].Input + rep.Models[i].CacheRead) > (rep.Models[j].Input + rep.Models[j].CacheRead)
	})

	// Low-hit session diagnosis: aggregate by (agent, session) within window.
	type sAgg struct {
		agent, sid, proj string
		in, cr, cw       int64
		calls            int64
		missUSD          float64
	}
	sMap := map[string]*sAgg{}
	for _, s := range sessions {
		if s.Day < opt.Since || s.Day > opt.Until || s.Session == "" {
			continue
		}
		k := s.Agent + "\x1f" + s.Session
		cur, ok := sMap[k]
		if !ok {
			cur = &sAgg{agent: DisplayAgent(s.Agent), sid: s.Session, proj: shortProject(s.Project)}
			sMap[k] = cur
		}
		if cur.proj == "" && s.Project != "" {
			cur.proj = shortProject(s.Project)
		}
		cur.in += s.Input
		cur.cr += s.CacheRead
		cur.cw += s.CacheWrite
		cur.calls += s.Calls
		if opt.Price != nil {
			if in, _, cr, _, priced := opt.Price(s.Model); priced && in > cr {
				prompt := float64(s.Input + s.CacheRead)
				targetRead := prompt * TargetCacheHitRate
				if targetRead > float64(s.CacheRead) {
					cur.missUSD += (targetRead - float64(s.CacheRead)) / 1e6 * (in - cr)
				}
			}
		}
	}
	for _, s := range sMap {
		hr := hitPct(s.in, s.cr)
		if s.in >= 50_000 && hr < 50 {
			reason := "上下文可能未复用"
			if s.calls <= 2 {
				reason = "短会话冷启动"
			} else if s.cw > s.cr {
				reason = "缓存写入高于命中（可能过期或切换）"
			}
			rep.LowHit = append(rep.LowHit, render.CacheRow{
				Name:         s.sid,
				Project:      s.proj,
				Agent:        s.agent,
				Input:        s.in,
				CacheRead:    s.cr,
				CacheWrite:   s.cw,
				Calls:        s.calls,
				HitRate:      hr,
				PotentialUSD: s.missUSD,
				Reason:       reason,
				Priced:       true,
			})
		}
	}
	sort.Slice(rep.LowHit, func(i, j int) bool {
		return rep.LowHit[i].Input > rep.LowHit[j].Input
	})
	return rep
}

func hitPct(in, cr int64) float64 {
	denom := in + cr
	if denom <= 0 {
		return 0
	}
	return float64(cr) / float64(denom) * 100
}
