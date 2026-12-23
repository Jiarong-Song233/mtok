// Package skills audits locally installed agent skills and estimates their
// standing system-prompt token overhead. It also supports safe enable/disable
// by moving skill directories into a sibling .disabled/ folder.
package skills

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"gopkg.in/yaml.v3"
)

// Root describes one agent skill directory.
type Root struct {
	Source string
	Dir    string
}

// DefaultRoots returns the standard per-agent skill directories under home.
func DefaultRoots(home string) []Root {
	return []Root{
		{Source: "agents", Dir: filepath.Join(home, ".agents", "skills")},
		{Source: "claude", Dir: filepath.Join(home, ".claude", "skills")},
		{Source: "codex", Dir: filepath.Join(home, ".codex", "skills")},
		{Source: "gemini", Dir: filepath.Join(home, ".gemini", "config", "skills")},
		{Source: "opencode", Dir: filepath.Join(home, ".config", "opencode", "skills")},
	}
}

// Skill holds metadata and estimated token cost for one skill directory.
type Skill struct {
	Name         string `json:"name"`
	DirName      string `json:"dir_name"`
	Source       string `json:"source"`
	Path         string `json:"path"`
	Enabled      bool   `json:"enabled"`
	Description  string `json:"description,omitempty"`
	HeaderTokens int    `json:"header_tokens"`
	FullTokens   int    `json:"full_tokens"`
	FileBytes    int64  `json:"file_bytes"`
}

// Report summarizes all discovered skills and their standing overhead.
type Report struct {
	Skills              []Skill        `json:"skills"`
	TotalEnabled        int            `json:"total_enabled"`
	TotalDisabled       int            `json:"total_disabled"`
	EnabledHeaderTokens int            `json:"enabled_header_tokens"`
	BySource            map[string]int `json:"by_source"`
}

// Scan discovers enabled and disabled skills across roots.
func Scan(roots []Root) Report {
	var rep Report
	rep.BySource = map[string]int{}
	for _, r := range roots {
		rep.Skills = append(rep.Skills, scanDir(r.Source, r.Dir, true)...)
		rep.Skills = append(rep.Skills, scanDir(r.Source, filepath.Join(r.Dir, ".disabled"), false)...)
	}
	for _, s := range rep.Skills {
		if s.Enabled {
			rep.TotalEnabled++
			rep.EnabledHeaderTokens += s.HeaderTokens
			rep.BySource[s.Source] += s.HeaderTokens
		} else {
			rep.TotalDisabled++
		}
	}
	sort.Slice(rep.Skills, func(i, j int) bool {
		if rep.Skills[i].Enabled != rep.Skills[j].Enabled {
			return rep.Skills[i].Enabled
		}
		if rep.Skills[i].HeaderTokens != rep.Skills[j].HeaderTokens {
			return rep.Skills[i].HeaderTokens > rep.Skills[j].HeaderTokens
		}
		return rep.Skills[i].Name < rep.Skills[j].Name
	})
	return rep
}

func scanDir(source, dir string, enabled bool) []Skill {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	out := make([]Skill, 0, len(entries))
	for _, e := range entries {
		name := e.Name()
		if strings.HasPrefix(name, ".") {
			continue
		}
		full := filepath.Join(dir, name)
		info, err := os.Stat(full)
		if err != nil || !info.IsDir() {
			continue
		}
		skillMD := filepath.Join(full, "SKILL.md")
		data, err := os.ReadFile(skillMD)
		if err != nil {
			continue
		}
		fmName, desc := parseFrontmatter(string(data))
		if fmName == "" {
			fmName = name
		}
		header := fmName + ": " + desc + " (" + skillMD + ")"
		out = append(out, Skill{
			Name:         fmName,
			DirName:      name,
			Source:       source,
			Path:         full,
			Enabled:      enabled,
			Description:  desc,
			HeaderTokens: EstimateTokens(header),
			FullTokens:   EstimateTokens(string(data)),
			FileBytes:    int64(len(data)),
		})
	}
	return out
}

func parseFrontmatter(content string) (name, desc string) {
	s := strings.TrimPrefix(content, "\ufeff")
	if !strings.HasPrefix(s, "---") {
		return "", ""
	}
	rest := s[3:]
	if strings.HasPrefix(rest, "\r\n") {
		rest = rest[2:]
	} else if strings.HasPrefix(rest, "\n") {
		rest = rest[1:]
	} else {
		return "", ""
	}
	end := strings.Index(rest, "\n---")
	if end < 0 {
		return "", ""
	}
	var fm struct {
		Name        string `yaml:"name"`
		Description string `yaml:"description"`
	}
	if yaml.Unmarshal([]byte(rest[:end]), &fm) != nil {
		return "", ""
	}
	return strings.TrimSpace(fm.Name), strings.TrimSpace(fm.Description)
}

// EstimateTokens approximates token count for mixed English and CJK text.
func EstimateTokens(s string) int {
	if s == "" {
		return 0
	}
	var ascii, nonASCII float64
	for _, r := range s {
		if r < utf8.RuneSelf {
			ascii++
		} else {
			nonASCII++
		}
	}
	est := int(ascii/4.0 + nonASCII*1.5 + 0.5)
	if est < 1 {
		return 1
	}
	return est
}

// Toggle safely enables or disables matching skills by moving them to/from a
// sibling .disabled directory. It never deletes files.
func Toggle(roots []Root, target string, enable bool, sourceFilter, eventsPath string) ([]Skill, error) {
	rep := Scan(roots)
	targetLow := strings.ToLower(strings.TrimSpace(target))
	if targetLow == "" {
		return nil, fmt.Errorf("skill name is required")
	}
	var matches []Skill
	for _, s := range rep.Skills {
		if sourceFilter != "" && !strings.EqualFold(s.Source, sourceFilter) {
			continue
		}
		if strings.EqualFold(s.Name, target) || strings.EqualFold(s.DirName, target) {
			if s.Enabled == enable {
				continue
			}
			matches = append(matches, s)
		}
	}
	if len(matches) == 0 {
		state := "disabled"
		if enable {
			state = "enabled"
		}
		return nil, fmt.Errorf("no matching skill %q to mark %s", target, state)
	}
	var changed []Skill
	for _, s := range matches {
		var dst string
		if enable {
			// .../<root>/.disabled/<dir> -> .../<root>/<dir>
			rootDir := filepath.Dir(filepath.Dir(s.Path))
			dst = filepath.Join(rootDir, s.DirName)
		} else {
			disabledDir := filepath.Join(filepath.Dir(s.Path), ".disabled")
			if err := os.MkdirAll(disabledDir, 0o755); err != nil {
				return changed, err
			}
			dst = filepath.Join(disabledDir, s.DirName)
		}
		if err := os.Rename(s.Path, dst); err != nil {
			return changed, err
		}
		s.Path = dst
		s.Enabled = enable
		changed = append(changed, s)
		if eventsPath != "" {
			_ = logEvent(eventsPath, s, enable)
		}
	}
	return changed, nil
}

func logEvent(path string, s Skill, enabled bool) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	action := "skill_disable"
	if enabled {
		action = "skill_enable"
	}
	ev := map[string]any{
		"t":             time.Now().Format(time.RFC3339),
		"event":         action,
		"source":        s.Source,
		"skill":         s.Name,
		"header_tokens": s.HeaderTokens,
	}
	b, err := json.Marshal(ev)
	if err != nil {
		return err
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	defer f.Close()
	_, err = fmt.Fprintf(f, "%s\n", b)
	return err
}
