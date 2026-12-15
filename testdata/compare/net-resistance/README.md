Two DSPF extractions of the same buffer: one resistor of net `mid` goes
from 0.8 Ω to 2 Ω (ΣR 4.6 Ω → 5.8 Ω, outside the 1 % / 1 Ω tolerance),
one resistor of net `out` from 1 Ω to 1.02 Ω (within tolerance). The
total resistance per net is compared (REQ-CMP-063…065) and makes the exit
code 1 with `--fail-on any`.
