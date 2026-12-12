# lib-encrypted

Encrypted blocks are never decrypted: each gives an `encrypted` row keyed
by library path and ordinal, compared by the SHA-256 of its lines with
line endings normalised (REQ-CMP-088). Block 1 differs, block 2 is the
same (CRLF in B), block 3 is B-only.
