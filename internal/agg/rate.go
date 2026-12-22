package agg

import (
	"math"
	"sort"
	"time"

	"github.com/Jiarong-Song233/mtok/internal/render"
	"github.com/Jiarong-Song233/mtok/internal/store"
)

// BuildRate computes rolling burn rates (15m, 1h, 24h), day/month spend
// projections, and quota depletion ETAs from 5-minute buckets and local quotas.
func BuildRate(buckets []store.Bucket, rows []store.Row, quotas []render.Quota, now time.Time, excludeMagpie bool, priceFn func(string) (float64, float64, float64, float64, bool)) render.RateReport {
	covered := make(map[string]bool, 64)
	if !excludeMagpie {
		for _, b := range buckets {
			if b.FromMagpie() {
				day := time.Unix(b.TS, 0).In(now.Location()).Format("2006-01-02")
				covered[store.CoverageKey(day, b.Agent)] = true
			}
		}
	}

	windows := []struct {
		label string
		dur   time.Duration
	}{
		{"15m", 15 * time.Minute},
		{"1h", time.Hour},
		{"24h", 24 * time.Hour},
	}

	rep := render.RateReport{
		Generated: now,
		Windows:   make([]render.RateWindow, len(windows)),
	}
	for i, w := range windows {
		rep.Windows[i] = render.RateWindow{Label: w.label, Minutes: w.dur.Minutes()}
	}

	nowUnix := now.Unix()
	for _, b := range buckets {
		if b.TS > nowUnix+store.BucketSeconds {
			continue
		}
		if b.FromMagpie() && excludeMagpie {
			continue
		}
		if b.Routed {
			day := time.Unix(b.TS, 0).In(now.Location()).Format("2006-01-02")
			if covered[store.CoverageKey(day, b.Agent)] {
				continue
			}
		}
		age := time.Duration(nowUnix-b.TS) * time.Second
		if age < 0 {
			age = 0
		}
		var cost float64
		if priceFn != nil {
			if in, out, cr, cw, ok := priceFn(b.Model); ok {
				cost = float64(b.Input)/1e6*in + float64(b.Output)/1e6*out +
					float64(b.CacheRead)/1e6*cr + float64(b.CacheWrite)/1e6*cw
			}
		}
		tok := b.Total()
		for i, w := range windows {
			if age <= w.dur {
				rep.Windows[i].Tokens += tok
				rep.Windows[i].CostUSD += cost
				rep.Windows[i].Calls += b.Calls
			}
		}
	}
	for i := range rep.Windows {
		rw := &rep.Windows[i]
		if rw.Minutes > 0 {
			rw.TokPerMin = float64(rw.Tokens) / rw.Minutes
			rw.CostPerHour = rw.CostUSD / (rw.Minutes / 60.0)
		}
	}

	// Day and month spend projections from store rows.
	todayStr := now.Format("2006-01-02")
	monthStart := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, now.Location()).Format("2006-01-02")
	dayRes := Build(rows, Options{Since: todayStr, Until: todayStr, ExcludeMagpie: excludeMagpie, Price: priceFn})
	monthRes := Build(rows, Options{Since: monthStart, Until: todayStr, ExcludeMagpie: excludeMagpie, Price: priceFn})
	rep.TodayUSD = dayRes.Totals.CostUSD
	rep.MonthUSD = monthRes.Totals.CostUSD

	elapsedDayHours := now.Sub(time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())).Hours()
	if elapsedDayHours < 1.0/6.0 {
		elapsedDayHours = 1.0 / 6.0
	}
	rep.DayProjectedUSD = rep.TodayUSD / elapsedDayHours * 24.0

	daysInMonth := time.Date(now.Year(), now.Month()+1, 0, 0, 0, 0, 0, now.Location()).Day()
	elapsedMonthDays := float64(now.Day()-1) + elapsedDayHours/24.0
	if elapsedMonthDays < 0.25 {
		elapsedMonthDays = 0.25
	}
	rep.MonthProjectedUSD = rep.MonthUSD / elapsedMonthDays * float64(daysInMonth)

	// Quota depletion ETA based on each window's burn rate.
	for _, q := range quotas {
		for _, w := range q.Windows {
			if w.UsedPercent <= 0 || w.ResetsAt <= nowUnix || w.WindowMinutes <= 0 {
				continue
			}
			totalDur := float64(w.WindowMinutes) * 60.0
			remainSec := float64(w.ResetsAt - nowUnix)
			elapsedSec := totalDur - remainSec
			if elapsedSec < 300 || elapsedSec > totalDur {
				continue
			}
			ratePctPerSec := w.UsedPercent / elapsedSec
			if ratePctPerSec <= 0 {
				continue
			}
			leftPct := math.Max(0, 100.0-w.UsedPercent)
			etaSec := leftPct / ratePctPerSec
			willHit := etaSec < remainSec
			rep.QuotaETAs = append(rep.QuotaETAs, render.QuotaETA{
				Provider:       q.Provider,
				Source:         q.Source,
				WindowLabel:    w.Label,
				UsedPercent:    w.UsedPercent,
				RemainingPct:   leftPct,
				ETAMinutes:     etaSec / 60.0,
				ResetInMinutes: remainSec / 60.0,
				WillExhaust:    willHit,
			})
		}
	}
	sort.Slice(rep.QuotaETAs, func(i, j int) bool {
		if rep.QuotaETAs[i].WillExhaust != rep.QuotaETAs[j].WillExhaust {
			return rep.QuotaETAs[i].WillExhaust
		}
		return rep.QuotaETAs[i].ETAMinutes < rep.QuotaETAs[j].ETAMinutes
	})
	return rep
}
