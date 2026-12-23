"use client";

import { t } from "@/i18n";
import * as React from "react";

import { BellIcon, PlusIcon, SendIcon, Trash2Icon } from "lucide-react";
import { toast } from "sonner";

import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Card, CardContent, CardHeader, CardTitle } from "@/components/ui/card";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
import { Sheet, SheetContent, SheetDescription, SheetHeader, SheetTitle } from "@/components/ui/sheet";
import { Switch } from "@/components/ui/switch";
import { Tabs, TabsContent, TabsList, TabsTrigger } from "@/components/ui/tabs";
import { Textarea } from "@/components/ui/textarea";
import { api } from "@/lib/api";
import type { NotificationChannel, NotificationFilter, NotificationMeta } from "@/lib/types";

import {
  CHANNEL_FIELDS,
  type ChannelForm,
  emptyForm,
  KIND_LABEL,
  parseIDs,
  parseKeywords,
  parseKV,
  SEVERITY_OPTIONS,
} from "./_components/channel-fields";
import { ConfigField, FilterSummary } from "./_components/channel-form";
import { DeliveryList } from "./_components/delivery-list";
import { formatBacklog, StatTile } from "./_components/stat-tile";

// This page only orchestrates: it loads the data, keeps the form state and calls the endpoints.
// Field definitions and parsing are in _components/channel-fields.ts, the controls and the filter
// summary in _components/channel-form.tsx, and the delivery log in _components/delivery-list.tsx. They
// are apart because each can be read on its own; in one file the page was close to 1100 lines.
export default function NotifyPage() {
  const [meta, setMeta] = React.useState<NotificationMeta | null>(null);
  const [channels, setChannels] = React.useState<NotificationChannel[]>([]);
  const [tab, setTab] = React.useState<"channels" | "deliveries">("channels");

  const [open, setOpen] = React.useState(false);
  const [editing, setEditing] = React.useState<NotificationChannel | null>(null);
  const [form, setForm] = React.useState<ChannelForm>(emptyForm("dingtalk"));
  const [saving, setSaving] = React.useState(false);
  const [testing, setTesting] = React.useState(false);

  const [globalSaving, setGlobalSaving] = React.useState(false);
  const [baseURL, setBaseURL] = React.useState("");
  const [digestMin, setDigestMin] = React.useState("");

  const load = React.useCallback(() => {
    api
      .notifyMeta()
      .then((m) => {
        setMeta(m);
        setBaseURL(m.public_base_url);
        setDigestMin(m.digest_interval_min);
      })
      .catch((e) => toast.error(t("Could not read notification settings: ", "Falha ao ler a configuração de notificações: ") + (e as Error).message));
    // A failure to load the channels must be reported: silence would look like "there are no
    // channels", and users would think their settings were lost, which is worse than an error.
    api
      .notifyChannels()
      .then(setChannels)
      .catch((e) => toast.error(t("Could not read the channel list: ", "Falha ao ler os canais: ") + (e as Error).message));
  }, []);
  React.useEffect(() => {
    load();
  }, [load]);

  function setF(patch: Partial<ChannelForm>) {
    setForm((f) => ({ ...f, ...patch }));
  }
  function setCfg(key: string, value: unknown) {
    setForm((f) => ({ ...f, config: { ...f.config, [key]: value } }));
  }

  function openAdd() {
    setEditing(null);
    setForm(emptyForm(meta?.kinds[0]?.kind ?? "dingtalk"));
    setOpen(true);
  }

  function openEdit(ch: NotificationChannel) {
    setEditing(ch);
    // filter is a Go struct in the backend and always serialized as an object (never null), so no
    // fallback is needed.
    const f = ch.filter;
    setForm({
      name: ch.name,
      kind: ch.kind,
      mode: ch.mode,
      enabled: ch.enabled,
      ratePerMin: String(ch.rate_per_min),
      // The credentials in the config echoed by the backend are masks; they go into the form and back
      // as they are, and the backend keeps the stored values.
      config: { ...ch.config },
      minSeverity: f.min_severity ?? "",
      includeText: (f.vulnclass_include ?? []).join("\n"),
      excludeText: (f.vulnclass_exclude ?? []).join("\n"),
      taskIDsText: (f.task_ids ?? []).join(","),
      assetIDsText: (f.asset_ids ?? []).join(","),
      onStatusChange: f.on_status_change ?? false,
    });
    setOpen(true);
  }

  // buildConfig turns the form state into the channel's config.
  //
  // One rule, two kinds of values:
  //   - a mask ("__masked__...") goes back as it is → the backend reads it as "field unchanged, keep
  //     the stored value"
  //   - anything else is sent as typed, and an empty string means "clear this field"
  //
  // Credentials get no special treatment (such as "skip when empty") because users could then **never
  // clear** a wrong key: nothing in the interface could say "I want to remove it". With this rule,
  // clearing the box clears the field, which has a single meaning and is up to the user.
  // Masks never appear in the box (see ConfigField), so "text in the box" always means "typed by the
  // user".
  function buildConfig(): Record<string, unknown> {
    const defs = CHANNEL_FIELDS[form.kind] ?? [];
    const out: Record<string, unknown> = {};
    for (const d of defs) {
      const raw = form.config[d.key];
      if (d.kind === "switch") {
        out[d.key] = raw === true;
        continue;
      }
      if (typeof raw === "string" && raw.startsWith("__masked__")) {
        out[d.key] = raw;
        continue;
      }
      if (d.kind === "number") {
        const n = Number(raw);
        out[d.key] = Number.isFinite(n) && n > 0 ? n : 0;
        continue;
      }
      if (d.kind === "kv") {
        out[d.key] = parseKV(String(raw ?? ""));
        continue;
      }
      if (d.kind === "list") {
        out[d.key] = String(raw ?? "")
          .split(/[\s,\uff0c]+/)
          .map((s) => s.trim())
          .filter(Boolean);
        continue;
      }
      out[d.key] = String(raw ?? "").trim();
    }
    return out;
  }

  function buildFilter(): NotificationFilter {
    return {
      min_severity: form.minSeverity || undefined,
      vulnclass_include: parseKeywords(form.includeText),
      vulnclass_exclude: parseKeywords(form.excludeText),
      task_ids: parseIDs(form.taskIDsText),
      asset_ids: parseIDs(form.assetIDsText),
      on_status_change: form.onStatusChange,
    };
  }

  async function saveForm() {
    if (!form.name.trim()) {
      toast.error(t("Enter a channel name", "Informe o nome do canal"));
      return;
    }
    setSaving(true);
    try {
      const payload = {
        name: form.name.trim(),
        kind: form.kind,
        mode: form.mode,
        enabled: form.enabled,
        config: buildConfig(),
        filter: buildFilter(),
        rate_per_min: form.ratePerMin.trim() === "" ? undefined : Number(form.ratePerMin),
      };
      if (editing) {
        await api.notifyUpdateChannel(editing.id, payload);
        toast.success(t("Saved", "Salvo"));
        setOpen(false);
      } else {
        await api.notifyCreateChannel(payload);
        toast.success(t("Channel added", "Canal adicionado"));
        setOpen(false);
      }
      load();
    } catch (e) {
      toast.error(t("Save failed: ", "Falha ao salvar: ") + (e as Error).message);
    } finally {
      setSaving(false);
    }
  }

  async function testChannel() {
    if (!editing) return;
    setTesting(true);
    try {
      const r = await api.notifyTestChannel(editing.id);
      toast.success(t(`Test message sent (${r.latency_ms} ms); check the group`, `Mensagem de teste enviada (${r.latency_ms} ms); confira no grupo`));
    } catch (e) {
      // The backend returns the channel's original error, the only clue for fixing the settings; show
      // it as it is.
      toast.error(t("Test failed: ", "Teste falhou: ") + (e as Error).message, { duration: 12000 });
    } finally {
      setTesting(false);
    }
  }

  async function removeChannel(ch: NotificationChannel) {
    try {
      await api.notifyDeleteChannel(ch.id);
      toast.success(t(`Deleted: ${ch.name}`, `Excluído: ${ch.name}`));
      setOpen(false);
      load();
    } catch (e) {
      toast.error(t("Delete failed: ", "Falha ao excluir: ") + (e as Error).message);
    }
  }

  async function toggleEnabled(ch: NotificationChannel) {
    try {
      await api.notifyUpdateChannel(ch.id, { enabled: !ch.enabled });
      load();
    } catch (e) {
      toast.error(t("Action failed: ", "Falha na ação: ") + (e as Error).message);
    }
  }

  async function toggleGlobal(on: boolean) {
    setGlobalSaving(true);
    try {
      await api.setSettings({ notify_enabled: on });
      setMeta((m) => (m ? { ...m, enabled: on } : m));
      toast.success(on ? t("Notifications on", "Notificações ativadas") : t("Notifications paused", "Notificações pausadas"));
    } catch (e) {
      toast.error(t("Action failed: ", "Falha na ação: ") + (e as Error).message);
    } finally {
      setGlobalSaving(false);
    }
  }

  async function saveGlobal() {
    setGlobalSaving(true);
    try {
      const patch: Record<string, unknown> = { notify_public_base_url: baseURL.trim() };
      const n = Number(digestMin);
      if (Number.isFinite(n) && n > 0) patch.notify_digest_interval_min = n;
      await api.setSettings(patch);
      toast.success(t("Saved", "Salvo"));
      load();
    } catch (e) {
      toast.error(t("Save failed: ", "Falha ao salvar: ") + (e as Error).message);
    } finally {
      setGlobalSaving(false);
    }
  }

  const fields = CHANNEL_FIELDS[form.kind] ?? [];
  const secretKeys = new Set(meta?.kinds.find((k) => k.kind === form.kind)?.secret_keys ?? []);
  const defaultRate = meta?.kinds.find((k) => k.kind === form.kind)?.default_rate_per_min ?? 0;

  return (
    <div className="flex flex-1 flex-col gap-4 md:gap-6">
      <div className="flex items-start justify-between gap-4">
        <div>
          <h1 className="text-xl font-semibold tracking-tight">{t("Notifications", "Notificações")}</h1>
          <p className="text-muted-foreground text-sm">
            {t("Push findings to DingTalk / Feishu / WeCom and other channels · each channel has its own timing and filters", "Envia findings para DingTalk / Feishu / WeCom e outros canais · cada um com momento e filtros próprios")}
          </p>
        </div>
        {meta && (
          // A div and not a label: Switch has its own aria-label, and a label around it would not be
          // tied to any native control and would suggest that clicking the text toggles it.
          <div className="flex shrink-0 items-center gap-2 text-sm">
            <span className="text-muted-foreground">{t("Master switch", "Chave geral")}</span>
            <Switch
              checked={meta.enabled}
              disabled={globalSaving}
              onCheckedChange={toggleGlobal}
              aria-label={t("Notification master switch", "Chave geral de notificações")}
            />
          </div>
        )}
      </div>

      {meta && (
        <div className="grid grid-cols-2 gap-3 sm:grid-cols-3 lg:grid-cols-5">
          <StatTile label={t("Channel", "Canal")} value={`${meta.stats.channels_on} / ${meta.stats.channels}`} hint={t("Enabled / total", "Ativos / total")} />
          <StatTile label={t("Delivered today", "Entregues hoje")} value={String(meta.stats.sent_today)} />
          <StatTile label={t("Waiting to send", "Aguardando envio")} value={String(meta.stats.pending)} />
          <StatTile label={t("Failed", "Falhou")} value={String(meta.stats.failed)} tone={meta.stats.failed > 0 ? "red" : undefined} />
          <StatTile
            label={t("Oldest backlog", "Pendência mais antiga")}
            value={formatBacklog(meta.stats.backlog_age_ms)}
            // The age of the backlog says much more than its size: 3 pending items can be 3 seconds or
            // 3 hours old.
            hint={meta.stats.backlog_age_ms > 5 * 60_000 ? t("Delivery may be stuck", "O envio pode estar travado") : undefined}
            tone={meta.stats.backlog_age_ms > 5 * 60_000 ? "red" : undefined}
          />
        </div>
      )}

      <Card className="gap-3">
        <CardHeader>
          <CardTitle className="text-base">{t("Global settings", "Configuração global")}</CardTitle>
        </CardHeader>
        <CardContent className="grid gap-4 sm:grid-cols-2">
          <div className="grid gap-2">
            <Label htmlFor="n-base">{t("Link-back address", "Endereço de retorno")}</Label>
            <Input
              id="n-base"
              placeholder="https://echis.example.com"
              value={baseURL}
              onChange={(e) => setBaseURL(e.target.value)}
            />
            <p className="text-muted-foreground text-xs">{t("Target of the \"View details\" button in messages. Empty removes the button.", "Destino do botão \"Ver detalhes\" nas mensagens. Vazio remove o botão.")}</p>
          </div>
          <div className="grid gap-2">
            <Label htmlFor="n-digest">{t("Digest period (minutes)", "Período do resumo (minutos)")}</Label>
            <Input
              id="n-digest"
              type="number"
              min={1}
              max={1440}
              placeholder="30"
              value={digestMin}
              onChange={(e) => setDigestMin(e.target.value)}
            />
            <p className="text-muted-foreground text-xs">{t("Applies only to channels in \"digest\" mode.", "Vale só para canais no modo \"resumo\".")}</p>
          </div>
          <div className="sm:col-span-2">
            <Button onClick={saveGlobal} disabled={globalSaving}>
              {t("Save global settings", "Salvar configuração global")}
            </Button>
          </div>
        </CardContent>
      </Card>

      <Tabs value={tab} onValueChange={(v) => setTab(v as "channels" | "deliveries")} className="flex flex-col gap-4">
        <TabsList>
          <TabsTrigger value="channels">{t("Channel", "Canal")}</TabsTrigger>
          <TabsTrigger value="deliveries">{t("Delivery log", "Registro de envios")}</TabsTrigger>
        </TabsList>

        <TabsContent value="channels">
          <div className="grid grid-cols-1 gap-4 sm:grid-cols-2 lg:grid-cols-3">
            <button
              type="button"
              onClick={openAdd}
              className="text-foreground/70 border-foreground/70 hover:bg-muted/60 hover:shadow-sm flex min-h-[130px] flex-col items-center justify-center gap-2 rounded-xl border border-dashed transition"
            >
              <PlusIcon className="size-6" />
              <span className="text-sm">{t("Add channel", "Adicionar canal")}</span>
            </button>

            {channels.map((ch) => (
              <Card
                key={ch.id}
                onClick={() => openEdit(ch)}
                className="hover:border-primary/60 cursor-pointer gap-3 transition hover:shadow-sm"
              >
                <CardHeader>
                  <div className="flex items-center gap-2">
                    <BellIcon className="text-muted-foreground size-4 shrink-0" />
                    <CardTitle className="truncate text-base">{ch.name}</CardTitle>
                    {/* The whole card is clickable (opens the edit form), so these two controls must
                        stop the event themselves or toggling/deleting would open it too.
                        stopPropagation is on the controls and not on a wrapping div, which would be a
                        static element that looks interactive but has no role: an a11y warning, and
                        semantically wrong. */}
                    <div className="ml-auto flex items-center gap-2">
                      <Switch
                        checked={ch.enabled}
                        onCheckedChange={() => toggleEnabled(ch)}
                        onClick={(e) => e.stopPropagation()}
                        aria-label={t("Enabled", "Ativa")}
                      />
                      <Button
                        size="icon"
                        variant="outline"
                        aria-label={t("Delete", "Excluir")}
                        onClick={(e) => {
                          e.stopPropagation();
                          // void discards the Promise explicitly: removeChannel does its own catch and
                          // toast, so no await is needed (onClick is not async).
                          void removeChannel(ch);
                        }}
                      >
                        <Trash2Icon className="text-destructive" />
                      </Button>
                    </div>
                  </div>
                </CardHeader>
                <CardContent className="grid gap-3">
                  <div className="flex flex-wrap items-center gap-2">
                    <Badge variant="outline">{KIND_LABEL[ch.kind] ?? ch.kind}</Badge>
                    <Badge variant="outline">{ch.mode === "digest" ? t("Digest", "Resumo") : t("Live", "Ao vivo")}</Badge>
                    {!ch.enabled && <Badge variant="outline">{t("Disabled", "Desativado")}</Badge>}
                  </div>
                  <FilterSummary filter={ch.filter} />
                </CardContent>
              </Card>
            ))}
          </div>
        </TabsContent>

        <TabsContent value="deliveries">
          <DeliveryList channels={channels} />
        </TabsContent>
      </Tabs>

      <Sheet open={open} onOpenChange={setOpen}>
        <SheetContent side="right" className="w-full data-[side=right]:sm:max-w-lg">
          <SheetHeader>
            <SheetTitle>{editing ? editing.name : t("Add notification channel", "Adicionar canal de notificação")}</SheetTitle>
            <SheetDescription>
              {KIND_LABEL[form.kind] ?? form.kind}
              {defaultRate > 0 ? t(` · default limit ${defaultRate}/min`, ` · limite padrão ${defaultRate}/min`) : t(" · no limit", " · sem limite")}
            </SheetDescription>
          </SheetHeader>

          <div className="flex min-h-0 flex-1 flex-col overflow-y-auto px-4">
            <div className="grid gap-4 py-4">
              <div className="grid gap-2">
                <Label>{t("Channel type", "Tipo de canal")}</Label>
                <Select
                  value={form.kind}
                  onValueChange={(v) => {
                    // Another type means another set of credential fields; the old config must not be
                    // merged in.
                    setF({ kind: v, config: {} });
                  }}
                  disabled={!!editing}
                >
                  <SelectTrigger>
                    <SelectValue />
                  </SelectTrigger>
                  <SelectContent>
                    {(meta?.kinds ?? []).map((k) => (
                      <SelectItem key={k.kind} value={k.kind}>
                        {KIND_LABEL[k.kind] ?? k.kind}
                      </SelectItem>
                    ))}
                  </SelectContent>
                </Select>
                {editing && (
                  <p className="text-muted-foreground text-xs">
                    {t("The type cannot be changed (it would mean other credentials); create a new channel.", "O tipo não muda (seriam outras credenciais); crie um novo canal.")}
                  </p>
                )}
              </div>

              <div className="grid gap-2">
                <Label htmlFor="n-name">{t("Channel name", "Nome do canal")}</Label>
                <Input
                  id="n-name"
                  placeholder={t("Incident response group / daily updates group", "Grupo de resposta a incidentes / grupo diário")}
                  value={form.name}
                  onChange={(e) => setF({ name: e.target.value })}
                />
              </div>

              {fields.length === 0 ? (
                <p className="text-muted-foreground text-sm">
                  {t("This channel's form is not defined yet (missing CHANNEL_FIELDS entry in the frontend); add it and try again.", "O formulário deste canal não foi definido (falta a entrada em CHANNEL_FIELDS no frontend); complete e tente de novo.")}
                </p>
              ) : (
                fields.map((d) => (
                  <ConfigField
                    key={d.key}
                    def={d}
                    value={form.config[d.key]}
                    isSecret={secretKeys.has(d.key)}
                    onChange={(v) => setCfg(d.key, v)}
                  />
                ))
              )}

              <div className="grid gap-2">
                <Label>{t("When to send", "Quando enviar")}</Label>
                <Select value={form.mode} onValueChange={(v) => setF({ mode: v as "realtime" | "digest" })}>
                  <SelectTrigger>
                    <SelectValue />
                  </SelectTrigger>
                  <SelectContent>
                    <SelectItem value="realtime">{t("Real time · one message per finding", "Tempo real · uma mensagem por finding")}</SelectItem>
                    <SelectItem value="digest">{t("Digest · merged per period", "Resumo · agrupado por período")}</SelectItem>
                  </SelectContent>
                </Select>
                <p className="text-muted-foreground text-xs">
                  {t("For \"high in real time, the rest digested\", create two channels: one real-time with High threshold, one digest with no level limit.", "Para \"High em tempo real, o resto em resumo\", crie dois canais: um em tempo real com mínimo High e um em resumo sem limite de severidade.")}
                </p>
              </div>

              <div className="grid gap-2">
                <Label htmlFor="n-rate">{t("Rate limit (per minute)", "Limite (por minuto)")}</Label>
                <Input
                  id="n-rate"
                  type="number"
                  min={0}
                  placeholder={defaultRate > 0 ? String(defaultRate) : t("0 = unlimited", "0 = sem limite")}
                  value={form.ratePerMin}
                  onChange={(e) => setF({ ratePerMin: e.target.value })}
                />
                <p className="text-muted-foreground text-xs">
                  {t("Empty uses the channel default; 0 means unlimited. Messages over the limit are delayed, not lost.", "Vazio usa o padrão do canal; 0 é sem limite. O excedente atrasa, não se perde.")}
                </p>
              </div>

              <div className="border-t pt-4">
                <p className="mb-3 text-sm font-medium">{t("Filters (empty = no filtering)", "Filtros (vazio = sem filtro)")}</p>
                <div className="grid gap-4">
                  <div className="grid gap-2">
                    <Label>{t("Minimum severity", "Severidade mínima")}</Label>
                    <Select
                      value={form.minSeverity || "all"}
                      onValueChange={(v) => setF({ minSeverity: v === "all" ? "" : v })}
                    >
                      <SelectTrigger>
                        <SelectValue />
                      </SelectTrigger>
                      <SelectContent>
                        {SEVERITY_OPTIONS.map((o) => (
                          <SelectItem key={o.value || "all"} value={o.value || "all"}>
                            {o.label}
                          </SelectItem>
                        ))}
                      </SelectContent>
                    </Select>
                  </div>
                  <div className="grid gap-2">
                    <Label htmlFor="n-inc">{t("Only these vulnerability types", "Só estes tipos de vulnerabilidade")}</Label>
                    <Textarea
                      id="n-inc"
                      placeholder={t("SQL injection\nCommand execution", "SQL injection\nCommand execution")}
                      value={form.includeText}
                      onChange={(e) => setF({ includeText: e.target.value })}
                    />
                    <p className="text-muted-foreground text-xs">
                      {t("One keyword per line, case-insensitive substring match. Empty = all types.", "Uma palavra-chave por linha, sem diferenciar maiúsculas. Vazio = todos os tipos.")}
                    </p>
                  </div>
                  <div className="grid gap-2">
                    <Label htmlFor="n-exc">{t("Exclude these vulnerability types", "Excluir estes tipos")}</Label>
                    <Textarea
                      id="n-exc"
                      placeholder={t("Information disclosure", "Information disclosure")}
                      value={form.excludeText}
                      onChange={(e) => setF({ excludeText: e.target.value })}
                    />
                    <p className="text-muted-foreground text-xs">{t("Exclusion wins: a finding matching both is excluded.", "A exclusão prevalece: se casar com os dois, fica de fora.")}</p>
                  </div>
                  <div className="grid gap-2">
                    <Label htmlFor="n-tasks">{t("Limit to task IDs", "Limitar a IDs de tarefa")}</Label>
                    <Input
                      id="n-tasks"
                      placeholder="1, 2, 3"
                      value={form.taskIDsText}
                      onChange={(e) => setF({ taskIDsText: e.target.value })}
                    />
                  </div>
                  <div className="grid gap-2">
                    <Label htmlFor="n-assets">{t("Limit to asset IDs", "Limitar a IDs de ativo")}</Label>
                    <Input
                      id="n-assets"
                      placeholder="10, 11"
                      value={form.assetIDsText}
                      onChange={(e) => setF({ assetIDsText: e.target.value })}
                    />
                    <p className="text-muted-foreground text-xs">{t("Empty = no limit; otherwise the finding must intersect.", "Vazio = sem limite; preenchido, o finding precisa coincidir.")}</p>
                  </div>
                  <div className="flex items-center gap-2 text-sm">
                    <Switch
                      checked={form.onStatusChange}
                      onCheckedChange={(v) => setF({ onStatusChange: v })}
                      aria-label={t("Receive status changes", "Receber mudanças de status")}
                    />
                    {t("Also send when a finding's handling status changes (real-time only)", "Envia também quando muda o status do finding (só tempo real)")}
                  </div>
                </div>
              </div>

              <div className="flex items-center gap-2 text-sm">
                <Switch checked={form.enabled} onCheckedChange={(v) => setF({ enabled: v })} aria-label={t("Enabled", "Ativa")} />
                {t("Enable this channel", "Ativar este canal")}
              </div>
            </div>

            <div className="flex gap-2 pt-2 pb-6">
              <Button onClick={saveForm} disabled={saving}>
                {editing ? t("Save", "Salvar") : t("Add", "Adicionar")}
              </Button>
              {editing && (
                <Button variant="outline" onClick={testChannel} disabled={testing}>
                  <SendIcon />{t(" Send test message", " Enviar teste")}
                </Button>
              )}
            </div>
          </div>
        </SheetContent>
      </Sheet>
    </div>
  );
}
