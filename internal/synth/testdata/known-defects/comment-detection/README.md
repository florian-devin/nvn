# An Eldo file with ! remarks is read as SPICE

- **Expected**: 0 differences and no error: an Eldo comment is added.
- **Obtained**: the error `PAR-E-SYNTAX` (invalid expression "40n ! input pair"). Below six remarks, `!` weighs less than the dot statements that any SPICE file has.
- **Specification**: format-detection.md: `!` preceded by white space is a marker of Eldo.
