package query

// Statuses of device rows (specs/comparison/parameter-diff.md).
var Statuses = []string{"identical", "mismatch", "conn", "a-only", "b-only", "waived"}

// DeviceTypes are the values of the type field.
var DeviceTypes = []string{"nmos", "pmos", "res", "cap", "ind", "diode", "bjt", "jfet", "blackbox", "other"}

// Methods are the device pairing methods (specs/comparison/matching.md).
var Methods = []string{"anchor-name", "anchor-port", "anchor-user", "topology", "tie-break", "partial", "manual", "unmatched"}

func typeField() *Field {
	return &Field{Name: "type", Type: Enum, Values: DeviceTypes, Sided: true,
		Expand: map[string][]string{"mos": {"nmos", "pmos"}}, Aliases: map[string]string{
			"resistor": "res", "capacitor": "cap", "inductor": "ind", "subckt": "blackbox", "r": "res", "c": "cap",
		}, Doc: "device type: nmos, pmos, mos, res, cap, ind, diode, bjt, jfet, blackbox, other"}
}

func sharedDeviceFields() []*Field {
	return []*Field{
		typeField(),
		{Name: "name", Type: Text, Sided: true, Doc: "instance name (last path component)"},
		{Name: "path", Type: Text, Sided: true, Doc: "hierarchical path; path:XI3 also matches below XI3"},
		{Name: "cell", Type: Text, Sided: true, Doc: "cell that contains the device"},
		{Name: "model", Type: Text, Sided: true, Doc: "model or black-box cell name"},
		{Name: "net", Type: Text, Sided: true, Doc: "net on any pin"},
		{Name: "pin", Type: Text, Sided: true, Arg: true, Doc: "net on a pin role: pin.g, pin.d, pin.sd"},
		{Name: "has", Type: Text, Sided: true, Doc: "device has the parameter"},
		{Name: "file", Type: Text, Sided: true, Doc: "source file"},
		{Name: "line", Type: Number, Sided: true, Doc: "source line"},
	}
}

// DeviceSchema is the schema of the Devices view; params are the
// parameter names present in the result.
func DeviceSchema(params map[string]bool) *Schema {
	fields := []*Field{
		{Name: "status", Type: Enum, Values: Statuses, Aliases: map[string]string{
			"same": "identical", "param": "mismatch", "missing": "a-only", "extra": "b-only", "new": "b-only",
		}, Doc: "identical, mismatch, conn, a-only, b-only, waived"},
	}
	fields = append(fields, sharedDeviceFields()...)
	fields = append(fields,
		&Field{Name: "changed", Type: List, Doc: "names of differing parameters"},
		&Field{Name: "delta", Type: Number, Doc: "largest relative difference (delta>5%)"},
		&Field{Name: "delta", Type: Number, Arg: true, Doc: "relative difference of one parameter"},
		&Field{Name: "absdelta", Type: Number, Arg: true, Doc: "absolute difference of one parameter"},
		&Field{Name: "merged", Type: Number, Sided: true, Doc: "number of origin elements"},
		&Field{Name: "method", Type: Enum, Values: Methods, Doc: "pairing method"},
		&Field{Name: "group", Type: Number, Doc: "interchangeable group; group>0 lists the devices that nothing tells apart"},
		&Field{Name: "waived", Type: Bool, Doc: "covered by a waiver"},
		&Field{Name: "modelchanged", Type: Bool, Doc: "the model cards of the pair differ"},
	)
	return &Schema{Name: "devices", Fields: fields, FieldAliases: map[string]string{"kind": "type"},
		Params: params, ParamSided: true}
}

// ScopeSchema is the schema of scope filters: pre-comparison fields only,
// plus side (specs/filtering/overview.md#scope-filters).
func ScopeSchema(params map[string]bool) *Schema {
	fields := []*Field{{Name: "side", Type: Enum, Values: []string{"a", "b"}, Doc: "a or b"}}
	for _, f := range sharedDeviceFields() {
		f.Sided = false
		fields = append(fields, f)
	}
	return &Schema{Name: "scope", Fields: fields, FieldAliases: map[string]string{"kind": "type"}, Params: params}
}

// DeviceType maps a device kind to the value of the type field.
func DeviceType(kind string) string {
	switch kind {
	case "nmos", "pmos", "res", "cap", "ind", "diode", "bjt", "jfet", "blackbox":
		return kind
	case "instance":
		return "blackbox"
	}
	return "other"
}

// PinMatches reports whether a pin role is selected by the argument of
// pin.<arg> (pin.sd selects d and s).
func PinMatches(arg, role string) bool {
	return arg == role || arg == "sd" && (role == "s" || role == "d")
}

// sideArgs are the arguments of the per-side numeric fields (c.a, c.b).
var sideArgs = []string{"a", "b"}

// sidedNumber returns a numeric field written name, a.name, b.name,
// name.a or name.b.
func sidedNumber(name, doc string) []*Field {
	return []*Field{
		{Name: name, Type: Number, Sided: true, Doc: doc},
		{Name: name, Type: Number, Arg: true, ArgValues: sideArgs, Doc: doc + " on one side (" + name + ".a, " + name + ".b)"},
	}
}

// CapacitanceSchema is the schema of the Capacitance view
// (specs/filtering/query-language.md#fields--capacitance-view).
func CapacitanceSchema() *Schema {
	fields := []*Field{
		{Name: "net", Type: Text, Sided: true, Doc: "either net of the pair"},
		{Name: "pair", Type: List, Pair: true, Doc: "pair:X,Y — unordered pair, each glob matching a different net"},
	}
	fields = append(fields, sidedNumber("c", "total capacitance in farads (c.b>5f)")...)
	fields = append(fields, sidedNumber("count", "number of capacitors aggregated")...)
	fields = append(fields,
		&Field{Name: "delta", Type: Number, Doc: "relative change (delta>2%)"},
		&Field{Name: "absdelta", Type: Number, Doc: "absolute change in farads"},
		&Field{Name: "factor", Type: Text, Doc: "common factor of values that cannot be evaluated (factor:number)"},
		&Field{Name: "outside", Type: Bool, Doc: "outside tolerance"},
		&Field{Name: "ground", Type: Bool, Doc: "one net is a ground net"},
		&Field{Name: "unmatched", Type: Bool, Doc: "a net of the pair is not paired"},
	)
	return &Schema{Name: "capacitance", Fields: fields}
}

// NetMethods are the net pairing methods.
var NetMethods = []string{"anchor-name", "anchor-port", "anchor-user", "topology", "tie-break", "partial", "vote", "unmatched"}

// NetSchema is the schema of the Net mapping view.
func NetSchema() *Schema {
	fields := []*Field{
		{Name: "net", Type: Text, Sided: true, Doc: "net name, aliases included"},
		{Name: "method", Type: Enum, Values: NetMethods, Aliases: map[string]string{
			"name": "anchor-name", "port": "anchor-port", "user": "anchor-user", "auto": "topology",
		}, Expand: map[string][]string{"auto-mapped": {"topology", "tie-break", "partial", "vote"}},
			Doc: "anchor-name, anchor-port, anchor-user, topology, tie-break, vote, unmatched"},
		{Name: "port", Type: Bool, Doc: "net is a port"},
		{Name: "global", Type: Bool, Doc: "net is a global"},
	}
	fields = append(fields, sidedNumber("pins", "number of connected device pins")...)
	fields = append(fields, sidedNumber("ctotal", "total capacitance of the net")...)
	fields = append(fields, sidedNumber("rtotal", "total parasitic resistance of the net")...)
	fields = append(fields, &Field{Name: "rdelta", Type: Number, Doc: "relative change of the total resistance"},
		&Field{Name: "routside", Type: Bool, Doc: "total resistance outside tolerance"})
	fields = append(fields, &Field{Name: "subnodes", Type: Number, Doc: "sub-nodes and aliases folded into the net"},
		&Field{Name: "group", Type: Number, Doc: "interchangeable group; group>0 lists the nets that nothing tells apart"})
	return &Schema{Name: "nets", Fields: fields}
}

// SubcktStatuses are the statuses of Subcircuits rows.
var SubcktStatuses = []string{"identical", "differs", "a-only", "b-only", "unused"}

// SubcktSchema is the schema of the Subcircuits view.
func SubcktSchema() *Schema {
	return &Schema{Name: "subckts", Fields: []*Field{
		{Name: "cell", Type: Text, Sided: true, Doc: "cell name"},
		{Name: "path", Type: Text, Doc: "instance path (flatten mode)"},
		{Name: "status", Type: Enum, Values: SubcktStatuses, Doc: "identical, differs, a-only, b-only, unused"},
		{Name: "differences", Type: Number, Doc: "number of differences"},
		{Name: "devices", Type: Number, Sided: true, Doc: "number of devices"},
		{Name: "instances", Type: Number, Sided: true, Doc: "number of instances"},
	}}
}

// LibraryStatuses are the statuses of library rows (conn never occurs).
var LibraryStatuses = []string{"identical", "mismatch", "a-only", "b-only", "waived"}

// LibraryKinds are the kinds of library rows.
var LibraryKinds = []string{"section", "param", "model", "family", "subckt", "encrypted", "ahdl"}

// ModelSchema is the schema of the Models view of a library comparison
// (specs/filtering/query-language.md#fields--models-view); params are
// the card and section parameter names present in the result.
func ModelSchema(params map[string]bool) *Schema {
	fields := []*Field{
		{Name: "status", Type: Enum, Values: LibraryStatuses, Aliases: map[string]string{
			"same": "identical", "changed": "mismatch", "missing": "a-only", "extra": "b-only", "new": "b-only",
		}, Doc: "identical, mismatch, a-only, b-only, waived"},
		{Name: "kind", Type: Enum, Values: LibraryKinds, Aliases: map[string]string{"bin": "model", "cell": "subckt", "veriloga": "ahdl"},
			Doc: "section, param, model, family, subckt, encrypted, ahdl"},
		{Name: "section", Type: Text, Sided: true, Doc: "section name; grouped rows: any section where the item differs"},
		{Name: "name", Type: Text, Sided: true, Doc: "model, bin, parameter, cell or file name"},
		{Name: "family", Type: Text, Doc: "bin family (a model that is not a bin is its own family)"},
		typeField(),
		{Name: "mtype", Type: Text, Sided: true, Doc: "raw model type (nmos, bsim4, psp103, …)"},
		{Name: "structural", Type: Bool, Doc: "type, level or version differs"},
		{Name: "exprchanged", Type: Bool, Doc: "an expression changed while its value did not"},
		{Name: "changed", Type: List, Doc: "names of differing parameters"},
		{Name: "delta", Type: Number, Doc: "largest relative difference (delta>5%)"},
		{Name: "delta", Type: Number, Arg: true, Doc: "relative difference of one parameter"},
		{Name: "absdelta", Type: Number, Arg: true, Doc: "absolute difference of one parameter"},
		{Name: "has", Type: Text, Sided: true, Doc: "card has the parameter"},
		{Name: "sections", Type: Number, Doc: "grouped rows: number of sections where the item differs"},
		{Name: "waived", Type: Bool, Doc: "covered by a waiver"},
		{Name: "file", Type: Text, Sided: true, Doc: "source file"},
		{Name: "line", Type: Number, Sided: true, Doc: "source line"},
	}
	return &Schema{Name: "models", Fields: fields, Params: params, ParamSided: true}
}

// SettingStatuses are the statuses of settings rows.
var SettingStatuses = []string{"identical", "mismatch", "a-only", "b-only", "waived"}

// SettingDialects are the dialects of the effective definition of a
// setting.
var SettingDialects = []string{"spice", "hspice", "eldo", "cdl", "spectre", "dspf"}

// SettingsSchema is the schema of the Settings view
// (specs/filtering/query-language.md#fields--settings-view).
func SettingsSchema() *Schema {
	return &Schema{Name: "settings", Fields: []*Field{
		{Name: "status", Type: Enum, Values: SettingStatuses, Aliases: map[string]string{
			"same": "identical", "changed": "mismatch", "missing": "a-only", "extra": "b-only", "new": "b-only",
		}, Doc: "identical, mismatch, a-only, b-only, waived"},
		{Name: "kind", Type: Enum, Values: []string{"option", "param"}, Aliases: map[string]string{"parameter": "param"},
			Doc: "option or param (global parameter)"},
		{Name: "name", Type: Text, Sided: true, Doc: "setting name"},
		{Name: "value", Type: Text, Sided: true, Doc: "effective value as written (flag for a flag)"},
		{Name: "delta", Type: Number, Doc: "relative difference of numeric values"},
		{Name: "flag", Type: Bool, Doc: "the setting is a flag on a side"},
		{Name: "overridden", Type: Bool, Doc: "a side has more than one definition"},
		{Name: "ignored", Type: Bool, Doc: "removed by ignore_options or ignore_global_params"},
		{Name: "library", Type: Bool, Doc: "a global parameter defined in a model library file"},
		{Name: "waived", Type: Bool, Doc: "covered by a waiver"},
		{Name: "dialect", Type: Enum, Values: SettingDialects, Sided: true, Doc: "dialect of the effective definition"},
		{Name: "file", Type: Text, Sided: true, Doc: "file of the effective definition"},
		{Name: "line", Type: Number, Sided: true, Doc: "line of the effective definition"},
	}}
}
