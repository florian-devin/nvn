package query

// Statuses of device rows (specs/comparison/parameter-diff.md).
var Statuses = []string{"identical", "mismatch", "conn", "a-only", "b-only", "waived"}

// DeviceTypes are the values of the type field.
var DeviceTypes = []string{"nmos", "pmos", "res", "cap", "ind", "diode", "bjt", "jfet", "blackbox", "other"}

// Methods are the device pairing methods (specs/comparison/matching.md).
var Methods = []string{"anchor-name", "anchor-port", "anchor-user", "topology", "tie-break", "partial", "unmatched"}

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
		&Field{Name: "waived", Type: Bool, Doc: "covered by a waiver"},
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
