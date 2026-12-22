// @vitest-environment jsdom
import { cleanup, fireEvent, render, screen } from "@testing-library/react";
import type { ReactNode } from "react";
import { afterEach, describe, expect, it, vi } from "vitest";
import type { SpecDecision } from "@/api";
import { Decide } from "./approvals";

const mutate = vi.fn();

vi.mock("@/api", () => ({ useDecideSpec: () => ({ mutate, isPending: false, error: null }) }));
vi.mock("@/ui", () => ({
  Button: ({ children, onClick, disabled }: { children: ReactNode; onClick?: () => void; disabled?: boolean }) => (
    <button type="button" onClick={onClick} disabled={disabled}>
      {children}
    </button>
  ),
  TextField: ({ label, value, onChange }: { label: string; value: string; onChange: (e: { target: { value: string } }) => void }) => <input aria-label={label} value={value} onChange={onChange} />,
  TextArea: ({ label, value, onChange }: { label: string; value: string; onChange: (e: { target: { value: string } }) => void }) => <textarea aria-label={label} value={value} onChange={onChange} />,
  Dialog: ({ open, children, actions }: { open: boolean; children: ReactNode; actions?: ReactNode }) =>
    open ? (
      <div role="dialog">
        {children}
        {actions}
      </div>
    ) : null,
  Isolate: ({ children }: { children: ReactNode }) => <bdi>{children}</bdi>,
}));

const decision: SpecDecision = { id: 7, question: "Where?", options: ["Per pool", "Global"], recommended: 0, chosen: -1, answer: "", infoRequest: "", note: "", state: "open", optionIds: [1, 2], parent: 0, parentOption: 0, locked: false };

afterEach(() => {
  cleanup();
  mutate.mockClear();
});

describe("Decide", () => {
  it("own answer sends answer and note", () => {
    render(<Decide decision={decision} />);
    fireEvent.change(screen.getByLabelText("Note for decision 7"), { target: { value: "line one\nline two" } });
    fireEvent.change(screen.getByLabelText("Other answer for decision 7"), { target: { value: "Per tenant" } });
    fireEvent.click(screen.getByRole("button", { name: "Answer" }));
    expect(mutate).toHaveBeenCalledWith({ id: 7, answer: "Per tenant", note: "line one\nline two" });
  });

  it("ask for more info sends ask", () => {
    render(<Decide decision={decision} />);
    fireEvent.click(screen.getByRole("button", { name: "Ask for more info" }));
    fireEvent.change(screen.getByLabelText("What do you need to know?"), { target: { value: "Which pool?" } });
    fireEvent.click(screen.getByRole("button", { name: "Send" }));
    expect(mutate).toHaveBeenCalledWith({ id: 7, ask: "Which pool?" });
  });

  it("the expanded editor writes the note back", () => {
    render(<Decide decision={decision} />);
    fireEvent.click(screen.getByRole("button", { name: "Expand" }));
    fireEvent.change(screen.getByLabelText("Note editor"), { target: { value: "long note" } });
    fireEvent.click(screen.getByRole("button", { name: "Done" }));
    expect((screen.getByLabelText("Note for decision 7") as HTMLTextAreaElement).value).toBe("long note");
  });

  it("an open decision with an info request shows the badge", () => {
    render(<Decide decision={{ ...decision, infoRequest: "Which pool?" }} />);
    expect(screen.getByText("More info asked")).toBeTruthy();
  });
});
