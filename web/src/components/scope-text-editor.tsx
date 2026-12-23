"use client";

import { t } from "@/i18n";
import * as React from "react";

import { Badge } from "@/components/ui/badge";
import { Field, FieldDescription, FieldError, FieldLabel } from "@/components/ui/field";
import { Textarea } from "@/components/ui/textarea";
import type { ParsedCompanyScopeText } from "@/lib/company-scope";
import type { CompanyScopeKind } from "@/lib/types";

const SCOPE_KIND_LABELS: Record<CompanyScopeKind, string> = {
  domain: t("Domain", "Domínio"),
  ip: "IP",
  cidr: "CIDR",
  icp: "ICP",
  keyword: t("Keyword", "Palavra-chave"),
};

export function ScopeTextEditor({
  id,
  value,
  onValueChange,
  parsed,
  label = t("Asset scope", "Escopo de ativos"),
  description = t("One per line; domains, IPs, CIDRs, ICP numbers and company keywords are detected automatically.", "Um por linha; domínios, IPs, CIDRs, ICP e palavras-chave de empresa são reconhecidos automaticamente."),
}: {
  id: string;
  value: string;
  onValueChange: (value: string) => void;
  parsed: ParsedCompanyScopeText;
  label?: string;
  description?: string;
}) {
  const counts = React.useMemo(() => {
    const result = new Map<CompanyScopeKind, number>();
    for (const rule of parsed.rules) result.set(rule.kind, (result.get(rule.kind) ?? 0) + 1);
    return result;
  }, [parsed.rules]);

  return (
    <Field data-invalid={parsed.errors.length > 0}>
      <FieldLabel htmlFor={id}>{label}</FieldLabel>
      <FieldDescription>{description}</FieldDescription>
      <Textarea
        id={id}
        rows={8}
        value={value}
        aria-invalid={parsed.errors.length > 0}
        placeholder={t("example.com\\n203.0.113.10\\n198.51.100.0/24\\nICP filing number\\ncompany name keyword", "example.com\\n203.0.113.10\\n198.51.100.0/24\\nnúmero de registro ICP\\npalavra-chave da empresa")}
        className="min-h-36 resize-y font-mono text-sm"
        onChange={(event) => onValueChange(event.target.value)}
      />
      {parsed.rules.length > 0 && (
        <div className="flex flex-wrap items-center gap-1.5 text-muted-foreground text-xs">
          <span>{t("Recognized ", "Reconhecidas ")}{parsed.rules.length}{t(" ", " ")}</span>
          {Object.entries(SCOPE_KIND_LABELS).map(([kind, kindLabel]) => {
            const count = counts.get(kind as CompanyScopeKind) ?? 0;
            return count > 0 ? (
              <Badge key={kind} variant="secondary" className="font-mono tabular-nums">
                {kindLabel} {count}
              </Badge>
            ) : null;
          })}
        </div>
      )}
      {parsed.errors.length > 0 && (
        <FieldError>
          {parsed.errors.slice(0, 5).map((item) => (
            <span key={`${item.line}-${item.error}`} className="block">
              {t("Page ", "Página ")}{item.line}{t(" lines: ", " linhas: ")}{item.error}
            </span>
          ))}
          {parsed.errors.length > 5 && <span className="block">{t("Another ", "Mais ")}{parsed.errors.length - 5}{t(" lines with errors", " linhas com erro")}</span>}
        </FieldError>
      )}
    </Field>
  );
}
