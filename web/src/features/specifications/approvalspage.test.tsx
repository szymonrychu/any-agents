// @vitest-environment jsdom
import { cleanup, fireEvent, render, screen } from "@testing-library/react";
import type { ReactNode } from "react";
import { afterEach, describe, expect, it, vi } from "vitest";
import type { SpecDecision } from "@/api";
import ApprovalsPage from "./approvals";
import type * as TreeModule from "./tree";

let rows: SpecDecision[] = [];
const mutate = vi.fn();
let bp = "expanded";
let status = { isPending: false, isSuccess: true, isError: false };

vi.mock("@tanstack/react-router", () => ({ useParams: () => ({ spec: "queue-limits" }), useNavigate: () => vi.fn() }));
vi.mock("@/api", () => ({
  canRepick: () => true,
  useApproveSpec: () => ({ mutate, isPending: false, error: { message: "Refused: decision 7 is open" } }),
  useSpecApprovals: () => ({ data: [] }),
  useSpecDecisions: () => ({ data: rows, ...status }),
  useSpecPage: () => ({ data: { spec: { name: "queue-limits", status: "review" }, docs: [] } }),
}));
vi.mock("@/app/LoadProblem", () => ({ QueryGate: ({ query, children }: { query: { data: unknown }; children: (d: unknown) => ReactNode }) => children(query.data) }));
vi.mock("@/app/breakpoints", () => ({ useBreakpoint: () => bp, atLeast: () => false }));
vi.mock("@/app/PaneHeader", () => ({ PaneHeader: () => null }));
vi.mock("./tree", async () => ({ hashDecision: (await vi.importActual<typeof TreeModule>("./tree")).hashDecision, decisionAnchor: (id: number) => `decision-${id}`, spendHash: (await vi.importActual<typeof TreeModule>("./tree")).spendHash, DecisionTree: () => <p>tree view</p>, DecisionGraph: () => null, DecisionWizard: () => <p>wizard view</p> }));
vi.mock("@/ui", () => ({
  Button: ({ children, onClick, disabled, disabledInteractive, "aria-describedby": describedBy }: { children: ReactNode; onClick?: () => void; disabled?: boolean; disabledInteractive?: boolean; "aria-describedby"?: string }) => (
    <button type="button" onClick={onClick} disabled={disabled} data-interactive={disabled && disabledInteractive ? "" : undefined} aria-describedby={describedBy}>
      {children}
    </button>
  ),
  TextField: ({ label, value, onChange }: { label: string; value: string; onChange: (e: { target: { value: string } }) => void }) => <input aria-label={label} value={value} onChange={onChange} />,
  Isolate: ({ children }: { children: ReactNode }) => <bdi>{children}</bdi>,
}));

const d = (id: number, question: string, state: SpecDecision["state"]): SpecDecision => ({
  id, question, options: ["A", "B"], optionIds: [1, 2], recommended: 0, chosen: -1, answer: "", infoRequest: "", note: "", state, parent: 0, parentOption: 0,
});

afterEach(() => {
  cleanup();
  mutate.mockClear();
  bp = "expanded";
  status = { isPending: false, isSuccess: true, isError: false };
  window.location.hash = "";
});

describe("Approvals page gate", () => {
  it("lists open decisions with links and disables Approve; Reject stays enabled", () => {
    rows = [d(7, "Where?", "open")];
    render(<ApprovalsPage />);
    expect(screen.getByText("Answer these decisions before approving")).toBeTruthy();
    const link = screen.getByRole("link", { name: /Decision 7: Where\?/ });
    expect(link.getAttribute("href")).toBe("#decision-7");
    const why = screen.getByText("Answer these decisions before approving");
    expect(screen.getByRole("list", { name: "Answer these decisions before approving" })).toBeTruthy();
    const approve = screen.getByRole("button", { name: "Approve" }) as HTMLButtonElement;
    expect(approve.disabled).toBe(true);
    expect(approve.getAttribute("aria-describedby")).toBe(`${why.id} ${screen.getByRole("list", { name: "Answer these decisions before approving" }).id}`);
    expect(approve.hasAttribute("data-interactive")).toBe(true); // focusable, so its reason is read
    fireEvent.change(screen.getByLabelText("Note"), { target: { value: "no" } });
    expect((screen.getByRole("button", { name: "Reject" }) as HTMLButtonElement).disabled).toBe(false);
    expect(screen.getByRole("alert").textContent).toBe("Refused: decision 7 is open");
  });

  it("enables Approve without open decisions", () => {
    rows = [d(7, "Where?", "decided")];
    render(<ApprovalsPage />);
    expect(screen.queryByText("Answer these decisions before approving")).toBeNull();
    expect((screen.getByRole("button", { name: "Approve" }) as HTMLButtonElement).disabled).toBe(false);
  });

  it("a locked decision does not hold Approve", () => {
    rows = [d(7, "Where?", "decided"), d(8, "Which pool?", "locked")];
    render(<ApprovalsPage />);
    expect((screen.getByRole("button", { name: "Approve" }) as HTMLButtonElement).disabled).toBe(false);
    expect(screen.queryByRole("link", { name: /Decision 8/ })).toBeNull();
  });

  it("keeps Approve off while the decisions load", () => {
    rows = [];
    status = { isPending: true, isSuccess: false, isError: false };
    render(<ApprovalsPage />);
    expect((screen.getByRole("button", { name: "Approve" }) as HTMLButtonElement).disabled).toBe(true);
  });

  it("leaves Approve to the server refusal when the decisions failed to load", () => {
    rows = [];
    status = { isPending: false, isSuccess: false, isError: true };
    render(<ApprovalsPage />);
    expect((screen.getByRole("button", { name: "Approve" }) as HTMLButtonElement).disabled).toBe(false);
    expect(screen.getByText(/decisions could not be loaded/)).toBeTruthy();
  });

  it("leaves modifier and non-primary clicks on a decision link to the browser", () => {
    rows = [d(7, "Where?", "open")];
    render(<ApprovalsPage />);
    const link = screen.getByRole("link", { name: /Decision 7: Where\?/ });
    expect(fireEvent.click(link, { ctrlKey: true })).toBe(true);
    expect(fireEvent.click(link, { metaKey: true })).toBe(true);
    expect(fireEvent.click(link, { shiftKey: true })).toBe(true);
    expect(fireEvent.click(link, { altKey: true })).toBe(true);
    expect(fireEvent.click(link, { button: 1 })).toBe(true);
    expect(fireEvent.click(link)).toBe(false);
  });

  it("shows the tree on a compact first load with a decision hash, the steps without", () => {
    rows = [d(7, "Where?", "open")];
    bp = "compact";
    render(<ApprovalsPage />);
    expect(screen.getByText("wizard view")).toBeTruthy();
    cleanup();
    window.location.hash = "#decision-7";
    render(<ApprovalsPage />);
    expect(screen.getByText("tree view")).toBeTruthy();
    expect(screen.queryByText("wizard view")).toBeNull();
  });

  it("keeps the steps on a compact load whose hash names a decision outside the list", () => {
    rows = [d(7, "Where?", "open")];
    bp = "compact";
    window.location.hash = "#decision-999";
    render(<ApprovalsPage />);
    expect(screen.getByText("wizard view")).toBeTruthy();
    expect(screen.queryByText("tree view")).toBeNull();
  });

  it("spends a hash still waiting for its decision when the user switches the view", () => {
    rows = [d(7, "Where?", "open")];
    window.location.hash = "#decision-999";
    render(<ApprovalsPage />);
    fireEvent.click(screen.getByRole("button", { name: "Step through" }));
    expect(window.location.hash).toBe("");
    expect(screen.getByText("wizard view")).toBeTruthy();
  });
});
