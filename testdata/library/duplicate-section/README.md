# duplicate-section

Section `tt` is defined twice in `top.lib` (the second time as `TT`: case
is ignored in SPICE files) and `ss` is defined again in the second entry
file. Each repeat raises `LIB-E-DUPLICATE-SECTION`; the first definition
is read (`corner_id` 1 and 3), the repeats are not.
