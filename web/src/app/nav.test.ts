import { describe, expect, it } from "vitest";
import { BAR_DESTINATIONS, DESTINATIONS, destinationFor } from "./nav";

describe("destinations", () => {
  it("has the 10 entries in the owner's order and 4 in the bar", () => {
    expect(DESTINATIONS.map((d) => d.label)).toEqual([
      "Dashboard", "Agents", "Queue", "Webhooks", "Schedules", "RAG", "Skills", "Plugins", "Specifications", "Settings",
    ]);
    expect(BAR_DESTINATIONS.map((d) => d.label)).toEqual(["Dashboard", "Agents", "Queue", "Webhooks"]);
  });

  it("maps paths to entries", () => {
    expect(destinationFor("/")?.id).toBe("dashboard");
    expect(destinationFor("/agents/abc/review")?.id).toBe("agents");
    expect(destinationFor("/settings/appearance")?.id).toBe("settings");
    expect(destinationFor("/nowhere")).toBeNull();
  });
});
