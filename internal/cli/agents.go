package cli

import (
	"embed"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
)

// agentFiles is the skill for AI agents shipped with nvn
// (specs/cli/nvn-command.md#skill-for-ai-agents, REQ-CLI-029): SKILL.md,
// short, and reference pages read on demand.
//
//go:embed agents
var agentFiles embed.FS

// AgentFiles returns the files of the agent skill by their path under
// share/nvn/agents/, for the release archive (tools/gendocs).
func AgentFiles() map[string]string {
	files := map[string]string{}
	_ = fs.WalkDir(agentFiles, "agents", func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		b, err := agentFiles.ReadFile(p)
		if err == nil {
			files[strings.TrimPrefix(p, "agents/")] = string(b)
		}
		return err
	})
	return files
}

// agentTopics are the reference pages: nvn help agents TOPIC.
func agentTopics() []string {
	var t []string
	for p := range AgentFiles() {
		if strings.HasPrefix(p, "reference/") {
			t = append(t, strings.TrimSuffix(path.Base(p), ".md"))
		}
	}
	sort.Strings(t)
	return t
}

// printAgentsHelp prints SKILL.md, or a reference page.
func printAgentsHelp(env Env, topic string) int {
	name := "agents/SKILL.md"
	if topic != "" {
		name = "agents/reference/" + topic + ".md"
	}
	b, err := agentFiles.ReadFile(name)
	if err != nil {
		return usageFail(env, usagef("no agent help for %q (expected %s)", topic, strings.Join(agentTopics(), ", ")))
	}
	_, _ = env.Stdout.Write(b)
	return ExitOK
}

// skillPathNote names the installed SKILL.md, found next to the
// executable (nvn-cli archive) or above bin/ (full archive), for the
// usage text; "" when it is not installed.
func skillPathNote() string {
	exe, err := os.Executable()
	if err != nil {
		return ""
	}
	dir := filepath.Dir(exe)
	for _, d := range []string{dir, filepath.Dir(dir)} {
		p := filepath.Join(d, "share", "nvn", "agents", "SKILL.md")
		if st, err := os.Stat(p); err == nil && st.Mode().IsRegular() {
			return " (also " + p + ")"
		}
	}
	return ""
}
