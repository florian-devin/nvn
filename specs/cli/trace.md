# Finding what drives a net: `nvn trace`

> Status: Implemented
> Related: [command line](nvn-command.md), [reduction](../comparison/reduction.md#1-parasitic-folding),
> [device classification](../parsing/device-classification.md), [IR](../parsing/intermediate-representation.md)

To debug a circuit, an engineer or an AI agent starts from a net with a
wrong value and walks back: what drives it, from which inputs, and what
drives those. `nvn trace` answers this on **one** netlist, stage by stage.

```
$ nvn trace sar8_core.cdl --node "ctlp<3>" --depth 2
supplies: vdd | vss

ctlp<3> = !XSAR.ctlpb<3>    INV
XSAR.ctlpb<3> = !(XSAR.seq<4> & dout<3>)    NAND2
not expanded: XSAR.seq<4>, dout<3>
```

nvn describes the structure only: it does not simulate and does not know
the value of a net at a given time.

## Command

```
nvn trace [OPTIONS] PATH... --node NET [--node NET]...
```

- **REQ-CLI-033** `nvn trace` MUST read one side like `nvn parse` (same
  dialects, includes and `--set netlist.…` options), elaborate it flat from
  the top cell with the default normalisation, parasitics folded but voltage
  and current sources kept (`exclude_sources` does not apply), and print
  the drivers of each `--node`. It MUST NOT need a second netlist or a
  comparison.

| Option | Meaning |
| --- | --- |
| `--node NET` | Net to explain, by its hierarchical name, compared like the names of a comparison (`XI3/n1` finds `XI3.n1`). Repeatable: the netlist is read once for all. |
| `--depth N` | Stages to walk back (default 1). |
| `--max-stages N` | Stages printed for each node (default 50, `0` = no limit). |
| `--supply NET`, `--ground NET` | Adds a high or a low supply. Repeatable. |
| `--not-supply NET` | The net is a signal, whatever its name. Repeatable. |
| `--devices` | Lists the transistors of each stage with `file:line`, and the loads left on one line. |
| `--top CELL` | Top cell (new option of this command; same as `--set netlist.top=CELL`). |
| `--json FILE` | JSON document, `-` for standard output. |

- An unknown net is an input error (`TRC-E-NODE`, exit code 3) that
  suggests the closest names. The other nodes are still answered.
- The `TRC-…` codes are in the [catalogue](../parsing/diagnostics.md).
- Exit codes: 0, 2 for a usage error, 3 for an input error. What drives a
  net never changes the exit code.

## Supplies

- **REQ-CLI-034** The supplies MUST be the ground aliases, the nets of
  `--supply` and `--ground`, and the nets accepted by name, minus those of
  `--not-supply`. `.global` alone does not make a supply: a clock may be
  global.
- The whole name must match a built-in pattern, with an optional final `!`:
  high `vdd…`, `vcc…`, `avdd…`, `dvdd…`, `avcc…`, `dvcc…`, `vpwr`, `vpb`;
  low `vss…`, `gnd…`, `avss…`, `dvss…`, `agnd…`, `dgnd…`, `vgnd`, `vnb`.
- A name is not enough (`vdd_ok`, `vss_en`). The net is a signal, with the
  warning `TRC-W-SUPPLY-NAME`, when no bulk is on it, it drives a gate, and
  it has either no channel (an input) or channels of both polarities (the
  output of a gate). It is also a signal, whether it drives a gate or not,
  when no bulk is on it and an NMOS and a PMOS with the same gate have a
  channel on it: the output of a stage, such as a power-good `vdd_ok`.
  Gates tied to a supply do not count here (clamp, always-on switch). A
  supply that a gate input is tied to keeps its sources of one polarity, and
  stays a supply.
- A net that is not a supply raises `TRC-W-SUPPLY-MISSED` when it looks like
  one: no transistor gate on it, and the bulk of at least two transistors
  whose own source and drain are elsewhere. No high or no low supply raises
  `TRC-W-NO-SUPPLY`. These warnings name the option to use; the first two
  only concern nets met by the trace. A domain in which every bulk is tied to its
  own source shows nothing unusual and raises no warning.
- The answer MUST list the supplies the trace met, since every result depends on
  them.
- References (`vrefp`) and regulated rails are signals unless the user names
  them: a switch to `vrefp` is then a pass gate.

## Logic transistor or pass gate

Everything below is decided from how the transistors are connected. There
is no catalogue of gates, and cell and instance names are not used.

- A **stack net** is an inner net of a series stack: not a supply, a port
  of the top cell nor the gate of a transistor; every channel on it has the
  same polarity; and nothing else is on it but capacitors, bulk pins and
  diodes of which the other end is a supply or a bulk net (junction and
  antenna diodes). A bulk tied to its source in an isolated well thus
  changes nothing.
- A stack net **reaches a supply** when transistor channels lead from it to
  a supply through stack nets only.
- A stack net that reaches a supply and has more than 8 channels, parallel
  fingers counted once, is a **switched rail** (header or footer of a power
  domain). Paths stop there and name it: it counts as a high supply for
  PMOS and a low one for NMOS, and can be traced as a node. A gate says it on
  its line (`y3 = !a3    INV, through switched rail vv`), and the rail is in
  the list of nets not expanded, since it leads to its whole domain. Up to that
  limit the switch is part of the stack (`up = !a & !slp`). The stacks of
  the circuits measured for this rule (SAR converter, OpenRAM, Caravel, IHP
  cells) have at most 6. A stack net with more than 8 channels that reaches no supply
  is a **bus** of pass gates: paths end there, as at a signal, and it can be
  traced as a node.
- Whatever its number of channels, a **global** stack net is treated the same
  way: a switched rail when it reaches a supply, the end of a pass path
  otherwise (a rail that is not recognised). So is a stack net with a
  designed capacitor that reaches no supply (storage node). A stack net that
  reaches a supply stays in its stack with such a capacitor: a schematic may
  put one on the inner net of a gate.
- Transistors that are always off do not count in these rules: a dummy with
  its gate at `vss` does not make a bus reach the ground.
- Two limits of these rules: a bus of more than 8 NMOS pass gates with a
  transistor that discharges it reaches the ground, so it reads as a low
  rail; a supply without a bulk that drives a gate and has channels of both
  polarities (clamp, follower) is refused, with its warning. `--supply` and
  `--not-supply` settle the second one.
- **REQ-CLI-035** A MOS MUST be a **pass gate** when neither its drain nor
  its source is a supply or a stack net that reaches a supply. Otherwise it
  is a **logic transistor**. Two consequences:
  - The middle transistor of a NAND or NOR stack touches no supply itself,
    but its stack reaches one: it is not a pass gate.
  - The search stops at nets that are not stack nets. The output of an
    inverter is connected to the supplies through that inverter, yet a
    transistor from it to another signal is a pass gate.
- **REQ-CLI-036** A **pass path** is a path of channels from the net,
  through stack nets only, to a net that is neither a stack net nor a
  supply, to a bus, a global net or a storage node (above), or to a dead end:
  a stack net with channels to one net only, or that only leads back to the
  start. No path disappears without being given. For each pass path the answer MUST give the net of every gate on
  it, with the level that closes it, **and** the net at its other end.
  - This covers a pass gate alone, pass gates in series, and a path whose
    stack also reaches a supply, such as the input of a T-switch.
  - Parallel fingers count once. An NMOS and a PMOS between the same two
    nets are one transmission gate with two controls.
  - On a stack net given with `--node`, the paths start in both directions,
    so that it shows the output it belongs to.

```
XSAR.XD0.m1:
  pass <-> XSAR.XD0.m3 when XSAR.XD0.ckbb=1 (N) or XSAR.XD0.ckb=0 (P)
  pass <-> compp when XSAR.XD0.ckb=1 (N) or XSAR.XD0.ckbb=0 (P)
```

- A pass gate conducts both ways, so nvn does not state a direction. Pass
  paths MUST be listed even when a logic stage is on the same net: the data
  of a latch arrives through one, next to the inverter that holds it. The
  logic stage always comes first.
- A path is put aside as a **load** only when this is certain: its other net
  is not a port, a global net nor on a designed capacitor, and has no driver
  but this path. Loads are counted on one
  line and listed with `--devices` and in JSON.
- A MOS whose gate is tied to a supply is always on or always off. One that
  is always off is left out of the drivers and counted.
- A MOS of unknown polarity (`PAR-W-UNKNOWN-POLARITY`) ends the analysis of
  its stage: kind `unknown`, with the gate and the other net of each
  transistor and no level.

## Function of a logic stage

- **REQ-CLI-037** The logic transistors MUST give two conditions on the
  gate nets: when the net is connected to the high supply (`up`) and when
  it is connected to the low one (`down`), over every path from the net
  through stack nets. When a condition can reach several supplies, each one
  is given with its own condition (`up vdda = !s`, `up vddb = !sb`). The
  stage is then:

| Kind | Condition | Answer |
| --- | --- | --- |
| `gate` | For every input, exactly one of `up` and `down` is true | The equation, and a name when it has one: `INV`, `NAND3`, `NOR2`, `XOR2`, `AOI21`, `OAI21`… |
| `released` | Never both; for some inputs neither (tri-state driver, dynamic gate, latch) | `up`, `down`, and when the net is released |
| `ratioed` | Both for some inputs (pseudo-NMOS, keeper, level shifter) | `up`, `down`, and when both conduct; no equation, since the sizes decide |
| `one-sided` | Only `up` or only `down` exists (open drain, precharge, analog stage) | The condition that exists |

- **REQ-CLI-038** **Custom complex gates** MUST be handled like the gates of
  a library, whatever their shape: stacks that are not series-parallel
  (bridges), stacks shared between outputs, transistors repeated in
  parallel. A complementary gate without a usual name gives its equation:

  ```
  y = !((a & b) | (d & e) | (a & c & e) | (b & c & d))      complex gate, 5 inputs
  ```

- **Independent branches** of a net, which share no transistor or stack net,
  are first tried as one stage. When that is not a `gate`, branches with a
  common input net are grouped. A group that has both `up` and `down` is a
  driver with its own kind and conditions; all the other branches together
  form one more driver. A bus with many tri-state drivers thus lists each of
  them, while a pseudo-NMOS gate, a domino gate or a level shifter, whose
  `up` and `down` have no input in common, stays one driver.
- An input that is the output of an inverter whose input is also an input
  of the stage counts as its complement, so that a gate that uses `s` and
  `sb` is not called `ratioed` for `s = sb`. It is used only when the stage
  is not a `gate` without it. This holds only when the
  inverter is the sole driver of `sb`, and the answer states it
  (`assuming sb = !s`), since a fault there may be what the user looks for.
- Up to 16 inputs for a driver, `up` and `down` are compared for every
  combination. Beyond, or above 10,000 paths, nvn gives the inputs with the
  kind `large` and says that the function was not computed. A `one-sided`
  driver has no such limit, since nothing is compared.
- An AND or OR gate shows as two stages (NAND then INV), as it is drawn.

## Other drivers

- **REQ-CLI-039** nvn MUST NOT choose when the driver is not clear: it lists
  every driver found, and each of these cases by its name.

| Case | Answer |
| --- | --- |
| Several drivers (a logic stage and pass gates, a bus) | All of them, with their conditions |
| Port of the top cell | `port`: driven from outside, plus any driver inside |
| Resistor, inductor, diode, BJT, source | `device`: the device, its model and its other nets. A designed resistor is not crossed |
| Cell without a definition | `blackbox`: cell, instance and pin. The direction is given only when known (CDL `*.PININFO`); otherwise it is a possible driver |
| Designed capacitors on the net | They do not drive it, but may move it (capacitive DAC): `coupled`, with their other nets and the sum of their values. Parasitic ones are left out |
| Only gates and capacitors on the net | `undriven`, plus `coupled` if any |
| The net is its own ancestor in the walk (flip-flop, latch, oscillator) | The walk stops there with `loop to NET` |
| Net already explained on another branch | `see NET`: not a loop |

- With `--depth`, nvn walks breadth first through the inputs of logic
  stages, then the controls and the other nets of pass gates. Each net is
  explained once. The pass paths of a net driven by a `gate` are listed but
  not followed (they often lead downstream): their nets are in the list of
  nets not expanded.
- Naming latches and flip-flops as such is left for later.

## Extracted netlists

- Parasitic resistors are folded before the trace and parasitic
  capacitors are left out, so a schematic and its extraction give the same
  stages. Fingers count once. A net cut by `CMP-W-FOLD-MERGES-NETS` shows as a
  `device` (the resistor kept).
- The trace only needs the connections: nvn does not add up the values of the
  parasitic elements nor evaluate the parameters of the transistors. This
  changes no stage and no warning about the netlist. The time saved depends
  on what the netlist holds: about half on a flat extraction with two or
  three parasitic elements per transistor, almost nothing on transistors with
  few parameters and no parasitics. A net that only parasitic elements
  use can still be asked for: it is `undriven`.

## Output

- **REQ-CLI-040** The text MUST be bounded (`--max-stages`, 8 drivers and 16
  inputs per stage, then `… N more`) and end with the nets not expanded.
  `--json` writes `"schema": "nvn.trace/1"`: supplies, then for each node
  its stages: net, kind, name, equation, `up`, `down`, inputs, pass paths
  (other net, controls with their level), loads, coupled nets, devices with
  their location, loops, and what was left out.
- Order is deterministic: drivers by kind then by net name, inputs by name.
  The result does not depend on the number of workers (REQ-GEN-038).

## MCP and agent skill

- **REQ-CLI-041** `nvn mcp` MUST serve the tool `trace` {`a`, `nodes`,
  `depth`, `args`}, which runs `nvn trace` and answers as the command line.
  The agent skill says when to use it. On the command line, pass several
  nodes at once: each run reads the netlist again.
- **REQ-CLI-042** `nvn mcp` MUST keep the last netlist its `trace` tool
  read in memory, so that the next calls on it only search it, and MUST
  answer exactly as if it read it again:
  - One child process (`nvn trace --keep`, not for users) holds the
    netlist and answers the calls one after the other. Nothing is written
    on disk. Only `--progress` differs: there is no reading stage when the
    netlist is not read.
  - The netlist is read again when the reading options, the top cell or
    the number of workers differ, or when anything looked up while reading
    changed: a file, a folder, or a place where an include was searched,
    even without success. A change is a different file, size, mode,
    modification time or (on Linux) inode change time. Files and folders
    are opened to compare them, not only looked up, because an NFS client
    asks the server again when a file is opened: a file changed from
    another host is seen as soon as a new `nvn trace` would see it. A file
    whose modification or inode change time is less than 2 s before it was
    read is read again: it may have changed since without a new date. One netlist is kept, never two.
  - The process is stopped, and its memory freed, after 5 minutes without
    a `trace` call, before a `compare` or a `parse`, when a `trace` call is
    cancelled, and at the end of the session. A process that died between
    two calls is replaced without an error.
  - On a 100 MB SPICE netlist with 1 million transistors and 4 cores, the
    first call takes 7 s, the next ones about 0.5 s, and 1.4 GB stay in
    memory (peak while reading: 3 GB).

## Tests

The engine is `internal/trace`; `testdata/trace` holds the fixtures
(`cases.txt`) with their expected text.

- The combinational cells of the IHP standard-cell library in
  `testdata/external`: the function computed back to the ports equals the
  one of the cell; no pass gate except in `mux4`.
- Small fixtures: middle transistors of NAND4 and NOR4, transmission gate,
  NMOS pass gates in series, custom bridge gate, dynamic gate, pseudo-NMOS
  gate, tri-state bus, bit cell, cross-coupled comparator, flip-flop loop,
  black box with and without `*.PININFO`.
- Fixtures from the review of this specification: latch written through a
  transmission gate, T-switch, `avdd`/`avss` and a `vdd_ok` input, net
  driven by a voltage source, bulk on a stack net, two high supplies,
  power switch, fan-out that reconverges, pseudo-NMOS and footless domino
  gates, supply with a tied gate input, bus of 70 pass gates, power domain
  of 20 inverters.
- Fixtures from the review of the code: inverter on a global rail that is not
  recognised, sample and hold, bus with a dummy transistor, power-good output
  named `vdd_ok`, names ending with `!`, dead ends and rings of stack nets.
- A schematic and its DSPF extraction give the same stages.
- `nvn mcp`: the netlist kept gives the text, errors and exit code of a new
  `nvn trace`, and is read again after each kind of change; the process is
  stopped when idle, cancelled, or before another large command.
