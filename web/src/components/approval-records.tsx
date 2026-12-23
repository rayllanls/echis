"use client";

import { dateLocale, t } from "@/i18n";
import * as React from "react";

import {
  BotIcon,
  CheckIcon,
  ChevronDownIcon,
  ChevronRightIcon,
  ClipboardListIcon,
  CopyIcon,
  RefreshCwIcon,
  ShieldAlertIcon,
  XIcon,
} from "lucide-react";
import { toast } from "sonner";

import { TablePagination } from "@/components/table-pagination";
import { Alert, AlertDescription } from "@/components/ui/alert";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Collapsible, CollapsibleContent, CollapsibleTrigger } from "@/components/ui/collapsible";
import { Empty, EmptyDescription, EmptyHeader, EmptyMedia, EmptyTitle } from "@/components/ui/empty";
import { Field, FieldGroup, FieldLabel } from "@/components/ui/field";
import { Select, SelectContent, SelectGroup, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
import { Skeleton } from "@/components/ui/skeleton";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table";
import { api } from "@/lib/api";
import type {
  InterceptApprovalFilter,
  InterceptApprovalRow,
  InterceptAudit,
  InterceptDetail,
  InterceptPending,
  InterceptReviewInput,
} from "@/lib/types";
import { cn } from "@/lib/utils";

function fmtTime(value?: string) {
  if (!value) return "—";
  return new Date(value).toLocaleString(dateLocale, {
    month: "2-digit",
    day: "2-digit",
    hour: "2-digit",
    minute: "2-digit",
    second: "2-digit",
  });
}

function source(row: InterceptApprovalRow) {
  if (row.decision_source) return row.decision_source;
  if (row.rule_id) return "rule";
  return row.reason?.startsWith("[model]") ? "model" : "unknown";
}

function originLabel(row: InterceptApprovalRow) {
  if (row.task_id) return row.task_id;
  if (row.conversation_id) return t(`Chat #${row.conversation_id}`, `Conversa #${row.conversation_id}`);
  return "—";
}

function ApprovalOrigin({ row, detail = false }: { row: InterceptApprovalRow; detail?: boolean }) {
  const [locating, setLocating] = React.useState(false);
  const label = detail && row.task_id ? t(`Task ${row.task_id}`, `Tarefa ${row.task_id}`) : originLabel(row);
  const query = new URLSearchParams({ approval: String(row.id) });
  let href: string | undefined;
  if (row.conversation_id) {
    query.set("c", String(row.conversation_id));
    href = `/chat?${query}`;
  } else if (row.task_id) {
    query.set("id", row.task_id);
    href = `/function/tasks/detail?${query}`;
  }
  return href ? (
    <a
      href={href}
      className="text-primary underline-offset-4 hover:underline"
      aria-label={t(`Locate the source of approval #${row.id}: ${label}`, `Localizar a origem da aprovação #${row.id}: ${label}`)}
      aria-busy={locating}
      onClick={async (e) => {
        e.stopPropagation();
        if (e.metaKey || e.ctrlKey || e.shiftKey || e.altKey) return;
        e.preventDefault();
        if (locating) return;
        setLocating(true);
        try {
          await api.interceptExecution(row.id, row.conversation_id ?? undefined);
          window.location.assign(href);
        } catch (error) {
          toast.error((error as Error).message || t("Cannot locate the matching execution", "Não foi possível localizar a execução"));
          setLocating(false);
        }
      }}
    >
      {label}
    </a>
  ) : (
    <span>{label}</span>
  );
}

function StatusBadge({ status }: { status: string }) {
  const labels: Record<string, string> = { pending: t("Pending approval", "Aguardando aprovação"), allowed: t("Allowed", "Permitido"), denied: t("Denied", "Negado"), timeout: t("Timed out", "Timeout") };
  let variant: "default" | "destructive" | "secondary" | "outline" = "outline";
  if (status === "allowed") variant = "default";
  if (status === "denied") variant = "destructive";
  if (status === "pending") variant = "secondary";
  return <Badge variant={variant}>{labels[status] ?? status}</Badge>;
}

function MatchCell({ row, showReason = true }: { row: InterceptApprovalRow; showReason?: boolean }) {
  const reason = row.reason?.replace(/^\[model\]\s*/, "");
  return (
    <div className="flex min-w-0 flex-col gap-1">
      {source(row) === "model" ? (
        <Badge variant="outline">
          <BotIcon />
          {t("Model decision", "Decisão do modelo")}
        </Badge>
      ) : (
        <span className="truncate">{row.rule_name || t("Rule not recorded or deleted", "Regra não registrada ou excluída")}</span>
      )}
      {showReason ? (
        <p className="truncate text-muted-foreground text-xs" title={reason}>
          {reason || t("No reason recorded", "Sem motivo registrado")}
        </p>
      ) : null}
    </div>
  );
}

function CodeBlock({ label, text, truncated = false }: { label: string; text: string; truncated?: boolean }) {
  async function copy() {
    try {
      await navigator.clipboard.writeText(text);
      toast.success(t("Copied", "Copiado"));
    } catch {
      toast.error(t("Copy failed; select the content and copy it manually", "Falha ao copiar; selecione e copie manualmente"));
    }
  }
  return (
    <section className="flex min-w-0 flex-col gap-2" aria-label={label}>
      <div className="flex items-center justify-between gap-2">
        <h3 className="font-medium text-muted-foreground text-xs">{label}</h3>
        {text ? (
          <Button variant="ghost" size="icon-xs" aria-label={t(`Copy ${label}`, `Copiar ${label}`)} onClick={() => void copy()}>
            <CopyIcon />
          </Button>
        ) : null}
      </div>
      <pre className="max-h-80 min-w-0 overflow-auto whitespace-pre-wrap break-words rounded-lg bg-muted/60 p-3 font-mono text-xs leading-6 [overflow-wrap:anywhere]">
        {text || t("Not recorded", "Não registrado")}
      </pre>
      {truncated ? <p className="text-muted-foreground text-xs">{t("Content truncated; above is the saved part.", "Conteúdo cortado; acima está o trecho salvo.")}</p> : null}
    </section>
  );
}

const contextLabels: Record<string, string> = {
  user: t("User message", "Mensagem do usuário"),
  assistant: t("Agent message", "Mensagem do Agent"),
  text: t("Agent message", "Mensagem do Agent"),
  tool_use: t("Tool request", "Pedido de tool"),
  tool_result: t("Tool output", "Saída da tool"),
};

const actionLabels: Record<string, string> = { allow: t("Allow", "Permitir"), ask: t("Escalate to human approval", "Passar para aprovação humana"), deny: t("Deny", "Negar") };
const executionLabels: Record<InterceptAudit["execution_status"], string> = {
  not_started: t("Not run yet", "Ainda não executado"),
  not_executed: t("Not run", "Não executado"),
  awaiting_result: t("Allowed, waiting for the result", "Permitido, aguardando o resultado"),
  succeeded: t("Executed successfully", "Executado com sucesso"),
  failed: t("Execution failed", "Falha na execução"),
  unknown: t("Result unknown", "Resultado desconhecido"),
};

function ModelReviewContext({ input }: { input: InterceptReviewInput }) {
  return (
    <section className="flex min-w-0 flex-col gap-4" aria-label={t("Model review context", "Contexto da análise do modelo")}>
      <div className="flex flex-col gap-2">
        <h3 className="font-medium text-sm">{t("Model review context", "Contexto da análise do modelo")}</h3>
        <p className="text-muted-foreground text-xs">
          {t("Below is the input snapshot actually sent to the reviewing model. Background only helps understand the action; the verdict is based on the review policy.", "Abaixo está o snapshot enviado de fato ao modelo revisor. O contexto só ajuda a entender a ação; a decisão segue a política de revisão.")}
          {input.version < 4 ? t("This record uses the legacy input format and keeps what was actually sent.", "Registro no formato antigo de entrada; mantém o que foi enviado de fato.") : null}
        </p>
      </div>
      <CodeBlock
        label={t("Call under review", "Chamada em análise")}
        text={JSON.stringify({ tool_name: input.tool_name, arguments: input.arguments }, null, 2)}
      />
      {input.version >= 2 ? (
        input.background ? (
          <div className="flex min-w-0 flex-col gap-2">
            <CodeBlock
              label={input.background.source === "user_message" ? t("Background · user message", "Contexto · mensagem do usuário") : t("Background · Worker intent summary (legacy)", "Contexto · resumo da intenção do Worker (antigo)")}
              text={input.background.text}
              truncated={input.background.truncated}
            />
            <p className="text-muted-foreground text-xs">
              {input.background.source === "user_message"
                ? t("Taken from the current user message.", "Tirado da mensagem atual do usuário.")
                : t("Worker intent summary sent by the old version; Worker reviews no longer send it.", "Resumo de intenção do Worker enviado pela versão antiga; hoje não é mais enviado.")}
            </p>
          </div>
        ) : (
          <p className="text-muted-foreground text-xs">{t("No background messages were attached to this review.", "Nenhuma mensagem de contexto nesta análise.")}</p>
        )
      ) : (
        <>
          {input.turn_input ? (
            <CodeBlock label={t("Current turn input (legacy)", "Entrada do turno (antigo)")} text={input.turn_input} truncated={input.background_truncated} />
          ) : null}
          {input.task ? (
            <>
              <CodeBlock label={t("Task description (legacy)", "Descrição da tarefa (antigo)")} text={input.task.description} truncated={input.task.truncated} />
              <CodeBlock label={t("Task goal (legacy)", "Objetivo da tarefa (antigo)")} text={input.task.goal} truncated={input.task.truncated} />
              <CodeBlock label={t("Task operation constraints (legacy)", "Restrições de operação (antigo)")} text={JSON.stringify(input.task.constraints, null, 2)} />
            </>
          ) : null}
          {input.worker_intent ? (
            <CodeBlock label={t("Worker intent (legacy)", "Intenção do Worker (antigo)")} text={input.worker_intent} truncated={input.background_truncated} />
          ) : null}
        </>
      )}
      {input.working_directory ? <CodeBlock label={t("Working directory", "Diretório de trabalho")} text={input.working_directory} /> : null}
      {input.version >= 3 ? (
        <p className="text-muted-foreground text-xs">{t("No earlier calls or results were sent in this review.", "Nenhuma chamada ou resultado anterior foi enviado nesta análise.")}</p>
      ) : (
        <div className="flex min-w-0 flex-col gap-3">
          <h4 className="font-medium text-muted-foreground text-xs">{t("Earlier calls given to the model (legacy)", "Chamadas anteriores dadas ao modelo (antigo)")}</h4>
          {input.history?.length ? (
            input.history.map((entry) => (
              <div key={entry.tool_use_id} className="flex min-w-0 flex-col gap-2 rounded-lg border p-3">
                <p className="break-words font-medium text-xs">
                  {entry.tool} · {entry.status === "succeeded" ? t("Success", "Sucesso") : t("Failed (may have partial side effects)", "Falhou (pode ter efeitos parciais)")}
                </p>
                <CodeBlock label={t("Earlier call arguments", "Argumentos da chamada anterior")} text={entry.arguments_preview} truncated={entry.truncated} />
                <CodeBlock label={t("Earlier execution result", "Resultado anterior")} text={entry.result} truncated={entry.truncated} />
              </div>
            ))
          ) : (
            <p className="text-muted-foreground text-xs">{t("No pairable tool execution history was provided.", "Não havia histórico de execuções de tool para parear.")}</p>
          )}
          {input.history_truncated ? (
            <p className="text-muted-foreground text-xs">{t("History is a limited window; some content is truncated.", "O histórico é uma janela limitada; parte foi cortada.")}</p>
          ) : null}
        </div>
      )}

      <Collapsible>
        <CollapsibleTrigger asChild>
          <Button variant="outline" size="sm" className="self-start">
            <ChevronDownIcon data-icon="inline-start" />
            {t("View the full model review input JSON", "Ver o JSON completo enviado ao modelo")}
          </Button>
        </CollapsibleTrigger>
        <CollapsibleContent className="pt-3">
          <CodeBlock label={t("Model review input", "Entrada enviada ao modelo")} text={JSON.stringify(input, null, 2)} />
        </CollapsibleContent>
      </Collapsible>
    </section>
  );
}

type Decide = (id: number, decision: "allowed" | "denied") => Promise<void>;

function DecisionActions({ row, busy, decide }: { row: InterceptApprovalRow; busy: boolean; decide: Decide }) {
  if (row.status !== "pending") return null;
  return (
    <div className="flex flex-wrap gap-2">
      <Button size="sm" disabled={busy} onClick={() => void decide(row.id, "allowed")}>
        <CheckIcon data-icon="inline-start" />
        {t("Allow", "Permitir")}
      </Button>
      <Button size="sm" variant="destructive" disabled={busy} onClick={() => void decide(row.id, "denied")}>
        <XIcon data-icon="inline-start" />
        {t("Deny", "Negar")}
      </Button>
    </div>
  );
}

export function ApprovalDetail({
  row,
  busy,
  decide,
  revision,
  readOnly = false,
  defaultExpanded = false,
  onResolved,
}: {
  row: InterceptApprovalRow;
  busy: boolean;
  decide: Decide;
  revision: number;
  readOnly?: boolean;
  defaultExpanded?: boolean;
  onResolved?: (status: "allowed" | "denied" | "timeout") => void;
}) {
  const [detail, setDetail] = React.useState<InterceptDetail | null>(null);
  const [error, setError] = React.useState("");
  const [retry, setRetry] = React.useState(0);
  const [more, setMore] = React.useState(defaultExpanded);

  // biome-ignore lint/correctness/useExhaustiveDependencies: Status, refresh and retry invalidate details without closing the panel.
  React.useEffect(() => {
    let cancelled = false;
    let timer: ReturnType<typeof setTimeout> | undefined;
    async function load() {
      try {
        const next = await api.interceptDetail(row.id);
        if (cancelled) return;
        setDetail(next);
        setError("");
        if (next.status !== "pending") onResolved?.(next.status);
        if (next.status === "pending" || next.audit?.execution_status === "awaiting_result")
          timer = setTimeout(() => void load(), 5000);
      } catch (e) {
        if (!cancelled) setError((e as Error).message || t("Could not load details", "Falha ao carregar detalhes"));
      }
    }
    void load();
    return () => {
      cancelled = true;
      clearTimeout(timer);
    };
  }, [row.id, row.status, revision, retry, onResolved]);

  // Row updates are authoritative until the lazy detail has caught up.
  const current = detail?.status === row.status ? detail : row;
  const audit = detail?.audit;
  let execution = audit ? executionLabels[audit.execution_status] : t("Not recorded", "Não registrado");
  if (row.status === "pending") execution = t("Not run yet", "Ainda não executado");
  if (audit && audit.correlation !== "exact" && audit.effective_action === "allow") execution = t("No linked result", "Sem resultado vinculado");
  const command = typeof row.tool_input?.command === "string" ? row.tool_input.command : undefined;
  let initialLabel = source(row) === "model" ? t("Model initial verdict", "Parecer inicial do modelo") : t("Rule initial verdict", "Parecer inicial da regra");
  if (audit?.model_fallback) initialLabel = t("Model failure fallback", "Fallback por falha do modelo");

  return (
    <div className="flex min-w-0 flex-col gap-4 p-3 sm:p-5">
      <div className="grid min-w-0 gap-5 rounded-xl border bg-muted/20 p-4 lg:grid-cols-2">
        <div className="flex min-w-0 flex-col gap-3">
          <CodeBlock
            label={t(`${current.agent_name || current.conv_agent_key || "Agent"} · tool request`, `${current.agent_name || current.conv_agent_key || "Agent"} · pedido de tool`)}
            text={JSON.stringify(row.tool_input ?? {}, null, 2)}
          />
          {command ? (
            <Collapsible>
              <CollapsibleTrigger asChild>
                <Button variant="ghost" size="sm">
                  <ChevronDownIcon data-icon="inline-start" />
                  {t("View command", "Ver comando")}
                </Button>
              </CollapsibleTrigger>
              <CollapsibleContent className="pt-2">
                <CodeBlock label={t("Command", "Comando")} text={command} />
              </CollapsibleContent>
            </Collapsible>
          ) : null}
          <p className="text-muted-foreground text-xs">
            {t("Result: ", "Resultado: ")}<span className="text-foreground">{detail ? execution : t("Loading…", "Carregando…")}</span>
          </p>
        </div>
        <div className="flex min-w-0 flex-col gap-4 lg:border-l lg:pl-5">
          <h3 className="font-medium text-muted-foreground text-xs">
            {current.status === "pending" ? t("Review status", "Status da análise") : t("Approval verdict", "Decisão")}
          </h3>
          <div className="flex flex-wrap items-center gap-2">
            <StatusBadge status={current.status} />
            <MatchCell row={current} showReason={false} />
          </div>
          <p className="whitespace-pre-wrap break-words text-sm leading-7 [overflow-wrap:anywhere]">
            {current.reason?.replace(/^\[model\]\s*/, "") || t("No approval reason recorded", "Sem motivo de aprovação registrado")}
          </p>
          {audit?.decision_reason ? <p className="text-sm">{audit.decision_reason}</p> : null}
          {audit?.effective_action ? <p className="text-sm">{t("Final action: ", "Ação final: ")}{actionLabels[audit.effective_action]}</p> : null}
          <dl className="grid grid-cols-[auto_minmax(0,1fr)] gap-x-4 gap-y-2 text-xs">
            <dt className="text-muted-foreground">{t("Source", "Origem")}</dt>
            <dd className="break-words">
              <ApprovalOrigin row={current} detail />
            </dd>
            <dt className="text-muted-foreground">{t("Requested at", "Pedido em")}</dt>
            <dd>{fmtTime(row.created_at)}</dd>
            <dt className="text-muted-foreground">{t("Decided at", "Decidido em")}</dt>
            <dd>{fmtTime(current.decided_at)}</dd>
            {audit?.rule_name ? (
              <>
                <dt className="text-muted-foreground">{t("Rule snapshot", "Snapshot da regra")}</dt>
                <dd>{audit.rule_name}</dd>
              </>
            ) : null}
            {audit?.profile_id ? (
              <>
                <dt className="text-muted-foreground">{t("Approval model config", "Config do modelo de aprovação")}</dt>
                <dd>#{audit.profile_id}</dd>
              </>
            ) : null}
          </dl>
          {!readOnly ? <DecisionActions row={current} busy={busy} decide={decide} /> : null}
        </div>
      </div>
      {error ? (
        <Alert variant="destructive">
          <AlertDescription>
            <div className="flex flex-wrap items-center gap-2">
              <span>{t("Could not load details: ", "Falha ao carregar detalhes: ")}{error}</span>
              <Button variant="outline" size="sm" onClick={() => setRetry((v) => v + 1)}>
                {t("Retry details", "Tentar carregar de novo")}
              </Button>
            </div>
          </AlertDescription>
        </Alert>
      ) : null}
      {!detail && !error ? <Skeleton className="h-8 w-60" /> : null}
      {detail && !audit ? (
        <Alert>
          <AlertDescription>{t("This record has no saved approval snapshot, so the context, initial verdict and output cannot be restored.", "Este registro não guardou o snapshot; não dá para recuperar contexto, parecer inicial nem saída.")}</AlertDescription>
        </Alert>
      ) : null}
      {audit ? (
        <Collapsible open={more} onOpenChange={setMore}>
          <CollapsibleTrigger asChild>
            <Button variant="ghost" size="sm">
              <ChevronDownIcon data-icon="inline-start" className={cn(more && "rotate-180")} />
              {more ? t("Hide context", "Recolher contexto") : t("View context and result", "Ver contexto e resultado")}
            </Button>
          </CollapsibleTrigger>
          <CollapsibleContent className="pt-4">
            <div className="flex min-w-0 flex-col gap-5">
              {audit.model_input ? (
                <ModelReviewContext input={audit.model_input} />
              ) : (
                <Alert>
                  <AlertDescription>
                    {audit.model_input_digest
                      ? t("This old record only saved a fingerprint of the review input, not the text, so the context sent to the model cannot be restored. That does not mean there was none; new model verdicts keep the input snapshot.", "Este registro antigo guardou só a impressão digital da entrada, não o texto, então não dá para recuperar o que foi enviado. Isso não quer dizer que não houve contexto; decisões novas guardam o snapshot.")
                      : t("This record saved no model review input; a rule may have decided directly, an error happened before the model call, or it comes from an old version.", "Este registro não guardou entrada ao modelo: a regra pode ter decidido direto, houve erro antes da chamada ou é de versão antiga.")}
                  </AlertDescription>
                </Alert>
              )}
              {audit.user_message || audit.context?.length ? (
                <Collapsible>
                  <CollapsibleTrigger asChild>
                    <Button variant="ghost" size="sm">
                      <ChevronDownIcon data-icon="inline-start" />
                      {audit.model_input && audit.model_input.version >= 3
                        ? t("View session audit excerpt (not sent to the model)", "Ver trecho de auditoria da sessão (não enviado ao modelo)")
                        : t("View session audit excerpt", "Ver trecho de auditoria da sessão")}
                    </Button>
                  </CollapsibleTrigger>
                  <CollapsibleContent className="pt-3">
                    <div className="flex min-w-0 flex-col gap-3">
                      {audit.user_message ? (
                        <CodeBlock
                          label={t("Current turn input (audit excerpt)", "Entrada do turno (trecho de auditoria)")}
                          text={audit.user_message}
                          truncated={audit.user_truncated}
                        />
                      ) : null}
                      <section className="flex min-w-0 flex-col gap-3">
                        <h3 className="font-medium text-muted-foreground text-xs">{t("Visible session context", "Contexto visível da sessão")}</h3>
                        <p className="text-muted-foreground text-xs">
                          {t("Session record excerpt saved at ", "Trecho da sessão salvo em ")}{fmtTime(audit.captured_at)}{t(". What the model actually used is shown in \"Model review input\".", ". O que o modelo usou de fato está em \"Entrada enviada ao modelo\".")}
                        </p>
                        {audit.context_truncated ? (
                          <p className="text-muted-foreground text-xs">{t("Only recent context was saved; some content is truncated.", "Só o contexto recente foi salvo; parte foi cortada.")}</p>
                        ) : null}
                        {audit.context?.length ? (
                          audit.context.map((entry, index) => (
                            <CodeBlock
                              key={`${entry.kind}-${entry.tool_use_id || index}`}
                              label={`${contextLabels[entry.kind] ?? entry.kind}${entry.tool ? ` · ${entry.tool}` : ""}${entry.is_error ? t(" · error", " · erro") : ""}`}
                              text={entry.text}
                              truncated={entry.truncated}
                            />
                          ))
                        ) : (
                          <p className="text-muted-foreground text-sm">{t("No linkable context recorded", "Sem contexto vinculável registrado")}</p>
                        )}
                      </section>
                    </div>
                  </CollapsibleContent>
                </Collapsible>
              ) : null}
              <CodeBlock
                label={t(`${initialLabel}: ${actionLabels[audit.initial_action] ?? audit.initial_action}`, `${initialLabel}: ${actionLabels[audit.initial_action] ?? audit.initial_action}`)}
                text={audit.initial_reason.replace(/^\[model\]\s*/, "")}
              />
              <CodeBlock
                label={t("Execution output", "Saída da execução")}
                text={audit.output ?? (audit.execution_status === "not_executed" ? t("The tool was not run.", "A tool não foi executada.") : t("No output yet", "Ainda sem saída"))}
                truncated={audit.output_truncated}
              />
              {audit.correlation !== "exact" ? (
                <Alert>
                  <AlertDescription>
                    {audit.correlation === "ambiguous"
                      ? t("Concurrent calls with identical arguments make the tool call ambiguous; no guessed result is shown.", "Há chamadas simultâneas com os mesmos argumentos; não mostramos resultado por suposição.")
                      : t("No uniquely linkable tool call ID was recorded.", "Nenhum ID de chamada de tool único foi registrado.")}
                  </AlertDescription>
                </Alert>
              ) : null}
              <dl className="grid gap-2 text-muted-foreground text-xs [overflow-wrap:anywhere]">
                <div>{t("Tool call ID: ", "ID da chamada: ")}{audit.tool_use_id || t("Not recorded", "Não registrado")}</div>
                <div>{t("Arguments digest SHA-256: ", "Hash SHA-256 dos argumentos: ")}{audit.input_digest}</div>
                <div>{t("Review config fingerprint SHA-256: ", "Hash SHA-256 da config de revisão: ")}{audit.config_digest || t("Not recorded", "Não registrado")}</div>
                {audit.model_input_digest ? <div>{t("Model review input SHA-256: ", "Hash SHA-256 da entrada ao modelo: ")}{audit.model_input_digest}</div> : null}
                {audit.execution_ended_at ? <div>{t("Result recorded at: ", "Resultado registrado em: ")}{fmtTime(audit.execution_ended_at)}</div> : null}
              </dl>
            </div>
          </CollapsibleContent>
        </Collapsible>
      ) : null}
    </div>
  );
}

// Hidden cells do not occupy table columns. Keep the detail span in sync so
// expansion cannot create empty columns and leave a gap in the selected row.
const approvalBreakpoints = ["(min-width: 40rem)", "(min-width: 48rem)", "(min-width: 64rem)", "(min-width: 80rem)"];
function subscribeColumns(onChange: () => void) {
  const queries = approvalBreakpoints.map((query) => window.matchMedia(query));
  for (const query of queries) query.addEventListener("change", onChange);
  return () => {
    for (const query of queries) query.removeEventListener("change", onChange);
  };
}
function visibleColumnCount() {
  const matches = approvalBreakpoints.map((query) => window.matchMedia(query).matches);
  return 3 + Number(matches[0]) + Number(matches[1]) + 2 * Number(matches[2]) + 2 * Number(matches[3]);
}
function serverColumnCount() {
  return 9;
}

function ApprovalTable({
  rows,
  busy,
  decide,
  revision,
  label,
}: {
  rows: InterceptApprovalRow[];
  busy: boolean;
  decide: Decide;
  revision: number;
  label: string;
}) {
  const [expanded, setExpanded] = React.useState<Set<number>>(() => new Set());
  const columns = React.useSyncExternalStore(subscribeColumns, visibleColumnCount, serverColumnCount);
  const prefix = React.useId();
  function toggle(id: number) {
    setExpanded((prev) => {
      const next = new Set(prev);
      if (next.has(id)) next.delete(id);
      else next.add(id);
      return next;
    });
  }
  return (
    <Table className="table-fixed" aria-label={label}>
      <TableHeader>
        <TableRow>
          <TableHead className="w-10">
            <span className="sr-only">{t("Show details", "Ver detalhes")}</span>
          </TableHead>
          <TableHead className="hidden w-14 sm:table-cell">#</TableHead>
          <TableHead className="w-28">{t("Tools", "Tools")}</TableHead>
          <TableHead className="hidden md:table-cell">{t("Source", "Origem")}</TableHead>
          <TableHead className="hidden lg:table-cell">{t("Matched rule", "Regra")}</TableHead>
          <TableHead className="hidden xl:table-cell">{t("Parameters", "Parâmetros")}</TableHead>
          <TableHead className="w-24">{t("Status", "Status")}</TableHead>
          <TableHead className="hidden w-36 lg:table-cell">{t("Requested at", "Pedido em")}</TableHead>
          <TableHead className="hidden w-36 xl:table-cell">{t("Decided at", "Decidido em")}</TableHead>
        </TableRow>
      </TableHeader>
      <TableBody>
        {rows.map((row) => {
          const open = expanded.has(row.id);
          const panelID = `${prefix}-${row.id}`;
          return (
            <React.Fragment key={row.id}>
              <TableRow
                data-state={open ? "selected" : undefined}
                className="cursor-pointer"
                onClick={() => toggle(row.id)}
              >
                <TableCell>
                  <Button
                    variant="ghost"
                    size="icon-sm"
                    aria-label={t(`${open ? t("Collapse", "Recolher") : t("Expand", "Expandir")} approval #${row.id}`, `${open ? t("Collapse", "Recolher") : t("Expand", "Expandir")} aprovação #${row.id}`)}
                    aria-expanded={open}
                    aria-controls={open ? panelID : undefined}
                    onClick={(e) => {
                      e.stopPropagation();
                      toggle(row.id);
                    }}
                  >
                    {open ? <ChevronDownIcon /> : <ChevronRightIcon />}
                  </Button>
                </TableCell>
                <TableCell className="hidden text-muted-foreground sm:table-cell">{row.id}</TableCell>
                <TableCell>
                  <code className="block truncate text-xs">{row.tool_name}</code>
                </TableCell>
                <TableCell className="hidden md:table-cell">
                  <div className="flex flex-col gap-1">
                    <span className="truncate" title={originLabel(row)}>
                      <ApprovalOrigin row={row} />
                    </span>
                    <span className="truncate text-muted-foreground text-xs">
                      {row.agent_name || row.conv_agent_key}
                    </span>
                  </div>
                </TableCell>
                <TableCell className="hidden lg:table-cell">
                  <MatchCell row={row} />
                </TableCell>
                <TableCell className="hidden xl:table-cell">
                  <code className="block truncate text-muted-foreground text-xs">{JSON.stringify(row.tool_input)}</code>
                </TableCell>
                <TableCell>
                  <StatusBadge status={row.status} />
                </TableCell>
                <TableCell className="hidden text-muted-foreground text-xs lg:table-cell">
                  {fmtTime(row.created_at)}
                </TableCell>
                <TableCell className="hidden text-muted-foreground text-xs xl:table-cell">
                  {fmtTime(row.decided_at)}
                </TableCell>
              </TableRow>
              {open ? (
                <TableRow className="hover:bg-transparent has-aria-expanded:bg-transparent">
                  <TableCell colSpan={columns} className="whitespace-normal p-0">
                    <section id={panelID} aria-label={t(`Approval details #${row.id}`, `Detalhes da aprovação #${row.id}`)}>
                      <ApprovalDetail row={row} busy={busy} decide={decide} revision={revision} />
                    </section>
                  </TableCell>
                </TableRow>
              ) : null}
            </React.Fragment>
          );
        })}
      </TableBody>
    </Table>
  );
}

export function ApprovalRecords({ taskId }: { taskId?: string }) {
  const [rows, setRows] = React.useState<InterceptApprovalRow[]>([]);
  const [pendingRows, setPendingRows] = React.useState<InterceptPending[]>([]);
  const [page, setPage] = React.useState(1);
  const [pageSize, setPageSize] = React.useState(20);
  const [total, setTotal] = React.useState(0);
  const [filter, setFilter] = React.useState<InterceptApprovalFilter>({});
  const [loading, setLoading] = React.useState(true);
  const [refreshing, setRefreshing] = React.useState(false);
  const [error, setError] = React.useState("");
  const [pendingError, setPendingError] = React.useState("");
  const [deciding, setDeciding] = React.useState(false);
  const [revision, setRevision] = React.useState(0);
  const request = React.useRef(0);
  const decisionLock = React.useRef(false);
  const filterID = React.useId();
  const filtered = Boolean(filter.status || filter.decision_source);

  // A task can stay mounted while the user switches between task details.
  // Reset the cursor so the new scope always starts at its newest records.
  // biome-ignore lint/correctness/useExhaustiveDependencies: taskId intentionally resets pagination when scope changes.
  React.useEffect(() => {
    setPage(1);
  }, [taskId]);

  const load = React.useCallback(
    async (manual = false) => {
      const id = ++request.current;
      if (manual) setRefreshing(true);
      try {
        // The approval queue is independent of the current history page and its
        // filter. Older requests must remain actionable even when newer decisions
        // fill the page or a filter would hide them.
        const [history, pending] = await Promise.allSettled([
          taskId ? api.interceptTaskPage(taskId, page, pageSize, filter) : api.interceptHistoryPage(page, pageSize, filter),
          api.interceptPending(),
        ]);
        if (id !== request.current) return;
        if (history.status === "fulfilled") {
          setRows(history.value.items);
          setTotal(history.value.total);
          setError("");
        } else {
          setError((history.reason as Error).message || t("Load failed", "Falha ao carregar"));
        }
        if (pending.status === "fulfilled") {
          setPendingRows(pending.value);
          setPendingError("");
        } else {
          setPendingError((pending.reason as Error).message || t("Load failed", "Falha ao carregar"));
        }
        if (manual) setRevision((v) => v + 1);
      } catch (e) {
        if (id === request.current) setError((e as Error).message || t("Load failed", "Falha ao carregar"));
      } finally {
        if (id === request.current) {
          setLoading(false);
          setRefreshing(false);
        }
      }
    },
    [taskId, page, pageSize, filter],
  );
  const latestLoad = React.useRef(load);
  latestLoad.current = load;

  React.useEffect(() => {
    void load();
    const timer = setInterval(() => void load(), 5000);
    return () => {
      request.current++;
      clearInterval(timer);
    };
  }, [load]);

  const changePageSize = (next: number) => {
    setPageSize(next);
    setPage(1);
  };

  const changeFilter = (next: InterceptApprovalFilter) => {
    // An in-flight response for the old filter must not repopulate the table.
    request.current++;
    setFilter(next);
    setPage(1);
    setRows([]);
    setTotal(0);
    setError("");
    setLoading(true);
  };

  const decide: Decide = async (id, decision) => {
    if (decisionLock.current) return;
    decisionLock.current = true;
    setDeciding(true);
    try {
      await api.interceptDecide(id, decision);
      // Invalidate a list request started before this decision.
      request.current++;
      // Optimistically drop the decided item from the independent pending queue
      // for instant feedback; the re-fetch below reconciles with server truth.
      setRows((prev) =>
        prev.map((row) => (row.id === id ? { ...row, status: decision, decided_at: new Date().toISOString() } : row)),
      );
      setPendingRows((prev) => prev.filter((row) => row.id !== id));
      setRevision((v) => v + 1);
      toast.success(decision === "allowed" ? t("Execution allowed", "Execução permitida") : t("Execution denied", "Execução negada"));
      // Re-fetch counts and rows: a decided item may no longer match the filter.
      await latestLoad.current(true);
    } catch (e) {
      toast.error((e as Error).message);
      await latestLoad.current(true);
    } finally {
      decisionLock.current = false;
      setDeciding(false);
    }
  };

  const historyById = new Map(rows.map((row) => [row.id, row]));
  const pending: InterceptApprovalRow[] = pendingRows
    .filter((row) => !taskId || row.task_id === taskId)
    .map((row) => ({
      conv_title: "",
      conv_agent_key: "",
      rule_name: row.rule_id ? t(`Rule #${row.rule_id}`, `Regra #${row.rule_id}`) : "",
      ...historyById.get(row.id),
      ...row,
    }));
  const title = taskId ? t("Interception approvals", "Aprovações") : t("Approvals", "Aprovações");
  return (
    <div className="flex min-w-0 flex-col gap-5">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <div className="flex items-center gap-2">
          <ClipboardListIcon className="size-5 text-muted-foreground" />
          <h1 className="font-semibold text-xl">{title}</h1>
          {pending.length ? <Badge variant="secondary">{pending.length}{t(" Pending approval", " Aguardando aprovação")}</Badge> : null}
        </div>
        <Button variant="outline" size="sm" onClick={() => void load(true)} disabled={loading || refreshing}>
          <RefreshCwIcon data-icon="inline-start" className={cn(refreshing && "animate-spin")} />
          {t("Refresh", "Atualizar")}
        </Button>
      </div>
      <p className="text-muted-foreground text-sm">{t("Expand a record to see the tool request, the verdict, and the context and result at the time.", "Abra um registro para ver o pedido, a decisão e o contexto e resultado da hora.")}</p>
      <FieldGroup className="flex-row flex-wrap items-end gap-3" aria-label={t("Approval record filters", "Filtros de aprovações")}>
        <Field className="w-full sm:w-40">
          <FieldLabel htmlFor={`${filterID}-status`}>{t("Approval status", "Status")}</FieldLabel>
          <Select
            value={filter.status ?? "all"}
            onValueChange={(value) =>
              changeFilter({
                ...filter,
                status: value === "all" ? undefined : (value as InterceptApprovalFilter["status"]),
              })
            }
          >
            <SelectTrigger id={`${filterID}-status`}>
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              <SelectGroup>
                <SelectItem value="all">{t("All statuses", "Todos os status")}</SelectItem>
                <SelectItem value="denied">{t("Denied", "Negado")}</SelectItem>
                <SelectItem value="pending">{t("Pending approval", "Aguardando aprovação")}</SelectItem>
                <SelectItem value="allowed">{t("Allowed", "Permitido")}</SelectItem>
                <SelectItem value="timeout">{t("Timed out", "Timeout")}</SelectItem>
              </SelectGroup>
            </SelectContent>
          </Select>
        </Field>
        <Field className="w-full sm:w-40">
          <FieldLabel htmlFor={`${filterID}-source`}>{t("Decision source", "Origem da decisão")}</FieldLabel>
          <Select
            value={filter.decision_source ?? "all"}
            onValueChange={(value) =>
              changeFilter({
                ...filter,
                decision_source: value === "all" ? undefined : (value as InterceptApprovalFilter["decision_source"]),
              })
            }
          >
            <SelectTrigger id={`${filterID}-source`}>
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              <SelectGroup>
                <SelectItem value="all">{t("All sources", "Todas as origens")}</SelectItem>
                <SelectItem value="model">{t("Model decision", "Decisão do modelo")}</SelectItem>
                <SelectItem value="rule">{t("Rule decision", "Decisão por regra")}</SelectItem>
                <SelectItem value="unknown">{t("Unknown source", "Origem desconhecida")}</SelectItem>
              </SelectGroup>
            </SelectContent>
          </Select>
        </Field>
        {filtered ? (
          <Button variant="ghost" size="sm" onClick={() => changeFilter({})}>
            {t("Clear filters", "Limpar filtros")}
          </Button>
        ) : null}
      </FieldGroup>
      {error ? (
        <Alert variant="destructive">
          <AlertDescription>{t("Could not load records: ", "Falha ao carregar registros: ")}{error}{t(". Click refresh to retry.", ". Clique em atualizar para tentar de novo.")}</AlertDescription>
        </Alert>
      ) : null}
      {pendingError ? (
        <Alert variant="destructive">
          <AlertDescription>{t("Could not load pending approvals: ", "Falha ao carregar pendências: ")}{pendingError}{t(". Click refresh to retry.", ". Clique em atualizar para tentar de novo.")}</AlertDescription>
        </Alert>
      ) : null}
      {pending.length ? (
        <section className="overflow-hidden rounded-xl border">
          <div className="flex items-center gap-2 border-b bg-muted/40 px-4 py-3 font-medium text-sm">
            <ShieldAlertIcon className="size-4" />
            {t("Pending (", "Pendentes (")}{pending.length}{t(") ", ") ")}<span className="text-muted-foreground text-xs">{t("Expand to allow or deny", "Abra para permitir ou negar")}</span>
          </div>
          <ApprovalTable rows={pending} busy={deciding} decide={decide} revision={revision} label={t("Pending approvals", "Aprovações pendentes")} />
        </section>
      ) : null}
      <section className="overflow-hidden rounded-xl border">
        <div className="border-b px-4 py-3 font-medium text-sm">
          {filtered ? t("Filtered results", "Resultado do filtro") : t("All records", "Todos os registros")}{t(" (", " (")}{total}{t(")", ")")}
        </div>
        {loading ? (
          <div className="flex flex-col gap-3 p-4">
            <Skeleton className="h-10 w-full" />
            <Skeleton className="h-10 w-full" />
            <Skeleton className="h-10 w-full" />
          </div>
        ) : null}
        {!loading && !rows.length && !error ? (
          <Empty>
            <EmptyHeader>
              <EmptyMedia variant="icon">
                <ClipboardListIcon />
              </EmptyMedia>
              <EmptyTitle>{filtered ? t("No approval records match the filters", "Nenhum registro corresponde aos filtros") : t("No approval records yet", "Ainda não há registros de aprovação")}</EmptyTitle>
              <EmptyDescription>
                {filtered
                  ? t("Adjust status or source, or clear the filters to see everything.", "Ajuste status ou origem, ou limpe os filtros para ver tudo.")
                  : t("Records appear here after a rule or the model makes a decision.", "Os registros aparecem quando uma regra ou o modelo decidir.")}
              </EmptyDescription>
            </EmptyHeader>
          </Empty>
        ) : null}
        {rows.length ? (
          <ApprovalTable rows={rows} busy={deciding} decide={decide} revision={revision} label={t("Approval record list", "Lista de aprovações")} />
        ) : null}
        {!loading && !error ? (
          <TablePagination
            page={page}
            pageSize={pageSize}
            total={total}
            onPageChange={setPage}
            onPageSizeChange={changePageSize}
            pageSizeOptions={[10, 20, 50]}
          />
        ) : null}
      </section>
    </div>
  );
}
