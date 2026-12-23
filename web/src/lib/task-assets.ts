import { t } from "@/i18n";
import type { NewAssetType } from "@/lib/types";

const ASSET_TYPE_LABELS: Record<NewAssetType, string> = {
  app: t("Application", "Aplicação"),
  endpoint: t("Endpoint", "Endpoint"),
  ip: "IP",
  root_domain: t("Root domain", "Root domain"),
  service: t("Service", "Serviço"),
  subdomain: t("Subdomain", "Subdomínio"),
};

const TASK_ASSET_SOURCE_LABELS: Record<string, string> = {
  agent: t("Found by Agent", "Achado pelo Agent"),
  anchor: t("Blackboard anchor", "Âncora do blackboard"),
  api: t("Asset API", "API de ativos"),
  company: t("Company link", "Vínculo da empresa"),
  legacy: t("Historical link", "Vínculo histórico"),
  manual: t("Added manually", "Adicionado manualmente"),
  system: t("System link", "Vínculo do sistema"),
  task: t("Task setup", "Criação da tarefa"),
};

export function taskAssetTypeLabel(type: NewAssetType): string {
  return ASSET_TYPE_LABELS[type];
}

export function taskAssetSourceLabel(source: string): string {
  return TASK_ASSET_SOURCE_LABELS[source] ?? source;
}
