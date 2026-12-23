import { t } from "@/i18n";
// Centralised status → color/label semantics, reused across the whole app.
// Spec §8.3: intent / coverage / task / severity each have a consistent color set.

export type Tone = "neutral" | "blue" | "green" | "amber" | "red" | "rose" | "violet" | "slate";

export const toneClasses: Record<Tone, string> = {
  neutral: "bg-muted text-muted-foreground border-transparent",
  blue: "bg-blue-500/15 text-blue-600 dark:text-blue-400 border-blue-500/20",
  green: "bg-emerald-500/15 text-emerald-600 dark:text-emerald-400 border-emerald-500/20",
  amber: "bg-amber-500/15 text-amber-600 dark:text-amber-400 border-amber-500/20",
  red: "bg-red-500/15 text-red-600 dark:text-red-400 border-red-500/20",
  // rose is for "Critical": solid and strong, clearly above the soft red outline of "High".
  rose: "bg-rose-600 text-white border-rose-600 dark:bg-rose-600 dark:text-white",
  violet: "bg-violet-500/15 text-violet-600 dark:text-violet-400 border-violet-500/20",
  slate: "bg-slate-500/15 text-slate-600 dark:text-slate-400 border-slate-500/20",
};

export const toneDot: Record<Tone, string> = {
  neutral: "bg-muted-foreground",
  blue: "bg-blue-500",
  green: "bg-emerald-500",
  amber: "bg-amber-500",
  red: "bg-red-500",
  rose: "bg-white",
  violet: "bg-violet-500",
  slate: "bg-slate-500",
};

interface StatusMeta {
  label: string;
  tone: Tone;
}

const intent: Record<string, StatusMeta> = {
  open: { label: t("Open", "Na fila"), tone: "slate" },
  running: { label: t("Running", "Em execução"), tone: "blue" },
  paused: { label: t("Paused", "Pausado"), tone: "amber" },
  done: { label: t("Done", "Concluído"), tone: "green" },
  // blocked = retries ran out on a model/API/network failure; the intent was hardly explored (the
  // target did not block it).
  blocked: { label: t("Error", "Erro na execução"), tone: "red" },
  // exhausted = cut off when the step/time budget ran out, with partial results written back (the
  // direction is not used up).
  exhausted: { label: t("Budget exhausted", "Budget esgotado"), tone: "violet" },
  // stopped = old soft-delete state (kept for historical data).
  stopped: { label: t("Stopped", "Parado"), tone: "slate" },
  // deleted = the user soft-deleted the intent (node and lineage are kept; the reason is in
  // delete_reason).
  deleted: { label: t("Deleted", "Excluído"), tone: "slate" },
};

const task: Record<string, StatusMeta> = {
  created: { label: t("Created", "Criado"), tone: "slate" },
  queued: { label: t("Queued", "Na fila"), tone: "amber" },
  running: { label: t("Running", "Em execução"), tone: "blue" },
  paused: { label: t("Paused", "Pausado"), tone: "amber" },
  done: { label: t("Done", "Concluído"), tone: "green" },
  failed: { label: t("Failed", "Falhou"), tone: "red" },
  timeout: { label: t("Timed out", "Timeout"), tone: "amber" },
};

const severity: Record<string, StatusMeta> = {
  critical: { label: t("Critical", "Crítico"), tone: "rose" },
  high: { label: t("High", "Alto"), tone: "red" },
  medium: { label: t("Medium", "Médio"), tone: "amber" },
  low: { label: t("Low", "Baixo"), tone: "slate" },
};

const finding: Record<string, StatusMeta> = {
  pending: { label: t("Pending", "Pendente"), tone: "amber" },
  in_progress: { label: t("In progress", "Em tratamento"), tone: "blue" },
  confirmed: { label: t("Confirmed", "Confirmado"), tone: "red" },
  resolved: { label: t("Handled", "Tratado"), tone: "green" },
  fixed: { label: t("Fixed", "Corrigido"), tone: "green" },
  false_positive: { label: t("False positive", "Falso positivo"), tone: "slate" },
  ignored: { label: t("Ignored", "Ignorado"), tone: "neutral" },
  duplicate: { label: t("Duplicate", "Duplicado"), tone: "neutral" },
  risk_accepted: { label: t("Risk accepted", "Risco aceito"), tone: "violet" },
};

const engine: Record<string, StatusMeta> = {
  exploring: { label: t("Exploring", "Explorando"), tone: "blue" },
  paused: { label: t("Paused", "Pausado"), tone: "amber" },
  stalled: { label: t("Stalled", "Parado"), tone: "red" },
  idle: { label: t("Idle", "Ocioso"), tone: "neutral" },
};

const goal: Record<string, StatusMeta> = {
  open: { label: t("In progress", "Em andamento"), tone: "blue" },
  met: { label: t("Achieved", "Atingido"), tone: "green" },
  abandoned: { label: t("Abandoned", "Abandonado"), tone: "slate" },
};

const audit: Record<string, StatusMeta> = {
  allow: { label: t("Allow", "Permitir"), tone: "green" },
  block: { label: t("Block", "Bloquear"), tone: "red" },
};

const node: Record<string, StatusMeta> = {
  observed: { label: t("Observe", "Observar"), tone: "slate" },
  confirmed: { label: t("Confirm", "Confirmar"), tone: "green" },
  tombstoned: { label: t("Discarded", "Descartado"), tone: "neutral" },
};

// Delivery state of a notification. sending is blue and not amber: nothing is wrong, it was "claimed
// and is being sent", which must be told apart from the waiting of pending.
const delivery: Record<string, StatusMeta> = {
  pending: { label: t("Waiting to send", "Aguardando envio"), tone: "amber" },
  sending: { label: t("Sending", "Enviando"), tone: "blue" },
  sent: { label: t("Delivered", "Entregue"), tone: "green" },
  failed: { label: t("Failed", "Falhou"), tone: "red" },
  skipped: { label: t("Skipped", "Ignorado"), tone: "neutral" },
};

const maps = {
  intent,
  task,
  severity,
  finding,
  engine,
  goal,
  audit,
  node,
  delivery,
} as const;

export type StatusDomain = keyof typeof maps;

export function statusMeta(domain: StatusDomain, key: string): StatusMeta {
  return maps[domain][key] ?? { label: key, tone: "neutral" };
}
