# Vendored fonts

The UI fonts are bundled so that nvn never loads anything from the network
(REQ-GEN-003). Both families are under the SIL Open Font License 1.1; the
licence text sits next to the files (`OFL.txt`).

| Family | Weights | Subsets | Source |
| --- | --- | --- | --- |
| Inter | 400, 500, 600, 700 | latin, latin-ext | npm `@fontsource/inter@5.3.0` (Google Fonts v20) |
| JetBrains Mono | 400, 500 | latin, latin-ext | npm `@fontsource/jetbrains-mono@5.3.0` (Google Fonts v24) |

The `@font-face` rules with their `unicode-range` are in
`web/src/styles/fonts.css`. Characters outside these subsets (for example
`→` or `≠`) fall back to the system fonts.
