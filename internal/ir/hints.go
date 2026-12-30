package ir

// Hints say, for the most frequent codes, what usually fixes the cause
// (REQ-CLI-027). They are given once per code (nvn help codes,
// --error-format json), never stored in each diagnostic.
var Hints = map[string]string{
	"IN-E-NOT-FOUND":         "check the path; a folder is read as one side (-r for its subfolders)",
	"INC-E-NOT-FOUND":        "add the directory of the file with -I DIR (both sides) or --include-path-a/-b DIR",
	"INC-E-UNDEFINED-ENV":    "export the environment variable before running nvn",
	"PAR-W-UNDEFINED-SUBCKT": "include the file that defines it (-I DIR), or list the cell in --set netlist.blackbox_cells=NAME",
	"ELAB-E-NO-TOP":          "name the top cell with --top-a CELL and --top-b CELL",
	"ELAB-W-MULTI-TOP":       "name the top cell with --top-a CELL and --top-b CELL",
	"CMP-W-PARTIAL-MATCH":    "list these pairs with: nvn query RESULT devices method:partial",
	"CMP-I-INTERCHANGEABLE":  "list them with: nvn query RESULT devices 'group>0' (or nets); keep the names of the ports, or pair one member of a group with --set net_map=A=B or device_map=A=B",
	"CMP-E-FLAT":             "use --set hierarchy=flatten",
	"RES-W-MEMORY":           "run where more memory is allocated, or set --memory-limit; nvn help resources explains the limit",
	"FLT-E-QUERY":            "nvn help fields VIEW lists the fields of the view",
	"IN-E-RESULT":            "write the result with nvn compare --json FILE",
	"CLI-E-UNKNOWN-OPTION":   "nvn help COMMAND lists the options of a command",
}
