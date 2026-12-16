SPEF name map with `/* */` comments: entries inside a comment are not
read, a `*NAME_MAP` inside a header comment is not the map, and a stray
`*/` line is not a keyword that ends the map (`*3` is still `nc`). Every
chunk size gives the same names (REQ-DIA-011, REQ-DIA-016).
