# 0005. Topology matching by iterative partition refinement

> Status: Accepted
> Date: 2026-11-26

## Context

Devices must be paired between A and B without relying on instance names, and
internal net names may differ completely. Results must include partial
matches: most of the circuit matches while some devices are missing, extra or
re-sized. Inputs reach millions of elements.

## Decision

Model each netlist as a bipartite graph (devices ↔ nets, edges labelled by pin
class) and match A and B with **iterative partition refinement** (colour
refinement, as used by LVS tools such as Gemini and Netgen):

1. Initial colours from invariants (device kind, model, pin classes; nets from
   anchors and degree).
2. Refine colours jointly over A ∪ B until stable.
3. Pair singletons; break remaining ties with heuristics (anchored
   neighbours, parameter closeness) and refine again.
4. Leftover devices are reported as A-only / B-only with a closest-candidate
   hint.

Details in [matching](../comparison/matching.md).

## Alternatives considered

| Option | Why not |
| --- | --- |
| Name-based matching | Fails on the main use case (schematic vs extracted names). |
| Exact (sub)graph isomorphism (VF2) | Exponential worst case; no meaningful partial result when graphs differ. |
| Hungarian assignment on feature vectors | Ignores global structure; O(n³). Used only locally for tie-breaking within small classes. |

## Consequences

- Near-linear complexity (O((V + E) log V) per refinement pass).
- Symmetric circuits (bit-slices, arrays) need deterministic tie-breaking;
  results must be reproducible for identical inputs and options.
