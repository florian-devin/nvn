A global card `nch` (`vth0` 0.42 → 0.50) and two subcircuits that define
their own local `nch`: unchanged in `inv`, changed in `buf` (0.30 → 0.35).
Only `M2`, which uses the global card, gets `model_changed`; `X1.M1` and
`X2.M1` use local cards, which are not compared: their rows say
`modelcard_reason = "local model card"` and no card of another scope is
compared with theirs (REQ-CMP-090).
