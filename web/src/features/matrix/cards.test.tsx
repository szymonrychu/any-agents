// @vitest-environment jsdom
import { render } from "@testing-library/react";
import type { ReactNode } from "react";
import { describe, expect, it, vi } from "vitest";
import { ConsoleProvider } from "@/api/provider";
import { MockBackend } from "@/api/mock/backend";
import { chatSeed } from "@/api/mock/fixtures/area";
import { groupChats } from "./model";
import { ChatCard } from "./cards";

vi.mock("@/ui", async (orig) => ({
  ...(await orig<Record<string, unknown>>()),
  Card: ({ children }: { children: ReactNode }) => <div>{children}</div>,
  Button: ({ children }: { children: ReactNode }) => <button type="button">{children}</button>,
}));

describe("names written by strangers", () => {
  it("show as plain text: no link, no markup, no markdown, isolated direction", () => {
    const hostile = chatSeed(Date.now()).find((c) => c.roomId === "!inv2:example.com")!;
    const backend = new MockBackend({ scenario: "calm", frozen: true, latency: 0 });
    const { container } = render(
      <ConsoleProvider backend={backend}>
        <ChatCard chat={hostile} canAllow canBlock onSaid={() => {}} />
      </ConsoleProvider>,
    );
    const names = [...container.querySelectorAll("bdi.plain-name")];
    expect(names.length).toBeGreaterThanOrEqual(4);
    for (const n of names) {
      expect(n.getAttribute("dir")).toBe("auto");
      expect(n.children).toHaveLength(0);
    }
    expect(names.some((n) => n.textContent === hostile.names.title)).toBe(true);
    expect(container.querySelector("a, img, strong, b")).toBeNull();
  });
});

describe("chats", () => {
  it("the ones that wait come first, then the allowed, then the blocked", () => {
    const g = groupChats(chatSeed(Date.now()));
    expect(g.waiting.map((c) => c.roomId)).toEqual(["!inv2:example.com", "!inv1:example.com"]);
    expect(g.allowed.every((c) => c.access.allowed)).toBe(true);
    expect(g.blocked.map((c) => c.roomId)).toEqual(["!blocked1:example.com"]);
  });
});
