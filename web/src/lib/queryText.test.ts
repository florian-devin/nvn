import { describe, expect, it } from "vitest";
import { clauseValues, setClause, tokenize } from "./queryText";

describe("query text", () => {
  it("tokenises fields, operators, values and free text", () => {
    const kinds = tokenize('type:nmos -changed:l,nf w>1u "a b" OR (x)')
      .filter((t) => t.kind !== "space")
      .map((t) => `${t.kind}:${t.text}`);
    expect(kinds).toEqual([
      "field:type",
      "op::",
      "value:nmos",
      "not:-",
      "field:changed",
      "op::",
      "value:l",
      "op:,",
      "value:nf",
      "field:w",
      "op:>",
      "value:1u",
      'text:"a b"',
      "keyword:OR",
      "paren:(",
      "text:x",
      "paren:)",
    ]);
  });

  // Covers: REQ-FLT-002
  it("reads and rewrites the clause of a facet", () => {
    expect(clauseValues("type:nmos status:a-only,b-only MN1", ["status"])).toEqual(["a-only", "b-only"]);
    expect(clauseValues("MN1", ["status"])).toBeNull();
    expect(clauseValues("-status:identical", ["status"])).toBeNull();
    expect(setClause("type:nmos MN1", ["status"], "status", ["conn"])).toBe("status:conn type:nmos MN1");
    expect(setClause("status:conn type:nmos", ["status"], "status", ["conn", "mismatch"])).toBe(
      "status:conn,mismatch type:nmos",
    );
    expect(setClause("status:conn type:nmos", ["status"], "status", null)).toBe("type:nmos");
    expect(setClause("a OR b", ["type", "kind"], "type", ["res"])).toBe("type:res (a OR b)");
    expect(setClause("kind:res (x OR status:conn)", ["type", "kind"], "type", ["cap"])).toBe(
      "type:cap (x OR status:conn)",
    );
    expect(setClause("", ["model"], "model", ["nch svt"])).toBe('model:"nch svt"');
  });
});
