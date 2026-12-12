# nested-calls

Sections `tt` and `ff` call section `common` of their own file, which
includes `base.inc`. The include guard applies within one section: `tt`
includes `base.inc` again (`INC-I-DUPLICATE`), `ff` reads it once. `ff`
also has an encrypted block (counted, not read) and a Verilog-A include.
`common` is a section of its own too.
