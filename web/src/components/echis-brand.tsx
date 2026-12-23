import { t } from "@/i18n";
import { cn } from "@/lib/utils";

/** Nome "ECHiS" em vetor; as letras seguem a cor do texto e o topo do "i" fica vermelho. */
export function EchisWordmark({ className }: { className?: string }) {
  return (
    <svg viewBox="40 50 1548 309" role="img" aria-label="Echis" className={className}>
      <g fill="currentColor"><path d="M70 52H366L326 120H118V171H302L249 236H118V290H335L347 357H70L43 330V79Z"/><path d="M470 52H704L696 120H495Q457 120 457 158V252Q457 290 495 290H680L696 357H470Q382 357 382 270V140Q382 52 470 52Z"/><path d="M745 52H821V163H1003V52H1080V357H1003V236H821V357H745Z"/><path d="M1134 180 1210 150V357H1134Z"/><path d="M1350 52H1580L1551 120H1365Q1330 120 1330 146T1365 171H1495Q1585 175 1585 264T1495 357H1268V290H1485Q1510 290 1510 263T1485 236H1350Q1257 236 1257 145T1350 52Z"/></g>
      <path fill="#F01418" d="M1134 52H1210V135L1134 163Z"/>
    </svg>
  );
}

/** Cobra detalhada. No tema claro vai sobre um disco preto, porque a arte é branca. */
export function EchisCobra({ size, className }: { size: number; className?: string }) {
  return (
    <span
      className={cn("inline-flex shrink-0 items-center justify-center rounded-full bg-[#0A0A0B] dark:bg-transparent", className)}
      style={{ width: size, height: size }}
    >
      {/* eslint-disable-next-line @next/next/no-img-element */}
      <img src="/echis-cobra.webp" alt="" className="size-[82%] dark:size-full" />
    </span>
  );
}

/** Licença com link para o código-fonte, onde ficam os créditos (AGPL-3.0, seção 13). */
export function EchisLicense() {
  return (
    <a
      href="https://github.com/rayllanls/echis"
      target="_blank"
      rel="noreferrer"
      className="text-muted-foreground text-xs underline-offset-4 hover:underline"
    >
      {t("Echis · AGPL-3.0 License", "Echis · Licença AGPL-3.0")}
    </a>
  );
}
