// Demo data of the notifications page. It lives in memory and never sends a message.
import type { NotificationChannel, NotificationDelivery, NotificationKind } from "../types";

const MASK = "__masked__";
const at = (minutes: number) => new Date(Date.now() - minutes * 60_000).toISOString();

// Same kinds, limits and credential fields as the notify package of the server.
const kinds: NotificationKind[] = [
  { kind: "dingtalk", default_rate_per_min: 20, secret_keys: ["webhook", "secret"] },
  { kind: "email", default_rate_per_min: 60, secret_keys: ["password"] },
  { kind: "feishu", default_rate_per_min: 100, secret_keys: ["webhook", "secret"] },
  { kind: "telegram", default_rate_per_min: 20, secret_keys: ["bot_token"] },
  { kind: "webhook", default_rate_per_min: 0, secret_keys: ["url", "headers"] },
  { kind: "wecom", default_rate_per_min: 20, secret_keys: ["webhook"] },
];

const global = { enabled: true, baseURL: "https://echis.example.com", digest: "30" };

let channels: NotificationChannel[] = [
  {
    id: 1,
    name: "Security team",
    kind: "telegram",
    enabled: true,
    mode: "realtime",
    config: { bot_token: `${MASK}:…demo01`, chat_id: "-1001234567890" },
    filter: { min_severity: "high", on_status_change: true },
    rate_per_min: 20,
    created_at: at(20160),
    updated_at: at(2880),
    secret_keys: ["bot_token"],
  },
  {
    id: 2,
    name: "Daily summary",
    kind: "email",
    enabled: true,
    mode: "digest",
    config: {
      host: "smtp.example.com",
      port: 587,
      username: "echis@example.com",
      password: MASK,
      from: "echis@example.com",
      to: ["security@example.com"],
      tls: false,
    },
    filter: { min_severity: "medium" },
    rate_per_min: 60,
    created_at: at(20160),
    updated_at: at(10080),
    secret_keys: ["password"],
  },
  {
    id: 3,
    name: "Ticket system",
    kind: "webhook",
    enabled: false,
    mode: "realtime",
    config: { url: `${MASK}:…m/hook`, method: "POST", headers: MASK, body_template: "" },
    filter: { min_severity: "critical", vulnclass_exclude: ["Rate Limit"] },
    rate_per_min: 0,
    created_at: at(10080),
    updated_at: at(1440),
    secret_keys: ["url", "headers"],
  },
];

function delivery(
  id: number,
  channel: NotificationChannel,
  finding: Pick<NotificationDelivery, "finding_id" | "title" | "severity">,
  minutes: number,
  rest: Partial<NotificationDelivery> = {},
): NotificationDelivery {
  const state = rest.state ?? "sent";
  return {
    ...finding,
    id,
    event_kind: "finding_created",
    channel_id: channel.id,
    channel_name: channel.name,
    channel_kind: channel.kind,
    state,
    attempts: 1,
    last_error: "",
    created_at: at(minutes),
    sent_at: state === "sent" ? at(minutes) : undefined,
    next_attempt_at: at(minutes),
    ...rest,
  };
}

const sqli = {
  finding_id: "f-1",
  title: "Error-based SQL injection in the website search endpoint",
  severity: "high",
};
const rce = {
  finding_id: "f-12",
  title: "Remote command execution through Fastjson deserialization in shop",
  severity: "critical",
};
const segmentation = { finding_id: "f-14", title: "Network Segmentation", severity: "medium" };

let deliveries: NotificationDelivery[] = [
  delivery(6, channels[1], segmentation, 2, { state: "pending", attempts: 0 }),
  delivery(5, channels[0], rce, 12),
  delivery(4, channels[1], rce, 40, { batch_id: 1 }),
  delivery(3, channels[2], rce, 1500, { state: "failed", attempts: 5, last_error: "HTTP 503 Service Unavailable" }),
  delivery(2, channels[0], sqli, 1560, { event_kind: "finding_status_changed" }),
  delivery(1, channels[0], sqli, 1600),
];

// Hides the credentials, as the server does. A mask that comes back means "keep the stored value".
function maskConfig(kind: string, config: Record<string, unknown>, stored: Record<string, unknown> = {}) {
  const out = { ...config };
  for (const key of secretKeys(kind)) {
    const value = out[key];
    if (typeof value === "string" && value.startsWith(MASK)) out[key] = stored[key] ?? "";
    else if (typeof value === "string" && value) out[key] = value.length > 6 ? `${MASK}:…${value.slice(-6)}` : MASK;
    else if (value && typeof value === "object" && Object.keys(value).length > 0) out[key] = MASK;
  }
  return out;
}

function secretKeys(kind: string): string[] {
  const found = kinds.find((k) => k.kind === kind);
  if (!found) throw new Error("Invalid channel type");
  return found.secret_keys;
}

function meta() {
  const pending = deliveries.filter((d) => d.state === "pending");
  const today = new Date().toDateString();
  return {
    kinds,
    enabled: global.enabled,
    public_base_url: global.baseURL,
    digest_interval_min: global.digest,
    defaults: { digest_interval_min: 30 },
    stats: {
      channels: channels.length,
      channels_on: channels.filter((c) => c.enabled).length,
      pending: pending.length,
      failed: deliveries.filter((d) => d.state === "failed").length,
      sent_today: deliveries.filter((d) => d.sent_at && new Date(d.sent_at).toDateString() === today).length,
      backlog_age_ms: Math.max(0, ...pending.map((d) => Date.now() - Date.parse(d.created_at))),
    },
  };
}

// The three global values are saved through /settings, together with the other ones.
export function saveMockNotifySettings(b: Record<string, unknown>) {
  if (typeof b.notify_enabled === "boolean") global.enabled = b.notify_enabled;
  if (typeof b.notify_public_base_url === "string") global.baseURL = b.notify_public_base_url;
  if (typeof b.notify_digest_interval_min === "number") global.digest = String(b.notify_digest_interval_min);
}

// Answers the requests under /notify; undefined means that the path is unknown.
export function mockNotify(m: string, seg: string[], q: URLSearchParams, b: Record<string, unknown>): unknown {
  if (seg[1] === "meta") return structuredClone(meta());
  if (seg[1] === "deliveries") {
    if (seg[3] === "retry") throw new Error("The demo does not send messages");
    const page = Number(q.get("page")) || 1;
    const size = Number(q.get("page_size")) || 50;
    const list = deliveries.filter(
      (d) =>
        (!q.get("channel_id") || d.channel_id === Number(q.get("channel_id"))) &&
        (!q.get("state") || d.state === q.get("state")),
    );
    return {
      deliveries: structuredClone(list.slice((page - 1) * size, page * size)),
      total: list.length,
      page,
      page_size: size,
    };
  }
  if (seg[1] !== "channels") return undefined;
  if (seg.length === 2 && m === "GET") return { channels: structuredClone(channels) };

  const patch = b as Partial<NotificationChannel>;
  const now = new Date().toISOString();
  if (seg.length === 2 && m === "POST") {
    const kind = String(patch.kind);
    const channel: NotificationChannel = {
      id: Math.max(0, ...channels.map((c) => c.id)) + 1,
      name: String(patch.name),
      kind,
      enabled: patch.enabled ?? true,
      mode: patch.mode ?? "realtime",
      config: maskConfig(kind, patch.config ?? {}),
      filter: patch.filter ?? {},
      rate_per_min: patch.rate_per_min ?? kinds.find((k) => k.kind === kind)?.default_rate_per_min ?? 0,
      created_at: now,
      updated_at: now,
      secret_keys: secretKeys(kind),
    };
    channels = [...channels, channel];
    return { id: channel.id };
  }

  const channel = channels.find((c) => c.id === Number(seg[2]));
  if (!channel) throw new Error("Channel not found");
  if (seg[3] === "test") throw new Error("The demo does not send messages");
  if (m === "DELETE") {
    channels = channels.filter((c) => c !== channel);
    deliveries = deliveries.filter((d) => d.channel_id !== channel.id);
    return { ok: true };
  }
  if (m !== "PATCH") return undefined;
  const kind = patch.kind ?? channel.kind;
  const stored = kind === channel.kind ? channel.config : {};
  Object.assign(channel, {
    ...patch,
    rate_per_min: patch.rate_per_min ?? channel.rate_per_min,
    config: patch.config ? maskConfig(kind, patch.config, stored) : channel.config,
    secret_keys: secretKeys(kind),
    updated_at: now,
  });
  return { id: channel.id };
}
