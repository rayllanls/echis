"use client";

import { dateLocale, t } from "@/i18n";
import * as React from "react";
import { toast } from "sonner";
import { EyeIcon, GitCompareIcon, InfoIcon, PencilIcon, RotateCcwIcon, SaveIcon, Trash2Icon, XIcon } from "lucide-react";

import { Button } from "@/components/ui/button";
import { Badge } from "@/components/ui/badge";
import { Textarea } from "@/components/ui/textarea";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { Checkbox } from "@/components/ui/checkbox";
import { Switch } from "@/components/ui/switch";
import { Separator } from "@/components/ui/separator";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
import { Tabs, TabsContent, TabsList, TabsTrigger } from "@/components/ui/tabs";
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogHeader,
  DialogTitle,
  DialogTrigger,
} from "@/components/ui/dialog";
import { Tooltip, TooltipContent, TooltipTrigger } from "@/components/ui/tooltip";
import { Markdown } from "@/components/markdown";
import { api } from "@/lib/api";
import { cn } from "@/lib/utils";
import type { Agent, AgentDetail, AgentTrigger, MCPServer, PromptVar, PromptVersion, Settings, SkillItem, Tool } from "@/lib/types";

// Traffic tools are host tools gated by the global traffic capture switch: bindable, but
// only usable when capture is on. Keep this list in sync with traffic.SeedToolMetas.
const TRAFFIC_TOOL_KEYS = new Set(["traffic_search", "traffic_get"]);

// AgentEditor is the tabbed editor for one agent, used inside the agents-page
// drawer (and reused full-page for deep links). Tabs: Config and prompt / MCP / Skill /
// Tools. Config + prompt save as before; visibility + tool bindings toggle live.
export function AgentEditor({ agentKey, onSaved }: { agentKey: string; onSaved?: () => void }) {
  const [detail, setDetail] = React.useState<AgentDetail | null>(null);
  const [versions, setVersions] = React.useState<PromptVersion[]>([]);
  const [variables, setVariables] = React.useState<PromptVar[]>([]);
  const [mcp, setMcp] = React.useState<MCPServer[]>([]);
  const [skills, setSkills] = React.useState<SkillItem[]>([]);
  const [tools, setTools] = React.useState<Tool[]>([]);
  const [loaded, setLoaded] = React.useState(false);
  const [viewVer, setViewVer] = React.useState<PromptVersion | null>(null);
  const [diffVer, setDiffVer] = React.useState<PromptVersion | null>(null);

  const [prompt, setPrompt] = React.useState("");
  const [mcpVisible, setMcpVisible] = React.useState<number[]>([]);
  const [skillVisible, setSkillVisible] = React.useState<string[]>([]);
  const [preview, setPreview] = React.useState("");
  const [maxTurns, setMaxTurns] = React.useState("0");
  const [runSecs, setRunSecs] = React.useState("600");
  // "" = follow (not bound); otherwise the profile id as a string
  const [llmProfileId, setLlmProfileId] = React.useState("");
  const [llmProfiles, setLlmProfiles] = React.useState<NonNullable<AgentDetail["llm_profiles"]>>([]);
  const [webSearch, setWebSearch] = React.useState(false);
  const [interactiveShell, setInteractiveShell] = React.useState(false);
  const [wrapup, setWrapup] = React.useState("");
  const [wrapupDefault, setWrapupDefault] = React.useState("");
  const [wrapupTurns, setWrapupTurns] = React.useState("0");
  const [wrapupTurnsDefault, setWrapupTurnsDefault] = React.useState(5);
  // Wrap-up prompt for the task-level timeout (worker/planner only)
  const [ttSupported, setTtSupported] = React.useState(false);
  const [ttWrapup, setTtWrapup] = React.useState("");
  const [ttWrapupDefault, setTtWrapupDefault] = React.useState("");
  const [ttTurns, setTtTurns] = React.useState("0");
  const [ttTurnsDefault, setTtTurnsDefault] = React.useState(5);
  const [settings, setSettings] = React.useState<Settings | null>(null);

  React.useEffect(() => {
    api.mcpServers().then(setMcp).catch(() => {});
    api.skills().then(setSkills).catch(() => {});
    api.tools().then(setTools).catch(() => {});
    api.settings().then(setSettings).catch(() => {});
  }, []);
  // global gates: traffic tools need traffic capture, web search needs the master switch.
  const captureOn = !!settings?.traffic_capture;
  const webSearchGlobalOn = !!settings?.web_search_enabled;

  const reload = React.useCallback(() => {
    api
      .getAgent(agentKey)
      .then((d) => {
        setDetail(d);
        setPrompt(d.prompt ?? "");
        setVariables(d.variables ?? []);
        setVersions(d.versions ?? []);
        setMcpVisible(d.visibility?.mcp ?? []);
        setSkillVisible(d.visibility?.skill ?? []);
        setMaxTurns(String(d.agent?.max_turns ?? 0));
        setRunSecs(String(d.agent?.run_seconds ?? 600));
        setLlmProfileId(d.agent?.llm_profile_id != null ? String(d.agent.llm_profile_id) : "");
        setLlmProfiles(d.llm_profiles ?? []);
        setWebSearch(!!d.agent?.web_search);
        setInteractiveShell(!!d.agent?.interactive_shell);
        setWrapup(d.wrapup_prompt ?? "");
        setWrapupDefault(d.wrapup_default ?? "");
        setWrapupTurns(String(d.wrapup_max_turns ?? 0));
        setWrapupTurnsDefault(d.wrapup_max_turns_default ?? 5);
        setTtSupported(!!d.task_timeout_wrapup_supported);
        setTtWrapup(d.task_timeout_wrapup_prompt ?? "");
        setTtWrapupDefault(d.task_timeout_wrapup_default ?? "");
        setTtTurns(String(d.task_timeout_wrapup_max_turns ?? 0));
        setTtTurnsDefault(d.task_timeout_wrapup_max_turns_default ?? 5);
      })
      .catch(() => setDetail(null))
      .finally(() => setLoaded(true));
  }, [agentKey]);
  React.useEffect(() => {
    reload();
  }, [reload]);

  async function doPreview() {
    try {
      const r = await api.previewAgentPrompt(agentKey, prompt);
      setPreview(r.error ? t("Render error: ", "Erro de renderização: ") + r.error : r.rendered);
    } catch (e) {
      setPreview(t("Preview failed: ", "Falha na prévia: ") + (e as Error).message);
    }
  }
  async function savePrompt() {
    try {
      const r = await api.saveAgentPrompt(agentKey, prompt);
      toast.success(t(`Saved as version v${r.version}`, `Salvo como versão v${r.version}`));
      reload();
      onSaved?.();
    } catch (e) {
      toast.error(t("Save failed: ", "Falha ao salvar: ") + (e as Error).message);
    }
  }
  async function resetPrompt() {
    try {
      const r = await api.resetAgentPrompt(agentKey);
      toast.success(t(`Restored to the built-in default (v${r.version})`, `Padrão nativo restaurado (v${r.version})`));
      reload();
    } catch (e) {
      toast.error(t("Restore failed: ", "Falha ao restaurar: ") + (e as Error).message);
    }
  }
  async function saveWrapup() {
    try {
      const turns = Math.max(0, Math.floor(Number(wrapupTurns) || 0));
      await api.saveAgentWrapup(agentKey, wrapup, turns);
      toast.success(wrapup.trim() || turns > 0 ? t("Wrap-up settings saved (apply on the next run)", "Configuração de encerramento salva (vale na próxima execução)") : t("Cleared; the built-in default will be used", "Limpo; será usado o padrão nativo"));
      reload();
    } catch (e) {
      toast.error(t("Save failed: ", "Falha ao salvar: ") + (e as Error).message);
    }
  }
  async function resetWrapup() {
    try {
      await api.resetAgentWrapup(agentKey);
      toast.success(t("Restored to the built-in default", "Padrão nativo restaurado"));
      reload();
    } catch (e) {
      toast.error(t("Restore failed: ", "Falha ao restaurar: ") + (e as Error).message);
    }
  }
  async function saveTaskTimeoutWrapup() {
    try {
      const turns = Math.max(0, Math.floor(Number(ttTurns) || 0));
      await api.saveAgentTaskTimeoutWrapup(agentKey, ttWrapup, turns);
      toast.success(t("Task-timeout wrap-up settings saved (apply on the next run)", "Encerramento por timeout salvo (vale na próxima execução)"));
      reload();
    } catch (e) {
      toast.error(t("Save failed: ", "Falha ao salvar: ") + (e as Error).message);
    }
  }
  async function resetTaskTimeoutWrapup() {
    try {
      await api.resetAgentTaskTimeoutWrapup(agentKey);
      toast.success(t("Restored to the built-in default", "Padrão nativo restaurado"));
      reload();
    } catch (e) {
      toast.error(t("Restore failed: ", "Falha ao restaurar: ") + (e as Error).message);
    }
  }
  async function saveConfig() {
    try {
      // Only submit the fields this agent really shows, so hidden ones (such as goals' max_turns) are
      // not overwritten with defaults.
      const patch: Parameters<typeof api.saveAgentConfig>[1] = {
        llm_profile_id: llmProfileId === "" ? null : Number(llmProfileId),
      };
      if (showConfig) {
        patch.max_turns = Math.max(0, Math.floor(Number(maxTurns) || 0));
        patch.run_seconds = Math.max(0, Math.floor(Number(runSecs) || 0));
      }
      if (showWebSearch) patch.web_search = webSearch;
      if (showInteractiveShell) patch.interactive_shell = interactiveShell;
      await api.saveAgentConfig(agentKey, patch);
      toast.success(t("Run settings saved (effective now)", "Configuração de execução salva (já vale)"));
      reload();
    } catch (e) {
      toast.error(t("Save failed: ", "Falha ao salvar: ") + (e as Error).message);
    }
  }
  // applyVis optimistically updates, persists, and toasts success/failure. On
  // failure it reverts to the prior selection so the UI never lies about state.
  async function applyVis(nextMcp: number[], nextSkill: string[], okMsg: string) {
    const prevMcp = mcpVisible;
    const prevSkill = skillVisible;
    setMcpVisible(nextMcp);
    setSkillVisible(nextSkill);
    try {
      await api.setAgentVisibility(agentKey, nextMcp, nextSkill);
      toast.success(okMsg);
      onSaved?.(); // refresh the list so the card's MCP/Skill counts stay in sync
    } catch (e) {
      setMcpVisible(prevMcp);
      setSkillVisible(prevSkill);
      toast.error(t("Save failed: ", "Falha ao salvar: ") + (e as Error).message);
    }
  }
  function toggleMcp(id: number) {
    const on = mcpVisible.includes(id);
    const name = mcp.find((m) => m.id === id)?.name ?? String(id);
    applyVis(
      on ? mcpVisible.filter((x) => x !== id) : [...mcpVisible, id],
      skillVisible,
      t(`${on ? t("Cancelled", "Cancelado") : t("On", "Ligada")} MCP "${name}" visibility`, `Visibilidade do MCP "${name}": ${on ? t("Cancelled", "Cancelado") : t("On", "Ligada")}`),
    );
  }
  function toggleSkill(name: string) {
    const on = skillVisible.includes(name);
    applyVis(
      mcpVisible,
      on ? skillVisible.filter((x) => x !== name) : [...skillVisible, name],
      t(`${on ? t("Cancelled", "Cancelado") : t("On", "Ligada")} skill "${name}" visibility`, `Visibilidade da Skill "${name}": ${on ? t("Cancelled", "Cancelado") : t("On", "Ligada")}`),
    );
  }
  async function toggleTool(item: Tool) {
    const on = item.agents.includes(agentKey);
    const nextAgents = on ? item.agents.filter((k) => k !== agentKey) : [...item.agents, agentKey];
    // optimistic update
    setTools((ts) => ts.map((x) => (x.key === item.key ? { ...x, agents: nextAgents } : x)));
    try {
      await api.saveTool(item.key, {
        description: item.description,
        schema: item.schema,
        agents: nextAgents,
        enabled: item.enabled,
      });
      toast.success(t(`${on ? t("Unbound", "Desvinculada") : t("Linked", "Vinculado")} tool "${item.key}"`, `${on ? t("Unbound", "Desvinculada") : t("Linked", "Vinculado")} tool "${item.key}"`));
      onSaved?.(); // refresh the list so the card's tool count stays in sync
    } catch (e) {
      toast.error(t("Could not save the tool binding: ", "Falha ao salvar o vínculo da tool: ") + (e as Error).message);
      reload();
      api.tools().then(setTools).catch(() => {});
    }
  }

  if (loaded && !detail) {
    return <div className="text-muted-foreground p-6 text-center text-sm">{t("Agent not found: ", "Agent não encontrado: ")}{agentKey}</div>;
  }
  // config is meaningless for the conversational main agent and the fixed-budget
  // goals decomposer; every other agent (workers, custom assistants) honors it.
  const showConfig = agentKey !== "mainagent" && agentKey !== "goals";
  // web search applies to every conversational/executing agent except the one-shot
  // goals decomposer; it's gated by the global master switch.
  const showWebSearch = agentKey !== "goals";
  // interactive shell (the persistent PTY session tools) is also open to every agent except goals; it
  // has no global gate.
  const showInteractiveShell = agentKey !== "goals";
  // Every agent (goals/mainagent included) runs on some LLM, so the "default model" binding is open to
  // all.
  const showLLM = true;
  // triggers (P3) only attach to custom agents.
  const isCustom = !!detail && !detail.agent?.builtin;

  return (
    <Tabs defaultValue="prompt" className="flex min-h-0 flex-1 flex-col">
      <TabsList className="mx-4 mt-2 w-fit">
        <TabsTrigger value="prompt">{t("Settings and prompt", "Configuração e prompt")}</TabsTrigger>
        <TabsTrigger value="wrapup">{t("Wrap-up prompt", "Prompt de encerramento")}</TabsTrigger>
        <TabsTrigger value="mcp">MCP</TabsTrigger>
        <TabsTrigger value="skill">Skill</TabsTrigger>
        <TabsTrigger value="tools">Tools</TabsTrigger>
        {isCustom && <TabsTrigger value="triggers">{t("Triggers", "Dispara")}</TabsTrigger>}
      </TabsList>

      {/* Config + prompt */}
      <TabsContent value="prompt" className="min-h-0 flex-1 overflow-y-auto px-4 pb-4">
        <div className="grid gap-4">
          {(showLLM || showConfig || showWebSearch || showInteractiveShell) && (
            <div className="grid gap-3 rounded-md border p-3">
              {showLLM && (
                <div className="grid gap-1.5">
                  <Label htmlFor="llm-profile" className="text-xs">{t("Default model (LLM config)", "Modelo padrão (config de LLM)")}</Label>
                  <div className="flex flex-wrap items-center gap-3">
                    <Select value={llmProfileId || "__follow__"} onValueChange={(v) => setLlmProfileId(v === "__follow__" ? "" : v)}>
                      <SelectTrigger id="llm-profile" className="h-8 w-72">
                        <SelectValue />
                      </SelectTrigger>
                      <SelectContent>
                        <SelectItem value="__follow__">{t("Follow the task / global active config", "Seguir a config da tarefa / global")}</SelectItem>
                        {llmProfiles.map((p) => (
                          <SelectItem key={p.id} value={String(p.id)}>
                            {p.name}{t(" (", " (")}{p.model}{t(")", ")")}{p.is_default ? t(" · default", " · padrão") : ""}
                          </SelectItem>
                        ))}
                      </SelectContent>
                    </Select>
                    <span className="text-muted-foreground max-w-md text-xs">
                      {t("Binds a fixed LLM config to this Agent (applies on \"Save settings\"). Precedence: Agent binding &gt; task/chat choice &gt; global active.", "Fixa uma config de LLM neste Agent (vale ao salvar). Precedência: Agent &gt; tarefa/conversa &gt; ativa global.")}
                    </span>
                  </div>
                </div>
              )}
              <div className="flex flex-wrap items-end gap-3">
                {showConfig && (
                  <>
                    <div className="grid gap-1.5">
                      <Label htmlFor="max-turns" className="text-xs">{t("Max iterations (0 = unlimited)", "Máx. de iterações (0 = sem limite)")}</Label>
                      <Input id="max-turns" type="number" min={0} className="h-8 w-32"
                        value={maxTurns} onChange={(e) => setMaxTurns(e.target.value)} />
                    </div>
                    <div className="grid gap-1.5">
                      <Label htmlFor="run-seconds" className="text-xs">{t("Run time (seconds, 0 = unlimited)", "Tempo de execução (segundos, 0 = sem limite)")}</Label>
                      <Input id="run-seconds" type="number" min={0} className="h-8 w-32"
                        value={runSecs} onChange={(e) => setRunSecs(e.target.value)} />
                    </div>
                  </>
                )}
                <Button size="sm" variant="outline" onClick={saveConfig}>
                  <SaveIcon />{t(" Save settings", " Salvar configuração")}
                </Button>
              </div>
              {showWebSearch && (
                <div className="flex items-center gap-3 border-t pt-3">
                  <Switch
                    id="web-search"
                    checked={webSearch}
                    disabled={!webSearchGlobalOn}
                    onCheckedChange={setWebSearch}
                  />
                  <div className="grid gap-0.5">
                    <Label htmlFor="web-search" className="text-sm">{t("Web search", "Busca na web")}</Label>
                    <span className="text-muted-foreground text-xs">
                      {webSearchGlobalOn
                        ? t("When on for this Agent (save above), it can search the web with web_search", "Ligado neste Agent (salve acima), ele pode usar web_search")
                        : t("Turn on web search and configure a backend in \"System settings\" before enabling it here", "Ative a busca web e configure a fonte em \"Configuração do sistema\" antes")}
                    </span>
                  </div>
                </div>
              )}
              {showInteractiveShell && (
                <div className="flex items-center gap-3 border-t pt-3">
                  <Switch
                    id="interactive-shell"
                    checked={interactiveShell}
                    onCheckedChange={setInteractiveShell}
                  />
                  <div className="grid gap-0.5">
                    <Label htmlFor="interactive-shell" className="text-sm">{t("Interactive shell", "Shell interativo")}</Label>
                    <span className="text-muted-foreground text-xs">
                      {t("When on for this Agent (save above), persistent PTY session tools (shell_open/send/read/close/list) can drive interactive programs such as msfconsole/ssh/REPL", "Ligado neste Agent (salve acima), as tools de sessão PTY (shell_open/send/read/close/list) controlam programas interativos como msfconsole/ssh/REPL")}
                    </span>
                  </div>
                </div>
              )}
            </div>
          )}

          <div className="grid gap-2">
            <Label className="text-muted-foreground text-xs">{t("Variables (click to insert a placeholder, replaced with runtime data on render)", "Variáveis (clique para inserir o placeholder, trocado pelos dados na execução)")}</Label>
            <div className="flex flex-wrap gap-2">
              {variables.map((v) => (
                <Tooltip key={v.name}>
                  <TooltipTrigger asChild>
                    <button type="button" onClick={() => setPrompt((p) => `${p}{{.${v.name}}}`)}
                      className="hover:bg-muted inline-flex items-center gap-1 rounded-md border bg-muted/40 px-2 py-1 font-mono text-xs">
                      {`{{.${v.name}}}`}
                      <Badge variant="secondary" className="px-1 py-0 text-[10px]">{v.source}</Badge>
                    </button>
                  </TooltipTrigger>
                  <TooltipContent className="max-w-xs">
                    <p className="font-medium">{v.description}</p>
                    <p className="text-muted-foreground mt-1">{t("Example: ", "Exemplo: ")}{v.example}</p>
                  </TooltipContent>
                </Tooltip>
              ))}
              {variables.length === 0 && <span className="text-muted-foreground text-xs">{t("(no variables)", "(sem variáveis)")}</span>}
            </div>
          </div>

          <Textarea className="font-mono text-xs" rows={16} value={prompt}
            placeholder={t("Leave empty to use the built-in default prompt", "Vazio usa o prompt padrão nativo")} onChange={(e) => setPrompt(e.target.value)} />

          <div className="flex flex-wrap gap-2">
            <Dialog>
              <DialogTrigger asChild>
                <Button variant="outline" size="sm" onClick={doPreview}>
                  <EyeIcon />{t(" Preview", " Pré-visualizar")}
                </Button>
              </DialogTrigger>
              <DialogContent className="sm:max-w-2xl">
                <DialogHeader>
                  <DialogTitle>{t("Render preview", "Prévia")}</DialogTitle>
                  <DialogDescription>{t("All ", "Todos os ")}{`{{.Var}}`}{t(" were replaced by the backend with sample values.", " foram trocados pelo backend por valores de exemplo.")}</DialogDescription>
                </DialogHeader>
                <div className="max-h-[60vh] overflow-auto rounded-md border bg-muted/30 p-3">
                  <Markdown text={preview} />
                </div>
              </DialogContent>
            </Dialog>
            <Button size="sm" onClick={savePrompt}>
              <SaveIcon />{t(" Save as new version", " Salvar nova versão")}
            </Button>
            <Button variant="outline" size="sm" onClick={resetPrompt}>
              <RotateCcwIcon />{t(" Restore default", " Restaurar padrão")}
            </Button>
          </div>


          <Separator />
          <div className="grid gap-2">
            <Label className="text-muted-foreground text-xs">{t("Version history", "Histórico de versões")}</Label>
            <ul className="grid gap-1">
              {versions.map((ver, i) => (
                <li key={ver.version} className="flex items-center gap-2 rounded-md px-1 py-0.5 text-xs hover:bg-muted/50">
                  <span className="font-mono shrink-0">v{ver.version}</span>
                  {i === 0 && <Badge variant="secondary" className="px-1.5 py-0 shrink-0">{t("Current", "Atual")}</Badge>}
                  <span className="text-muted-foreground truncate flex-1">{ver.note}</span>
                  {ver.ts && (
                    <span className="text-muted-foreground/60 shrink-0 tabular-nums">
                      {new Date(ver.ts).toLocaleDateString(dateLocale, { month: "2-digit", day: "2-digit", hour: "2-digit", minute: "2-digit" })}
                    </span>
                  )}
                  <Button variant="ghost" size="icon-sm" className="size-6 shrink-0" onClick={() => setViewVer(ver)}>
                    <EyeIcon className="size-3" />
                  </Button>
                  {i > 0 && versions[0] && (
                    <Button variant="ghost" size="icon-sm" className="size-6 shrink-0" onClick={() => setDiffVer(ver)}>
                      <GitCompareIcon className="size-3" />
                    </Button>
                  )}
                </li>
              ))}
              {versions.length === 0 && (
                <li className="text-muted-foreground text-xs">{t("(no saved versions, using the built-in default)", "(sem versões salvas, usa o padrão nativo)")}</li>
              )}
            </ul>
          </div>

          {/* View version dialog */}
          <Dialog open={!!viewVer} onOpenChange={(o) => { if (!o) setViewVer(null); }}>
            <DialogContent className="sm:max-w-2xl">
              <DialogHeader>
                <DialogTitle>
                  v{viewVer?.version}
                  {viewVer?.version === versions[0]?.version && (
                    <Badge variant="secondary" className="ml-2 px-1.5 py-0 align-middle">{t("Current", "Atual")}</Badge>
                  )}
                </DialogTitle>
                <DialogDescription>
                  {viewVer?.note || t("(no note)", "(sem nota)")}
                  {viewVer?.ts && (
                    <span className="ml-2 text-muted-foreground/60">
                      {new Date(viewVer.ts).toLocaleString(dateLocale)}
                    </span>
                  )}
                </DialogDescription>
              </DialogHeader>
              <pre className="bg-muted max-h-[55vh] overflow-auto whitespace-pre-wrap rounded-md p-3 font-mono text-xs">
                {viewVer?.template_text || t("(empty)", "(vazio)")}
              </pre>
              <div className="flex gap-2 justify-end">
                {viewVer && viewVer.version !== versions[0]?.version && (
                  <Button variant="outline" size="sm" onClick={() => {
                    if (viewVer) { setDiffVer(viewVer); setViewVer(null); }
                  }}>
                    <GitCompareIcon className="mr-1 size-3.5" />{t(" Compare with current", " Comparar com a atual")}
                  </Button>
                )}
                <Button size="sm" onClick={() => {
                  if (viewVer) { setPrompt(viewVer.template_text); setViewVer(null); toast.success(t(`Loaded v${viewVer.version} into the editor; confirm with "Save as new version"`, `v${viewVer.version} carregada no editor; confirme em "Salvar nova versão"`)); }
                }}>
                  {t("Load into editor", "Carregar no editor")}
                </Button>
              </div>
            </DialogContent>
          </Dialog>

          {/* Compare versions dialog */}
          <Dialog open={!!diffVer} onOpenChange={(o) => { if (!o) setDiffVer(null); }}>
            <DialogContent className="sm:max-w-3xl">
              <DialogHeader>
                <DialogTitle>{t("Version comparison: v", "Comparação de versões: v")}{diffVer?.version} → v{versions[0]?.version}{t(" (current)", " (atual)")}</DialogTitle>
                <DialogDescription>
                  <span className="inline-flex items-center gap-3 text-xs">
                    <span className="rounded bg-red-500/15 px-1.5 py-0.5 text-red-600 dark:text-red-400">{t("- removed", "- removido")}</span>
                    <span className="rounded bg-green-500/15 px-1.5 py-0.5 text-green-600 dark:text-green-400">{t("+ added", "+ adicionado")}</span>
                  </span>
                </DialogDescription>
              </DialogHeader>
              <DiffView oldText={diffVer?.template_text ?? ""} newText={versions[0]?.template_text ?? ""} />
            </DialogContent>
          </Dialog>
        </div>
      </TabsContent>

      {/* Wrap-up prompt */}
      <TabsContent value="wrapup" className="min-h-0 flex-1 overflow-y-auto px-4 pb-4">
        <div className="grid gap-3">
          <p className="text-muted-foreground text-xs leading-relaxed">
            {t("When this Agent is stopped by ", "Quando este Agent é encerrado por ")}<b>{t("timeout", "timeout")}</b>{t(" or ", " ou ")}<b>{t("running out of steps", "fim dos passos")}</b>{t(", this \"wrap-up prompt\" is injected for one final round: first write back what was found but not stored, then output a one-line summary (no dangling work). Empty uses the built-in default.", ", este \"prompt de encerramento\" é injetado para uma última rodada: primeiro grava o que achou e não salvou, depois resume em uma frase (sem deixar pontas). Vazio usa o padrão.")}
          </p>
          <div className="flex items-center gap-2">
            <Label className="text-xs">{t("Wrap-up prompt text", "Texto do prompt de encerramento")}</Label>
            {wrapup.trim() ? (
              <Badge variant="secondary" className="px-1.5 py-0">{t("Custom", "Personalizado")}</Badge>
            ) : (
              <Badge variant="outline" className="px-1.5 py-0">{t("Use built-in default", "Usar o padrão")}</Badge>
            )}
          </div>
          <Textarea
            className="font-mono text-xs"
            rows={10}
            value={wrapup}
            placeholder={wrapupDefault || t("Leave empty to use the built-in wrap-up prompt", "Vazio usa o prompt de encerramento padrão")}
            onChange={(e) => setWrapup(e.target.value)}
          />
          <div className="grid gap-1.5">
            <Label htmlFor="wrapup-turns" className="text-xs">
              {t("Wrap-up rounds (max rounds of the wrap-up itself; 0 = built-in default ", "Rodadas de encerramento (máx. nessa fase; 0 = padrão ")}{wrapupTurnsDefault}{t(" rounds)", " rodadas)")}
            </Label>
            <Input id="wrapup-turns" type="number" min={0} className="h-8 w-32"
              value={wrapupTurns} onChange={(e) => setWrapupTurns(e.target.value)} />
          </div>
          <div className="flex gap-2">
            <Button size="sm" onClick={saveWrapup}>{t("Save", "Salvar")}</Button>
            <Button size="sm" variant="outline" onClick={resetWrapup}>{t("Restore default", "Restaurar padrão")}</Button>
          </div>
          {wrapupDefault && (
            <>
              <Separator />
              <div className="grid gap-1.5">
                <Label className="text-muted-foreground text-xs">{t("Built-in default (read-only, for reference)", "Padrão nativo (só leitura, referência)")}</Label>
                <pre className="text-muted-foreground max-h-40 overflow-y-auto rounded-md border bg-muted/30 p-2 text-xs whitespace-pre-wrap">
                  {wrapupDefault}
                </pre>
              </div>
            </>
          )}

          {ttSupported && (
            <>
              <Separator className="my-2" />
              <p className="text-muted-foreground text-xs leading-relaxed">
                <b>{t("Task-timeout wrap-up", "Encerramento por timeout da tarefa")}</b>{t(" (a separate setting from the per-run wrap-up above: ", " (é ")}<b>{t("two sets", "outro conjunto")}</b>{t("): injected when the ", ", separado do encerramento por execução acima): injetado quando a ")}<b>{t("whole task", "tarefa inteira")}</b>{t(" reaches its timeout and is about to end. Often the opposite of per-run (e.g. planner: per-run says \"keep planning\", task timeout says \"time is up, give the final verdict\"). Empty uses the built-in default.", " atinge o tempo limite e vai acabar. Costuma ser o oposto do por execução (ex.: planner: um diz \"continue planejando\", o outro \"acabou o tempo, dê o veredito\"). Vazio usa o padrão.")}
              </p>
              <div className="flex items-center gap-2">
                <Label className="text-xs">{t("Task-timeout wrap-up prompt text", "Texto do encerramento por timeout da tarefa")}</Label>
                {ttWrapup.trim() ? (
                  <Badge variant="secondary" className="px-1.5 py-0">{t("Custom", "Personalizado")}</Badge>
                ) : (
                  <Badge variant="outline" className="px-1.5 py-0">{t("Use built-in default", "Usar o padrão")}</Badge>
                )}
              </div>
              <Textarea
                className="font-mono text-xs"
                rows={10}
                value={ttWrapup}
                placeholder={ttWrapupDefault || t("Leave empty to use the built-in task-timeout wrap-up prompt", "Vazio usa o prompt padrão de timeout da tarefa")}
                onChange={(e) => setTtWrapup(e.target.value)}
              />
              <div className="grid gap-1.5">
                <Label htmlFor="tt-turns" className="text-xs">
                  {t("Wrap-up rounds (0 = built-in default ", "Rodadas de encerramento (0 = padrão ")}{ttTurnsDefault}{t(" rounds)", " rodadas)")}
                </Label>
                <Input id="tt-turns" type="number" min={0} className="h-8 w-32"
                  value={ttTurns} onChange={(e) => setTtTurns(e.target.value)} />
              </div>
              <div className="flex gap-2">
                <Button size="sm" onClick={saveTaskTimeoutWrapup}>{t("Save", "Salvar")}</Button>
                <Button size="sm" variant="outline" onClick={resetTaskTimeoutWrapup}>{t("Restore default", "Restaurar padrão")}</Button>
              </div>
              {ttWrapupDefault && (
                <div className="grid gap-1.5">
                  <Label className="text-muted-foreground text-xs">{t("Built-in default (read-only, for reference)", "Padrão nativo (só leitura, referência)")}</Label>
                  <pre className="text-muted-foreground max-h-40 overflow-y-auto rounded-md border bg-muted/30 p-2 text-xs whitespace-pre-wrap">
                    {ttWrapupDefault}
                  </pre>
                </div>
              )}
            </>
          )}
        </div>
      </TabsContent>

      {/* MCP visibility */}
      <TabsContent value="mcp" className="min-h-0 flex-1 overflow-y-auto px-4 pb-4">
        <p className="text-muted-foreground mb-3 text-xs">{t("Select the MCP servers this Agent can see.", "Marque os MCP servers visíveis para este Agent.")}</p>
        <div className="grid gap-2">
          {mcp.map((m) => (
            <label key={m.id} className="flex items-center gap-2 rounded-md border p-2 text-sm">
              <Checkbox checked={mcpVisible.includes(m.id)} onCheckedChange={() => toggleMcp(m.id)} />
              {m.name}
              <span className="text-muted-foreground ml-auto text-xs">{m.transport}</span>
            </label>
          ))}
          {mcp.length === 0 && <span className="text-muted-foreground text-xs">{t("(no MCP)", "(nenhum MCP)")}</span>}
        </div>
      </TabsContent>

      {/* Skill visibility */}
      <TabsContent value="skill" className="min-h-0 flex-1 overflow-y-auto px-4 pb-4">
        <p className="text-muted-foreground mb-3 text-xs">{t("Select the skills this Agent can see.", "Marque as Skills visíveis para este Agent.")}</p>
        <div className="grid gap-2">
          {skills.map((s) => (
            <label key={s.name} className="flex items-center gap-2 rounded-md border p-2 text-sm">
              <Checkbox checked={skillVisible.includes(s.name)} onCheckedChange={() => toggleSkill(s.name)} />
              <span className="font-mono text-xs">{s.name}</span>
              {s.description && <span className="text-muted-foreground ml-auto truncate text-xs">{s.description}</span>}
            </label>
          ))}
          {skills.length === 0 && <span className="text-muted-foreground text-xs">{t("(no skills)", "(nenhuma Skill)")}</span>}
        </div>
      </TabsContent>

      {/* Tools binding */}
      <TabsContent value="tools" className="min-h-0 flex-1 overflow-y-auto px-4 pb-4">
        <p className="text-muted-foreground mb-3 text-xs">{t("Select the built-in tools bound to this Agent.", "Marque as tools nativas vinculadas a este Agent.")}</p>
        <div className="grid gap-2">
          {tools.map((item) => {
            const isTraffic = TRAFFIC_TOOL_KEYS.has(item.key);
            const gated = isTraffic && !captureOn; // traffic tools need traffic capture on
            return (
              <label
                key={item.key}
                className={cn(
                  "flex items-center gap-2 rounded-md border p-2 text-sm",
                  gated && "opacity-60",
                )}
              >
                <Checkbox
                  checked={item.agents.includes(agentKey)}
                  disabled={gated}
                  onCheckedChange={() => toggleTool(item)}
                />
                <span className="font-mono text-xs">{item.key}</span>
                {isTraffic && (
                  <Badge variant="secondary" className="px-1 py-0 text-[9px]">{t("Traffic", "Tráfego")}</Badge>
                )}
                {!item.enabled && (
                  <Badge variant="outline" className="text-destructive px-1 py-0 text-[9px]">{t("Disabled", "Desativado")}</Badge>
                )}
                {gated ? (
                  <span className="text-muted-foreground ml-auto text-xs">{t("Traffic capture required", "Exige captura de tráfego")}</span>
                ) : (
                  item.description && (
                    <span className="text-muted-foreground ml-auto line-clamp-1 max-w-[55%] text-xs">
                      {item.description}
                    </span>
                  )
                )}
              </label>
            );
          })}
          {tools.length === 0 && <span className="text-muted-foreground text-xs">{t("(no tools)", "(nenhuma tool)")}</span>}
        </div>
      </TabsContent>

      {/* Triggers (P3, custom agents only) */}
      {isCustom && (
        <TabsContent value="triggers" className="min-h-0 flex-1 overflow-y-auto px-4 pb-4">
          <AgentTriggersTab agentKey={agentKey} agent={detail?.agent} />
        </TabsContent>
      )}
    </Tabs>
  );
}

// ---------- Diff helpers ----------

type DiffLine = { type: "same" | "add" | "del"; text: string };

function computeDiff(oldText: string, newText: string): DiffLine[] {
  const a = oldText.split("\n");
  const b = newText.split("\n");
  const m = a.length;
  const n = b.length;
  const dp: number[][] = Array.from({ length: m + 1 }, () => new Array(n + 1).fill(0));
  for (let i = 1; i <= m; i++)
    for (let j = 1; j <= n; j++)
      dp[i][j] = a[i - 1] === b[j - 1] ? dp[i - 1][j - 1] + 1 : Math.max(dp[i - 1][j], dp[i][j - 1]);
  const result: DiffLine[] = [];
  let i = m;
  let j = n;
  while (i > 0 || j > 0) {
    if (i > 0 && j > 0 && a[i - 1] === b[j - 1]) {
      result.unshift({ type: "same", text: a[i - 1] });
      i--;
      j--;
    } else if (j > 0 && (i === 0 || dp[i][j - 1] >= dp[i - 1][j])) {
      result.unshift({ type: "add", text: b[j - 1] });
      j--;
    } else {
      result.unshift({ type: "del", text: a[i - 1] });
      i--;
    }
  }
  return result;
}

function DiffView({ oldText, newText }: { oldText: string; newText: string }) {
  const lines = React.useMemo(() => computeDiff(oldText, newText), [oldText, newText]);
  return (
    <pre className="max-h-[60vh] overflow-auto rounded-md border bg-muted/30 p-2 font-mono text-xs leading-5">
      {lines.map((l, idx) => (
        <div
          key={idx}
          className={cn(
            "whitespace-pre-wrap px-1",
            l.type === "del" && "bg-red-500/15 text-red-700 dark:text-red-400",
            l.type === "add" && "bg-green-500/15 text-green-700 dark:text-green-400",
            l.type === "same" && "text-muted-foreground",
          )}
        >
          <span className="select-none mr-1 opacity-50">{l.type === "del" ? "-" : l.type === "add" ? "+" : " "}</span>
          {l.text}
        </div>
      ))}
    </pre>
  );
}

// AgentTriggersTab manages a custom agent's P3 triggers: list + add + delete.
// Each trigger fires (schedule/finding/goal met/task timeout/tool call, several allowed) → a new
// conversation runs
// in parallel with the base user message + auto context appended by the backend.
function AgentTriggersTab({ agentKey, agent }: { agentKey: string; agent?: Agent }) {
  const [triggers, setTriggers] = React.useState<AgentTrigger[]>([]);
  const [tools, setTools] = React.useState<Tool[]>([]);
  // What to do after a trigger (per agent); the initial value comes from the agent detail and changes
  // are saved at once.
  const [runMode, setRunMode] = React.useState<"serial" | "parallel">(agent?.trigger_run_mode ?? "serial");
  const [mergeMode, setMergeMode] = React.useState<"by_task" | "all" | "none">(agent?.trigger_merge_mode ?? "all");
  const [maxParallel, setMaxParallel] = React.useState(String(agent?.trigger_max_parallel ?? 5));
  React.useEffect(() => {
    setRunMode(agent?.trigger_run_mode ?? "serial");
    setMergeMode(agent?.trigger_merge_mode ?? "all");
    setMaxParallel(String(agent?.trigger_max_parallel ?? 5));
  }, [agent?.trigger_run_mode, agent?.trigger_merge_mode, agent?.trigger_max_parallel]);

  async function saveBehavior(patch: {
    trigger_run_mode?: "serial" | "parallel";
    trigger_merge_mode?: "by_task" | "all" | "none";
    trigger_max_parallel?: number;
  }) {
    try {
      await api.saveAgentConfig(agentKey, patch);
    } catch (e) {
      toast.error(t("Could not save the policy: ", "Falha ao salvar a política: ") + (e as Error).message);
    }
  }
  const [onInterval, setOnInterval] = React.useState(false);
  const [intervalSec, setIntervalSec] = React.useState("60");
  const [onFinding, setOnFinding] = React.useState(false);
  const [onGoalMet, setOnGoalMet] = React.useState(false);
  const [onTaskTimeout, setOnTaskTimeout] = React.useState(false);
  const [onToolCall, setOnToolCall] = React.useState(false);
  const [onTaskCreate, setOnTaskCreate] = React.useState(false);
  const [intervalMsg, setIntervalMsg] = React.useState("");
  const [findingMsg, setFindingMsg] = React.useState("");
  const [goalMsg, setGoalMsg] = React.useState("");
  const [taskTimeoutMsg, setTaskTimeoutMsg] = React.useState("");
  const [toolCallMsg, setToolCallMsg] = React.useState("");
  const [taskCreateMsg, setTaskCreateMsg] = React.useState("");
  const [toolNames, setToolNames] = React.useState<string[]>([]);
  const [saving, setSaving] = React.useState(false);
  // null = adding; otherwise the id of the trigger being edited.
  const [editingId, setEditingId] = React.useState<number | null>(null);

  const reload = React.useCallback(() => {
    api.agentTriggers(agentKey).then(setTriggers).catch(() => setTriggers([]));
  }, [agentKey]);
  React.useEffect(() => {
    reload();
  }, [reload]);
  React.useEffect(() => {
    api.tools().then(setTools).catch(() => setTools([]));
  }, []);

  function toggleTool(key: string) {
    setToolNames((prev) => (prev.includes(key) ? prev.filter((k) => k !== key) : [...prev, key]));
  }

  // resetForm clears the form and goes back to adding.
  function resetForm() {
    setEditingId(null);
    setOnInterval(false);
    setIntervalSec("60");
    setOnFinding(false);
    setOnGoalMet(false);
    setOnTaskTimeout(false);
    setOnToolCall(false);
    setOnTaskCreate(false);
    setIntervalMsg("");
    setFindingMsg("");
    setGoalMsg("");
    setTaskTimeoutMsg("");
    setToolCallMsg("");
    setTaskCreateMsg("");
    setToolNames([]);
  }

  // startEdit fills the form with an existing trigger and starts editing it.
  function startEdit(item: AgentTrigger) {
    setEditingId(item.id);
    setOnInterval(item.interval_sec > 0);
    setIntervalSec(item.interval_sec > 0 ? String(item.interval_sec) : "60");
    setOnFinding(item.on_finding);
    setOnGoalMet(item.on_goal_met);
    setOnTaskTimeout(item.on_task_timeout);
    setOnToolCall(item.on_tool_call);
    setOnTaskCreate(item.on_task_create);
    setIntervalMsg(item.interval_message);
    setFindingMsg(item.finding_message);
    setGoalMsg(item.goal_message);
    setTaskTimeoutMsg(item.task_timeout_message);
    setToolCallMsg(item.tool_call_message);
    setTaskCreateMsg(item.task_create_message);
    setToolNames(item.tool_names ?? []);
  }

  // submit adds or saves depending on editingId; editing keeps the trigger's enabled state.
  async function submit() {
    const n = onInterval ? Math.max(1, Math.floor(Number(intervalSec) || 0)) : 0;
    if (n === 0 && !onFinding && !onGoalMet && !onTaskTimeout && !onToolCall && !onTaskCreate) {
      toast.error(t("Choose at least one trigger condition", "Escolha ao menos uma condição de disparo"));
      return;
    }
    if (onToolCall && toolNames.length === 0) {
      toast.error(t("A tool-call trigger needs at least one tool", "O trigger de tool precisa de ao menos uma tool"));
      return;
    }
    const body = {
      interval_sec: n,
      on_finding: onFinding,
      on_goal_met: onGoalMet,
      on_task_timeout: onTaskTimeout,
      on_tool_call: onToolCall,
      on_task_create: onTaskCreate,
      interval_message: intervalMsg.trim(),
      finding_message: findingMsg.trim(),
      goal_message: goalMsg.trim(),
      task_timeout_message: taskTimeoutMsg.trim(),
      tool_call_message: toolCallMsg.trim(),
      task_create_message: taskCreateMsg.trim(),
      tool_names: onToolCall ? toolNames : [],
    };
    setSaving(true);
    try {
      if (editingId != null) {
        const cur = triggers.find((x) => x.id === editingId);
        await api.updateTrigger(editingId, { ...body, enabled: cur?.enabled ?? true });
        toast.success(t("Changes saved", "Alterações salvas"));
      } else {
        await api.createTrigger(agentKey, { ...body, enabled: true });
        toast.success(t("Trigger added", "Trigger adicionado"));
      }
      resetForm();
      reload();
    } catch (e) {
      toast.error((editingId != null ? t("Save failed: ", "Falha ao salvar: ") : t("Add failed: ", "Falha ao adicionar: ")) + (e as Error).message);
    } finally {
      setSaving(false);
    }
  }
  async function toggleEnabled(item: AgentTrigger) {
    try {
      await api.updateTrigger(item.id, {
        enabled: !item.enabled,
        interval_sec: item.interval_sec,
        on_finding: item.on_finding,
        on_goal_met: item.on_goal_met,
        on_task_timeout: item.on_task_timeout,
        on_tool_call: item.on_tool_call,
        on_task_create: item.on_task_create,
        interval_message: item.interval_message,
        finding_message: item.finding_message,
        goal_message: item.goal_message,
        task_timeout_message: item.task_timeout_message,
        tool_call_message: item.tool_call_message,
        task_create_message: item.task_create_message,
        tool_names: item.tool_names,
      });
      reload();
    } catch (e) {
      toast.error(t("Save failed: ", "Falha ao salvar: ") + (e as Error).message);
    }
  }
  async function del(id: number) {
    try {
      await api.deleteTrigger(id);
      if (editingId === id) resetForm();
      reload();
    } catch (e) {
      toast.error(t("Delete failed: ", "Falha ao excluir: ") + (e as Error).message);
    }
  }

  function condLabel(item: AgentTrigger): string {
    const parts: string[] = [];
    if (item.interval_sec > 0) parts.push(t(`Every ${item.interval_sec}s`, `A cada ${item.interval_sec}s`));
    if (item.on_finding) parts.push(t("Finding discovered", "Finding encontrado"));
    if (item.on_goal_met) parts.push(t("Goal reached", "Objetivo alcançado"));
    if (item.on_task_timeout) parts.push(t("Task timeout", "Timeout da tarefa"));
    if (item.on_tool_call) parts.push(t(`Tool call (${item.tool_names.length})`, `Chamada de tool (${item.tool_names.length})`));
    if (item.on_task_create) parts.push(t("Task created", "Tarefa criada"));
    return parts.join(" · ") || t("(no condition)", "(sem condição)");
  }

  return (
    <div className="grid gap-4">
      <p className="text-muted-foreground text-xs">
        {t("Triggers make this custom Agent run by itself: each firing ", "Triggers fazem este Agent rodar sozinho: cada disparo ")}<b>{t("runs in a new chat", "roda em uma conversa nova")}</b>{t(" (visible on the \"Chat\" page). Several conditions can be chosen; why it fired and the related task/finding/goal are appended to your base message.", " (visível em \"Conversa\"). Dá para marcar várias condições; o motivo do disparo e a tarefa/finding/objetivo entram depois da sua mensagem.")}
      </p>

      {/* What to do after a trigger */}
      <div className="grid gap-3 rounded-md border p-3">
        <Label className="text-muted-foreground text-xs">{t("Handling policy (how firings are queued/merged)", "Política (como os disparos entram na fila/juntam)")}</Label>
        <div className="flex flex-wrap items-center gap-4">
          <div className="grid gap-1">
            <Label className="text-xs">{t("Run mode", "Modo de execução")}</Label>
            <Select
              value={runMode}
              onValueChange={(v) => {
                const rm = v as "serial" | "parallel";
                setRunMode(rm);
                saveBehavior({ trigger_run_mode: rm });
              }}
            >
              <SelectTrigger size="sm" className="h-8 w-40">
                <SelectValue />
              </SelectTrigger>
              <SelectContent position="popper">
                <SelectItem value="serial">{t("Serial (queued, one at a time)", "Em série (fila, um por vez)")}</SelectItem>
                <SelectItem value="parallel">{t("Parallel (separate concurrent chats)", "Paralelo (conversas simultâneas)")}</SelectItem>
              </SelectContent>
            </Select>
          </div>

          <div className="grid gap-1">
            <Label className="text-xs">{t("Merge mode", "Modo de junção")}</Label>
            <Select
              value={mergeMode}
              disabled={runMode === "parallel"}
              onValueChange={(v) => {
                const mm = v as "by_task" | "all" | "none";
                setMergeMode(mm);
                saveBehavior({ trigger_merge_mode: mm });
              }}
            >
              <SelectTrigger size="sm" className="h-8 w-44">
                <SelectValue />
              </SelectTrigger>
              <SelectContent position="popper">
                <SelectItem value="by_task">{t("Merge by task", "Juntar por tarefa")}</SelectItem>
                <SelectItem value="all">{t("Merge all into one", "Juntar tudo em uma")}</SelectItem>
                <SelectItem value="none">{t("Do not merge", "Não juntar")}</SelectItem>
              </SelectContent>
            </Select>
          </div>

          {runMode === "parallel" && (
            <div className="grid gap-1">
              <Label htmlFor="tr-maxpar" className="text-xs">{t("Max concurrency (0 = unlimited)", "Máx. simultâneos (0 = sem limite)")}</Label>
              <Input
                id="tr-maxpar"
                type="number"
                min={0}
                className="h-8 w-28"
                value={maxParallel}
                onChange={(e) => setMaxParallel(e.target.value)}
                onBlur={() => {
                  const n = Math.max(0, Math.floor(Number(maxParallel) || 0));
                  setMaxParallel(String(n));
                  saveBehavior({ trigger_max_parallel: n });
                }}
              />
            </div>
          )}
        </div>
        <p className="text-muted-foreground text-xs">
          {runMode === "parallel"
            ? t("Parallel: each firing opens its own chat at once, no merging; firings over the limit wait for a slot.", "Paralelo: cada disparo abre uma conversa na hora, sem juntar; acima do limite, espera vaga.")
            : mergeMode === "by_task"
              ? t("Serial, by task: one run at a time per agent; queued events of the same task are merged into one chat.", "Série, por tarefa: uma execução por vez; eventos da mesma tarefa na fila viram uma conversa só.")
              : mergeMode === "all"
                ? t("Serial, merge all: one run at a time per agent; everything queued is merged into one chat.", "Série, juntar tudo: uma por vez; tudo que estiver na fila vira uma conversa só.")
                : t("Serial, no merge: one run at a time per agent; each firing gets its own chat.", "Série, sem juntar: uma por vez; cada disparo tem sua conversa.")}
        </p>
      </div>

      {/* Add / edit a trigger */}
      <div className="grid gap-3 rounded-md border p-3">
        <Label className="text-muted-foreground text-xs">
          {editingId != null
            ? t(`Edit trigger #${editingId} (click "Save changes" when done)`, `Editar trigger #${editingId} (clique em "Salvar alterações")`)
            : t("Add trigger (each condition can have its own message)", "Novo trigger (cada condição pode ter sua mensagem)")}
        </Label>

        {/* Schedule */}
        <div className="grid gap-1.5">
          <label className="flex items-center gap-2 text-sm">
            <Checkbox checked={onInterval} onCheckedChange={(v) => setOnInterval(!!v)} />{t(" Scheduled trigger", " Trigger agendado")}
          </label>
          {onInterval && (
            <div className="grid gap-1.5">
              <div className="flex items-center gap-2">
                <Label htmlFor="tr-interval" className="text-xs">{t("Every", "A cada")}</Label>
                <Input id="tr-interval" type="number" min={1} className="h-8 w-24"
                  value={intervalSec} onChange={(e) => setIntervalSec(e.target.value)} />
                <span className="text-muted-foreground text-xs">{t("seconds", "segundos")}</span>
              </div>
              <Textarea className="text-xs" rows={2} value={intervalMsg}
                placeholder={t("Message sent to the agent on schedule, e.g. check all tasks", "Mensagem enviada ao agent no agendamento, ex.: revisar todas as tarefas")} onChange={(e) => setIntervalMsg(e.target.value)} />
            </div>
          )}
        </div>

        {/* finding */}
        <div className="grid gap-1.5">
          <label className="flex items-center gap-2 text-sm">
            <Checkbox checked={onFinding} onCheckedChange={(v) => setOnFinding(!!v)} />{t(" On finding", " Ao encontrar um finding")}
          </label>
          {onFinding && (
            <Textarea className="text-xs" rows={2} value={findingMsg}
              placeholder={t("Message sent when a finding appears (task and finding details are attached)", "Mensagem quando surgir um finding (vão junto a tarefa e o finding)")} onChange={(e) => setFindingMsg(e.target.value)} />
          )}
        </div>

        {/* Goal met */}
        <div className="grid gap-1.5">
          <label className="flex items-center gap-2 text-sm">
            <Checkbox checked={onGoalMet} onCheckedChange={(v) => setOnGoalMet(!!v)} />{t(" On goal reached", " Ao alcançar o objetivo")}
          </label>
          {onGoalMet && (
            <Textarea className="text-xs" rows={2} value={goalMsg}
              placeholder={t("Message sent when the goal is reached (task and goal are attached)", "Mensagem quando o objetivo for alcançado (vão junto a tarefa e o objetivo)")} onChange={(e) => setGoalMsg(e.target.value)} />
          )}
        </div>

        {/* Task timeout */}
        <div className="grid gap-1.5">
          <label className="flex items-center gap-2 text-sm">
            <Checkbox checked={onTaskTimeout} onCheckedChange={(v) => setOnTaskTimeout(!!v)} />{t(" On task timeout", " No timeout da tarefa")}
          </label>
          {onTaskTimeout && (
            <Textarea className="text-xs" rows={2} value={taskTimeoutMsg}
              placeholder={t("Message sent on task timeout (task number and goal are attached)", "Mensagem no timeout (vão junto o número e o objetivo da tarefa)")} onChange={(e) => setTaskTimeoutMsg(e.target.value)} />
          )}
        </div>

        {/* Tool call */}
        <div className="grid gap-1.5">
          <label className="flex items-center gap-2 text-sm">
            <Checkbox checked={onToolCall} onCheckedChange={(v) => setOnToolCall(!!v)} />{t(" On tool call", " Na chamada de tool")}
          </label>
          {onToolCall && (
            <div className="grid gap-1.5">
              <div className="text-muted-foreground text-xs">
                {t("Choose the tools to watch (at least one); during a task, every ", "Escolha as tools a observar (ao menos uma); durante a tarefa, cada ")}<b>{t("completed call", "chamada concluída")}</b>{t(" of them fires. Selected: ", " delas dispara. Selecionadas: ")}{toolNames.length}{t(".", ".")}
              </div>
              <div className="max-h-40 overflow-y-auto rounded-md border p-2">
                {tools.length === 0 && <span className="text-muted-foreground text-xs">{t("(the tool list is empty)", "(lista de tools vazia)")}</span>}
                <div className="grid gap-1">
                  {tools.map((tool) => (
                    <label key={tool.key} className="flex items-start gap-2 text-xs">
                      <Checkbox className="mt-0.5" checked={toolNames.includes(tool.key)}
                        onCheckedChange={() => toggleTool(tool.key)} />
                      <span className="min-w-0">
                        <span className="font-medium">{tool.key}</span>
                        {tool.description && <span className="text-muted-foreground line-clamp-1"> {tool.description}</span>}
                      </span>
                    </label>
                  ))}
                </div>
              </div>
              <Textarea className="text-xs" rows={2} value={toolCallMsg}
                placeholder={t("Message sent when the tool is called (task, arguments and result are attached)", "Mensagem na chamada (vão junto a tarefa, os argumentos e o retorno)")} onChange={(e) => setToolCallMsg(e.target.value)} />
            </div>
          )}
        </div>

        {/* Task created */}
        <div className="grid gap-1.5">
          <label className="flex items-center gap-2 text-sm">
            <Checkbox checked={onTaskCreate} onCheckedChange={(v) => setOnTaskCreate(!!v)} />{t(" On task created", " Na criação da tarefa")}
          </label>
          {onTaskCreate && (
            <Textarea className="text-xs" rows={2} value={taskCreateMsg}
              placeholder={t("Message sent when a task is created (task number and goal are attached)", "Mensagem quando uma tarefa é criada (vão junto o número e o objetivo)")} onChange={(e) => setTaskCreateMsg(e.target.value)} />
          )}
        </div>

        <div className="flex items-center gap-2">
          <Button size="sm" onClick={submit} disabled={saving}>
            <SaveIcon /> {editingId != null ? t("Save changes", "Salvar alterações") : t("Add trigger", "Adicionar trigger")}
          </Button>
          {editingId != null && (
            <Button size="sm" variant="ghost" onClick={resetForm} disabled={saving}>
              <XIcon />{t(" Cancel editing", " Cancelar edição")}
            </Button>
          )}
        </div>
      </div>

      {/* Existing triggers */}
      <div className="grid gap-2">
        <Label className="text-muted-foreground text-xs">{t("Existing triggers", "Triggers cadastrados")}</Label>
        {triggers.length === 0 && <span className="text-muted-foreground text-xs">{t("(none)", "(nenhum)")}</span>}
        {triggers.map((item) => (
          <div
            key={item.id}
            className={cn(
              "flex items-start gap-2 rounded-md border p-2 text-sm",
              editingId === item.id && "border-primary bg-primary/5",
            )}
          >
            <Switch checked={item.enabled} onCheckedChange={() => toggleEnabled(item)} className="mt-0.5" />
            <div className="min-w-0 flex-1">
              <div className="flex flex-wrap items-center gap-1.5">
                <span className="font-medium">{condLabel(item)}</span>
                {!item.enabled && (
                  <Badge variant="outline" className="text-destructive px-1 py-0 text-[9px]">{t("Disabled", "Desativado")}</Badge>
                )}
              </div>
              <div className="text-muted-foreground grid gap-0.5 text-xs">
                {item.interval_sec > 0 && item.interval_message && <div className="line-clamp-1">{t("Schedule: ", "Agendado: ")}{item.interval_message}</div>}
                {item.on_finding && item.finding_message && <div className="line-clamp-1">{t("finding: ", "finding: ")}{item.finding_message}</div>}
                {item.on_goal_met && item.goal_message && <div className="line-clamp-1">{t("Goal: ", "Objetivo: ")}{item.goal_message}</div>}
                {item.on_task_timeout && item.task_timeout_message && <div className="line-clamp-1">{t("Timeout: ", "Timeout: ")}{item.task_timeout_message}</div>}
                {item.on_task_create && item.task_create_message && <div className="line-clamp-1">{t("Task created: ", "Tarefa criada: ")}{item.task_create_message}</div>}
                {item.on_tool_call && (
                  <>
                    <div className="line-clamp-1">{t("Tool: ", "Tool: ")}{item.tool_names.join(t(", ", ", ")) || t("(none selected)", "(nenhuma)")}</div>
                    {item.tool_call_message && <div className="line-clamp-1">{t("Message: ", "Mensagem: ")}{item.tool_call_message}</div>}
                  </>
                )}
              </div>
            </div>
            <Button variant="ghost" size="icon-sm" className="text-muted-foreground hover:text-foreground"
              onClick={() => startEdit(item)} title={t("Edit", "Editar")}>
              <PencilIcon className="size-3.5" />
            </Button>
            <Button variant="ghost" size="icon-sm" className="text-muted-foreground hover:text-destructive"
              onClick={() => del(item.id)} title={t("Delete", "Excluir")}>
              <Trash2Icon className="size-3.5" />
            </Button>
          </div>
        ))}
      </div>
    </div>
  );
}
