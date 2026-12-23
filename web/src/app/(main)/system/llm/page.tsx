"use client";

import { t } from "@/i18n";
import * as React from "react";

import {
  Loader2Icon,
  PlugZapIcon,
  PlusIcon,
  RefreshCwIcon,
  RotateCcwIcon,
  SaveIcon,
  StarIcon,
  Trash2Icon,
  ZapIcon,
} from "lucide-react";
import { toast } from "sonner";

import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Card, CardContent } from "@/components/ui/card";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { Popover, PopoverContent, PopoverTrigger } from "@/components/ui/popover";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
import { Separator } from "@/components/ui/separator";
import { Sheet, SheetContent, SheetDescription, SheetHeader, SheetTitle } from "@/components/ui/sheet";
import { Switch } from "@/components/ui/switch";
import { Tabs, TabsContent, TabsList, TabsTrigger } from "@/components/ui/tabs";
import { api } from "@/lib/api";
import type { LLMPoolMember, LLMPoolStatus, LLMProfile, LLMRetryOverride } from "@/lib/types";
import { cn } from "@/lib/utils";

import { AssistantPanel } from "./_components/assistant";
import { ProfileRetryFields, RetryPolicyPanel, ZERO_OVERRIDE } from "./_components/retry";

// The thinking switch (thinking.type) and the thinking effort (reasoning_effort) are two INDEPENDENT
// fields set separately: some APIs have no thinking field and start thinking from the effort alone.
// An empty string in the database = the field is NOT SENT. Radix Select does not accept an empty
// value, so the UI uses the sentinel "none" and converts it to and from "" (NONE / fromStore /
// toStore).
const NONE = "none";
const fromStore = (v?: string) => (v ? v : NONE);
const toStore = (v: string) => (v === NONE ? "" : v);
const THINKING_TYPES: { value: string; label: string }[] = [
  { value: NONE, label: t("Do not send (default)", "Não enviar (padrão)") },
  { value: "disabled", label: t("Close", "Fechar") },
  { value: "enabled", label: t("On", "Ligada") },
];
// Which request field carries the output limit (only meaningful for the openai format). NONE ↔ "" uses
// the same sentinel conversion.
const MAX_TOKENS_FIELDS: { value: string; label: string }[] = [
  { value: NONE, label: t("max_tokens (default)", "max_tokens (padrão)") },
  { value: "max_completion_tokens", label: "max_completion_tokens" },
];
// The other two formats have a fixed field name, so the options mean nothing to them; the help text
// says so.
const MAX_TOKENS_FIELD_HINTS: Record<string, string> = {
  openai:
    t("Which key carries the limit. max_tokens is the default and most compatible gateways only accept it; official OpenAI reasoning models (o series / GPT-5) only accept max_completion_tokens and reject max_tokens with unsupported_parameter.", "Qual campo leva o limite. max_tokens é o padrão e quase todo gateway compatível só aceita ele; os modelos de raciocínio oficiais da OpenAI (série o / GPT-5) só aceitam max_completion_tokens e recusam max_tokens com unsupported_parameter."),
  anthropic: t("Only for the openai format. Anthropic's field is always max_tokens.", "Só no formato openai. Na Anthropic o campo é sempre max_tokens."),
  "openai-responses": t("Only for the openai format. The Responses API field is always max_output_tokens.", "Só no formato openai. Na Responses API o campo é sempre max_output_tokens."),
};
const EFFORT_LEVELS: { value: string; label: string }[] = [
  { value: NONE, label: t("Do not send (default)", "Não enviar (padrão)") },
  { value: "low", label: "low" },
  { value: "medium", label: "medium" },
  { value: "high", label: "high" },
  { value: "xhigh", label: "xhigh" },
  { value: "max", label: "max" },
];

function cooldownText(secs: number) {
  if (secs <= 0) return "";
  if (secs < 60) return `${secs}s`;
  return `${Math.ceil(secs / 60)}min`;
}

// "Is it healthy" as shown on a profile's card. A profile without a Key cannot send requests at all,
// which matters more than the breaker; the other states come from the failover's breaker records (none
// are created while failover is off, so "OK" then means no known failure).
// Address of a local Ollama, which works without an API Key.
const OLLAMA_URL = "http://127.0.0.1:11434/v1";
// Below this the instructions and tools of the Agents do not leave room for the work.
const MIN_CONTEXT_TOKENS = 32_000;
type Health = { label: string; cls: string; hint?: string };
function healthOf(p: LLMProfile, m?: LLMPoolMember): Health {
  if (!p.api_key_hint && !p.key_optional) {
    return {
      label: t("No key configured", "Sem Key"),
      cls: "border-muted-foreground/40 text-muted-foreground",
      hint: t("No API Key, cannot call", "Sem API Key, não dá para chamar"),
    };
  }
  if (m?.state === "tripped") {
    return {
      label: m.cooldown_secs > 0 ? t(`Circuit open · ${cooldownText(m.cooldown_secs)}`, `Circuit breaker aberto · ${cooldownText(m.cooldown_secs)}`) : t("Circuit open", "Circuit breaker aberto"),
      cls: "border-destructive/50 text-destructive",
      hint: m.last_error,
    };
  }
  if (m?.state === "degraded") {
    return {
      label: t(`Unhealthy · failed ${m.fails} times`, `Com erro · falhou ${m.fails} vezes`),
      cls: "border-amber-500/50 text-amber-600 dark:text-amber-400",
      hint: m.last_error,
    };
  }
  return { label: t("Healthy", "Normal"), cls: "border-emerald-500/50 text-emerald-600 dark:text-emerald-400" };
}

// ─────────────────────────────────────────────────────────────────────────────
// Failover settings drawer
// ─────────────────────────────────────────────────────────────────────────────

function PoolSheet({
  open,
  onOpenChange,
  pool,
  onReload,
}: {
  open: boolean;
  onOpenChange: (o: boolean) => void;
  pool: LLMPoolStatus | null;
  onReload: () => Promise<void>;
}) {
  const [busy, setBusy] = React.useState(false);

  // The cooldown is the remaining seconds calculated by the backend; it is only polled while the
  // drawer is open and a profile is unhealthy, to keep it counting.
  React.useEffect(() => {
    if (!open || !pool?.enabled || !pool.chain.some((m) => m.state !== "ok")) return;
    const t = setInterval(() => void onReload(), 10_000);
    return () => clearInterval(t);
  }, [open, pool, onReload]);

  async function toggle(patch: { llm_pool_enabled?: boolean; llm_pool_bind_fallback?: boolean }) {
    if (busy) return;
    setBusy(true);
    try {
      await api.setSettings(patch);
      await onReload();
      if (patch.llm_pool_enabled !== undefined) {
        toast.success(patch.llm_pool_enabled ? t("LLM rotation enabled", "Rotação de LLM ativada") : t("LLM rotation disabled", "Rotação de LLM desativada"));
      } else {
        toast.success(t("Fallback settings updated", "Fallback atualizado"));
      }
    } catch (e) {
      toast.error(t(`Update failed: ${(e as Error).message}`, `Falha ao alterar: ${(e as Error).message}`));
    } finally {
      setBusy(false);
    }
  }

  async function recover(id?: string) {
    try {
      await api.resetLLMPool(id);
      await onReload();
      toast.success(id ? t("Config restored", "Config restaurada") : t("All configs restored", "Todas as configs restauradas"));
    } catch (e) {
      toast.error(t(`Restore failed: ${(e as Error).message}`, `Falha ao restaurar: ${(e as Error).message}`));
    }
  }

  const enabled = pool?.enabled ?? false;
  const chain = pool?.chain ?? [];
  // Members of the failover (without those marked "not in failover"), in the order the backend really
  // tries them.
  const inChain = chain.filter((m) => m.active || !m.excluded);
  const tripped = chain.filter((m) => m.state === "tripped");

  return (
    <Sheet open={open} onOpenChange={onOpenChange}>
      <SheetContent side="right" className="flex flex-col gap-0 p-0 data-[side=right]:sm:max-w-lg">
        <SheetHeader className="px-4">
          <SheetTitle className="flex items-center gap-2">
            <ZapIcon className="size-4" />{t(" LLM rotation · failover", " Rotação de LLM · failover")}
          </SheetTitle>
          <SheetDescription>
            {t("When on, ", "Ligada, os ")}<b>{t("no model specified", "sem modelo definido")}</b>{t(" Agents switch to the next config when the current one is unavailable (no balance / bad key / rate limit / service error).", " (Agents) passam para a próxima config quando a atual está indisponível (sem saldo / Key inválida / rate limit / erro do serviço).")}
          </SheetDescription>
        </SheetHeader>

        <div className="flex min-h-0 flex-1 flex-col gap-4 overflow-y-auto px-4 pb-6">
          <div className="flex items-center justify-between gap-4 rounded-lg border p-3">
            <div className="grid gap-0.5">
              <Label className="text-sm">{t("Enable rotation", "Ativar rotação")}</Label>
              <p className="text-muted-foreground text-xs">{t("Off by default. When off, only the active config is used and a failure is a failure.", "Desligada por padrão. Assim, só a config ativa é usada e falhou, falhou.")}</p>
            </div>
            <Switch
              checked={enabled}
              disabled={busy}
              onCheckedChange={(v) => void toggle({ llm_pool_enabled: v })}
              aria-label={t("LLM rotation switch", "Chave da rotação de LLM")}
            />
          </div>

          {enabled && (
            <>
              <div className="flex items-center justify-between gap-4 rounded-lg border p-3">
                <div className="grid gap-0.5">
                  <Label className="text-sm">{t("Also fall back when a chosen model fails", "Fallback também quando o modelo escolhido falhar")}</Label>
                  <p className="text-muted-foreground text-xs">
                    {t("Off by default: if an Agent or task picks a config, only it is used and a failure is a failure (no silent model swap). When on, a failing chosen config also falls back to the chain below.", "Desligado por padrão: se um Agent ou tarefa escolhe uma config, só ela é usada (nada de trocar de modelo sem avisar). Ligado, a config escolhida que falhar também cai na cadeia abaixo.")}
                  </p>
                </div>
                <Switch
                  checked={pool?.bind_fallback ?? false}
                  disabled={busy}
                  onCheckedChange={(v) => void toggle({ llm_pool_bind_fallback: v })}
                  aria-label={t("Fallback for bound configs switch", "Chave de fallback para config fixada")}
                />
              </div>

              <Separator />

              <div className="grid gap-2">
                <div className="flex items-center justify-between">
                  <Label className="text-sm">{t("Rotation order", "Ordem da rotação")}</Label>
                  {tripped.length > 0 && (
                    <Button size="sm" variant="ghost" onClick={() => void recover()}>
                      <RotateCcwIcon />{t(" Restore all", " Restaurar todas")}
                    </Button>
                  )}
                </div>
                {inChain.length < 2 && (
                  <p className="text-muted-foreground text-xs">
                    {t("Only ", "Há só ")}{inChain.length}{t(" usable config, so rotation has no effect: at least 2 configs with an API Key and in rotation are needed.", " config utilizável, então a rotação não faz efeito: são necessárias ao menos 2 com API Key e participando.")}
                  </p>
                )}
                {chain.map((m) => {
                  const excluded = m.excluded && !m.active;
                  const order = excluded ? null : inChain.findIndex((x) => x.profile_id === m.profile_id) + 1;
                  return (
                    <div
                      key={m.profile_id}
                      className={cn(
                        "grid gap-1 rounded-lg border p-2.5 text-sm",
                        excluded && "opacity-55",
                        m.state === "tripped" && "border-destructive/40",
                      )}
                    >
                      <div className="flex flex-wrap items-center gap-x-2 gap-y-1">
                        <span className="w-5 shrink-0 text-center font-mono text-muted-foreground text-xs">
                          {order ?? "—"}
                        </span>
                        <span className="font-medium">{m.name}</span>
                        {m.active && (
                          <Badge variant="outline" className="border-amber-400/50 text-amber-500">
                            {t("Active", "Ativa")}
                          </Badge>
                        )}
                        {excluded && <Badge variant="outline">{t("Out of rotation", "Fora da rotação")}</Badge>}
                        <div className="ml-auto flex items-center gap-2">
                          {m.state === "tripped" && m.cooldown_secs > 0 && (
                            <span className="text-muted-foreground text-xs">{t("Cooling down ", "Em cooldown ")}{cooldownText(m.cooldown_secs)}</span>
                          )}
                          {m.state === "degraded" && (
                            <span className="text-muted-foreground text-xs">{t("Consecutive failures ", "Falhas seguidas ")}{m.fails}{t(" times", " vezes")}</span>
                          )}
                          {m.state !== "ok" && (
                            <Button
                              size="icon"
                              variant="ghost"
                              className="size-7"
                              aria-label={t("Restore now", "Restaurar agora")}
                              title={t("Restore now: clear the breaker and retry this config on the next call", "Restaurar agora: limpa o circuit breaker e tenta esta config na próxima chamada")}
                              onClick={() => void recover(m.profile_id)}
                            >
                              <RotateCcwIcon className="size-3.5" />
                            </Button>
                          )}
                        </div>
                      </div>
                      <div className="flex flex-wrap items-center gap-x-3 pl-7 text-muted-foreground text-xs">
                        <code className="truncate font-mono">{m.model}</code>
                        {!m.active && <span>{t("Priority ", "Prioridade ")}{m.priority}</span>}
                      </div>
                      {m.last_error && (
                        <p className="truncate pl-7 font-mono text-muted-foreground text-xs" title={m.last_error}>
                          {m.last_error}
                        </p>
                      )}
                    </div>
                  );
                })}
                {chain.length === 0 && (
                  <div className="rounded-lg border border-dashed p-4 text-center text-muted-foreground text-sm">
                    {t("No configs yet", "Nenhuma config")}
                  </div>
                )}
              </div>

              <div className="rounded-lg border border-dashed p-3 text-muted-foreground text-xs leading-relaxed">
                {t("The active config is always first, the rest by priority from high to low (set in each config). A failing config cools down (60s → 5min → 30min), is skipped meanwhile and comes back afterwards. Configs whose context window cannot hold the request are skipped. Agents and tasks with a chosen model do not rotate by default.", "A config ativa é sempre a primeira; as demais por prioridade, da maior para a menor (definida em cada uma). Config que falha entra em cooldown (60s → 5min → 30min), é pulada e volta depois. Quem não tem janela de contexto para a request também é pulada. Agents e tarefas com modelo definido não rotacionam por padrão.")}
              </div>
            </>
          )}
        </div>
      </SheetContent>
    </Sheet>
  );
}

// ─────────────────────────────────────────────────────────────────────────────
// Model profile drawer (the same form for new / edit)
// ─────────────────────────────────────────────────────────────────────────────

function ProfileSheet({
  profile,
  open,
  onOpenChange,
  onSaved,
}: {
  profile: LLMProfile | null; // null = new
  open: boolean;
  onOpenChange: (o: boolean) => void;
  onSaved: (id: string) => void;
}) {
  const isNew = !profile;
  const [name, setName] = React.useState("");
  const [format, setFormat] = React.useState<"anthropic" | "openai" | "openai-responses">("anthropic");
  const [model, setModel] = React.useState("");
  const [baseUrl, setBaseUrl] = React.useState("");
  const [proxy, setProxy] = React.useState("");
  const [apiKey, setApiKey] = React.useState("");
  const [keyHint, setKeyHint] = React.useState("");
  const [rps, setRps] = React.useState("0");
  const [rpm, setRpm] = React.useState("0");
  const [cw, setCw] = React.useState("0"); // context window (K tokens); 0 = default 200K
  const [thinkingType, setThinkingType] = React.useState(NONE);
  const [effort, setEffort] = React.useState(NONE);
  const [priority, setPriority] = React.useState("0"); // failover position; higher goes first
  const [poolExclude, setPoolExclude] = React.useState(false);
  const [streaming, setStreaming] = React.useState(true); // true = streaming (default); false = non-streaming
  const [maxTokens, setMaxTokens] = React.useState("0"); // output limit of one reply; 0 = not sent
  const [maxTokensField, setMaxTokensField] = React.useState(NONE); // which field carries the limit; NONE = max_tokens
  const [sessionHeaderKey, setSessionHeaderKey] = React.useState(""); // custom session header name; empty = not sent
  const [retry, setRetry] = React.useState<LLMRetryOverride>(ZERO_OVERRIDE); // retry overrides of this profile; all 0 = follow the global policy
  const [testing, setTesting] = React.useState(false);
  const [saving, setSaving] = React.useState(false);
  const [models, setModels] = React.useState<string[]>([]);
  const [loadingModels, setLoadingModels] = React.useState(false);
  const [modelsOpen, setModelsOpen] = React.useState(false);

  // Fills the form from the given profile every time it opens (defaults for a new one). Closing and
  // opening the drawer is a clean start with nothing left from the previous profile.
  React.useEffect(() => {
    if (!open) return;
    setName(profile?.name ?? "");
    setFormat(profile?.format === "openai" || profile?.format === "openai-responses" ? profile.format : "anthropic");
    setModel(profile?.model ?? "");
    setBaseUrl(profile?.base_url ?? "");
    setProxy(profile?.proxy ?? "");
    setRps(String(profile?.rate_per_second ?? 0));
    setRpm(String(profile?.rate_per_minute ?? 0));
    setCw(String(profile?.context_window_k ?? 0));
    setThinkingType(fromStore(profile?.thinking_type));
    setEffort(fromStore(profile?.reasoning_effort));
    setPriority(String(profile?.priority ?? 0));
    setPoolExclude(profile?.pool_exclude ?? false);
    setStreaming(profile?.streaming ?? true);
    setMaxTokens(String(profile?.max_tokens ?? 0));
    setMaxTokensField(fromStore(profile?.max_tokens_field));
    setSessionHeaderKey(profile?.session_header_key ?? "");
    setRetry(profile?.retry ?? ZERO_OVERRIDE);
    setApiKey("");
    setKeyHint(profile?.api_key_hint ?? "");
    setModels([]);
    setModelsOpen(false);
  }, [open, profile]);

  const profileId = profile ? Number(profile.id) : undefined;

  function fillOllama() {
    setName((n) => n || "Ollama");
    setFormat("openai");
    setBaseUrl(OLLAMA_URL);
    setApiKey("");
    setModel("");
    setModels([]);
  }

  async function loadModels() {
    if (loadingModels) return;
    setLoadingModels(true);
    setModels([]);
    try {
      const r = await api.fetchLLMModels(format, baseUrl, apiKey, proxy, profileId);
      if (r.ok && r.models && r.models.length > 0) {
        setModels(r.models);
        setModelsOpen(true);
        toast.success(t(`${r.models.length} models loaded`, `${r.models.length} modelos carregados`));
      } else {
        toast.error(t(`Could not load models: ${r.error ?? t("No models returned", "Nenhum modelo retornado")}`, `Falha ao carregar modelos: ${r.error ?? t("No models returned", "Nenhum modelo retornado")}`));
      }
    } catch (e) {
      toast.error(t(`Error loading models: ${(e as Error).message}`, `Erro ao carregar modelos: ${(e as Error).message}`));
    } finally {
      setLoadingModels(false);
    }
  }

  async function testConnection() {
    if (testing) return;
    setTesting(true);
    try {
      // Test with the thinking parameters the profile will really use, so a model that does not
      // support the field fails here and not in the middle of a task. The profile id is sent so the
      // stored Key is used when the Key box is empty.
      const r = await api.testLLM(
        format,
        model,
        baseUrl,
        apiKey,
        proxy,
        toStore(thinkingType),
        toStore(effort),
        profileId,
        streaming,
        sessionHeaderKey.trim(),
      );
      // Show the reply too: seeing that the model really said something is what makes the test equal
      // to a working conversation.
      if (r.ok) {
        toast.success(t(`Connected · ${r.latency_ms ?? "?"}ms · ${r.model ?? model}`, `Conectado · ${r.latency_ms ?? "?"}ms · ${r.model ?? model}`), {
          description: r.reply ? t(`Reply: ${r.reply}`, `Resposta: ${r.reply}`) : undefined,
        });
        // Ollama tells the context it really loaded: the compaction must work with that number.
        if (r.context_tokens) {
          const k = Math.max(1, Math.floor(r.context_tokens / 1000));
          if (!Number(cw) || Number(cw) > k) setCw(String(k));
          if (r.context_tokens < MIN_CONTEXT_TOKENS)
            toast.warning(
              t(
                `Ollama loaded this model with only ${r.context_tokens} tokens of context`,
                `O Ollama carregou este modelo com só ${r.context_tokens} tokens de contexto`,
              ),
              {
                duration: 15000,
                description: t(
                  "The Agents need at least 32000, better 64000. Ollama cuts the rest without an error. Start it with OLLAMA_CONTEXT_LENGTH=64000 and test again.",
                  "Os Agents precisam de pelo menos 32000, melhor 64000. O Ollama corta o resto sem dar erro. Inicie com OLLAMA_CONTEXT_LENGTH=64000 e teste de novo.",
                ),
              },
            );
        }
      } else toast.error(t(`Connection failed: ${r.error ?? t("unknown", "desconhecido")}`, `Falha na conexão: ${r.error ?? t("unknown", "desconhecido")}`));
    } catch (e) {
      toast.error(t(`Test error: ${(e as Error).message}`, `Erro no teste: ${(e as Error).message}`));
    } finally {
      setTesting(false);
    }
  }

  async function save() {
    if (!name.trim() || !model.trim()) {
      toast.error(t("Enter a name and a model", "Informe nome e modelo"));
      return;
    }
    if (saving) return;
    setSaving(true);
    try {
      const { id } = await api.saveLLMProfile({
        ...(profile ? { id: Number(profile.id) } : {}),
        name: name.trim(),
        format,
        model: model.trim(),
        base_url: baseUrl.trim(),
        proxy: proxy.trim(),
        api_key: apiKey,
        rate_per_second: Number(rps) || 0,
        rate_per_minute: Number(rpm) || 0,
        context_window_k: Number(cw) || 0,
        thinking_type: toStore(thinkingType),
        reasoning_effort: toStore(effort),
        priority: Number(priority) || 0,
        pool_exclude: poolExclude,
        streaming,
        max_tokens: Math.max(0, Number(maxTokens) || 0),
        // The field name option only makes sense for openai (Chat Completions); any other format goes
        // back to the default. The backend normalizes it again; this just keeps the UI from sending
        // contradictory values.
        max_tokens_field: format === "openai" ? toStore(maxTokensField) : "",
        session_header_key: sessionHeaderKey.trim(),
        retry,
      });
      if (isNew) toast.success(t(`Created: ${name.trim()} (use "Set as active" on the card to enable it)`, `Criada: ${name.trim()} (use "Ativar" no card)`));
      else toast.success(profile?.is_default ? t("Saved; the active config applies immediately, no restart needed", "Salvo; a config ativa vale na hora, sem reiniciar") : t("Saved", "Salvo"));
      onSaved(String(id));
      onOpenChange(false);
    } catch (e) {
      toast.error(t(`Save failed: ${(e as Error).message}`, `Falha ao salvar: ${(e as Error).message}`));
    } finally {
      setSaving(false);
    }
  }

  return (
    <Sheet open={open} onOpenChange={onOpenChange}>
      <SheetContent
        side="right"
        className="flex flex-col gap-0 p-0 data-[side=right]:min-w-[420px] data-[side=right]:sm:max-w-xl"
      >
        <SheetHeader className="px-4">
          <SheetTitle className="flex items-center gap-2">
            {isNew ? t("New model config", "Nova config de modelo") : t(`Edit: ${profile?.name}`, `Editar: ${profile?.name}`)}
            {profile?.is_default && (
              <Badge variant="outline" className="border-amber-400/50 text-amber-500">
                {t("In use", "Ativa")}
              </Badge>
            )}
          </SheetTitle>
          <SheetDescription>
            {isNew
              ? t("A new config is not activated automatically; use \"Set as active\" on the card.", "Config nova não é ativada sozinha; use \"Ativar\" no card.")
              : t("Save after editing; saving the active config applies to all Agents at once.", "Salve depois de editar; a config ativa passa a valer para todos os Agents na hora.")}
          </SheetDescription>
        </SheetHeader>

        <div className="flex min-h-0 flex-1 flex-col gap-4 overflow-y-auto px-4 pb-4">
          {isNew && (
            <div className="flex items-center justify-between gap-4 rounded-lg border p-3">
              <p className="text-muted-foreground text-xs">
                {t(
                  "Model on this machine: with Ollama already running, no API Key is needed and the task data does not leave the machine.",
                  "Modelo nesta máquina: com o Ollama já rodando, não precisa de API Key e os dados da tarefa não saem da máquina.",
                )}
              </p>
              <Button type="button" variant="outline" size="sm" className="shrink-0" onClick={fillOllama}>
                {t("Use Ollama", "Usar Ollama")}
              </Button>
            </div>
          )}
          <div className="grid gap-4 sm:grid-cols-2">
            <div className="grid gap-2">
              <Label htmlFor="p-name">{t("Name", "Nome")}</Label>
              <Input
                id="p-name"
                placeholder={t("e.g. OpenAI production", "ex.: OpenAI produção")}
                value={name}
                onChange={(e) => setName(e.target.value)}
              />
            </div>
            <div className="grid gap-2">
              <Label>{t("Format", "Formato")}</Label>
              <Select value={format} onValueChange={(v) => setFormat(v as "anthropic" | "openai" | "openai-responses")}>
                <SelectTrigger>
                  <SelectValue placeholder={t("Choose a format", "Escolha o formato")} />
                </SelectTrigger>
                <SelectContent>
                  <SelectItem value="anthropic">Anthropic</SelectItem>
                  <SelectItem value="openai">OpenAI (Chat Completions)</SelectItem>
                  <SelectItem value="openai-responses">OpenAI (Responses API)</SelectItem>
                </SelectContent>
              </Select>
            </div>
          </div>

          <div className="grid gap-2">
            <Label htmlFor="p-model">{t("Model", "Modelo")}</Label>
            <div className="flex gap-2">
              <Input
                id="p-model"
                className="font-mono"
                placeholder="claude-opus-4-8"
                value={model}
                onChange={(e) => setModel(e.target.value)}
              />
              {/* modal: this Popover's content is portaled to <body>, outside the Sheet's scroll lock;
                  without modal the list renders but does not scroll. With it the Popover holds the
                  topmost scroll lock. */}
              <Popover open={modelsOpen} onOpenChange={setModelsOpen} modal>
                <PopoverTrigger asChild>
                  <Button
                    type="button"
                    variant="outline"
                    size="icon"
                    className="shrink-0"
                    disabled={loadingModels}
                    onClick={loadModels}
                    title={t("Load available models from the API", "Carregar modelos pela API")}
                  >
                    {loadingModels ? <Loader2Icon className="animate-spin" /> : <RefreshCwIcon />}
                  </Button>
                </PopoverTrigger>
                {models.length > 0 && (
                  <PopoverContent className="max-h-72 w-72 gap-0 overflow-y-auto overscroll-contain p-1" align="end">
                    {models.map((m) => (
                      <button
                        key={m}
                        type="button"
                        className="w-full shrink-0 rounded-md px-2 py-1.5 text-left font-mono text-xs hover:bg-accent hover:text-accent-foreground"
                        onClick={() => {
                          setModel(m);
                          setModelsOpen(false);
                        }}
                      >
                        {m}
                      </button>
                    ))}
                  </PopoverContent>
                )}
              </Popover>
            </div>
          </div>

          <div className="grid gap-2">
            <Label htmlFor="p-base-url">{t("Base URL (optional)", "Base URL (opcional)")}</Label>
            <Input
              id="p-base-url"
              className="font-mono"
              placeholder="https://api.openai.com/v1"
              value={baseUrl}
              onChange={(e) => setBaseUrl(e.target.value)}
            />
          </div>

          <div className="grid gap-2">
            <Label htmlFor="p-proxy">{t("Proxy (optional)", "Proxy (opcional)")}</Label>
            <Input
              id="p-proxy"
              className="font-mono"
              placeholder="socks5://user:pass@127.0.0.1:1080 · http://127.0.0.1:8080"
              value={proxy}
              onChange={(e) => setProxy(e.target.value)}
            />
            <p className="text-muted-foreground text-xs">
              {t("Only outbound LLM requests use this proxy; http/https/socks5, credentials allowed (e.g. socks5://user:pass@host:port, URL-encode special characters); empty means direct.", "Só as requests ao LLM usam este proxy; http/https/socks5, pode ter usuário e senha (ex.: socks5://user:pass@host:port, com URL encode nos caracteres especiais); vazio = conexão direta.")}
            </p>
          </div>

          <div className="grid gap-2">
            <Label htmlFor="p-session-header">{t("Custom session header (optional)", "Header de sessão personalizado (opcional)")}</Label>
            <Input
              id="p-session-header"
              className="font-mono"
              placeholder={t("e.g. x-session-id (empty = not sent)", "ex.: x-session-id (vazio = não envia)")}
              value={sessionHeaderKey}
              onChange={(e) => setSessionHeaderKey(e.target.value)}
            />
            <p className="text-muted-foreground text-xs">
              {t("With a header name set, every request carries it, filled with ", "Com o nome preenchido, toda request leva esse header, com o ")}<b>{t("the current session id", "session id atual")}</b>{t(" (chat sessions like conv-12, workers like exp3-worker-i87). For gateways that do prompt caching / sticky routing by session-id header; stable within a session, different across sessions. Empty sends nothing.", " (chat como conv-12, worker como exp3-worker-i87). Para gateways que fazem prompt cache / sticky routing por header de session-id; fixo na sessão e diferente entre sessões. Vazio não envia.")}
            </p>
          </div>

          <div className="grid gap-2">
            <Label htmlFor="p-api-key">API Key</Label>
            <Input
              id="p-api-key"
              type="password"
              placeholder={keyHint ? t(`Set (${keyHint}); leave empty to keep`, `Definida (${keyHint}); vazio mantém`) : "sk-…"}
              value={apiKey}
              onChange={(e) => setApiKey(e.target.value)}
            />
            <p className="text-muted-foreground text-xs">
              {t(
                "Not needed when the Base URL is on this machine or on the local network (Ollama, LM Studio, vLLM…).",
                "Não precisa quando a Base URL está nesta máquina ou na rede local (Ollama, LM Studio, vLLM…).",
              )}
            </p>
          </div>

          <div className="grid gap-4 sm:grid-cols-3">
            <div className="grid gap-2">
              <Label htmlFor="p-rps">{t("Rate limit per second", "Limite por segundo")}</Label>
              <Input id="p-rps" type="number" min={0} value={rps} onChange={(e) => setRps(e.target.value)} />
            </div>
            <div className="grid gap-2">
              <Label htmlFor="p-rpm">{t("Rate limit per minute", "Limite por minuto")}</Label>
              <Input id="p-rpm" type="number" min={0} value={rpm} onChange={(e) => setRpm(e.target.value)} />
            </div>
            <div className="grid gap-2">
              <Label htmlFor="p-cw">{t("Context window (K)", "Janela de contexto (K)")}</Label>
              <Input
                id="p-cw"
                type="number"
                min={0}
                max={1000}
                value={cw}
                onChange={(e) => setCw(e.target.value)}
                placeholder="200"
              />
            </div>
          </div>
          <p className="-mt-2 text-muted-foreground text-xs">
            {t("Rate limit 0 = none, shared by all Agents. Context window in K (thousand tokens), 0 = default 200K, max 1000 (1M); too high and compaction never triggers.", "Limite 0 = sem limite, compartilhado por todos os Agents. Janela em K (mil tokens), 0 = padrão 200K, máximo 1000 (1M); alta demais e a compactação não dispara.")}
          </p>

          <div className="grid gap-3 rounded-lg border p-3">
            <div className="flex items-center justify-between gap-4">
              <div className="grid gap-0.5">
                <Label htmlFor="p-priority" className="text-sm">
                  {t("Rotation priority", "Prioridade na rotação")}
                </Label>
                <p className="text-muted-foreground text-xs">
                  {t("Higher is picked first; the active config is always first regardless. Equal priorities take turns, spreading the quota.", "Maior é escolhida antes; a ativa é sempre a primeira. Prioridades iguais se revezam, dividindo a cota.")}
                </p>
              </div>
              <Input
                id="p-priority"
                type="number"
                className="w-24 shrink-0"
                value={priority}
                onChange={(e) => setPriority(e.target.value)}
              />
            </div>
            <div className="flex items-center justify-between gap-4 border-t pt-3">
              <div className="grid gap-0.5">
                <Label className="text-sm">{t("Out of rotation", "Fora da rotação")}</Label>
                <p className="text-muted-foreground text-xs">
                  {t("When on it is not used as a failover target (Agents / tasks can still pick it). Good for an expensive config reserved for one Agent.", "Ligado, não é usada como destino de failover (Agents / tarefas ainda podem escolhê-la). Boa para uma config cara reservada a um Agent.")}
                </p>
              </div>
              <Switch checked={poolExclude} onCheckedChange={setPoolExclude} aria-label={t("Out of rotation", "Fora da rotação")} />
            </div>
            <div className="flex items-center justify-between gap-4 border-t pt-3">
              <div className="grid gap-0.5">
                <Label className="text-sm">{t("Streaming output · streaming", "Saída em stream · streaming")}</Label>
                <p className="text-muted-foreground text-xs">
                  {t("On (default) uses streaming SSE with live progress and live token counts. Off uses a true non-streaming call (stream:false, full response at once), which avoids gateways with poor SSE (empty frames / lost thinking) but loses live progress.", "Ligado (padrão) usa SSE, com progresso e contagem de tokens ao vivo. Desligado faz chamada sem stream (stream:false, resposta de uma vez), contorna gateways com SSE ruim (frames vazios / thinking perdido), mas sem progresso ao vivo.")}
                </p>
              </div>
              <Switch checked={streaming} onCheckedChange={setStreaming} aria-label={t("Streaming", "Streaming")} />
            </div>
          </div>

          <div className="grid gap-3 rounded-lg border p-3">
            <div className="flex items-center justify-between gap-4">
              <div className="grid gap-0.5">
                <Label htmlFor="p-max-tokens" className="text-sm">
                  {t("Output limit · max tokens", "Limite de saída · max tokens")}
                </Label>
                <p className="text-muted-foreground text-xs">
                  {t("Maximum tokens per reply, sent with every request. 0 (default) does not send the field and the server default applies. Different from the context window above, which is the model's total capacity and only used locally for compaction. Too small truncates reasoning models before any answer.", "Máximo de tokens por resposta, enviado em toda request. 0 (padrão) não envia o campo e vale o do servidor. É diferente da janela de contexto, que é a capacidade total do modelo e só serve para calcular a compactação. Muito baixo corta modelos de raciocínio antes de responder.")}
                </p>
              </div>
              <Input
                id="p-max-tokens"
                type="number"
                min={0}
                className="w-28 shrink-0"
                value={maxTokens}
                onChange={(e) => setMaxTokens(e.target.value)}
                placeholder="0"
              />
            </div>
            <div className="flex items-center justify-between gap-4 border-t pt-3">
              <div className="grid gap-0.5">
                <Label className="text-sm">{t("Limit field name", "Nome do campo de limite")}</Label>
                <p className="text-muted-foreground text-xs">{MAX_TOKENS_FIELD_HINTS[format]}</p>
              </div>
              <Select
                value={format === "openai" ? maxTokensField : NONE}
                onValueChange={setMaxTokensField}
                disabled={format !== "openai"}
              >
                <SelectTrigger className="w-56 shrink-0">
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  {MAX_TOKENS_FIELDS.map((o) => (
                    <SelectItem key={o.value} value={o.value}>
                      {o.label}
                    </SelectItem>
                  ))}
                </SelectContent>
              </Select>
            </div>
          </div>

          <div className="grid gap-3 rounded-lg border p-3">
            <div className="flex items-center justify-between gap-4">
              <div className="grid gap-0.5">
                <Label className="text-sm">{t("Thinking switch · thinking.type", "Chave de thinking · thinking.type")}</Label>
                <p className="text-muted-foreground text-xs">
                  {t("Whether to send the thinking field. Don't send = omit it (for models such as MiniMax that do not support it); off = send disabled; on = send enabled. Independent of the effort below.", "Se envia o campo thinking. Não enviar = omite (para modelos como MiniMax que não suportam); desligado = envia disabled; ligado = envia enabled. Independente da intensidade abaixo.")}
                </p>
              </div>
              <Select value={thinkingType} onValueChange={setThinkingType}>
                <SelectTrigger className="w-32 shrink-0">
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  {THINKING_TYPES.map((o) => (
                    <SelectItem key={o.value} value={o.value}>
                      {o.label}
                    </SelectItem>
                  ))}
                </SelectContent>
              </Select>
            </div>
            <div className="flex items-center justify-between gap-4 border-t pt-3">
              <div className="grid gap-0.5">
                <Label className="text-sm">{t("Reasoning effort · reasoning_effort", "Intensidade de raciocínio · reasoning_effort")}</Label>
                <p className="text-muted-foreground text-xs">
                  {t("A separate effort level (OpenAI reasoning_effort / Anthropic output_config.effort). Some APIs have no thinking field and enable reasoning by effort alone, so it can be set without the switch.", "Nível separado (OpenAI reasoning_effort / Anthropic output_config.effort). Algumas APIs não têm campo thinking e ativam só pela intensidade, então dá para definir sem a chave.")}
                </p>
              </div>
              <Select value={effort} onValueChange={setEffort}>
                <SelectTrigger className="w-32 shrink-0">
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  {EFFORT_LEVELS.map((o) => (
                    <SelectItem key={o.value} value={o.value}>
                      {o.label}
                    </SelectItem>
                  ))}
                </SelectContent>
              </Select>
            </div>
          </div>

          <ProfileRetryFields value={retry} onChange={setRetry} />
        </div>

        <div className="flex gap-2 border-t px-4 py-3">
          <Button variant="outline" onClick={testConnection} disabled={testing}>
            {testing ? <Loader2Icon className="animate-spin" /> : <PlugZapIcon />}
            {testing ? t("Testing…", "Testando…") : t("Test connection", "Testar conexão")}
          </Button>
          <Button onClick={save} disabled={saving} className="flex-1">
            {saving && <Loader2Icon className="animate-spin" />}
            {!saving && (isNew ? <PlusIcon /> : <SaveIcon />)}
            {isNew ? t("New", "Nova") : t("Save", "Salvar")}
          </Button>
        </div>
      </SheetContent>
    </Sheet>
  );
}

// ─────────────────────────────────────────────────────────────────────────────

export default function LLMPage() {
  const [profiles, setProfiles] = React.useState<LLMProfile[]>([]);
  const [pool, setPool] = React.useState<LLMPoolStatus | null>(null);
  const [tab, setTab] = React.useState("profiles");
  const [poolOpen, setPoolOpen] = React.useState(false);
  // The open state and the content of the drawer are kept apart: editing does not change on close,
  // otherwise the title would flash from "Edit X" to "New" during the closing animation. editing =
  // null means new.
  const [editOpen, setEditOpen] = React.useState(false);
  const [editing, setEditing] = React.useState<LLMProfile | null>(null);
  const openEditor = React.useCallback((p: LLMProfile | null) => {
    setEditing(p);
    setEditOpen(true);
  }, []);

  const loadPool = React.useCallback(async () => {
    try {
      setPool(await api.llmPool());
    } catch {
      /* ignore */
    }
  }, []);

  const load = React.useCallback(async () => {
    try {
      setProfiles(await api.llmProfiles());
    } catch {
      /* ignore */
    }
    await loadPool();
  }, [loadPool]);

  React.useEffect(() => {
    void load();
  }, [load]);

  // The health badge on the card takes the failover state by profile id.
  const health = React.useMemo(() => {
    const m = new Map<string, LLMPoolMember>();
    for (const c of pool?.chain ?? []) m.set(c.profile_id, c);
    return m;
  }, [pool]);

  async function activate(id: string, name: string) {
    try {
      await api.activateLLMProfile(id);
      toast.success(t(`Activated: ${name}`, `Ativada: ${name}`));
      await load();
    } catch (e) {
      toast.error(t(`Activation failed: ${(e as Error).message}`, `Falha ao ativar: ${(e as Error).message}`));
    }
  }

  async function remove(p: LLMProfile) {
    if (p.is_default) {
      toast.error(t("The active config cannot be deleted", "Não dá para excluir a config ativa"));
      return;
    }
    try {
      await api.deleteLLMProfile(p.id);
      toast.success(t(`Deleted: ${p.name}`, `Excluído: ${p.name}`));
      await load();
    } catch (e) {
      toast.error(t(`Delete failed: ${(e as Error).message}`, `Falha ao excluir: ${(e as Error).message}`));
    }
  }

  const poolOn = pool?.enabled ?? false;

  return (
    <div className="flex flex-1 flex-col gap-4 md:gap-6">
      <div className="flex flex-wrap items-start justify-between gap-3">
        <div>
          <h1 className="font-semibold text-xl tracking-tight">LLM</h1>
          <p className="text-muted-foreground text-sm">
            {t("Format / model / rate limit configs shared by all Agents. Click a card to edit; the star marks the active one.", "Configs de formato / modelo / limite usadas por todos os Agents. Clique no card para editar; a estrela marca a ativa.")}
          </p>
        </div>
        <div className="flex items-center gap-2">
          <Button size="sm" variant="outline" onClick={() => setPoolOpen(true)}>
            <ZapIcon />{t(" Rotation settings", " Rotação")}
            {poolOn && (
              <Badge variant="outline" className="ml-1 border-emerald-500/50 text-emerald-600 dark:text-emerald-400">
                {t("On", "Ligada")}
              </Badge>
            )}
          </Button>
          <Button size="sm" variant="outline" onClick={() => openEditor(null)}>
            <PlusIcon />{t(" New", " Nova")}
          </Button>
        </div>
      </div>

      <Tabs value={tab} onValueChange={setTab} className="flex-1">
        <TabsList>
          <TabsTrigger value="profiles">{t("Model settings", "Configurar modelo")}</TabsTrigger>
          <TabsTrigger value="assistant">{t("Claude Code / Codex (no API key)", "Claude Code / Codex (sem API key)")}</TabsTrigger>
          <TabsTrigger value="retry">{t("Retry and backoff", "Retry e backoff")}</TabsTrigger>
        </TabsList>

        <TabsContent value="profiles" className="mt-4">
          <div className="grid grid-cols-1 gap-4 md:grid-cols-2 xl:grid-cols-3">
            {profiles.map((p) => {
              const h = healthOf(p, health.get(p.id));
              return (
                // biome-ignore lint/a11y/useSemanticElements: the card has its own action buttons; a native <button> would nest buttons (invalid HTML)
                <Card
                  key={p.id}
                  role="button"
                  tabIndex={0}
                  onClick={() => openEditor(p)}
                  onKeyDown={(e) => {
                    if (e.key === "Enter" || e.key === " ") {
                      e.preventDefault();
                      openEditor(p);
                    }
                  }}
                  className={cn(
                    "cursor-pointer gap-0 py-4 outline-none transition-colors hover:border-foreground/30",
                    p.is_default && "border-amber-400/50 bg-amber-400/5",
                  )}
                >
                  <CardContent className="grid gap-2 px-4">
                    <div className="flex items-start gap-2">
                      <StarIcon
                        className={cn(
                          "mt-0.5 size-4 shrink-0",
                          p.is_default ? "fill-amber-400 text-amber-400" : "text-muted-foreground",
                        )}
                      />
                      <div className="min-w-0 flex-1">
                        <div className="flex flex-wrap items-center gap-2">
                          <span className="truncate font-medium text-sm">{p.name}</span>
                          <Badge variant="outline" className="uppercase">
                            {p.format}
                          </Badge>
                          <Badge variant="outline" className={cn("ml-auto", h.cls)} title={h.hint}>
                            {h.label}
                          </Badge>
                        </div>
                        <code className="mt-1 block truncate font-mono text-muted-foreground text-xs">{p.model}</code>
                      </div>
                    </div>

                    <div className="flex flex-wrap gap-x-3 gap-y-0.5 pl-6 text-muted-foreground text-xs">
                      {p.api_key_hint && <span>{p.api_key_hint}</span>}
                      <span>
                        {p.rate_per_second}/s · {p.rate_per_minute}/min
                      </span>
                      {p.proxy && <span className="truncate">{t("Proxy ", "Proxy ")}{p.proxy}</span>}
                      {p.reasoning_effort && (
                        <span>{t("Thinking ", "Thinking ")}{p.reasoning_effort === "off" ? t("Off", "Desligado") : p.reasoning_effort}</span>
                      )}
                      {/* The two failover fields only matter while it is on; they take no space when it
                          is off */}
                      {poolOn &&
                        !p.is_default &&
                        (p.pool_exclude ? <span>{t("Out of rotation", "Fora da rotação")}</span> : <span>{t("Priority ", "Prioridade ")}{p.priority ?? 0}</span>)}
                    </div>

                    <div className="mt-1 flex gap-2">
                      <Button
                        size="sm"
                        variant="outline"
                        className="flex-1"
                        disabled={p.is_default}
                        onClick={(e) => {
                          e.stopPropagation();
                          void activate(p.id, p.name);
                        }}
                      >
                        {p.is_default ? t("Active", "Ativa") : t("Set as active", "Ativar")}
                      </Button>
                      <Button
                        size="icon"
                        variant="outline"
                        aria-label={t("Delete config", "Excluir config")}
                        onClick={(e) => {
                          e.stopPropagation();
                          void remove(p);
                        }}
                      >
                        <Trash2Icon className="text-destructive" />
                      </Button>
                    </div>
                  </CardContent>
                </Card>
              );
            })}
            {profiles.length === 0 && (
              <div className="col-span-full rounded-lg border border-dashed p-10 text-center text-muted-foreground text-sm">
                {t("No model config yet; click \"New\" at the top right to create one.", "Nenhuma config de modelo; clique em \"Nova\" no canto superior direito.")}
                <p className="mt-2">
                  {t("No API key? ", "Sem API key? ")}
                  <button type="button" className="text-foreground underline underline-offset-4" onClick={() => setTab("assistant")}>
                    {t("Connect Claude Code, Codex or another assistant", "Conecte o Claude Code, o Codex ou outro assistente")}
                  </button>
                </p>
              </div>
            )}
          </div>
        </TabsContent>

        <TabsContent value="assistant" className="mt-4">
          <AssistantPanel />
        </TabsContent>

        <TabsContent value="retry" className="mt-4">
          <RetryPolicyPanel />
        </TabsContent>
      </Tabs>

      <ProfileSheet profile={editing} open={editOpen} onOpenChange={setEditOpen} onSaved={() => void load()} />
      <PoolSheet open={poolOpen} onOpenChange={setPoolOpen} pool={pool} onReload={loadPool} />
    </div>
  );
}
