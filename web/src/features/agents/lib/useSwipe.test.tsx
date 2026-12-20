import { fireEvent, render } from "@testing-library/react";
import { useRef } from "react";
import { describe, expect, it, vi } from "vitest";
import { useSwipe } from "./useSwipe";

function Pane({ onPrev, onNext, enabled = true }: { onPrev: () => void; onNext: () => void; enabled?: boolean }) {
  const ref = useRef<HTMLDivElement>(null);
  useSwipe(ref, { enabled, onPrev, onNext });
  return (
    <div ref={ref} data-testid="pane">
      <p data-testid="text">text</p>
      <div data-testid="scroller" style={{ overflowX: "auto" }}>
        <span data-testid="wide">wide</span>
      </div>
    </div>
  );
}

function swipe(target: Element, dx: number, dy = 0) {
  fireEvent.touchStart(target, { touches: [{ clientX: 200, clientY: 300 }] });
  fireEvent.touchEnd(target, { changedTouches: [{ clientX: 200 + dx, clientY: 300 + dy }] });
}

describe("useSwipe", () => {
  it("goes to the next on a left swipe and the previous on a right one, but not from inside a sideways scroller", () => {
    const onPrev = vi.fn();
    const onNext = vi.fn();
    const { getByTestId } = render(<Pane onPrev={onPrev} onNext={onNext} />);
    Object.defineProperty(getByTestId("scroller"), "scrollWidth", { value: 900 });
    Object.defineProperty(getByTestId("scroller"), "clientWidth", { value: 300 });

    swipe(getByTestId("text"), -120);
    expect(onNext).toHaveBeenCalledTimes(1);
    swipe(getByTestId("text"), 120);
    expect(onPrev).toHaveBeenCalledTimes(1);

    swipe(getByTestId("text"), -120, 100);
    swipe(getByTestId("text"), -40);
    swipe(getByTestId("wide"), -120);
    expect(onNext).toHaveBeenCalledTimes(1);
    expect(onPrev).toHaveBeenCalledTimes(1);
  });
});
