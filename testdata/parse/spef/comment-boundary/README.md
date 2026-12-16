SPEF `/* */` comments across lines: the comment holds a `*D_NET` that is
not read, and the net that follows starts on the line that closes the
comment (`*/ *D_NET n2 1`). Every chunk size gives the same netlist,
whichever line a chunk starts on (REQ-DIA-016).
