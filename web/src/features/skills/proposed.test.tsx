// @vitest-environment jsdom
import { render, screen } from "@testing-library/react";
import type { ReactNode } from "react";
import { describe, expect, it, vi } from "vitest";
import { ConsoleProvider } from "@/api/provider";
import { MockBackend } from "@/api/mock/backend";
import { BrokenToolRefs, Proposed } from "./proposed";

vi.mock("@/features/rag/Related", () => ({ Anchor: ({ to, children }: { to: string; children: ReactNode }) => <a href={to}>{children}</a> }));

const view = (node: ReactNode) =>
  render(
    <ConsoleProvider backend={new MockBackend({ scenario: "calm", frozen: true, latency: 0 })}>
      {node}
    </ConsoleProvider>,
  );

describe("proposed and broken", () => {
  it("lists a skill whose draft an agent changed, with the author and its changes view", async () => {
    view(<Proposed />);
    const link = await screen.findByRole("link", { name: "Review changes" });
    expect(link.getAttribute("href")).toBe("/skills/bump-chart/changes");
    expect(screen.getByText("bump-chart")).toBeTruthy();
    expect(screen.getByText(/dreamer/)).toBeTruthy();
  });

  it("lists a skill that references a gone tool with the tool name", async () => {
    view(<BrokenToolRefs />);
    expect(await screen.findByText("triage-alert")).toBeTruthy();
    expect(screen.getByText(/any-agents\/session_old/)).toBeTruthy();
  });
});
