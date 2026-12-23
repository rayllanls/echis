import { t } from "@/i18n";
// Channel field table and helpers that parse the config values.
//
// It is apart from the page because it is **data** and not view: it describes which fields each
// channel has, which control each one uses, and the conversion between form text and config value
// (JSON) in both directions. With its own file, a new channel only changes this and not the page.
// Display name and description of each channel type. They are in the frontend because they are only
// text the backend need not know.
export const KIND_LABEL: Record<string, string> = {
  dingtalk: t("DingTalk", "DingTalk"),
  feishu: t("Feishu", "Feishu"),
  wecom: t("WeCom", "WeCom"),
  webhook: t("Generic Webhook", "Webhook genérico"),
  telegram: "Telegram",
  email: t("Email", "E-mail"),
};

// Definition of the config fields of each channel.
//
// The field table is kept in the frontend on purpose instead of a schema sent by the backend: the
// backend only does Validate (required/format) while the UI needs layout and control types, which are
// different concerns. The only coupling is secret_keys: the backend says which fields are password
// boxes, because only the channel implementation knows which values are credentials (the whole Webhook
// of WeCom is one, while DingTalk only has a secret). A missing entry here leaves the form blank but
// never fails silently (hasFields below warns about it).
export type FieldKind = "text" | "password" | "number" | "select" | "textarea" | "switch" | "kv" | "list";
export interface FieldDef {
  key: string;
  label: string;
  kind: FieldKind;
  placeholder?: string;
  help?: string;
  options?: { value: string; label: string }[];
}
export const CHANNEL_FIELDS: Record<string, FieldDef[]> = {
  dingtalk: [
    {
      key: "webhook",
      label: t("Webhook address", "Endereço do webhook"),
      kind: "text",
      placeholder: "https://oapi.dingtalk.com/robot/send?access_token=...",
    },
    {
      key: "secret",
      label: t("Signing secret", "Secret de assinatura"),
      kind: "password",
      help: t("Fill in if the robot uses \"signature\"; leave empty for \"custom keywords\" or no security setting", "Preencha se o bot usa \"assinatura\"; deixe vazio para \"palavra-chave\" ou sem segurança"),
    },
  ],
  feishu: [
    {
      key: "webhook",
      label: t("Webhook address", "Endereço do webhook"),
      kind: "text",
      placeholder: "https://open.feishu.cn/open-apis/bot/v2/hook/...",
    },
    { key: "secret", label: t("Signature verification secret", "Secret de verificação de assinatura"), kind: "password", help: t("Fill in if \"signature verification\" is enabled on the robot, otherwise leave empty", "Preencha se o bot tem \"verificação de assinatura\", senão deixe vazio") },
  ],
  wecom: [
    {
      key: "webhook",
      label: t("Webhook address", "Endereço do webhook"),
      kind: "text",
      placeholder: "https://qyapi.weixin.qq.com/cgi-bin/webhook/send?key=...",
    },
  ],
  webhook: [
    { key: "url", label: t("Target URL", "URL de destino"), kind: "text", placeholder: "https://your-endpoint.example.com/hook" },
    {
      key: "method",
      label: t("Request method", "Método da request"),
      kind: "select",
      options: [
        { value: "POST", label: t("POST (with body)", "POST (com body)") },
        { value: "PUT", label: t("PUT (with body)", "PUT (com body)") },
        { value: "PATCH", label: t("PATCH (with body)", "PATCH (com body)") },
        { value: "GET", label: t("GET (no body)", "GET (sem body)") },
      ],
    },
    { key: "headers", label: t("Custom headers", "Headers personalizados"), kind: "kv", help: t("One KEY=VALUE per line, e.g. Authorization=Bearer xxx", "Um KEY=VALUE por linha, ex.: Authorization=Bearer xxx") },
    {
      key: "body_template",
      label: t("Body template", "Template do body"),
      kind: "textarea",
      help:
        t("Empty uses the default template. Variables: {{.Title}} {{.Batch}} {{.Count}} {{.HomeURL}} {{.SentAt}}, ", "Vazio usa o template padrão. Variáveis: {{.Title}} {{.Batch}} {{.Count}} {{.HomeURL}} {{.SentAt}}, ") +
        t("and, inside range .Items, .Name/.VulnClass/.Severity/.Summary/.Assets/.DetailURL/.StatusLabel. ", "e, dentro de range .Items, .Name/.VulnClass/.Severity/.Summary/.Assets/.DetailURL/.StatusLabel. ") +
        t("Insert strings with {{json .Xxx}} instead of {{.Xxx}}, or quotes in a title will break the JSON.", "Insira strings com {{json .Xxx}} e não {{.Xxx}}, senão aspas no título quebram o JSON."),
    },
  ],
  telegram: [
    { key: "bot_token", label: "Bot Token", kind: "password", placeholder: "123456:ABC-DEF..." },
    { key: "chat_id", label: "Chat ID", kind: "text", placeholder: "-1001234567890" },
    {
      key: "base_url",
      label: t("API address", "Endereço da API"),
      kind: "text",
      placeholder: "https://api.telegram.org",
      help: t("Empty uses the official address; set it for a self-hosted Bot API reverse proxy", "Vazio usa o endereço oficial; preencha se usar proxy reverso próprio da Bot API"),
    },
  ],
  email: [
    { key: "host", label: t("SMTP server", "Servidor SMTP"), kind: "text", placeholder: "smtp.example.com" },
    {
      key: "port",
      label: t("Port", "Porta"),
      kind: "number",
      placeholder: "587",
      help: t("587 uses STARTTLS; for 465 turn on \"Implicit TLS\"", "587 usa STARTTLS; para 465 ative \"TLS implícito\""),
    },
    { key: "username", label: t("Account", "Conta"), kind: "text" },
    { key: "password", label: t("Password / app password", "Senha / senha de app"), kind: "password" },
    { key: "from", label: t("Sender", "Remetente"), kind: "text", placeholder: "echis@example.com" },
    { key: "to", label: t("Recipients", "Destinatários"), kind: "list", help: t("Separate multiple addresses with commas", "Separe vários endereços por vírgula") },
    { key: "tls", label: t("Implicit TLS", "TLS implícito"), kind: "switch", help: t("On for port 465; off for 587 (STARTTLS is automatic)", "Ligado na porta 465; desligado na 587 (STARTTLS automático)") },
  ],
};

export const SEVERITY_OPTIONS = [
  { value: "", label: t("Any", "Todas") },
  { value: "low", label: t("Low and above", "Low ou acima") },
  { value: "medium", label: t("Medium and above", "Medium ou acima") },
  { value: "high", label: t("High and above", "High ou acima") },
  { value: "critical", label: t("Critical only", "Só Critical") },
];

export type ChannelForm = {
  name: string;
  kind: string;
  mode: "realtime" | "digest";
  enabled: boolean;
  ratePerMin: string;
  config: Record<string, unknown>;
  minSeverity: string;
  includeText: string;
  excludeText: string;
  taskIDsText: string;
  assetIDsText: string;
  onStatusChange: boolean;
};

export const emptyForm = (kind: string): ChannelForm => ({
  name: "",
  kind,
  mode: "realtime",
  enabled: true,
  ratePerMin: "",
  config: {},
  minSeverity: "",
  includeText: "",
  excludeText: "",
  taskIDsText: "",
  assetIDsText: "",
  onStatusChange: false,
});

// parseKV parses a text area with one KEY=VALUE per line.
export function parseKV(text: string): Record<string, string> {
  const out: Record<string, string> = {};
  for (const line of text.split("\n")) {
    const t = line.trim();
    if (!t) continue;
    const i = t.indexOf("=");
    if (i > 0) out[t.slice(0, i).trim()] = t.slice(i + 1).trim();
  }
  return out;
}
// parseIDs parses a list of ids separated by commas/whitespace.
export function parseIDs(text: string): number[] {
  return text
    .split(/[\s,\uff0c]+/)
    .map((s) => s.trim())
    .filter(Boolean)
    .map((s) => Number(s))
    .filter((n) => Number.isFinite(n) && n > 0);
}
// parseKeywords parses a list of keywords separated by lines/commas (finding type names may contain
// spaces, so only those two split).
export function parseKeywords(text: string): string[] {
  return text
    .split(/[\n,\uff0c]+/)
    .map((s) => s.trim())
    .filter(Boolean);
}
