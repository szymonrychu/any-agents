// @vitest-environment jsdom
import { fireEvent, render, screen } from "@testing-library/react";
import { useState } from "react";
import type { ReactNode } from "react";
import { describe, expect, it, vi } from "vitest";
import { ConsoleProvider } from "@/api/provider";
import { MockBackend } from "@/api/mock/backend";
import { ToolSuggestions } from "./cards";
import { UsesTools } from "./skill";

vi.mock("@/ui", async (orig) => ({
  ...(await orig<Record<string, unknown>>()),
  Button: ({ children, onClick, "aria-label": label }: { children: string; onClick: () => void; "aria-label"?: string }) => (
    <button type="button" aria-label={label} onClick={onClick}>
      {children}
    </button>
  ),
}));
vi.mock("@/features/rag/Related", () => ({ Anchor: ({ to, children }: { to: string; children: ReactNode }) => <a href={to}>{children}</a> }));

const view = (node: ReactNode) => render(<ConsoleProvider backend={new MockBackend({ scenario: "calm", frozen: true, latency: 0 })}>{node}</ConsoleProvider>);

function Host({ initial }: { initial: string }) {
  const [body, setBody] = useState(initial);
  return (
    <>
      <output aria-label="body">{body}</output>
      <ToolSuggestions body={body} onChange={setBody} />
    </>
  );
}

describe("tools in skills", () => {
  it("typing [[tool:ses offers session_search and picking it completes the reference", async () => {
    view(<Host initial="Then call [[tool:ses" />);
    fireEvent.click(await screen.findByRole("button", { name: "any-agents/session_search" }));
    expect(screen.getByLabelText("body").textContent).toBe("Then call [[tool:any-agents/session_search]]");
    expect(screen.queryByRole("button", { name: "any-agents/session_old" })).toBeNull();
  });

  it("Uses tools lists each referenced tool and marks a gone one", async () => {
    view(<UsesTools name="triage-alert" />);
    expect(await screen.findByText("any-agents/session_old")).toBeTruthy();
    expect(screen.getByText("gone")).toBeTruthy();
  });
});
