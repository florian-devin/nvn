package session

import (
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"github.com/florian-devin/nvn/internal/server/api"
)

// The Parameters of the Load screen (specs/input/sources.md#parameters):
// text for both sides and text for one side, read before the side's
// netlist as if written at the start of its entry files. A line that is
// only name = value assignments gets ".param" in front of it, so that
// "number = 1" is enough.

var assignment = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_.]*\s*=`)

// preludeLines normalises the text of a Parameters box.
func preludeLines(text string) []string {
	var out []string
	for _, line := range strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n") {
		t := strings.TrimSpace(line)
		switch {
		case t == "":
			continue
		case assignment.MatchString(t):
			out = append(out, ".param "+t)
		default:
			out = append(out, line)
		}
	}
	return out
}

// preludeText is the prelude of a side: the common text, then the side's
// own (its definitions come last and win). "" when both are empty.
func preludeText(common, own string) string {
	lines := append(preludeLines(common), preludeLines(own)...)
	if len(lines) == 0 {
		return ""
	}
	// The first line of an entry file may be read as a title: start with
	// a comment.
	return "* nvn: Parameters of the Load screen\n" + strings.Join(lines, "\n") + "\n"
}

// writePrelude writes the prelude of a side to a new file of the private
// temporary directory and returns its path ("" when there is none), s.mu
// held. Each version gets its own file, so that an earlier comparison
// keeps the text it was read with (re-scan, source view).
func (s *Session) writePrelude(sd *side) (string, error) {
	text := preludeText(s.prelude, sd.st.Prelude)
	if text == "" {
		return "", nil
	}
	dir := s.cfg.TmpDir
	if dir == "" {
		if s.preludeDir == "" {
			d, err := os.MkdirTemp("", "nvn-prelude-")
			if err != nil {
				return "", errorf(500, "API-E-INTERNAL", "cannot create a temporary directory: %v", err)
			}
			s.preludeDir = d
		}
		dir = s.preludeDir
	}
	s.preludes++
	p := filepath.Join(dir, "parameters-"+sd.letter+"-"+strconv.Itoa(s.preludes)+".sp")
	if err := os.WriteFile(p, []byte(text), 0o600); err != nil {
		return "", errorf(500, "API-E-INTERNAL", "cannot write the parameters: %v", err)
	}
	return p, nil
}

// SetPrelude sets the Parameters for both sides and reads the loaded
// sides again (PUT /prelude). It returns the jobs started.
func (s *Session) SetPrelude(req api.PreludeRequest) (api.PreludeStarted, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := api.PreludeStarted{Jobs: []string{}}
	if req.Text == s.prelude {
		return out, nil
	}
	s.prelude = req.Text
	for _, sd := range s.sides {
		if len(sd.st.Paths) == 0 {
			continue
		}
		sd.epoch++
		j, err := s.startLoad(sd)
		if err != nil {
			return out, err
		}
		out.Jobs = append(out.Jobs, j)
	}
	return out, nil
}

// Prelude returns the Parameters text for both sides.
func (s *Session) Prelude() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.prelude
}
