# A diode with its area and its perimeter by position is misread

- **Expected**: 0 differences: `1p 4u` is the area then the perimeter.
- **Obtained**: 2 differences: `dn` and `1p` are read as nodes or models and `4u` as the area.
- **Specification**: device-classification.md only knows a trailing number, the area. HSPICE writes `Dname a k model area pj`: a limit of the specification.
