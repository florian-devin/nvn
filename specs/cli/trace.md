# Finding what drives a net: `nvn trace`

> Status: Draft
> Related: [command line](nvn-command.md), [reduction](../comparison/reduction.md#1-parasitic-folding),
> [device classification](../parsing/device-classification.md), [IR](../parsing/intermediate-representation.md)

To debug a circuit, an engineer or an AI agent starts from a net with a
wrong value and walks back: what drives it, from which inputs, and what
drives those. `nvn trace` answers this on **one** netlist, stage by stage.

```
$ nvn trace sar8_core.cdl --node "ctlp<3>" --depth 2
supplies: vdd | vss

ctlp<3> = !XSAR.ctlpb<3>                      INV
XSAR.ctlpb<3> = !(XSAR.seq<4> & dout<3>)      NAND2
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
  the top cell with the default normalisation, parasitics folded, and print
  the drivers of each `--node`. It MUST NOT need a second netlist or a
  comparison.

| Option | Meaning |
| --- | --- |
| `--node NET` | Net to explain, by its hierarchical name, compared like the names of a comparison (`XI3/n1` finds `XI3.n1`). Repeatable: the netlist is read once for all. |
| `--depth N` | Stages to walk back (default 1). |
| `--max-stages N` | Stages printed for each node (default 50, `0` = no limit). |
| `--supply NET`, `--ground NET` | Adds a high or a low supply. Repeatable. |
| `--not-supply NET` | The net is a signal, whatever its name. Repeatable. |
| `--devices` | Lists the transistors of each stage with `file:line`. |
| `--top CELL`, `--json FILE` | As in `nvn parse`. |

- An unknown net is an input error (`TRC-E-NODE`, exit code 3) that
  suggests the closest names. The other nodes are still answered.
- The `TRC-…` codes join the [catalogue](../parsing/diagnostics.md) with the
  implementation.
- Exit codes: 0, 2 for a usage error, 3 for an input error. What drives a
  net never changes the exit code.

## Supplies

- **REQ-CLI-034** The supplies MUST be the ground aliases, the nets whose
  whole name matches the built-in patterns (high: `vdd…`, `vcc…`, `vpwr`,
  `vpb`; low: `vss…`, `gnd…`, `vgnd`, `vnb`; an optional final `!`), and
  the nets of `--supply` and `--ground`, minus those of `--not-supply`.
  `.global` alone does not make a supply: a clock may be global. The answer
  MUST list the supplies used, since every result depends on them. When no
  high or no low supply is found, nvn warns (`TRC-W-NO-SUPPLY`).
- References (`vrefp`), regulated rails and switched rails are signals
  unless the user names them: a switch to `vrefp` is then a pass gate.

## Logic transistor or pass gate

Everything below is decided from how the transistors are connected. There
is no catalogue of gates, and cell and instance names are not used.

- A **stack net** is an inner net of a series stack: not a supply, a port
  of the top cell nor the gate of a transistor; every channel on it has the
  same polarity; and nothing else is on it but capacitors.
- A stack net **reaches a supply** when transistor channels lead from it to
  a supply through stack nets only.
- **REQ-CLI-035** A MOS MUST be a **pass gate** when neither its drain nor
  its source is a supply or a stack net that reaches a supply. Otherwise it
  is a **logic transistor**. Two consequences:
  - The middle transistor of a NAND or NOR stack touches no supply itself,
    but its stack reaches one: it is not a pass gate.
  - The search stops at nets that are not stack nets. The output of an
    inverter is connected to the supplies through that inverter, yet a
    transistor from it to another signal is a pass gate.
- **REQ-CLI-036** For each pass gate on the net, the answer MUST give the
  net of its gate **and** the net on its other side (drain or source), with
  the level that closes it. Parallel fingers count once. An NMOS and a PMOS
  between the same two nets are one transmission gate with two controls.
  Pass gates in series through stack nets are one path with all their
  controls.

```
XSAR.XD0.m1    2 pass paths
  from compp         when XSAR.XD0.ckb=1 (N), XSAR.XD0.ckbb=0 (P)
  from XSAR.XD0.m3   when XSAR.XD0.ckbb=1 (N), XSAR.XD0.ckb=0 (P)
```

- A pass gate conducts both ways, so nvn does not state a direction. On a
  net that a logic stage already drives, pass gates usually lead to loads:
  they are counted on one line and listed with `--devices` or in JSON.
- A MOS whose gate is tied to a supply is always on or always off. One that
  is always off is left out of the drivers and counted.

## Function of a logic stage

- **REQ-CLI-037** The logic transistors MUST give two conditions on the
  gate nets: when the net is connected to the high supply (`up`) and when
  it is connected to the low one (`down`), over every path from the net
  through stack nets. The stage is then:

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
  y = !((a & b) | (d & e) | (a & c & e) | (b & c & d))      custom gate, 5 inputs
  ```

- An input that is the output of an inverter whose input is also an input
  of the stage counts as its complement, so that a gate that uses `s` and
  `sb` is not called `ratioed` for `s = sb`.
- Up to 16 inputs, `up` and `down` are compared for every combination.
  Beyond, or above 10,000 paths, nvn gives the inputs with the kind `large`
  and says that the function was not computed.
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
| Only gates and capacitors on the net | `undriven` |
| Net already explained higher up (flip-flop, latch, oscillator) | The walk stops there with `loop to NET` |

- With `--depth`, nvn walks breadth first through the inputs of logic
  stages, then the controls and the other nets of pass gates. Each net is
  explained once.
- Naming latches and flip-flops as such is left for later.

## Extracted netlists

- Parasitic resistors are folded before the trace and capacitors never
  drive a net, so a schematic and its extraction give the same stages.
  Fingers count once. A net cut by `CMP-W-FOLD-MERGES-NETS` shows as a
  `device` (the resistor kept).

## Output

- **REQ-CLI-040** The text MUST be bounded (`--max-stages`, 8 drivers and 16
  inputs per stage, then `… N more`) and end with the nets not expanded.
  `--json` writes `"schema": "nvn.trace/1"`: supplies, then for each node
  its stages: net, kind, name, equation, `up`, `down`, inputs, pass paths
  (other net, controls with their level), devices with their location,
  loops, and what was left out.
- Order is deterministic: drivers by kind then by net name, inputs by name.
  The result does not depend on the number of workers (REQ-GEN-038).

## MCP and agent skill

- **REQ-CLI-041** `nvn mcp` MUST serve the tool `trace` {`a`, `nodes`,
  `depth`, `args`}, which runs `nvn trace` and answers as the command line.
  The agent skill says when to use it: pass several nodes in one call,
  since each call reads the netlist again.

## Tests

- The combinational cells of the IHP standard-cell library in
  `testdata/external`: the function computed back to the ports equals the
  one of the cell; no pass gate except in `mux4`.
- Small fixtures: middle transistors of NAND4 and NOR4, transmission gate,
  NMOS pass gates in series, custom bridge gate, dynamic gate, pseudo-NMOS
  gate, tri-state bus, bit cell, cross-coupled comparator, flip-flop loop,
  black box with and without `*.PININFO`.
- A schematic and its DSPF extraction give the same stages.
