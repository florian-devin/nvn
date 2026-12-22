Per-subcircuit mode (REQ-CMP-021) with definitions nested in other cells: a
resistor of the cell `inner` nested in `outer` changes from 42 to 99 ohm.
`other` nests another cell of the same name, which must not be confused with
it. Expected: `outer.inner` differs, every other cell is identical.
