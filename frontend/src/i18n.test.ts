import { describe, expect, it } from "vitest";
import { translator } from "./i18n";

describe("localization", () => {
  it("provides Russian and English connection labels", () => {
    expect(translator("ru")("connect")).toBe("Подключить");
    expect(translator("en")("connect")).toBe("Connect");
  });

  it("has matching keys for both languages", () => {
    const keys = ["overview", "profiles", "subscriptions", "settings", "diagnostics", "bypassRussianServices", "bypassRussianServicesHint"] as const;
    for (const key of keys) {
      expect(translator("ru")(key)).not.toBe(key);
      expect(translator("en")(key)).not.toBe(key);
    }
  });
});
