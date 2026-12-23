package app

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/Jiarong-Song233/mtok/internal/config"
	"github.com/Jiarong-Song233/mtok/internal/render"
	"github.com/Jiarong-Song233/mtok/internal/skills"
)

func runSkills(a Args, paths config.Paths, set config.Settings, o options) int {
	roots := skills.DefaultRoots(paths.Home)
	eventsPath := filepath.Join(paths.ConfigDir, "events.jsonl")

	action := "audit"
	target := ""
	rest := skillArgs(a.Argv)
	if len(rest) > 0 {
		action = strings.ToLower(rest[0])
		if len(rest) > 1 {
			target = rest[1]
		}
	}

	switch action {
	case "audit", "list", "ls":
		rep := skills.Scan(roots)
		if o.json {
			out := struct {
				SchemaVersion string        `json:"schema_version"`
				Report        skills.Report `json:"skills"`
				Generated     string        `json:"generated"`
			}{
				SchemaVersion: render.JSONSchemaVersion,
				Report:        rep,
				Generated:     time.Now().Format(time.RFC3339),
			}
			enc := json.NewEncoder(a.Stdout)
			enc.SetIndent("", "  ")
			if err := enc.Encode(out); err != nil {
				fmt.Fprintln(a.Stderr, "mtok: "+err.Error())
				return 1
			}
			return 0
		}
		renderSkillsTable(a, set, o, rep)
		return 0
	case "disable", "off":
		changed, err := skills.Toggle(roots, target, false, "", eventsPath)
		if err != nil {
			fmt.Fprintln(a.Stderr, "mtok: "+err.Error())
			return 1
		}
		for _, s := range changed {
			fmt.Fprintf(a.Stdout, "disabled %s (%s) — saves ~%d tok/turn\n", s.Name, s.Source, s.HeaderTokens)
		}
		return 0
	case "enable", "on":
		changed, err := skills.Toggle(roots, target, true, "", eventsPath)
		if err != nil {
			fmt.Fprintln(a.Stderr, "mtok: "+err.Error())
			return 1
		}
		for _, s := range changed {
			fmt.Fprintf(a.Stdout, "enabled %s (%s) — ~%d tok/turn\n", s.Name, s.Source, s.HeaderTokens)
		}
		return 0
	default:
		fmt.Fprintf(a.Stderr, "mtok: unknown skills action %q (use list | audit | enable <name> | disable <name>)\n", action)
		return 2
	}
}

func skillArgs(argv []string) []string {
	found := false
	var out []string
	for _, arg := range argv {
		if strings.HasPrefix(arg, "-") {
			continue
		}
		if !found && strings.EqualFold(arg, "skills") || strings.EqualFold(arg, "skill") {
			found = true
			continue
		}
		if found {
			out = append(out, arg)
		}
	}
	return out
}

func renderSkillsTable(a Args, set config.Settings, o options, rep skills.Report) {
	width := set.Width
	if o.width > 0 {
		width = o.width
	}
	if width < 48 {
		width = 48
	}
	inner := width - 2
	top := set.Top
	if o.top > 0 {
		top = o.top
	}
	if top <= 0 {
		top = 12
	}
	color := !o.noColor && a.IsTTY && os.Getenv("NO_COLOR") == ""
	p := render.Painter{On: color}
	_ = p

	fmt.Fprintf(a.Stdout, "  mtok skills  启用 %d · 禁用 %d · 常驻约 ~%s tok/轮\n",
		rep.TotalEnabled, rep.TotalDisabled, render.FmtNum(int64(rep.EnabledHeaderTokens)))
	fmt.Fprintf(a.Stdout, "  %s\n", strings.Repeat("─", inner))
	wN := inner - 10 - 1 - 8 - 1 - 8 - 1 - 6 - 2
	if wN < 14 {
		wN = 14
	}
	fmt.Fprintf(a.Stdout, "  %s %s %s %s %s\n",
		render.PadR("Skill", wN),
		render.PadR("来源", 10),
		render.PadL("常驻tok", 8),
		render.PadL("全文tok", 8),
		render.PadL("状态", 6))
	shown := rep.Skills
	if len(shown) > top {
		shown = shown[:top]
	}
	for _, s := range shown {
		st := "启用"
		if !s.Enabled {
			st = "禁用"
		}
		fmt.Fprintf(a.Stdout, "  %s %s %s %s %s\n",
			render.PadR(render.Clip(s.Name, wN), wN),
			render.PadR(render.Clip(s.Source, 10), 10),
			render.PadL(fmt.Sprintf("%d", s.HeaderTokens), 8),
			render.PadL(render.FmtNum(int64(s.FullTokens)), 8),
			render.PadL(st, 6))
	}
	if len(rep.Skills) > top {
		fmt.Fprintf(a.Stdout, "  …另有 %d 个 skill（用 --top N 查看更多）\n", len(rep.Skills)-top)
	}
	fmt.Fprintf(a.Stdout, "  启停: mtok skills disable <name> | enable <name>（移动到 .disabled/，不删文件）\n")
}
