// @vitest-environment jsdom
import { render, screen } from "@testing-library/react";
import { beforeEach, describe, expect, it } from "vitest";
import { resetPrefsCache, setPrefs } from "@/theme/prefs";
import { Progress } from "./Feedback";

describe("Progress", () => {
  beforeEach(() => {
    localStorage.clear();
    resetPrefsCache();
  });

  it("is the static text Working... in e-paper, with no indicator", () => {
    setPrefs({ contrast: "epaper" });
    render(<Progress label="Loading the list" />);
    expect(screen.getByRole("status", { name: "Loading the list" }).textContent).toBe("Working...");
    expect(screen.queryByRole("progressbar")).toBeNull();
  });
});
