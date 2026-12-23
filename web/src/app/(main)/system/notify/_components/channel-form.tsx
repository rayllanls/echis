"use client";

import { t } from "@/i18n";
import { CheckIcon } from "lucide-react";

import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
import { Switch } from "@/components/ui/switch";
import { Textarea } from "@/components/ui/textarea";
import type { NotificationFilter } from "@/lib/types";

// asText / inputType are value helpers local to this file (tied to rendering the controls), so they
// are not in channel-fields.
import { type FieldDef, type FieldKind, SEVERITY_OPTIONS } from "./channel-fields";

// asText renders any config value as a string an input can use.
// config comes from JSON, so a value may be string / number / boolean / array / null; here it only has
// to fit in a text box, and buildConfig takes care of the serialization.
function asText(v: unknown): string {
  if (typeof v === "string") return v;
  if (v === null || v === undefined) return "";
  return String(v);
}

// inputType maps the field type to the type attribute of the input.
function inputType(kind: FieldKind): "text" | "password" | "number" {
  if (kind === "password") return "password";
  if (kind === "number") return "number";
  return "text";
}

// ConfigField renders the control of a field definition.
//
// The only subtle part is masked fields: the box **does not show** the mask itself, only an "already
// saved" line. The screen then has a single rule: text in the box was typed by the user, and an empty
// box is an empty value. With "__masked__:…abc123" in the box, users would take it for a placeholder
// to delete and clear the credential by mistake.
export function ConfigField({
  def,
  value,
  isSecret,
  onChange,
}: {
  def: FieldDef;
  value: unknown;
  isSecret: boolean;
  onChange: (v: unknown) => void;
}) {
  const id = `n-cfg-${def.key}`;
  const raw = asText(value);
  // The mask echoed by the backend looks like "__masked__:…abc123", ending with a recognizable piece
  // of the original value.
  const masked = isSecret && raw.startsWith("__masked__");
  const maskedTail = masked ? (raw.split("…")[1] ?? "") : "";

  if (def.kind === "switch") {
    return (
      <div className="flex items-center gap-2 text-sm">
        <Switch checked={value === true} onCheckedChange={onChange} aria-label={def.label} />
        {def.label}
        {def.help && <span className="text-muted-foreground">{t(" (", " (")}{def.help}{t(")", ")")}</span>}
      </div>
    );
  }

  if (def.kind === "select") {
    return (
      <div className="grid gap-2">
        <Label>{def.label}</Label>
        <Select value={raw || def.options?.[0]?.value} onValueChange={onChange}>
          <SelectTrigger>
            <SelectValue />
          </SelectTrigger>
          <SelectContent>
            {(def.options ?? []).map((o) => (
              <SelectItem key={o.value} value={o.value}>
                {o.label}
              </SelectItem>
            ))}
          </SelectContent>
        </Select>
      </div>
    );
  }

  // The control is chosen by field type. It is a chain of ifs and not a nested ternary because there
  // are four kinds, and three levels of ternary already force the reader to count parentheses.
  function control() {
    if (def.kind === "textarea" || def.kind === "kv") {
      return (
        <Textarea
          id={id}
          className="font-mono"
          placeholder={def.placeholder}
          value={masked ? "" : raw}
          onChange={(e) => onChange(e.target.value)}
        />
      );
    }
    if (def.kind === "list") {
      return (
        <Input
          id={id}
          value={Array.isArray(value) ? (value as string[]).join(", ") : raw}
          onChange={(e) => onChange(e.target.value)}
          placeholder={def.placeholder}
        />
      );
    }
    return (
      <Input
        id={id}
        className={def.kind === "text" ? "font-mono" : ""}
        type={inputType(def.kind)}
        placeholder={def.placeholder}
        value={masked ? "" : raw}
        onChange={(e) => onChange(e.target.value)}
      />
    );
  }

  const hint = masked ? (
    <p className="text-muted-foreground flex items-center gap-1 text-xs">
      <CheckIcon className="size-3" />
      {t("Saved", "Salvo")}{maskedTail ? t(` (ending ${maskedTail})`, ` (final ${maskedTail})`) : ""}{t(" · type a new value to replace, or clear to remove", " · digite um novo valor para substituir, ou apague para remover")}
    </p>
  ) : (
    def.help && <p className="text-muted-foreground text-xs">{def.help}</p>
  );

  return (
    <div className="grid gap-2">
      <Label htmlFor={id}>{def.label}</Label>
      {control()}
      {hint}
    </div>
  );
}

// FilterSummary sums up the filter in one line, so the card shows what the channel sends without being
// opened.
export function FilterSummary({ filter }: { filter: NotificationFilter }) {
  const parts: string[] = [];
  if (filter.min_severity) {
    parts.push(SEVERITY_OPTIONS.find((o) => o.value === filter.min_severity)?.label ?? filter.min_severity);
  }
  if (filter.vulnclass_include?.length) parts.push(t(`Types: ${filter.vulnclass_include.length} terms`, `Tipos: ${filter.vulnclass_include.length} termos`));
  if (filter.vulnclass_exclude?.length) parts.push(t(`Exclude ${filter.vulnclass_exclude.length} terms`, `Excluir ${filter.vulnclass_exclude.length} termos`));
  if (filter.task_ids?.length) parts.push(t(`${filter.task_ids.length} tasks`, `${filter.task_ids.length} tarefas`));
  if (filter.asset_ids?.length) parts.push(t(`${filter.asset_ids.length} assets`, `${filter.asset_ids.length} ativos`));
  if (filter.on_status_change) parts.push(t("Includes status changes", "Inclui mudanças de status"));
  if (parts.length === 0) {
    return <p className="text-muted-foreground text-sm">{t("All findings", "Todos os findings")}</p>;
  }
  return <p className="text-muted-foreground text-sm">{parts.join(" · ")}</p>;
}
