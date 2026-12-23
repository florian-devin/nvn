# A library read as Eldo loses its sections

- **Expected**: 0 differences and no error: two corners on both sides.
- **Obtained**: the errors `INC-E-NOT-FOUND` (include file tt not found): `.lib tt` includes a file.
- **Specification**: includes-and-libraries.md: `.lib section` … `.endl` defines a section in the SPICE family; for Eldo, one bare name is read as a path even when `.endl` follows.
