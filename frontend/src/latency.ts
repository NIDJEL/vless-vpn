import type { LatencyResult } from "./types";

export function formatLatency(result?: LatencyResult, idleLabel = "—"): string {
  if (!result) return idleLabel;
  if (result.status === "pending") return "…";
  if (result.status === "error") return "!";
  if (result.status !== "ok" || typeof result.ms !== "number" || !Number.isFinite(result.ms) || result.ms <= 0) {
    return idleLabel;
  }
  if (result.ms < 1) return "<1 ms";
  if (result.ms < 10) return `${result.ms.toFixed(1).replace(/\.0$/, "")} ms`;
  return `${Math.round(result.ms)} ms`;
}
