// @vitest-environment jsdom
import { cleanup, render, screen, within } from "@testing-library/react";
import type { ReactNode } from "react";
import { afterEach, describe, expect, it, vi } from "vitest";
import type * as SpecsHttp from "@/api/http/specs";
import type { SpecDecision } from "@/api";
import { withLocks } from "@/api/mock/fixtures/specs";
import { Decisions } from "./spec";

let rows: SpecDecision[] = [];

vi.mock("@/api", async () => {
  const { hasAnswer } = await vi.importActual<typeof SpecsHttp>("@/api/http/specs");
  return { hasAnswer, useSpecDecisions: () => ({ data: rows }) };
});
vi.mock("@/app/LoadProblem", () => ({ QueryGate: ({ query, children }: { query: { data: SpecDecision[] }; children: (d: SpecDecision[]) => ReactNode }) => children(query.data) }));
vi.mock("@/ui", () => ({ Isolate: ({ children }: { children: ReactNode }) => <bdi>{children}</bdi> }));

const d = (id: number, question: string, extra: Partial<SpecDecision> = {}): SpecDecision => ({
  id,
  question,
  options: ["Per pool", "Global"],
  recommended: 0,
  chosen: -1,
  answer: "",
  infoRequest: "",
  note: "",
  state: "open",
  optionIds: [10, 20],
  parent: 0,
  parentOption: 0,
  ...extra,
});

afterEach(cleanup);

describe("Decision anchors on the spec page", () => {
  it("each row carries id decision-<id>", () => {
    rows = withLocks([d(12, "Where?"), d(15, "Which pool?", { parent: 12, parentOption: 10 })]);
    render(<Decisions name="queue-limits" />);
    expect(screen.getAllByRole("listitem").filter((li) => li.id).map((li) => li.id)).toEqual(["decision-12", "decision-15"]);
  });
});

describe("Decisions on the spec page", () => {
  it("shows a locked follow-up greyed, numbered, with what unlocks it", () => {
    rows = withLocks([d(12, "Where?"), d(15, "Which pool?", { parent: 12, parentOption: 10 })]);
    render(<Decisions name="queue-limits" />);
    const row = screen.getAllByRole("listitem").find((li) => li.className.includes("spc-decision--locked"))!;
    expect(within(row).getByText("Decision 15:", { exact: false })).toBeTruthy();
    expect(within(row).getByText("Locked")).toBeTruthy();
    expect(within(row).getByText("Unlocks when decision 12 is answered: Per pool", { exact: false })).toBeTruthy();
  });

  it("names the parent without a dangling colon when its option is unknown", () => {
    rows = withLocks([d(12, "Where?"), d(15, "Which pool?", { parent: 12, parentOption: 99 })]);
    render(<Decisions name="queue-limits" />);
    expect(screen.getByText("Follow-up of decision 12")).toBeTruthy();
  });
});
