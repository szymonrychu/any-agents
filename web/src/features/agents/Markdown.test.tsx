import { render, screen } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";
import { SnackbarProvider } from "@/ui";
import { enterSends } from "./Composer";
import { Markdown } from "./Markdown";

// jsdom cannot upgrade the m3e icon button of a code block; a plain button stands in for it.
vi.mock("@/ui", async (orig) => ({
  ...(await orig<Record<string, unknown>>()),
  IconButton: ({ label, onClick }: { label: string; onClick?: () => void }) => <button type="button" aria-label={label} onClick={onClick} />,
}));

const view = (text: string) =>
  render(
    <SnackbarProvider>
      <Markdown text={text} />
    </SnackbarProvider>,
  );

describe("Markdown", () => {
  it("opens links in a new tab without leaking the opener", () => {
    view("See [the docs](https://example.com/a)");
    const a = screen.getByRole("link", { name: "the docs" });
    expect(a.getAttribute("target")).toBe("_blank");
    expect(a.getAttribute("rel")).toContain("noopener");
    expect(a.getAttribute("rel")).toContain("noreferrer");
  });

  it("does not render raw html", () => {
    const { container } = view('<script>window.x=1</script><img src="x" onerror="window.x=2"> plain');
    expect(container.querySelector("script")).toBeNull();
    expect(container.querySelector("img")).toBeNull();
    expect(container.textContent).toContain("plain");
  });

  it("renders tables and code blocks that scroll inside themselves", () => {
    const { container } = view("| a | b |\n|---|---|\n| 1 | 2 |\n\n```sh\nls -la\n```");
    expect(container.querySelector("table")).not.toBeNull();
    expect(container.querySelector("pre")?.textContent).toContain("ls -la");
  });
});

describe("enterSends", () => {
  const key = (o: Partial<Parameters<typeof enterSends>[0]> = {}) => ({ key: "Enter", shiftKey: false, ctrlKey: false, metaKey: false, ...o });
  it("sends on a keyboard and makes a new line on touch", () => {
    expect(enterSends(key(), false)).toBe("send");
    expect(enterSends(key(), true)).toBe("newline");
  });
  it("lets modifiers do the other thing and ignores composition", () => {
    expect(enterSends(key({ shiftKey: true }), false)).toBe("newline");
    expect(enterSends(key({ ctrlKey: true }), true)).toBe("send");
    expect(enterSends(key({ isComposing: true }), false)).toBeNull();
    expect(enterSends({ ...key(), key: "a" }, false)).toBeNull();
  });
});
