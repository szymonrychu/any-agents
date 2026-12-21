// @vitest-environment jsdom
import { cleanup, fireEvent, render, screen } from "@testing-library/react";
import type { ReactNode } from "react";
import { afterEach, describe, expect, it, vi } from "vitest";
import type { SpecSubscription } from "@/api";
import { Subscriptions } from "./subscriptions";

const end = vi.fn();
const sub: SpecSubscription = { id: 4, spec: "queue-limits", agent: "kagent/dev", session: "s-9", level: 2, state: "failed", lastDeliveredAt: "", lastError: "any-agents answered 400: bad group" };

vi.mock("@/api", () => ({
  useCan: () => true,
  useSpecSubscriptions: () => ({ data: [sub] }),
  useEndSpecSubscription: () => ({ mutate: end, isPending: false }),
}));
vi.mock("@/app/LoadProblem", () => ({ QueryGate: ({ query, children }: { query: { data: unknown }; children: (d: unknown) => ReactNode }) => <>{children(query.data)}</> }));
vi.mock("@/ui", () => ({
  Button: ({ children, onClick }: { children: ReactNode; onClick?: () => void }) => (
    <button type="button" onClick={onClick}>
      {children}
    </button>
  ),
  Isolate: ({ children }: { children: ReactNode }) => <bdi>{children}</bdi>,
  useSnackbar: () => ({ show: vi.fn() }),
}));

afterEach(cleanup);

describe("Subscriptions", () => {
  it("shows a failed subscription with its error and ends one", () => {
    render(<Subscriptions name="queue-limits" />);
    expect(screen.getByText(/failed/)).toBeTruthy();
    expect(screen.getByText(/any-agents answered 400: bad group/)).toBeTruthy();
    fireEvent.click(screen.getByRole("button", { name: "End" }));
    expect(end.mock.calls[0]![0]).toBe(4);
  });
});
