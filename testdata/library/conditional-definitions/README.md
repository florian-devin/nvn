# conditional-definitions

Conditionals around section definitions are evaluated with what a section
sees before its own statements: the overrides (`-D mode=2`) and the
Parameters boxes. `tt` is defined in both branches of one `.if`: only the
`.else` definition is in a branch taken, so it is read (`x = 2`) and is
not a duplicate. The element in the branch not taken does not count, so
the side is still a library. `ff` sits inside `.if (1)`: reading stops at
its `.endl`, and the `.endif` after it is not reported missing.
