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

// The server translates its own messages, reports and notifications, and reads
// the choice from this cookie.
if (typeof document !== "undefined") {
  // biome-ignore lint/suspicious/noDocumentCookie: same approach as the auth token
  document.cookie = `echis_lang=${lang}; path=/; max-age=31536000; SameSite=Lax`;
}

// For toLocaleString and the like.
export const dateLocale = lang === "pt" ? "pt-BR" : "en-US";

export function t(en: string, pt: string): string {
  return lang === "pt" ? pt : en;
}

export function setLang(next: Lang) {
  try {
    window.localStorage.setItem(STORAGE_KEY, next);
  } catch {
    return;
  }
  // biome-ignore lint/suspicious/noDocumentCookie: same approach as the auth token
  document.cookie = `echis_lang=${next}; path=/; max-age=31536000; SameSite=Lax`;
  window.location.reload();
}
