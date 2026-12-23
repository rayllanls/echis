import { t } from "@/i18n";
// 渠道字段表与配置值的解析工具。
//
// 与页面拆开是因为这一份是**数据**而不是视图：它描述每种渠道有哪些字段、
// 各自该用什么控件，以及表单文本到配置值（JSON）的双向转换。
// 单独放一个文件后，新增渠道只需要动这里，页面本身不必改。
// 渠道类型的展示名与简介。放在前端是因为它只影响文案，后端不需要知道。
export const KIND_LABEL: Record<string, string> = {
  dingtalk: t("DingTalk", "DingTalk"),
  feishu: t("Feishu", "Feishu"),
  wecom: t("WeCom", "WeCom"),
  webhook: t("Generic Webhook", "Webhook genérico"),
  telegram: "Telegram",
  email: t("Email", "E-mail"),
};

// 各渠道的配置字段定义。
//
// 这里刻意保留一份前端字段表，而不是让后端下发 schema：后端只负责
// Validate（必填/格式），UI 需要的是布局与控件类型，两者关注的不是同一件事。
// 唯一的耦合点是 secret_keys —— 哪些字段该渲染成密码框由后端给出，
// 因为只有渠道实现自己清楚哪些值算凭据（企业微信的整个 Webhook 就是凭据，
// 而钉钉的只是其中一个 secret）。新增渠道时这里少一个条目只会让表单变空白，
// 不会静默出错（下面的 hasFields 会提示）。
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

// parseKV 解析「每行 KEY=VALUE」的文本域。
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
// parseIDs 解析逗号/空白分隔的 id 列表。
export function parseIDs(text: string): number[] {
  return text
    .split(/[\s,\uff0c]+/)
    .map((s) => s.trim())
    .filter(Boolean)
    .map((s) => Number(s))
    .filter((n) => Number.isFinite(n) && n > 0);
}
// parseKeywords 解析行/逗号分隔的关键词列表（漏洞类型名可能含空格，所以按行或逗号切）。
export function parseKeywords(text: string): string[] {
  return text
    .split(/[\n,\uff0c]+/)
    .map((s) => s.trim())
    .filter(Boolean);
}
