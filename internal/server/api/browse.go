package api

// SidePin is a pin of a device of one side.
type SidePin struct {
	Role string `json:"role"`
	Net  string `json:"net"`
}

// SideParam is a parameter of a device of one side, as text.
type SideParam struct {
	Name  string `json:"name"`
	Value string `json:"value"`
}

// SideDevice is a device of one side (Browse devices).
type SideDevice struct {
	ID     int         `json:"id"`
	Path   string      `json:"path"`
	Type   string      `json:"type"`
	Model  string      `json:"model"`
	Pins   []SidePin   `json:"pins"`
	Params []SideParam `json:"params"`
	// Source is "file:line" of the element.
	Source string `json:"source"`
}

// SideDevicePage answers GET /sides/{a|b}/devices: the devices of one
// loaded side, elaborated and normalised as a comparison reads them,
// filtered with the fields of scope filters.
type SideDevicePage struct {
	Side       string       `json:"side"`
	Generation int          `json:"generation"`
	Total      int          `json:"total"`
	Offset     int          `json:"offset"`
	Rows       []SideDevice `json:"rows"`
	// Error is set when the query is invalid; Rows then list every
	// device.
	Error         *QueryError `json:"error"`
	ElapsedMicros int64       `json:"elapsed_us"`
}
