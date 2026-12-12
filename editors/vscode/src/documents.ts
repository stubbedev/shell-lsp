import served from "../../languages.json" with { type: "json" };

export const servedLanguages = served.languages;
export const languageIds: readonly string[] = servedLanguages.map((language) => language.languageId);
const schemes = ["file", "untitled"] as const;

export const documentSelector = languageIds.flatMap((language) => schemes.map((scheme) => ({ language, scheme })));
