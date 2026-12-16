import { describe, expect, it } from "vitest";
import { orderLikeTree } from "./FileTree";

describe("orderLikeTree", () => {
  it("lists folders before the files of their parent, as the tree shows them", () => {
    const paths = ["a/deploy.lock", "a/values/registry.yaml", "a/values/robots/ci.yaml", "docs/run.md", "top.md"];
    const shuffled = [paths[3]!, paths[1]!, paths[4]!, paths[0]!, paths[2]!].map((path) => ({ path }));
    expect(orderLikeTree(shuffled).map((f) => f.path)).toEqual([
      "a/values/robots/ci.yaml",
      "a/values/registry.yaml",
      "a/deploy.lock",
      "docs/run.md",
      "top.md",
    ]);
  });
});
