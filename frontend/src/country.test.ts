import { describe, expect, it } from "vitest";
import { profileCountryCode, profileDisplayName, profileFlag } from "./country";

describe("profile country flag", () => {
  it("keeps a flag supplied by a subscription", () => {
    expect(profileFlag({ name: "🇫🇷 Paris Reality", server: "45.155.54.157" })).toBe("🇫🇷");
    expect(profileCountryCode({ name: "🇫🇷 Paris Reality", server: "45.155.54.157" })).toBe("FR");
  });

  it("recognises a city and a country TLD locally", () => {
    expect(profileFlag({ name: "Frankfurt", server: "edge.example.net" })).toBe("🇩🇪");
    expect(profileFlag({ name: "Primary", server: "edge.example.nl" })).toBe("🇳🇱");
  });

  it("uses a neutral globe when the country is unknown", () => {
    expect(profileFlag({ name: "Main", server: "192.0.2.1" })).toBe("🌐");
  });

  it("removes a duplicated leading flag from the visible name", () => {
    expect(profileDisplayName("🇫🇷 Paris Reality")).toBe("Paris Reality");
  });
});
