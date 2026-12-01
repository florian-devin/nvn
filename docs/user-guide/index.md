# nvn user guide

nvn compares two SPICE netlists — typically a schematic netlist and its
post-layout extraction, or two revisions of the same design — and shows
the differences in Firefox. It runs entirely on your machine and never uses
the network.

nvn pairs devices and nets **by connectivity**, not by name, so it finds the
counterpart of a transistor even when the extraction renamed every instance
and net. It then reports:

- devices that exist on one side only, or whose connections differ;
- parameters that differ beyond a tolerance (`w`, `l`, `nf`, `m`, `r`, `c`…);
- parasitic capacitance between net pairs, aggregated from the extraction;
- how nets and subcircuits correspond between the two sides.

## Contents

1. [Getting started](getting-started.md) — install, open the interface, first comparison.
2. [Input netlists](inputs.md) — files, folders, dialects, includes, DSPF.
3. [Comparison options](comparing.md) — presets, matching, reduction, tolerances.
4. [Reading the results](results.md) — the views, the query language, waivers, exports.
5. [Batch mode and CI](batch.md) — `nvn compare`, reports, exit codes.
6. [Configuration](configuration.md) — config files, presets, project options.
7. [Large netlists](large-netlists.md) — CPU cores, memory, LSF, 100 GB inputs.
8. [Troubleshooting](troubleshooting.md) — display, Firefox, includes, detection.

The same information is available on the command line with `nvn help`,
`nvn help compare`, `nvn help parse`, `nvn help resources` and `man nvn`.
