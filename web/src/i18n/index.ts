export type Lang = "en" | "pt";

const STORAGE_KEY = "echis.lang";

function readLang(): Lang {
  try {
    return window.localStorage.getItem(STORAGE_KEY) === "pt" ? "pt" : "en";
  } catch {
    return "en";
  }
}

// English is the default. Switching reloads the page, so module-level labels
// are evaluated again in the chosen language.
export const lang: Lang = typeof window === "undefined" ? "en" : readLang();

export function t(en: string, pt: string): string {
  return lang === "pt" ? pt : en;
}

export function setLang(next: Lang) {
  try {
    window.localStorage.setItem(STORAGE_KEY, next);
  } catch {
    return;
  }
  window.location.reload();
}
