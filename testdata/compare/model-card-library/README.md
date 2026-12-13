Model cards read from a library section with `model_libraries = full`,
compared with `model_cards = mismatch` and the per-finger width
convention (REQ-CMP-090). `toxe` of bin `nch.2` changed (1.8n → 1.9n).
`M1` (w = 600n per finger, nf = 2: W = 1.2u) selects `nch.2` and becomes
`mismatch` with `modelcard` in `changed`; `M2` selects `nch.1`, equal on
both sides. `M3` and `M4` merge, but select different bins: their cards
are not compared. `M5` has no `l`: its bin cannot be selected.
