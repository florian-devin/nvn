// Package guide renders the embedded user guide (docs/user-guide) as HTML
// pages for /docs. It supports the Markdown the guide uses: headings,
// paragraphs, lists, fenced code, tables, and inline code, emphasis and
// links. Pages are rendered once, at first use.
package guide

import (
	"bytes"
	"fmt"
	"html"
	"io/fs"
	"path"
	"regexp"
	"sort"
	"strings"
	"sync"

	userguide "github.com/florian-devin/nvn/docs/user-guide"
)

// Page is a rendered page.
type Page struct {
	Name  string // file stem, "index" for the first page
	Title string
	HTML  []byte
}

var (
	once  sync.Once
	pages map[string]*Page
	order []string
)

// Get returns the page of a name ("" or "index" for the first page).
func Get(name string) (*Page, bool) {
	once.Do(load)
	if name == "" {
		name = "index"
	}
	p, ok := pages[strings.TrimSuffix(name, ".md")]
	return p, ok
}

// Names returns the page names, the first page first.
func Names() []string {
	once.Do(load)
	return order
}

func load() {
	pages = map[string]*Page{}
	files, _ := fs.Glob(userguide.Pages, "*.md")
	sort.Strings(files)
	type src struct{ name, title, body string }
	var srcs []src
	for _, f := range files {
		data, err := fs.ReadFile(userguide.Pages, f)
		if err != nil {
			continue
		}
		body := string(data)
		title := "nvn"
		if line, _, _ := strings.Cut(body, "\n"); strings.HasPrefix(line, "# ") {
			title = strings.TrimSpace(line[2:])
		}
		srcs = append(srcs, src{strings.TrimSuffix(f, ".md"), title, body})
	}
	// The index lists the pages in reading order: follow it.
	rank := map[string]int{"index": -1}
	for _, s := range srcs {
		if s.name == "index" {
			for i, m := range linkRE.FindAllStringSubmatch(s.body, -1) {
				if n := strings.TrimSuffix(m[2], ".md"); n != m[2] {
					if _, ok := rank[n]; !ok {
						rank[n] = i
					}
				}
			}
		}
	}
	sort.SliceStable(srcs, func(i, j int) bool {
		ri, oki := rank[srcs[i].name]
		rj, okj := rank[srcs[j].name]
		if oki != okj {
			return oki
		}
		return ri < rj
	})
	var nav []navItem
	for _, s := range srcs {
		order = append(order, s.name)
		nav = append(nav, navItem{s.name, s.title})
	}
	for _, s := range srcs {
		pages[s.name] = &Page{Name: s.name, Title: s.title, HTML: render(s.name, s.title, s.body, nav)}
	}
}

type navItem struct{ name, title string }

const style = `
:root{color-scheme:dark}
body{margin:0;background:#0e1014;color:#e6e8ec;font:15px/1.6 Inter,system-ui,sans-serif}
.layout{display:flex;max-width:1180px;margin:0 auto}
nav{flex:0 0 230px;padding:40px 24px;border-right:1px solid #232733;min-height:100vh;box-sizing:border-box}
nav .brand{font-weight:700;font-size:17px;margin-bottom:20px}
nav .brand span{color:#9aa3b2;font-weight:500;font-size:13px;margin-left:6px}
nav a{display:block;color:#9aa3b2;text-decoration:none;padding:5px 0;font-size:14px}
nav a:hover,nav a.current{color:#7fe0be}
main{flex:1;padding:40px 48px 80px;min-width:0}
h1{font-size:28px;margin:0 0 20px}h2{font-size:20px;margin:36px 0 12px}h3{font-size:16px;margin:28px 0 10px}
a{color:#7fe0be}a:hover{color:#a8edd5}
code{font:13px "JetBrains Mono",monospace;color:#c5cbd6;background:#171a21;border-radius:4px;padding:1px 5px}
pre{background:#171a21;border:1px solid #232733;border-radius:10px;padding:14px 16px;overflow-x:auto}
pre code{background:none;padding:0}
table{border-collapse:collapse;margin:12px 0;font-size:14px}
th,td{border-bottom:1px solid #232733;padding:7px 12px;text-align:left;vertical-align:top}
th{color:#9aa3b2;font-weight:600}
li{margin:3px 0}
@media (max-width:760px){.layout{display:block}nav{border:none;min-height:0;padding-bottom:0}main{padding:24px}}
`

func render(name, title, body string, nav []navItem) []byte {
	var b bytes.Buffer
	fmt.Fprintf(&b, "<!doctype html>\n<html lang=\"en\"><head><meta charset=\"utf-8\">"+
		"<meta name=\"viewport\" content=\"width=device-width, initial-scale=1\">"+
		"<title>%s — nvn user guide</title><style>%s</style></head><body><div class=\"layout\"><nav>"+
		"<div class=\"brand\">nvn<span>user guide</span></div>", html.EscapeString(title), style)
	for _, n := range nav {
		cls := ""
		if n.name == name {
			cls = ` class="current"`
		}
		fmt.Fprintf(&b, `<a href="/docs/%s"%s>%s</a>`, n.name, cls, html.EscapeString(n.title))
	}
	b.WriteString(`<a href="/">← Back to nvn</a></nav><main>`)
	b.WriteString(Markdown(body))
	b.WriteString("</main></div></body></html>\n")
	return b.Bytes()
}

// Markdown converts the Markdown subset of the guide to HTML.
func Markdown(src string) string {
	var b strings.Builder
	lines := strings.Split(strings.ReplaceAll(src, "\r\n", "\n"), "\n")
	var para []string
	flush := func() {
		if len(para) > 0 {
			b.WriteString("<p>" + inline(strings.Join(para, " ")) + "</p>\n")
			para = nil
		}
	}
	for i := 0; i < len(lines); i++ {
		line := lines[i]
		t := strings.TrimSpace(line)
		switch {
		case t == "":
			flush()
		case strings.HasPrefix(t, "```"):
			flush()
			lang := strings.TrimSpace(t[3:])
			var code []string
			for i++; i < len(lines) && !strings.HasPrefix(strings.TrimSpace(lines[i]), "```"); i++ {
				code = append(code, lines[i])
			}
			cls := ""
			if lang != "" {
				cls = ` class="language-` + html.EscapeString(lang) + `"`
			}
			b.WriteString("<pre><code" + cls + ">" + html.EscapeString(strings.Join(code, "\n")) + "</code></pre>\n")
		case strings.HasPrefix(t, "#"):
			flush()
			n := len(t) - len(strings.TrimLeft(t, "#"))
			if n > 6 || len(t) == n || t[n] != ' ' {
				para = append(para, t)
				continue
			}
			text := strings.TrimSpace(t[n:])
			fmt.Fprintf(&b, "<h%d id=\"%s\">%s</h%d>\n", n, slug(text), inline(text), n)
		case strings.HasPrefix(t, "|"):
			flush()
			var rows [][]string
			for ; i < len(lines) && strings.HasPrefix(strings.TrimSpace(lines[i]), "|"); i++ {
				rows = append(rows, cells(strings.TrimSpace(lines[i])))
			}
			i--
			b.WriteString("<table>")
			for r, cs := range rows {
				if r == 1 && isRule(cs) {
					continue
				}
				tag := "td"
				if r == 0 && len(rows) > 1 && isRule(rows[1]) {
					tag = "th"
				}
				b.WriteString("<tr>")
				for _, c := range cs {
					b.WriteString("<" + tag + ">" + inline(c) + "</" + tag + ">")
				}
				b.WriteString("</tr>")
			}
			b.WriteString("</table>\n")
		case isItem(t):
			flush()
			ordered := t[0] >= '0' && t[0] <= '9'
			tag := "ul"
			if ordered {
				tag = "ol"
			}
			b.WriteString("<" + tag + ">")
			var item []string
			end := func() {
				if item != nil {
					b.WriteString("<li>" + inline(strings.Join(item, " ")) + "</li>")
				}
				item = nil
			}
			for ; i < len(lines); i++ {
				l := lines[i]
				lt := strings.TrimSpace(l)
				if lt == "" {
					break
				}
				if isItem(lt) && len(l)-len(strings.TrimLeft(l, " ")) < 2 {
					end()
					item = []string{itemText(lt)}
					continue
				}
				item = append(item, lt) // continuation
			}
			end()
			b.WriteString("</" + tag + ">\n")
		default:
			para = append(para, t)
		}
	}
	flush()
	return b.String()
}

func isItem(t string) bool {
	if strings.HasPrefix(t, "- ") || strings.HasPrefix(t, "* ") {
		return true
	}
	j := 0
	for j < len(t) && t[j] >= '0' && t[j] <= '9' {
		j++
	}
	return j > 0 && j+1 < len(t) && t[j] == '.' && t[j+1] == ' '
}

func itemText(t string) string {
	if t[0] == '-' || t[0] == '*' {
		return strings.TrimSpace(t[2:])
	}
	_, rest, _ := strings.Cut(t, ". ")
	return strings.TrimSpace(rest)
}

// cells splits a table row; "\|" inside code stays a '|'.
func cells(row string) []string {
	row = strings.TrimSuffix(strings.TrimPrefix(row, "|"), "|")
	var out []string
	var cur strings.Builder
	code := false
	for i := 0; i < len(row); i++ {
		c := row[i]
		switch {
		case c == '\\' && i+1 < len(row) && row[i+1] == '|':
			cur.WriteByte('|')
			i++
		case c == '`':
			code = !code
			cur.WriteByte(c)
		case c == '|' && !code:
			out = append(out, strings.TrimSpace(cur.String()))
			cur.Reset()
		default:
			cur.WriteByte(c)
		}
	}
	return append(out, strings.TrimSpace(cur.String()))
}

func isRule(cs []string) bool {
	for _, c := range cs {
		if strings.Trim(c, "-: ") != "" || c == "" {
			return false
		}
	}
	return true
}

var (
	linkRE   = regexp.MustCompile(`\[([^\]]+)\]\(([^)\s]+)\)`)
	strongRE = regexp.MustCompile(`\*\*([^*]+)\*\*`)
	emRE     = regexp.MustCompile(`(^|[^*\w])\*([^*\s][^*]*)\*`)
)

// inline renders code spans, links, strong and emphasis.
func inline(s string) string {
	var b strings.Builder
	for {
		i := strings.IndexByte(s, '`')
		if i < 0 {
			break
		}
		j := strings.IndexByte(s[i+1:], '`')
		if j < 0 {
			break
		}
		b.WriteString(spans(s[:i]))
		b.WriteString("<code>" + html.EscapeString(s[i+1:i+1+j]) + "</code>")
		s = s[i+2+j:]
	}
	b.WriteString(spans(s))
	return b.String()
}

func spans(s string) string {
	s = html.EscapeString(s)
	s = linkRE.ReplaceAllStringFunc(s, func(m string) string {
		p := linkRE.FindStringSubmatch(m)
		return `<a href="` + href(html.UnescapeString(p[2])) + `">` + p[1] + `</a>`
	})
	s = strongRE.ReplaceAllString(s, "<strong>$1</strong>")
	return emRE.ReplaceAllString(s, "$1<em>$2</em>")
}

// href maps a link of the guide: another page (page.md#anchor) becomes
// /docs/page#anchor. The guide has no links outside nvn.
func href(target string) string {
	page, anchor, _ := strings.Cut(target, "#")
	if strings.HasSuffix(page, ".md") {
		page = "/docs/" + strings.TrimSuffix(path.Base(page), ".md")
	}
	if anchor != "" {
		page += "#" + anchor
	}
	return html.EscapeString(page)
}

func slug(s string) string {
	var b strings.Builder
	dash := false
	for _, r := range strings.ToLower(s) {
		switch {
		case r >= 'a' && r <= 'z' || r >= '0' && r <= '9':
			b.WriteRune(r)
			dash = false
		case !dash && b.Len() > 0:
			b.WriteByte('-')
			dash = true
		}
	}
	return strings.TrimSuffix(b.String(), "-")
}
