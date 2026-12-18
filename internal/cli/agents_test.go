package cli

import (
	"regexp"
	"strings"
	"testing"
)

// The skill for AI agents is short, printed by nvn help agents with its
// reference pages, named in the usage, and every topic and command it
// names exists.
// Covers: REQ-CLI-029
func TestAgentSkill(t *testing.T) {
	files := AgentFiles()
	skill := files["SKILL.md"]
	if !strings.HasPrefix(skill, "---\nname: nvn\ndescription: ") {
		t.Fatalf("SKILL.md front matter:\n%.200s", skill)
	}
	if n := strings.Count(skill, "\n"); n > 60 || len(skill) > 3000 {
		t.Errorf("SKILL.md is %d lines, %d bytes: keep it under 60 lines and 3 KB", n, len(skill))
	}
	code, out, _ := runNvn("help", "agents")
	if code != ExitOK || out != skill {
		t.Errorf("nvn help agents: exit %d", code)
	}
	for _, m := range regexp.MustCompile("nvn help agents ([a-z]+)").FindAllStringSubmatch(skill, -1) {
		page := files["reference/"+m[1]+".md"]
		code, out, _ := runNvn("help", "agents", m[1])
		if page == "" || code != ExitOK || out != page {
			t.Errorf("nvn help agents %s: exit %d", m[1], code)
		}
	}
	for name, content := range files {
		for _, m := range regexp.MustCompile("`nvn ([a-z]+)").FindAllStringSubmatch(content, -1) {
			if !commands[m[1]] {
				t.Errorf("%s names an unknown command nvn %s", name, m[1])
			}
		}
	}
	// Every option the skill names exists, short or long.
	known := map[string]bool{}
	for _, opt := range optionTable {
		if opt.long != "" {
			known["--"+opt.long] = true
		}
		if opt.short != 0 {
			known["-"+string(opt.short)] = true
		}
	}
	seen := 0
	for name, content := range files {
		for _, m := range regexp.MustCompile("(?:^|[\\s`(\\[\"])(--?[a-z][a-z0-9-]*)").FindAllStringSubmatch(content, -1) {
			seen++
			if !known[m[1]] {
				t.Errorf("%s names an unknown option %s", name, m[1])
			}
		}
	}
	if seen < 10 {
		t.Errorf("only %d options found in the skill: the pattern is broken", seen)
	}
	if code, _, errb := runNvn("help", "agents", "nope"); code != ExitUsage || !strings.Contains(errb, "jobs, results") {
		t.Errorf("unknown topic: exit %d %s", code, errb)
	}
	if _, out, _ := runNvn("help"); !strings.Contains(out, "\nAI agents: read 'nvn help agents'") {
		t.Errorf("usage does not point to the agent skill")
	}
}
