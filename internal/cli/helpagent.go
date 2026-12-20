package cli

import (
	"encoding/json"
	"fmt"
	"io"
	"strings"

	"github.com/florian-devin/nvn/internal/export"
	"github.com/florian-devin/nvn/internal/ir"
	"github.com/florian-devin/nvn/internal/query"
)

// Help topics for scripts and AI agents (REQ-CLI-026): short by default,
// details on request, because an agent pays for what it reads.

// queryHelpSchemas are the views of nvn help query.
var queryHelpSchemas = []struct {
	name   string
	schema func() *query.Schema
	note   string
}{
	{"devices", func() *query.Schema { return query.DeviceSchema(nil) }, "device pairs; parameters are fields too (w>1u, delta.w>5%, a.l=100n)"},
	{"nets", query.NetSchema, "net pairs"},
	{"caps", query.CapacitanceSchema, "capacitance between net pairs"},
	{"subckts", query.SubcktSchema, "subcircuits"},
	{"settings", query.SettingsSchema, "simulator options and global parameters (netlist comparisons)"},
	{"library", func() *query.Schema { return query.ModelSchema(nil) }, "library rows (model library comparison); parameters are fields too"},
}

const queryHelpHead = `Query language (--view, --scope, nvn query):
  field:value   glob match, a,b,c any of them; numbers: x..y range
  = != < <= > >=   comparisons; ~ !~ regular expression (/re/i)
  a b = a AND b; OR, NOT (or -term); ( ); a bare word searches every text
  numbers take SPICE suffixes (420n, 5meg) and % (delta>5%)
  a.field and b.field read one side of a sided field
Examples: status:mismatch type:nmos delta.w>5%   path:XI3.*   net:BL* -port:true
`

// printQueryHelp prints the syntax and the fields of every view, or the
// fields of one view with their meaning.
func printQueryHelp(w io.Writer, view string) int {
	if view == "" {
		fmt.Fprint(w, queryHelpHead)
		fmt.Fprintln(w, "Fields ('nvn help fields VIEW' explains them):")
		for _, v := range queryHelpSchemas {
			var names []string
			for _, f := range v.schema().Fields {
				names = append(names, fieldName(f))
			}
			fmt.Fprintf(w, "  %-8s %s\n", v.name, strings.Join(names, " "))
		}
		return ExitOK
	}
	for _, v := range queryHelpSchemas {
		if v.name != view {
			continue
		}
		fmt.Fprintf(w, "%s: %s\n", v.name, v.note)
		for _, f := range v.schema().Fields {
			name := fieldName(f)
			if f.Sided {
				name = "[a.|b.]" + name
			}
			doc := f.Doc
			if len(f.Values) > 0 && !strings.Contains(doc, f.Values[0]) {
				doc += " (" + strings.Join(f.Values, ", ") + ")"
			}
			fmt.Fprintf(w, "  %-22s %-9s %s\n", name, f.Type, doc)
		}
		return ExitOK
	}
	names := []string{}
	for _, v := range queryHelpSchemas {
		names = append(names, v.name)
	}
	fmt.Fprintf(w, "no view %q (expected %s)\n", view, strings.Join(names, ", "))
	return ExitUsage
}

// fieldName writes a field with its argument: ctotal.a|b, pin.ROLE,
// delta.PARAM.
func fieldName(f *query.Field) string {
	switch {
	case !f.Arg:
		return f.Name
	case strings.Contains(f.Doc, f.Name+".a"):
		return f.Name + ".a|b"
	case f.Name == "pin":
		return f.Name + ".ROLE"
	}
	return f.Name + ".PARAM"
}

// printCodesHelp prints the codes of the catalogue that start with
// prefix (case ignored), one per line.
func printCodesHelp(w io.Writer, prefix string) int {
	n := 0
	for _, c := range ir.Catalogue {
		if strings.HasPrefix(c.Code, strings.ToUpper(prefix)) {
			fmt.Fprintf(w, "%s  %s\n", c.Code, c.Meaning)
			if h := ir.Hints[c.Code]; h != "" {
				fmt.Fprintf(w, "  fix: %s\n", h)
			}
			n++
		}
	}
	if n == 0 {
		fmt.Fprintf(w, "no code starts with %q\n", prefix)
		return ExitUsage
	}
	return ExitOK
}

// runSchema implements nvn schema: the JSON Schema of the result
// document written by nvn compare --json.
func runSchema(env Env, o options) int {
	if len(o.args) > 0 {
		return usageFail(env, usagef("schema takes no argument"))
	}
	_, err := env.Stdout.Write(export.JSONSchema())
	if err != nil {
		return ExitInternal
	}
	return ExitOK
}

// writeJSONLine writes v as one line of JSON.
func writeJSONLine(w io.Writer, v any) {
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(v)
}
