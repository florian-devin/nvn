Same circuit as `dummy-gate-moved`, with every B instance renamed
(`XSW` → `XQW`, `XI` → `XJ`, `MSB` → `MSQ`), so that names cannot break
ties. Unambiguous partial pairs are committed first and the slice nets
they reach are paired by vote before the equal-score dummies are paired:
only the modified dummy is reported
(specs/comparison/matching.md#implementation-notes-m4).
