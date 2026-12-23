"use client";

import { lang, setLang } from "@/i18n";
import { cn } from "@/lib/utils";

export function LanguageSwitcher({ className }: { className?: string }) {
  return (
    <div className={cn("flex items-center gap-1 text-xs", className)}>
      {(["en", "pt"] as const).map((code) => (
        <button
          key={code}
          type="button"
          aria-pressed={lang === code}
          onClick={() => lang !== code && setLang(code)}
          className={cn("rounded px-2 py-1 uppercase", lang === code ? "bg-muted font-semibold" : "opacity-60")}
        >
          {code}
        </button>
      ))}
    </div>
  );
}
