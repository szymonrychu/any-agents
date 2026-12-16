import { describe, expect, it } from "vitest";
import { CRD_SCHEMAS } from "@/api/mock/schemas";
import type { ConfigKind } from "@/api";
import { copyName, copyText, newObjectText } from "./template";
import { toJS, valueAt } from "./doc";
import { rootSchema } from "./schema";
import { validateText } from "./validate";

const kindOf = (k: string): ConfigKind => {
  const c = CRD_SCHEMAS[k]!;
  return { kind: k, group: c.group, version: c.version, plural: c.plural, title: k, scope: c.scope, schema: { spec: c.spec, status: c.status }, objectCount: 0 };
};

describe("new objects", () => {
  it("start from the required fields of the schema", () => {
    const t = newObjectText(kindOf("RemoteMCPServer"), "my-server", "kagent");
    expect(toJS(t)).toMatchObject({ kind: "RemoteMCPServer", metadata: { name: "my-server", namespace: "kagent" }, spec: { url: "" } });
  });
  it("parse for every kind and only complain about what the person still has to fill in", () => {
    for (const k of Object.keys(CRD_SCHEMAS)) {
      const t = newObjectText(kindOf(k), "x-1", "kagent");
      const r = validateText(t, rootSchema(CRD_SCHEMAS[k]!.spec));
      expect(r.syntax).toEqual([]);
    }
  });
  it("copies under a free name", () => {
    expect(valueAt(copyText("metadata:\n  name: a\n", "b"), ["metadata", "name"])).toBe("b");
    expect(copyName("a", ["a", "a-copy"])).toBe("a-copy-2");
  });
});
