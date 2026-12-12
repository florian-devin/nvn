// Binned NMOS family and a macro-model wrapper
simulator lang=spectre
model nch.1 bsim4 type=n version=4.5 lmin=20n lmax=1u wmin=100n wmax=10u \
    vth0=0.42+dvth_n toxe=toxn u0=0.03
model nch.2 bsim4 type=n version=4.5 lmin=1u lmax=20u wmin=100n wmax=10u \
    vth0=0.40+dvth_n toxe=toxn u0=0.032
model pch bsim4 type=p version=4.5 vth0=-0.41-dvth_n toxe=toxn u0=0.012
subckt nch_rf d g s b
parameters w=1u l=100n
m0 (d g s b) nch w=w l=l
rg (g 0) resistor r=10
ends nch_rf
