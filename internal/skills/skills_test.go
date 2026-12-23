package skills

import (
	"os"
	"path/filepath"
	"testing"
)

func TestScanAndToggle(t *testing.T) {
	dir := t.TempDir()
	skillDir := filepath.Join(dir, "my-skill")
	if err := os.MkdirAll(skillDir, 0o755); err != nil {
		t.Fatal(err)
	}
	body := "---\nname: my-skill\ndescription: A concise helper skill for testing token overhead.\n---\n# My Skill\nDetails here.\n"
	if err := os.WriteFile(filepath.Join(skillDir, "SKILL.md"), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	roots := []Root{{Source: "agents", Dir: dir}}
	rep := Scan(roots)
	if rep.TotalEnabled != 1 || rep.TotalDisabled != 0 {
		t.Fatalf("unexpected counts: %+v", rep)
	}
	if rep.EnabledHeaderTokens <= 0 {
		t.Fatalf("expected positive header tokens, got %d", rep.EnabledHeaderTokens)
	}

	events := filepath.Join(t.TempDir(), "events.jsonl")
	changed, err := Toggle(roots, "my-skill", false, "", events)
	if err != nil || len(changed) != 1 {
		t.Fatalf("disable failed: %v %+v", err, changed)
	}
	rep2 := Scan(roots)
	if rep2.TotalEnabled != 0 || rep2.TotalDisabled != 1 {
		t.Fatalf("after disable: %+v", rep2)
	}

	changed, err = Toggle(roots, "my-skill", true, "", events)
	if err != nil || len(changed) != 1 {
		t.Fatalf("enable failed: %v %+v", err, changed)
	}
	rep3 := Scan(roots)
	if rep3.TotalEnabled != 1 || rep3.TotalDisabled != 0 {
		t.Fatalf("after enable: %+v", rep3)
	}
}
