"use client";

import { type ReactNode, useEffect, useState } from "react";

import { lang } from "@/i18n";

// The static export is prerendered in English. Rendering only after mount avoids
// a hydration mismatch when the stored language is Portuguese.
export function LanguageGate({ children }: { children: ReactNode }) {
  const [mounted, setMounted] = useState(false);
  useEffect(() => {
    document.documentElement.lang = lang === "pt" ? "pt-BR" : "en";
    setMounted(true);
  }, []);
  return mounted ? children : null;
}
