package guide

import (
	"regexp"
	"strings"
	"testing"
)

// Covers: REQ-GEN-003
func TestEveryPageRendersAndLinksResolve(t *testing.T) {
	names := Names()
	if len(names) < 5 || names[0] != "index" {
		t.Fatalf("pages: %v", names)
	}
	href := regexp.MustCompile(`href="([^"]*)"`)
	for _, n := range names {
		p, ok := Get(n)
		if !ok || !strings.Contains(string(p.HTML), "<h1") {
			t.Fatalf("page %s did not render", n)
		}
		page := string(p.HTML)
		// Offline: nothing is loaded from elsewhere (REQ-GEN-001); example
		// URLs in the text are not links.
		for _, bad := range []string{"<script", "src=", "@import", "url("} {
			if strings.Contains(page, bad) {
				t.Errorf("%s contains %q", n, bad)
			}
		}
		for _, m := range href.FindAllStringSubmatch(page, -1) {
			target, _, _ := strings.Cut(m[1], "#")
			switch {
			case target == "/" || target == "":
			case strings.HasPrefix(target, "/docs/"):
				if _, ok := Get(strings.TrimPrefix(target, "/docs/")); !ok {
					t.Errorf("%s links to a missing page %s", n, m[1])
				}
			default:
				t.Errorf("%s has a link outside the guide: %s", n, m[1])
			}
		}
	}
}

func TestMarkdown(t *testing.T) {
	got := Markdown("# Title\n\nSome `a<b` and **bold** and *em* [x](inputs.md#dialects).\n\n" +
		"| A | B |\n| --- | --- |\n| `x\\|y` | 2 |\n\n- one\n  more\n- two\n\n1. first\n2. second\n\n```bash\nnvn <a>\n```\n")
	for _, want := range []string{`<h1 id="title">Title</h1>`, "<code>a&lt;b</code>", "<strong>bold</strong>", "<em>em</em>",
		`<a href="/docs/inputs#dialects">x</a>`, "<th>A</th>", "<td><code>x|y</code></td>", "<li>one more</li>",
		"<ol><li>first</li>", `<pre><code class="language-bash">nvn &lt;a&gt;</code></pre>`} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %s in\n%s", want, got)
		}
	}
}
