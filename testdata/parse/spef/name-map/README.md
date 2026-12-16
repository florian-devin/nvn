SPEF name map: every `*index` reference is replaced by its mapped name,
also in `*index:suffix` nodes and instance pins; a later entry for an index
wins; escapes are removed (`data\[0\]` → `data[0]`); an undefined index
raises `SPEF-W-UNDEFINED-NAME` and is kept as written (REQ-DIA-011).
