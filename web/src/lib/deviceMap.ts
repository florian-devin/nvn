import type { DevicePair } from "../api/types.gen";

/**
 * Manual device pairs (specs/comparison/matching.md#manual-device-pairs).
 * Entries are compared as written: the engine reports, on each manual
 * row, the entry that made it, which may be written differently from the
 * row's paths (case, separators, merged element).
 */
const same = (x: DevicePair, y: DevicePair) => x.a === y.a && x.b === y.b;

/**
 * Adds the pair a ↔ b first, so that it wins over any later entry that
 * names one of its devices, and drops the given entries (the manual pairs
 * that used either device) and any copy of the new pair.
 */
export function withPair(
  map: DevicePair[] | undefined,
  pair: DevicePair,
  drop: DevicePair[] = [],
): DevicePair[] {
  return [pair, ...(map ?? []).filter((p) => !same(p, pair) && !drop.some((d) => same(p, d)))];
}

/** Removes an entry, as written. */
export function withoutPair(map: DevicePair[] | undefined, entry: DevicePair): DevicePair[] {
  return (map ?? []).filter((p) => !same(p, entry));
}

/** Whether the map holds the entry, as written. */
export function hasPair(map: DevicePair[] | undefined, entry: DevicePair): boolean {
  return (map ?? []).some((p) => same(p, entry));
}
