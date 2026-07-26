import { describe, expect, it } from "vitest";
import { formatLatency } from "./latency";

describe("latency formatting", () => {
  it("preserves useful precision for fast servers", () => {
    expect(formatLatency({ profileId: "fast", ms: 1.75, status: "ok" })).toBe("1.8 ms");
    expect(formatLatency({ profileId: "local", ms: 0.4, status: "ok" })).toBe("<1 ms");
  });

  it("never renders a missing value as undefined", () => {
    expect(formatLatency({ profileId: "missing", status: "ok" })).toBe("—");
    expect(formatLatency({ profileId: "pending", status: "pending" })).toBe("…");
  });
});
