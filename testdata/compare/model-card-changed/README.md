The same netlist on both sides with its model cards written in it; one
card parameter changed: `vth0` of bin `nch.1` (0.42 → 0.43). `M1`
(L = 100n) selects `nch.1` on both sides and gets `model_changed` with
`modelcard = ["vth0"]`; its status stays `identical` (`model_cards =
flag`). `M3` selects `nch.2`, whose cards are equal; `M4` (L = 30u) is in
no bin, so its cards are not compared (`modelcard_reason = "no bin"`).
`M2` uses the unbinned `pch`, equal on both sides (REQ-CMP-090).
