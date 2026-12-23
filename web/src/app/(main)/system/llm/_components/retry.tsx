"use client";

import { t } from "@/i18n";
// Shared parts of the LLM retry settings: "attempts + interval" for each of the five retry layers.
//
// From the inside out: connection (SDK) → empty response (SDK) → same-provider safe window → failover
// breaker → intent rerun.
// The first three follow the endpoint, so every model profile can override the global default; the
// last two belong to the process and only exist globally.
//
// Every field follows the same "empty = not set" rule as db.RetryRule in the backend:
//   attempts   empty/0 = built-in default | -1 = turn this layer off | >0 = this many
//   interval   empty/0 = the layer's own exponential backoff | >0 = this fixed number of ms

import * as React from "react";

import { Loader2Icon, SaveIcon } from "lucide-react";
import { toast } from "sonner";

import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { api } from "@/lib/api";
import type { LLMRetryOverride, LLMRetryPolicy, LLMRetryRule } from "@/lib/types";

export const ZERO_RULE: LLMRetryRule = { attempts: 0, interval_ms: 0 };
export const ZERO_OVERRIDE: LLMRetryOverride = {
  connect: ZERO_RULE,
  empty: ZERO_RULE,
  stream: ZERO_RULE,
};
const ZERO_POLICY: LLMRetryPolicy = {
  ...ZERO_OVERRIDE,
  breaker: ZERO_RULE,
  intent: ZERO_RULE,
};

type LayerMeta = {
  title: string;
  /** where this retry happens and who does it */
  where: string;
  /** which errors reach this layer, down to the status code, so nobody has to guess */
  trigger: string;
  /**
   * errors that look alike but do NOT reach this layer, so an apparent lack of effect is not taken for
   * a bug
   */
  skips?: string;
  desc: string;
  attemptsLabel: string;
  /** default when attempts is empty, for the placeholder */
  defAttempts: number;
  /** default strategy when the interval is empty, for the placeholder */
  defInterval: string;
  /** what -1 attempts means */
  offHint: string;
};

export const RETRY_LAYERS = {
  connect: {
    title: t("Connection retry", "Retry de conexão"),
    where: t("SDK · before a 200", "SDK · antes do 200"),
    trigger:
      t("Cannot connect or no 200 yet: network errors such as connection reset / read-write timeout / DNS failure, plus HTTP 408, 429, 500, 502, 503, 504.", "Sem conexão ou sem 200 ainda: erros de rede como connection reset / timeout / falha de DNS, além de HTTP 408, 429, 500, 502, 503, 504."),
    skips: t("Other status codes (400 / 401 / 403 / 404 / 413 / 422 …) are definitive rejections; resending fails the same way, so they are raised.", "Os demais status (400 / 401 / 403 / 404 / 413 / 422 …) são recusas definitivas; reenviar falha igual, então o erro sobe."),
    desc: t("Resends the same request. Once the stream has started (200 received), a drop is no longer handled here.", "Reenvia a mesma request. Depois que o stream começa (200 recebido), uma queda não é mais tratada aqui."),
    attemptsLabel: t("Retries", "Tentativas"),
    defAttempts: 3,
    defInterval: t("0.5s→1s→2s exponential (max 8s)", "Exponencial 0.5s→1s→2s (máx. 8s)"),
    offHint: t("-1 = no retries, fail immediately", "-1 = sem retry, falha na hora"),
  },
  empty: {
    title: t("Empty response retry", "Retry de resposta vazia"),
    where: t("SDK · openai format only", "SDK · só formato openai"),
    trigger:
      t("HTTP 200 with a normal stop finish_reason but no content block at all: empty gateway frames, dropped thinking fields and sampling hiccups look like this.", "HTTP 200 com finish_reason stop normal, mas sem nenhum bloco de conteúdo: frames vazios do gateway, campo de thinking perdido e falhas de sampling aparecem assim."),
    skips: t("Empty content caused by max_tokens truncation does not count (raise the output limit; resending hits it again).", "Vazio por corte de max_tokens não conta (aumente o limite de saída; reenviar bate de novo)."),
    desc: t("The whole prompt is resent, so it is expensive with long context; keep the number small.", "Reenvia o prompt inteiro, então é caro com contexto longo; mantenha o número baixo."),
    attemptsLabel: t("Retries", "Tentativas"),
    defAttempts: 2,
    defInterval: t("0.5s→1s→2s exponential (max 8s)", "Exponencial 0.5s→1s→2s (máx. 8s)"),
    offHint: t("-1 = pass the empty response through", "-1 = entrega a resposta vazia como está"),
  },
  stream: {
    title: t("Safe-window retry on the same provider", "Retry em janela segura no mesmo provider"),
    where: t("This project · before any output is delivered", "Este projeto · antes de entregar saída"),
    trigger:
      t("Failures after the stream is established (200 received): mid-stream disconnect, provider overloaded, in-stream 429 / 5xx error events, before any token reaches the caller.", "Falhas depois do stream aberto (200): desconexão no meio, provider overloaded, eventos 429 / 5xx no stream, antes de qualquer token chegar a quem chamou."),
    skips:
      t("Exhausted quota (402 / insufficient_quota, rotation switches config), context too long (413 / context length, handled by compaction) and definitive 400 / 401 / 403 / 404 / 422 are not retried.", "Cota esgotada (402 / insufficient_quota, a rotação troca de config), contexto longo demais (413 / context length, vai para compactação) e recusas 400 / 401 / 403 / 404 / 422 não têm retry."),
    desc: t("Replays the same request on the same config. Nothing was delivered yet, so no model output or tool run is duplicated.", "Repete a mesma request na mesma config. Como nada foi entregue, não duplica saída nem execução de tool."),
    attemptsLabel: t("Retries", "Tentativas"),
    defAttempts: 2,
    defInterval: t("0.5s→1s exponential (max 4s)", "Exponencial 0.5s→1s (máx. 4s)"),
    offHint: t("-1 = hand a broken stream straight to the outer intent rerun", "-1 = stream quebrado vai direto para a repetição da intenção"),
  },
  breaker: {
    title: t("Rotation circuit breaker", "Circuit breaker da rotação"),
    where: t("This project · process-wide, one for all", "Este projeto · nível do processo, um só"),
    trigger:
      t("Trips when consecutive transient failures (429, 5xx, network errors) reach the threshold; definitive ones such as no balance (402), bad key (401 / 403) or unknown model (404) trip on the first occurrence.", "Abre quando falhas transitórias seguidas (429, 5xx, rede) chegam ao limite; as definitivas, como sem saldo (402), chave inválida (401 / 403) ou modelo inexistente (404), abrem já na primeira."),
    skips: t("One success resets the count, so an occasionally flaky config does not slowly accumulate into a trip.", "Um sucesso zera a contagem, então uma config que falha de vez em quando não acumula até abrir."),
    desc: t("After tripping it cools down and rotation skips this config. State is persisted across restarts.", "Depois de abrir, entra em cooldown e a rotação pula a config. O estado fica salvo no banco."),
    attemptsLabel: t("Consecutive failures to trip", "Falhas seguidas para abrir"),
    defAttempts: 3,
    defInterval: t("1min→5min→30min steps", "Degraus 1min→5min→30min"),
    offHint: t("-1 = never trip on transient failures (definitive ones still trip)", "-1 = falha transitória nunca abre (definitiva continua abrindo)"),
  },
  intent: {
    title: t("Intent rerun", "Repetição da intenção"),
    where: t("This project · process-wide, one for all", "Este projeto · nível do processo, um só"),
    trigger:
      t("None of the earlier layers caught it: the worker ends with model_error, either because inner retries are used up or the stream broke after output had started (replay is unsafe, so it starts over).", "Nenhuma camada anterior resolveu: o worker termina com model_error, por esgotar os retries internos ou porque o stream caiu depois de começar a saída (repetir é inseguro, então recomeça)."),
    skips: t("Exhausted quota is already handled by rotation and is not rerun here; a paused / stopped / wrapping-up task yields at once without consuming backoff time.", "Cota esgotada já é tratada pela rotação; tarefa pausada / encerrada / finalizando sai na hora, sem gastar backoff."),
    desc: t("Runs the whole intent again. It is the outermost layer, so one rerun multiplies all inner attempts again.", "Roda a intenção inteira de novo. É a camada mais externa: cada repetição multiplica todas as tentativas internas."),
    attemptsLabel: t("Reruns", "Repetições"),
    defAttempts: 2,
    defInterval: t("fixed 3s", "3s fixos"),
    offHint: t("-1 = no rerun, the intent is marked blocked", "-1 = não repete, a intenção vira blocked"),
  },
} satisfies Record<string, LayerMeta>;

type LayerKey = keyof typeof RETRY_LAYERS;

/** Milliseconds in plain words, only echoed next to the input so nobody has to count zeros. */
function humanMs(ms: number) {
  if (!Number.isFinite(ms) || ms <= 0) return "";
  if (ms < 1000) return `${ms}ms`;
  if (ms < 60_000) return `${Number((ms / 1000).toFixed(2))}s`;
  return `${Number((ms / 60_000).toFixed(2))}min`;
}

/**
 * Controlled number input: empty string ↔ 0; intermediate states ("-", "1e") stay local and do not
 * bother the parent.
 */
function NumField({
  id,
  value,
  onChange,
  placeholder,
  min,
}: {
  id: string;
  value: number;
  onChange: (n: number) => void;
  placeholder: string;
  min: number;
}) {
  const [text, setText] = React.useState(value === 0 ? "" : String(value));
  // Follows when the parent replaces the whole set of values (policy loaded, another profile). Typing
  // never gets here, since value already equals the parsed local text.
  React.useEffect(() => {
    const incoming = value === 0 ? "" : String(value);
    setText((cur) => (Number(cur || 0) === value ? cur : incoming));
  }, [value]);
  return (
    <Input
      id={id}
      type="number"
      min={min}
      className="w-28 shrink-0"
      value={text}
      placeholder={placeholder}
      onChange={(e) => {
        setText(e.target.value);
        const n = Number(e.target.value);
        onChange(e.target.value.trim() === "" || !Number.isFinite(n) ? 0 : Math.trunc(n));
      }}
    />
  );
}

/**
 * The two knobs of one retry layer. idPrefix keeps each label's htmlFor unique when it appears several
 * times on a page.
 */
export function RetryRuleFields({
  layer,
  idPrefix,
  value,
  onChange,
  compact,
}: {
  layer: LayerKey;
  idPrefix: string;
  value: LLMRetryRule;
  onChange: (r: LLMRetryRule) => void;
  /**
   * true = compact version for the profile drawer: no long explanation, only the line about which
   * errors reach this layer
   */
  compact?: boolean;
}) {
  const meta = RETRY_LAYERS[layer];
  const human = humanMs(value.interval_ms);
  return (
    <div className={compact ? "grid gap-2" : "grid gap-3 rounded-lg border p-3"}>
      <div className="grid gap-0.5">
        <div className="flex flex-wrap items-baseline gap-2">
          <Label className="text-sm">{meta.title}</Label>
          <span className="text-muted-foreground text-xs">{meta.where}</span>
        </div>
        {/* Which errors reach this layer, down to the status code: a knob with no visible effect
            usually means the error never gets here. */}
        <p className="text-muted-foreground text-xs">
          <span className="font-medium text-foreground">{t("Triggers", "Dispara")}</span>{t(": ", ": ")}{meta.trigger}
        </p>
        {!compact && meta.skips && (
          <p className="text-muted-foreground text-xs">
            <span className="font-medium text-foreground">{t("Not handled", "Não trata")}</span>{t(": ", ": ")}{meta.skips}
          </p>
        )}
        {!compact && <p className="text-muted-foreground text-xs">{meta.desc}</p>}
      </div>
      <div className="flex flex-wrap items-center gap-x-4 gap-y-2">
        <div className="flex items-center gap-2">
          <Label htmlFor={`${idPrefix}-${layer}-n`} className="text-muted-foreground text-xs">
            {meta.attemptsLabel}
          </Label>
          <NumField
            id={`${idPrefix}-${layer}-n`}
            min={-1}
            value={value.attempts}
            placeholder={t(`Default ${meta.defAttempts}`, `Padrão ${meta.defAttempts}`)}
            onChange={(n) => onChange({ ...value, attempts: n })}
          />
        </div>
        <div className="flex items-center gap-2">
          <Label htmlFor={`${idPrefix}-${layer}-ms`} className="text-muted-foreground text-xs">
            {t("Interval ms", "Intervalo ms")}
          </Label>
          <NumField
            id={`${idPrefix}-${layer}-ms`}
            min={0}
            value={value.interval_ms}
            placeholder={t("Default backoff", "Backoff padrão")}
            onChange={(n) => onChange({ ...value, interval_ms: n })}
          />
          <span className="text-muted-foreground text-xs">{human ? t(`Fixed ${human}`, `Fixo ${human}`) : meta.defInterval}</span>
        </div>
      </div>
      {!compact && <p className="text-muted-foreground text-xs">{t("Empty = default; ", "Vazio = padrão; ")}{meta.offHint}{t(".", ".")}</p>}
    </div>
  );
}

/** The three overrides in the model profile drawer (the layers that follow the endpoint). */
export function ProfileRetryFields({
  value,
  onChange,
}: {
  value: LLMRetryOverride;
  onChange: (o: LLMRetryOverride) => void;
}) {
  return (
    <div className="grid gap-3 rounded-lg border p-3">
      <div className="grid gap-0.5">
        <Label className="text-sm">{t("Retry override", "Override de retry")}</Label>
        <p className="text-muted-foreground text-xs">
          {t("Applies only to this config, overriding the global defaults in \"Retry and backoff\". Empty = follow global; -1 retries = turn the layer off; an interval replaces exponential backoff. Circuit breaker and intent rerun are process-wide and set only on the global page.", "Vale só para esta config, sobrepondo o padrão global de \"Retry e backoff\". Vazio = segue o global; -1 = desliga a camada; um intervalo substitui o backoff exponencial. Circuit breaker e repetição de intenção são globais e só se ajustam lá.")}
        </p>
      </div>
      {(["connect", "empty", "stream"] as const).map((k) => (
        <div key={k} className="border-t pt-3 first:border-t-0 first:pt-0">
          <RetryRuleFields
            compact
            layer={k}
            idPrefix="pf"
            value={value[k]}
            onChange={(r) => onChange({ ...value, [k]: r })}
          />
        </div>
      ))}
    </div>
  );
}

/** The "retry and backoff" tab: global defaults of the five layers. */
export function RetryPolicyPanel() {
  const [policy, setPolicy] = React.useState<LLMRetryPolicy>(ZERO_POLICY);
  const [loading, setLoading] = React.useState(true);
  const [saving, setSaving] = React.useState(false);

  const load = React.useCallback(async () => {
    setLoading(true);
    try {
      const p = await api.llmRetryPolicy();
      setPolicy({ ...ZERO_POLICY, ...p });
    } catch (e) {
      toast.error(t(`Could not read the retry policy: ${(e as Error).message}`, `Falha ao ler a política de retry: ${(e as Error).message}`));
    } finally {
      setLoading(false);
    }
  }, []);

  React.useEffect(() => {
    void load();
  }, [load]);

  async function save() {
    if (saving) return;
    setSaving(true);
    try {
      // The backend clamps out-of-range values and returns them; refreshing with the answer shows
      // exactly what was saved.
      const saved = await api.saveLLMRetryPolicy(policy);
      setPolicy({ ...ZERO_POLICY, ...saved });
      toast.success(t("Saved and in effect (the call in progress still uses the old values)", "Salvo e já valendo (a chamada em andamento usa os valores antigos)"));
    } catch (e) {
      toast.error(t(`Save failed: ${(e as Error).message}`, `Falha ao salvar: ${(e as Error).message}`));
    } finally {
      setSaving(false);
    }
  }

  const set = (k: LayerKey) => (r: LLMRetryRule) => setPolicy((p) => ({ ...p, [k]: r }));

  if (loading) {
    return (
      <div className="flex items-center gap-2 rounded-lg border border-dashed p-10 text-muted-foreground text-sm">
        <Loader2Icon className="size-4 animate-spin" />{t(" Loading retry policy…", " Carregando política de retry…")}
      </div>
    );
  }

  return (
    <div className="grid gap-4">
      <div className="rounded-lg border bg-muted/30 p-3 text-muted-foreground text-xs leading-relaxed">
        {t("A failed model call goes through five retry layers, from inner to outer: ", "A falha de uma chamada ao modelo passa por cinco camadas de retry, de dentro para fora: ")}
        <span className="text-foreground">{t(" connection → empty response → safe window on same provider → rotation breaker → intent rerun", " conexão → resposta vazia → janela segura no mesmo provider → circuit breaker → repetição da intenção")}</span>
        {t(". An outer layer runs only when the inner one is exhausted, so attempts are ", ". A camada externa só entra quando a interna esgota, então as tentativas se ")}
        <span className="text-foreground">{t("multiplied", "multiplicam")}</span>
        {t(": max everything out and one glitch can burn dozens of requests. Leaving all empty keeps current defaults, the same as without this page. The first three layers can be overridden per model config.", ": com tudo no máximo, uma instabilidade gasta dezenas de requests. Deixar tudo vazio mantém o padrão atual, igual a não ter esta tela. As três primeiras podem ser sobrepostas por config de modelo.")}
      </div>

      <div className="grid gap-3 md:grid-cols-2 xl:grid-cols-3">
        {(Object.keys(RETRY_LAYERS) as LayerKey[]).map((k) => (
          <RetryRuleFields key={k} layer={k} idPrefix="gl" value={policy[k]} onChange={set(k)} />
        ))}
      </div>

      <div className="flex gap-2">
        <Button onClick={save} disabled={saving}>
          {saving ? <Loader2Icon className="animate-spin" /> : <SaveIcon />}
          {t("Save", "Salvar")}
        </Button>
        <Button variant="outline" onClick={() => setPolicy(ZERO_POLICY)} disabled={saving}>
          {t("Restore all defaults", "Restaurar tudo")}
        </Button>
      </div>
    </div>
  );
}
