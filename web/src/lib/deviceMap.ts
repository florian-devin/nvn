import type { DevicePair } from "../api/types.gen";

/**
 * Manual device pairs (specs/comparison/matching.md#manual-device-pairs).
 * Paths compare without case here: an entry written in another case in a
 * file still names the same device in a case-insensitive netlist.
 */
const same = (x: string, y: string) => x.toLowerCase() === y.toLowerCase();

/** Adds the pair a ↔ b, replacing any manual pair that used either device. */
export function withPair(map: DevicePair[] | undefined, a: string, b: string): DevicePair[] {
  return [...(map ?? []).filter((p) => !same(p.a, a) && !same(p.b, b)), { a, b }];
}

/** Removes the manual pair a ↔ b. */
export function withoutPair(map: DevicePair[] | undefined, a: string, b: string): DevicePair[] {
  return (map ?? []).filter((p) => !(same(p.a, a) && same(p.b, b)));
}

/** Whether the map holds the pair a ↔ b. */
export function hasPair(map: DevicePair[] | undefined, a: string, b: string): boolean {
  return (map ?? []).some((p) => same(p.a, a) && same(p.b, b));
}
