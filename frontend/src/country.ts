import type { ProfileSummary } from "./types";

const flagEmoji = /[\u{1F1E6}-\u{1F1FF}]{2}/u;

const countryHints: Array<[string, RegExp]> = [
  ["FR", /\b(france|french|paris|marseille|lyon)\b|франц|париж/u],
  ["DE", /\b(germany|german|deutschland|frankfurt|berlin|munich)\b|герман|франкфурт|берлин/u],
  ["NL", /\b(netherlands|dutch|amsterdam|rotterdam)\b|нидерланд|амстердам/u],
  ["FI", /\b(finland|finnish|helsinki)\b|финлянд|хельсинки/u],
  ["GB", /\b(united kingdom|great britain|britain|london|manchester|uk)\b|британ|лондон/u],
  ["US", /\b(united states|usa|new york|los angeles|chicago|miami|dallas|seattle)\b|сша|америк/u],
  ["CA", /\b(canada|canadian|toronto|montreal|vancouver)\b|канад/u],
  ["RU", /\b(russia|russian|moscow|saint petersburg)\b|росси|москв|петербург/u],
  ["PL", /\b(poland|polish|warsaw|krakow)\b|польш|варшав/u],
  ["SE", /\b(sweden|swedish|stockholm)\b|швец|стокгольм/u],
  ["CH", /\b(switzerland|swiss|zurich|geneva)\b|швейцар|цюрих/u],
  ["AT", /\b(austria|austrian|vienna)\b|австри|вен[ае]/u],
  ["CZ", /\b(czechia|czech republic|prague)\b|чехи|праг/u],
  ["ES", /\b(spain|spanish|madrid|barcelona)\b|испани|мадрид/u],
  ["IT", /\b(italy|italian|rome|milan)\b|итали|рим|милан/u],
  ["TR", /\b(turkey|turkiye|istanbul)\b|турци|стамбул/u],
  ["JP", /\b(japan|japanese|tokyo|osaka)\b|япони|токио/u],
  ["SG", /\b(singapore)\b|сингапур/u],
  ["HK", /\b(hong kong|hongkong)\b|гонконг/u],
  ["KR", /\b(south korea|korea|seoul)\b|коре|сеул/u],
  ["IN", /\b(india|indian|mumbai|delhi)\b|инди/u],
  ["AU", /\b(australia|australian|sydney|melbourne)\b|австрали/u],
  ["AE", /\b(united arab emirates|uae|dubai)\b|эмират|дубай/u],
];

const countryTlds: Record<string, string> = {
  fr: "FR", de: "DE", nl: "NL", fi: "FI", uk: "GB", us: "US", ca: "CA",
  ru: "RU", pl: "PL", se: "SE", ch: "CH", at: "AT", cz: "CZ", es: "ES",
  it: "IT", tr: "TR", jp: "JP", sg: "SG", hk: "HK", kr: "KR", in: "IN",
  au: "AU", ae: "AE",
};

function codeToFlag(code: string): string {
  return [...code.toUpperCase()]
    .map((character) => String.fromCodePoint(127397 + character.charCodeAt(0)))
    .join("");
}

export function profileFlag(profile: Pick<ProfileSummary, "name" | "server">): string {
  const code = profileCountryCode(profile);
  return code ? codeToFlag(code) : "🌐";
}

export function profileCountryCode(profile: Pick<ProfileSummary, "name" | "server">): string | undefined {
  const explicit = profile.name.match(flagEmoji)?.[0];
  if (explicit) {
    return [...explicit]
      .map((character) => String.fromCharCode((character.codePointAt(0) ?? 127397) - 127397))
      .join("");
  }

  const hintText = `${profile.name} ${profile.server}`.toLocaleLowerCase();
  const hint = countryHints.find(([, expression]) => expression.test(hintText));
  if (hint) return hint[0];

  const serverParts = profile.server.toLocaleLowerCase().replace(/\.$/, "").split(".");
  const tld = serverParts[serverParts.length - 1] ?? "";
  return countryTlds[tld];
}

export function profileDisplayName(name: string): string {
  return name.replace(flagEmoji, "").replace(/^[\s·•—–|:-]+|[\s·•—–|:-]+$/g, "").trim();
}
