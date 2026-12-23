// @vitest-environment jsdom
import { act, cleanup, fireEvent, render, screen, within } from "@testing-library/react";
import { useEffect, useState } from "react";
import type { ReactNode } from "react";
import { afterEach, describe, expect, it, vi } from "vitest";
import type { SpecDecideInput, SpecDecision } from "@/api";
import type * as SpecsHttp from "@/api/http/specs";
import { canRepick } from "@/api";
import { withLocks } from "@/api/mock/fixtures/specs";
import { graphOf } from "./decisiontree";
import { DecisionTree, DecisionWizard } from "./tree";

let apply: (input: SpecDecideInput) => void = () => {};

vi.mock("@/api", async () => {
  const { canRepick, hasAnswer } = await vi.importActual<typeof SpecsHttp>("@/api/http/specs");
  return {
    canRepick,
    hasAnswer,
    useDecideSpec: () => ({ mutate: (input: SpecDecideInput, opts?: { onSuccess?: () => void }) => { apply(input); opts?.onSuccess?.(); }, isPending: false, error: null }),
    useSpecGraphStyle: () => ({}),
  };
});
vi.mock("@/app/LoadProblem", () => ({ QueryGate: () => null }));
vi.mock("@/ui", () => ({
  Button: ({ children, onClick, disabled }: { children: ReactNode; onClick?: () => void; disabled?: boolean }) => (
    <button type="button" onClick={onClick} disabled={disabled}>
      {children}
    </button>
  ),
  TextField: ({ label, value, onChange }: { label: string; value: string; onChange: (e: { target: { value: string } }) => void }) => <input aria-label={label} value={value} onChange={onChange} />,
  TextArea: ({ label, value, onChange }: { label: string; value: string; onChange: (e: { target: { value: string } }) => void }) => <textarea aria-label={label} value={value} onChange={onChange} />,
  Dialog: () => null,
  Graph: () => null,
  Isolate: ({ children }: { children: ReactNode }) => <bdi>{children}</bdi>,
}));

const d = (id: number, question: string, extra: Partial<SpecDecision> = {}): SpecDecision => ({
  id,
  question,
  options: ["Per pool", "Global"],
  optionIds: [10, 20],
  recommended: 0,
  chosen: -1,
  answer: "",
  infoRequest: "",
  note: "",
  state: "open",
  parent: 0,
  parentOption: 0,
  ...extra,
});

const base = (): SpecDecision[] => [d(1, "Where?"), d(2, "Which pool?", { parent: 1, parentOption: 10 }), d(3, "Which cap?", { parent: 1, parentOption: 20 }), d(4, "Other root?")];

/** Holds the list like the server does: an answer changes chosen, locks follow. */
function Harness({ initial, editable = true, wizard = false }: { initial: SpecDecision[]; editable?: boolean; wizard?: boolean }) {
  const [rows, setRows] = useState(initial);
  useEffect(() => {
    apply = (i) => setRows((r) => r.map((x) => (x.id === i.id ? { ...x, chosen: i.chosen ?? -1, answer: i.answer ?? "", state: "decided" } : x)));
  }, []);
  const list = withLocks(rows);
  return wizard ? <DecisionWizard list={list} onTree={() => {}} /> : <DecisionTree list={list} editable={editable} />;
}

afterEach(() => {
  cleanup();
  window.location.hash = "";
});

const title = (t: string) => screen.getByText((_, el) => el?.tagName === "P" && el.textContent === t);

describe("DecisionTree", () => {
  it("renders levels and puts follow-ups under their parent", () => {
    render(<Harness initial={base()} />);
    const items = screen.getAllByRole("treeitem");
    expect(items.map((i) => i.getAttribute("aria-level"))).toEqual(["1", "2", "2", "1"]);
    const root = items[0]!;
    expect(root.getAttribute("aria-expanded")).toBe("true");
    expect(within(within(root).getByRole("group")).getAllByRole("treeitem")).toHaveLength(2);
    expect(within(items[1]!).getByText("Follow-up of decision 1: Per pool")).toBeTruthy();
    expect(items.map((i) => i.tabIndex)).toEqual([0, -1, -1, -1]);
  });

  it("keeps one tab stop when the item to land on is not in the list", () => {
    render(<DecisionTree list={withLocks(base())} editable focusId={99} />);
    expect(screen.getAllByRole("treeitem").map((i) => i.tabIndex)).toEqual([0, -1, -1, -1]);
  });

  it("gives every tree item a stable decision anchor", () => {
    render(<DecisionTree list={withLocks(base())} editable />);
    expect(screen.getAllByRole("treeitem").map((i) => i.id)).toEqual(["decision-1", "decision-2", "decision-3", "decision-4"]);
  });

  it("selects and scrolls to the decision named by the location hash", () => {
    window.location.hash = "#decision-4";
    const scroll = vi.fn();
    Element.prototype.scrollIntoView = scroll;
    render(<DecisionTree list={withLocks(base())} editable />);
    expect(screen.getAllByRole("treeitem").find((i) => i.getAttribute("aria-selected") === "true")?.id).toBe("decision-4");
    expect(scroll).toHaveBeenCalled();
  });

  it("lands on a hash decision once a refetch brings it into the list", () => {
    window.location.hash = "#decision-4";
    const all = withLocks(base());
    const { rerender } = render(<DecisionTree list={all.filter((d) => d.id !== 4)} editable />);
    expect(window.location.hash).toBe("#decision-4");
    rerender(<DecisionTree list={all} editable />);
    expect(screen.getAllByRole("treeitem").find((i) => i.getAttribute("aria-selected") === "true")?.id).toBe("decision-4");
    expect(window.location.hash).toBe("");
  });

  it("makes the hash decision the tab stop", () => {
    window.location.hash = "#decision-4";
    render(<DecisionTree list={withLocks(base())} editable />);
    const items = screen.getAllByRole("treeitem");
    expect(items.filter((i) => i.tabIndex === 0).map((i) => i.id)).toEqual(["decision-4"]);
  });

  it("selects and focuses a decision when the hash changes", () => {
    render(<DecisionTree list={withLocks(base())} editable />);
    window.location.hash = "#decision-2";
    act(() => {
      window.dispatchEvent(new HashChangeEvent("hashchange"));
    });
    expect(screen.getAllByRole("treeitem").find((i) => i.getAttribute("aria-selected") === "true")?.id).toBe("decision-2");
    expect(document.activeElement?.getAttribute("data-did")).toBe("2");
  });

  it("unfolds the parents of a hash decision, then selects and focuses it", () => {
    render(<DecisionTree list={withLocks(base())} editable />);
    fireEvent.keyDown(screen.getAllByRole("treeitem")[0]!, { key: "ArrowLeft" });
    expect(document.getElementById("decision-2")).toBeNull();
    window.location.hash = "#decision-2";
    act(() => {
      window.dispatchEvent(new HashChangeEvent("hashchange"));
    });
    const item = document.getElementById("decision-2")!;
    expect(item.getAttribute("aria-selected")).toBe("true");
    expect(document.activeElement).toBe(item);
    expect(item.tabIndex).toBe(0);
  });

  it("spends a hash still waiting for its decision when the user answers in the panel", () => {
    window.location.hash = "#decision-4";
    const all = withLocks(base());
    render(<DecisionTree list={all.filter((d) => d.id !== 4)} editable />);
    fireEvent.click(within(screen.getByRole("region", { name: /^Answer decision/ })).getAllByRole("button", { name: /^Choose / })[0]!);
    expect(window.location.hash).toBe("");
  });

  it("spends a hash still waiting for its decision when the user picks another", () => {
    window.location.hash = "#decision-4";
    const all = withLocks(base());
    render(<DecisionTree list={all.filter((d) => d.id !== 4)} editable />);
    fireEvent.click(screen.getAllByRole("treeitem")[0]!);
    expect(window.location.hash).toBe("");
  });

  it("keeps the user's pick when the tree mounts again after the hash landed", () => {
    window.location.hash = "#decision-4";
    const first = render(<DecisionTree list={withLocks(base())} editable />);
    expect(window.location.hash).toBe("");
    first.unmount();
    render(<DecisionTree list={withLocks(base())} editable />);
    expect(screen.getAllByRole("treeitem").find((i) => i.getAttribute("aria-selected") === "true")?.id).not.toBe("decision-4");
  });

  it("focuses the hash decision when the tree mounts on it", () => {
    window.location.hash = "#decision-4";
    render(<DecisionTree list={withLocks(base())} editable />);
    expect(document.activeElement?.getAttribute("data-did")).toBe("4");
  });

  it("spends the hash after a hashchange too, so a remount keeps the user's pick", () => {
    const Switch = () => {
      const [tree, setTree] = useState(true);
      return (
        <>
          <button type="button" onClick={() => setTree(!tree)}>switch</button>
          {tree && <DecisionTree list={withLocks(base())} editable />}
        </>
      );
    };
    render(<Switch />);
    window.location.hash = "#decision-2";
    act(() => {
      window.dispatchEvent(new HashChangeEvent("hashchange"));
    });
    expect(window.location.hash).toBe("");
    fireEvent.click(document.getElementById("decision-4")!);
    fireEvent.click(screen.getByText("switch"));
    fireEvent.click(screen.getByText("switch"));
    expect(screen.getAllByRole("treeitem").find((i) => i.getAttribute("aria-selected") === "true")?.id).not.toBe("decision-2");
  });

  it("ignores a hash that names no decision", () => {
    window.location.hash = "#decision-99";
    render(<DecisionTree list={withLocks(base())} editable />);
    expect(screen.getAllByRole("treeitem").find((i) => i.getAttribute("aria-selected") === "true")?.id).toBe("decision-1");
  });

  it("focuses the decision it lands on", () => {
    render(<DecisionTree list={withLocks(base())} editable focusId={2} />);
    expect(document.activeElement?.getAttribute("data-did")).toBe("2");
  });

  it("says so instead of an empty tree when there are no decisions", () => {
    render(<DecisionTree list={[]} editable />);
    expect(screen.getByText("No decisions yet.")).toBeTruthy();
    expect(screen.queryByRole("tree")).toBeNull();
  });

  it("shows a locked follow-up with its label, dormant answer and no controls", () => {
    render(<Harness initial={[d(1, "Where?", { chosen: 1, state: "decided" }), d(2, "Which pool?", { parent: 1, parentOption: 10, chosen: 0, state: "decided" })]} />);
    const locked = screen.getByText("Locked").closest('[role="treeitem"]') as HTMLElement;
    expect(within(locked).getByText("Unlocks when decision 1 is answered: Per pool")).toBeTruthy();
    expect(within(locked).getByText("Dormant answer: Chosen: Per pool")).toBeTruthy();
    expect(within(locked).queryByRole("button")).toBeNull();
    fireEvent.click(locked);
    expect(screen.queryByRole("region", { name: "Answer decision 2" })).toBeNull();
    expect(locked.getAttribute("aria-selected")).toBe("true");
    expect(locked.hasAttribute("aria-controls")).toBe(false); // no panel to point at
  });

  it("keeps the treeitems free of controls and shows the selected open decision's panel outside the tree", () => {
    render(<Harness initial={base()} />);
    const tree = screen.getByRole("tree");
    expect(within(tree).queryAllByRole("button")).toHaveLength(0);
    expect(within(tree).queryAllByRole("textbox")).toHaveLength(0);
    const panel = screen.getByRole("region", { name: "Answer decision 1" });
    expect(tree.contains(panel)).toBe(false);
    expect(screen.getAllByRole("treeitem")[0]!.getAttribute("aria-controls")).toBe(panel.id);
    fireEvent.click(screen.getAllByRole("treeitem")[3]!);
    expect(screen.getByRole("region", { name: "Answer decision 4" })).toBeTruthy();
    expect(screen.queryByRole("region", { name: "Answer decision 1" })).toBeNull();
  });

  it("answering the root unlocks only that option and switching swaps the locked branch", () => {
    render(<Harness initial={base()} />);
    const lockedTitles = () => screen.getAllByText("Locked").map((l) => l.closest('[role="treeitem"]')?.getAttribute("data-did"));
    expect(lockedTitles()).toEqual(["2", "3"]);
    fireEvent.click(screen.getByRole("button", { name: "Choose Per pool" }));
    expect(lockedTitles()).toEqual(["3"]);
    expect(screen.getAllByRole("treeitem")).toHaveLength(4);
    fireEvent.click(screen.getAllByRole("treeitem")[0]!);
    fireEvent.click(screen.getByRole("button", { name: "Change answer" }));
    fireEvent.click(screen.getByRole("button", { name: "Choose Global" }));
    expect(lockedTitles()).toEqual(["2"]);
  });

  it("offers Change answer only while draft or review", () => {
    const decided = [d(1, "Where?", { chosen: 0, state: "decided" })];
    const { unmount } = render(<Harness initial={decided} editable={canRepick("review")} />);
    expect(screen.getByRole("button", { name: "Change answer" })).toBeTruthy();
    unmount();
    render(<Harness initial={decided} editable={canRepick("approved")} />);
    expect(screen.queryByRole("button", { name: "Change answer" })).toBeNull();
    expect(canRepick("draft")).toBe(true);
    expect(canRepick("in_progress")).toBe(false);
  });

  it("moves with the arrow keys and folds with Left", () => {
    render(<Harness initial={base()} />);
    const items = () => screen.getAllByRole("treeitem");
    items()[0]!.focus();
    fireEvent.keyDown(items()[0]!, { key: "ArrowDown" });
    expect(document.activeElement).toBe(items()[1]);
    fireEvent.keyDown(items()[1]!, { key: "End" });
    expect(document.activeElement).toBe(items()[3]);
    fireEvent.keyDown(items()[3]!, { key: "Home" });
    fireEvent.keyDown(items()[3]!, { key: "Enter" });
    expect(screen.getByRole("region", { name: "Answer decision 4" })).toBeTruthy();
    fireEvent.keyDown(items()[0]!, { key: "ArrowLeft" });
    expect(items()).toHaveLength(2);
    expect(items()[0]!.getAttribute("aria-expanded")).toBe("false");
    fireEvent.keyDown(items()[0]!, { key: "ArrowRight" });
    expect(items()).toHaveLength(4);
  });
});

describe("graphOf", () => {
  it("gives no edge to a follow-up whose parent is missing", () => {
    const { nodes, edges } = graphOf([d(1, "Where?"), d(2, "Which pool?", { parent: 1, parentOption: 10 }), d(5, "Orphan?", { parent: 99, parentOption: 10 })]);
    expect(nodes).toHaveLength(3);
    expect(edges).toEqual([{ id: "e2", source: "1", target: "2", label: "Per pool" }]);
  });
});

describe("DecisionWizard", () => {
  it("spends a hash still waiting for its decision on Next, and on an answer", () => {
    window.location.hash = "#decision-999";
    render(<Harness initial={base()} wizard />);
    fireEvent.click(screen.getByRole("button", { name: "Next" }));
    expect(window.location.hash).toBe("");
    window.location.hash = "#decision-999";
    fireEvent.click(screen.getAllByRole("button", { name: /^Choose / })[0]!);
    expect(window.location.hash).toBe("");
  });

  it("shows the locked list and Whole tree, then goes to the unlocked follow-up", () => {
    render(<Harness initial={base()} wizard />);
    expect(screen.getByRole("button", { name: "Whole tree" })).toBeTruthy();
    const locked = screen.getByRole("region", { name: "Locked questions" });
    expect(within(locked).getByText("Unlocks when decision 1 is answered: Per pool")).toBeTruthy();
    expect(within(locked).getAllByRole("button", { name: /in the whole tree$/ })).toHaveLength(2);
    expect(title("Decision 1: Where?")).toBeTruthy();
    fireEvent.click(screen.getByRole("button", { name: "Choose Per pool" }));
    expect(title("Decision 2: Which pool?")).toBeTruthy();
    expect(screen.getByRole("navigation", { name: "Parent answers" }).textContent).toContain("Decision 1: Per pool");
    fireEvent.click(screen.getByRole("button", { name: "Choose Global" }));
    expect(title("Decision 4: Other root?")).toBeTruthy();
  });

  it("shows the dormant answer of a locked question", () => {
    render(<Harness initial={[d(1, "Where?", { chosen: 1, state: "decided" }), d(2, "Which pool?", { parent: 1, parentOption: 10, chosen: 0, state: "decided" })]} wizard />);
    const locked = screen.getByRole("region", { name: "Locked questions" });
    expect(within(locked).getByText("Dormant answer: Chosen: Per pool")).toBeTruthy();
  });
});

describe("DecisionTree panel", () => {
  it("brings the panel of a picked decision into view", () => {
    const into = vi.fn();
    Element.prototype.scrollIntoView = into;
    render(<Harness initial={base()} />);
    fireEvent.click(screen.getAllByRole("treeitem")[3]!);
    expect(into).toHaveBeenCalledWith({ block: "nearest" });
    fireEvent.click(screen.getAllByRole("treeitem")[3]!); // the same one again
    expect(into).toHaveBeenCalledTimes(2);
  });
});
