"use client";

import { t } from "@/i18n";
import * as React from "react";

import { CpuIcon, FlaskConicalIcon, KeyboardIcon, RadioTowerIcon, SearchIcon, ShieldAlertIcon } from "lucide-react";
import { toast } from "sonner";

import { Button } from "@/components/ui/button";
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
import { Switch } from "@/components/ui/switch";
import { api } from "@/lib/api";
import { CHAT_SEND_MODE_OPTIONS, type ChatSendMode, setChatSendMode, useChatSendMode } from "@/lib/chat-send-mode";
import type { Settings } from "@/lib/types";

import { UpdateCard } from "./_components/update-card";

export default function SystemSettingsPage() {
  const [trafficCapture, setTrafficCapture] = React.useState(false);
  const [agentTrafficBinding, setAgentTrafficBinding] = React.useState(false);
  const [webSearch, setWebSearch] = React.useState(false);
  const [backend, setBackend] = React.useState("ddgs");
  const [braveKeySet, setBraveKeySet] = React.useState(false);
  const [braveKeyInput, setBraveKeyInput] = React.useState("");
  const [tavilyKeySet, setTavilyKeySet] = React.useState(false);
  const [tavilyKeyInput, setTavilyKeyInput] = React.useState("");
  const [savingTavilyKey, setSavingTavilyKey] = React.useState(false);
  const [proxyInput, setProxyInput] = React.useState("");
  const [savingProxy, setSavingProxy] = React.useState(false);
  const [globalProxyInput, setGlobalProxyInput] = React.useState("");
  const [savingGlobalProxy, setSavingGlobalProxy] = React.useState(false);
  const [testing, setTesting] = React.useState(false);
  const [loaded, setLoaded] = React.useState(false);
  const [saving, setSaving] = React.useState(false);
  const [savingKey, setSavingKey] = React.useState(false);
  const [pyInterp, setPyInterp] = React.useState("");
  const [workers, setWorkers] = React.useState("3");
  const [savingWorkers, setSavingWorkers] = React.useState(false);
  // Where operation constraints are injected (all on by default).
  const [injectPlanner, setInjectPlanner] = React.useState(true);
  const [injectWorker, setInjectWorker] = React.useState(true);
  // Experimental: noa context compaction (off by default).
  const [noaCompaction, setNoaCompaction] = React.useState(false);
  // Frontend-only preference: read from and written to localStorage, not /api/settings.
  const sendMode = useChatSendMode();

  const apply = React.useCallback((s: Settings) => {
    setTrafficCapture(!!s.traffic_capture);
    setAgentTrafficBinding(!!s.agent_traffic_binding);
    setWebSearch(!!s.web_search_enabled);
    setBackend(s.web_search_backend || "ddgs");
    setBraveKeySet(!!s.brave_key_set);
    setTavilyKeySet(!!s.tavily_key_set);
    setProxyInput(s.web_search_proxy ?? "");
    setGlobalProxyInput(s.global_proxy ?? "");
    setPyInterp(s.python_interpreter ?? "");
    setWorkers(String(s.workers ?? 3));
    setInjectPlanner(s.constraints_inject_planner !== false);
    setInjectWorker(s.constraints_inject_worker !== false);
    setNoaCompaction(!!s.noa_compaction);
  }, []);

  const saveWorkers = () => {
    const n = Number(workers);
    if (!Number.isInteger(n) || n <= 0) {
      toast.error(t("Concurrency must be an integer greater than 0", "A concorrência precisa ser um inteiro maior que 0"));
      return;
    }
    setSavingWorkers(true);
    api
      .setSettings({ workers: n })
      .then((s) => {
        apply(s);
        toast.success(t("Concurrent work agents saved (applies to tasks started afterwards)", "Work agents simultâneos salvo (vale para tarefas iniciadas depois)"));
      })
      .catch((e) => toast.error(t("Save failed: ", "Falha ao salvar: ") + (e as Error).message))
      .finally(() => setSavingWorkers(false));
  };

  const savePython = () => {
    setSaving(true);
    api
      .setSettings({ python_interpreter: pyInterp.trim() })
      .then((s) => {
        apply(s);
        toast.success(t("Python interpreter setting saved", "Interpretador Python salvo"));
      })
      .catch((e) => toast.error(t("Save failed: ", "Falha ao salvar: ") + (e as Error).message))
      .finally(() => setSaving(false));
  };
  const detectPython = () => {
    setSaving(true);
    api
      .detectPython()
      .then((r) => setPyInterp(r.python_interpreter))
      .catch(() => undefined)
      .finally(() => setSaving(false));
  };

  React.useEffect(() => {
    api
      .settings()
      .then(apply)
      .catch(() => undefined)
      .finally(() => setLoaded(true));
  }, [apply]);

  const toggleTraffic = (v: boolean) => {
    setTrafficCapture(v); // optimistic
    setSaving(true);
    api
      .setSettings({ traffic_capture: v })
      .then(apply)
      .catch(() => setTrafficCapture(!v)) // revert on failure
      .finally(() => setSaving(false));
  };

  const toggleInjectPlanner = (v: boolean) => {
    setInjectPlanner(v); // optimistic
    api
      .setSettings({ constraints_inject_planner: v })
      .then(apply)
      .catch(() => setInjectPlanner(!v)); // revert on failure
  };

  const toggleAgentTrafficBinding = (v: boolean) => {
    setAgentTrafficBinding(v);
    setSaving(true);
    api
      .setSettings({ agent_traffic_binding: v })
      .then((s) => {
        apply(s);
        toast.success(v ? t("Automatic traffic linking by Agents enabled", "Vínculo automático de tráfego ativado") : t("Automatic traffic linking by Agents disabled", "Vínculo automático de tráfego desativado"));
      })
      .catch((e) => {
        setAgentTrafficBinding(!v);
        toast.error(t(`Save failed: ${(e as Error).message}`, `Falha ao salvar: ${(e as Error).message}`));
      })
      .finally(() => setSaving(false));
  };

  const toggleInjectWorker = (v: boolean) => {
    setInjectWorker(v); // optimistic
    api
      .setSettings({ constraints_inject_worker: v })
      .then(apply)
      .catch(() => setInjectWorker(!v)); // revert on failure
  };

  const toggleNoaCompaction = (v: boolean) => {
    setNoaCompaction(v); // optimistic
    api
      .setSettings({ noa_compaction: v })
      .then((s) => {
        apply(s);
        toast.success(v ? t("noa context compaction enabled (applies to runs started afterwards)", "Compactação noa ativada (vale para execuções novas)") : t("noa context compaction disabled (built-in compaction restored)", "Compactação noa desativada (voltou a nativa)"));
      })
      .catch((e) => {
        setNoaCompaction(!v); // revert on failure
        toast.error(t(`Save failed: ${(e as Error).message}`, `Falha ao salvar: ${(e as Error).message}`));
      });
  };

  // Persist a web-search patch (enable and/or backend). Optimistic with refetch.
  const saveWebSearch = (patch: Partial<Settings>) => {
    setSaving(true);
    api
      .setSettings(patch)
      .then((s) => {
        apply(s);
        toast.success(t("Web search settings saved", "Configuração de busca salva"));
      })
      .catch((e) => {
        toast.error(t("Save failed: ", "Falha ao salvar: ") + (e as Error).message);
        api
          .settings()
          .then(apply)
          .catch(() => undefined);
      })
      .finally(() => setSaving(false));
  };

  const saveBraveKey = () => {
    setSavingKey(true);
    api
      .setSettings({ brave_search_api_key: braveKeyInput })
      .then((s) => {
        apply(s);
        setBraveKeyInput("");
        toast.success(t("Brave API Key saved", "API Key do Brave salva"));
      })
      .catch((e) => toast.error(t("Save failed: ", "Falha ao salvar: ") + (e as Error).message))
      .finally(() => setSavingKey(false));
  };

  const saveTavilyKey = () => {
    setSavingTavilyKey(true);
    api
      .setSettings({ tavily_search_api_key: tavilyKeyInput })
      .then((s) => {
        apply(s);
        setTavilyKeyInput("");
        toast.success(t("Tavily API Key saved", "API Key do Tavily salva"));
      })
      .catch((e) => toast.error(t("Save failed: ", "Falha ao salvar: ") + (e as Error).message))
      .finally(() => setSavingTavilyKey(false));
  };

  const saveProxy = () => {
    setSavingProxy(true);
    api
      .setSettings({ web_search_proxy: proxyInput.trim() })
      .then((s) => {
        apply(s);
        toast.success(proxyInput.trim() ? t("Egress proxy saved", "Proxy de saída salvo") : t("Egress proxy cleared (direct connection)", "Proxy de saída removido (conexão direta)"));
      })
      .catch((e) => toast.error(t("Save failed: ", "Falha ao salvar: ") + (e as Error).message))
      .finally(() => setSavingProxy(false));
  };

  const saveGlobalProxy = () => {
    setSavingGlobalProxy(true);
    api
      .setSettings({ global_proxy: globalProxyInput.trim() })
      .then((s) => {
        apply(s);
        toast.success(globalProxyInput.trim() ? t("Global proxy saved", "Proxy global salvo") : t("Global proxy cleared (direct connection)", "Proxy global removido (conexão direta)"));
      })
      .catch((e) => toast.error(t("Save failed: ", "Falha ao salvar: ") + (e as Error).message))
      .finally(() => setSavingGlobalProxy(false));
  };

  // Run a real "test" search ("test") against the CURRENT form values (backend +
  // proxy + entered key), falling back to saved values server-side. Toasts result.
  const runTest = () => {
    setTesting(true);
    api
      .testWebSearch({
        web_search_backend: backend,
        web_search_proxy: proxyInput.trim(),
        brave_search_api_key: braveKeyInput,
        tavily_search_api_key: tavilyKeyInput,
      })
      .then((r) => {
        if (r.ok) toast.success(t(`Search test succeeded · ${r.backend} returned ${r.count} results`, `Teste de busca ok · ${r.backend} retornou ${r.count} resultados`));
        else toast.error(t("Search test failed: ", "Teste de busca falhou: ") + (r.error || t("Unknown error", "Erro desconhecido")));
      })
      .catch((e) => toast.error(t("Search test failed: ", "Teste de busca falhou: ") + (e as Error).message))
      .finally(() => setTesting(false));
  };

  // brave-free selected but no key stored and none being entered → tool stays off.
  const braveNeedsKey = webSearch && backend === "brave-free" && !braveKeySet;

  return (
    <div className="flex flex-1 flex-col gap-4 md:gap-6">
      <div>
        <h1 className="text-xl font-semibold tracking-tight">{t("Settings", "Configurações")}</h1>
        <p className="text-muted-foreground text-sm">{t("Global runtime switches", "Chaves globais de execução")}</p>
      </div>

      {/* Columns and not grid: the web search card is several times taller than the others, and its
          height changes with the chosen backend (the brave/tavily key input is conditional). A grid
          would stretch the row to the tallest card and leave a large gap beside it, while columns
          balance by content height. Cards are spaced with mb and not gap: in a multi-column layout
          column-gap only applies between columns, so the vertical spacing comes from the children. */}
      <div className="columns-1 gap-4 md:gap-6 lg:columns-2">
        <UpdateCard />

        <Card className="mb-4 break-inside-avoid md:mb-6">
          <CardHeader>
            <CardTitle className="flex items-center gap-2 text-base">
              <RadioTowerIcon className="size-4" />
              {t("Traffic capture", "Captura de tráfego")}
            </CardTitle>
            <CardDescription>
              {t("When on, all Agent HTTP traffic is recorded through the proxy, and Agents get the traffic_search / traffic_get tools and the proxy settings (mentioned in the prompt).", "Ligado, todo o tráfego HTTP dos Agents é gravado pelo proxy, e eles recebem as tools traffic_search / traffic_get e a config de proxy (citada no prompt).")}
              <br />
              {t("When off (default) no traffic is recorded: Agents ", "Desligado (padrão), nada é gravado: os Agents ")}
              <b>{t("do not", "não")}</b>{t(" get the proxy settings or traffic tools, and the prompts ", " recebem proxy nem tools de tráfego, e o prompt ")}<b>{t("contain nothing", "não traz nada")}</b>{t(" about the proxy. Switching rebuilds the Agents at once.", " sobre proxy. A troca recria os Agents na hora.")}
            </CardDescription>
          </CardHeader>
          <CardContent className="flex items-center justify-between gap-4">
            <Label htmlFor="traffic-capture" className="text-sm font-normal text-muted-foreground">
              {trafficCapture ? t("On · recording traffic and injecting the proxy", "Ligado · gravando tráfego e injetando o proxy") : t("Off · not recording or injecting the proxy", "Desligado · sem gravar nem injetar proxy")}
            </Label>
            <Switch
              id="traffic-capture"
              checked={trafficCapture}
              disabled={!loaded || saving}
              onCheckedChange={toggleTraffic}
            />
          </CardContent>
        </Card>

        <Card className="mb-4 break-inside-avoid md:mb-6">
          <CardHeader>
            <CardTitle className="flex items-center gap-2 text-base">
              <RadioTowerIcon className="size-4" />
              {t("Automatic traffic linking by Agents", "Vínculo automático de tráfego pelos Agents")}
            </CardTitle>
            <CardDescription id="agent-traffic-binding-description">
              {t("Off by default. When on, the report Agent triggered by a new finding checks existing HTTP requests/responses and links the matching traffic before writing the report. ", "Desligado por padrão. Ligado, o Agent de relatório acionado por um finding novo confere requests/responses HTTP e vincula o tráfego antes de escrever. ")}
              <b>{t("Reading packets and the extra tool calls use more tokens.", "Ler pacotes e as chamadas extras consomem mais tokens.")}</b>
              <br />
              {t("Reporting still works for TCP, uncaptured or unmatched traffic. This switch does not affect capture, manual linking or saved evidence. Applies from the next Agent round; turning it off rejects new automatic links at once.", "Com TCP, sem captura ou sem tráfego correspondente, o relatório continua normal. Não afeta a captura, o vínculo manual nem evidências salvas. Vale a partir da próxima rodada; desligar recusa novos vínculos na hora.")}
            </CardDescription>
          </CardHeader>
          <CardContent className="flex items-center justify-between gap-4">
            <Label htmlFor="agent-traffic-binding" className="text-sm font-normal text-muted-foreground">
              {agentTrafficBinding ? t("On · uses more tokens", "Ligado · consome mais tokens") : t("Off · manual linking still available", "Desligado · vínculo manual continua")}
            </Label>
            <Switch
              id="agent-traffic-binding"
              aria-describedby="agent-traffic-binding-description"
              checked={agentTrafficBinding}
              disabled={!loaded || saving}
              onCheckedChange={toggleAgentTrafficBinding}
            />
          </CardContent>
        </Card>

        <Card className="mb-4 break-inside-avoid md:mb-6">
          <CardHeader>
            <CardTitle className="flex items-center gap-2 text-base">
              <RadioTowerIcon className="size-4" />
              {t("Global proxy", "Proxy global")}
            </CardTitle>
            <CardDescription>
              {t("All Agents'", "Todo o ")}<b>{t("target traffic", "tráfego ao alvo")}</b>{t(" goes out through this proxy (hides the source IP / jump host). Supports ", " dos Agents sai por este proxy (esconde o IP de origem / jump host). Aceita ")}<b>http / https / socks5</b>{t(", with", ", com autenticação")}{" "}
              <code>user:pass</code>{t(" authentication. Empty = direct.", ". Vazio = direto.")}
              <br />
              {t("On ", "Ligada ")}<b>{t("Traffic capture", "Captura de tráfego")}</b>{t(" capture, it is the recording proxy's ", " a captura, ele é o ")}<b>{t("upstream", "upstream")}</b>{t(" (traffic is still fully recorded, then leaves through this proxy); with capture off, it is injected into the Agents' bash / WebFetch. Independent of the web search proxy and the LLM proxy.", " do proxy gravador (o tráfego é gravado e depois sai por ele); sem captura, é injetado no bash / WebFetch dos Agents. Independe do proxy de busca e do de LLM.")}
              <br />
              <b>{t("Hint", "Dica")}</b>{t(" Note: socks5 with ", " Atenção: socks5 com ")}<b>{t("capture off", "captura desligada")}</b>{t(" depends on each command line tool supporting ", " depende de cada ferramenta de linha de comando suportar ")}<code>ALL_PROXY</code>{t(" (curl does, some tools may ignore it). If you mainly use socks5, turn capture on: the MITM dials it itself, transparently to the tools.", " (curl suporta, algumas podem ignorar). Se usa mais socks5, ligue a captura: o MITM faz a conexão e as tools nem percebem.")}
            </CardDescription>
          </CardHeader>
          <CardContent className="flex flex-col gap-2">
            <Label htmlFor="global-proxy" className="text-sm font-normal text-muted-foreground">
              {t("Proxy address", "Endereço do proxy")}
            </Label>
            <div className="flex items-center gap-2">
              <Input
                id="global-proxy"
                autoComplete="off"
                placeholder={t("socks5://user:pass@host:1080 or http://host:port (empty = direct)", "socks5://user:pass@host:1080 ou http://host:port (vazio = direto)")}
                value={globalProxyInput}
                disabled={!loaded || savingGlobalProxy}
                onChange={(e) => setGlobalProxyInput(e.target.value)}
              />
              <Button type="button" onClick={saveGlobalProxy} disabled={!loaded || savingGlobalProxy}>
                {t("Save", "Salvar")}
              </Button>
            </div>
            <p className="text-muted-foreground text-xs">
              {globalProxyInput.trim() ? t("Configured · all target traffic goes through this proxy", "Configurado · todo o tráfego ao alvo passa por este proxy") : t("Not configured · target traffic goes out directly", "Não configurado · tráfego ao alvo sai direto")}
            </p>
          </CardContent>
        </Card>

        <Card className="mb-4 break-inside-avoid md:mb-6">
          <CardHeader>
            <CardTitle className="flex items-center gap-2 text-base">
              <ShieldAlertIcon className="size-4" />
              {t("Operation constraint injection", "Injeção de restrições de operação")}
            </CardTitle>
            <CardDescription>
              {t("When on, each task's ", "Ligado, as ")}<b>{t("operation constraints", "restrições de operação")}</b>{t(" (the allow/deny entries kept in the task overview) are added to the Agent's system prompt to bound exploration (e.g. \"current port only\", \"no brute force\").", " de cada tarefa (itens allow/deny da visão geral) entram no system prompt do Agent para delimitar a exploração (ex.: \"só a porta atual\", \"sem brute force\").")}
              <br />
              {t("Injection can be controlled separately for the ", "Dá para controlar separadamente a injeção no ")}<b>{t("planner", "planejador (planner)")}</b>{t(" and the ", " e no ")}<b>{t("worker", "executor (worker)")}</b>
              {t("; both on by default. Takes effect on the next round without rebuilding Agents. When off, that Agent no longer sees the constraints.", "; os dois vêm ligados. Vale na próxima rodada, sem recriar Agents. Desligado, o Agent não vê mais as restrições.")}
            </CardDescription>
          </CardHeader>
          <CardContent className="flex flex-col gap-4">
            <div className="flex items-center justify-between gap-4">
              <Label htmlFor="inject-planner" className="text-sm font-normal text-muted-foreground">
                {t("Inject into the planner", "Injetar no planner")}{injectPlanner ? t(" · on", " · ligado") : t(" · off", " · desligado")}
              </Label>
              <Switch
                id="inject-planner"
                checked={injectPlanner}
                disabled={!loaded}
                onCheckedChange={toggleInjectPlanner}
              />
            </div>
            <div className="flex items-center justify-between gap-4">
              <Label htmlFor="inject-worker" className="text-sm font-normal text-muted-foreground">
                {t("Inject into the worker", "Injetar no worker")}{injectWorker ? t(" · on", " · ligado") : t(" · off", " · desligado")}
              </Label>
              <Switch
                id="inject-worker"
                checked={injectWorker}
                disabled={!loaded}
                onCheckedChange={toggleInjectWorker}
              />
            </div>
          </CardContent>
        </Card>

        <Card className="mb-4 break-inside-avoid md:mb-6">
          <CardHeader>
            <CardTitle className="flex items-center gap-2 text-base">
              <FlaskConicalIcon className="size-4" />
              {t("Experimental features", "Recursos experimentais")}
            </CardTitle>
            <CardDescription>
              {t("Mechanisms still being validated, off by default. They may change Agent behavior or affect stability; enable them knowing the impact.", "Mecanismos ainda em validação, desligados por padrão. Podem mudar o comportamento dos Agents ou a estabilidade; ative sabendo do impacto.")}
              <br />
              <b>{t("noa context compaction", "Compactação de contexto noa")}</b>{t(": the model itself compresses long histories (norma v0.4.0). When on, the four Agent types on the platform (", ": o próprio modelo comprime históricos longos (norma v0.4.0). Ligado, os quatro tipos de Agent da plataforma (")}
              <b>{t("planner / worker / main Agent / chat", "planner / worker / Agent principal / chat")}</b>{t(") use noa to manage context instead of the built-in compaction; originals are archived in the task working directory. Applies to runs started afterwards without rebuilding Agents; turning it off restores the built-in compaction.", ") passam a usar o noa no lugar da compactação nativa; o original fica arquivado no diretório da tarefa. Vale para execuções novas, sem recriar Agents; desligar volta a nativa.")}
            </CardDescription>
          </CardHeader>
          <CardContent className="flex items-center justify-between gap-4">
            <Label htmlFor="noa-compaction" className="text-sm font-normal text-muted-foreground">
              {t("noa context compaction", "Compactação de contexto noa")}{noaCompaction ? t(" · on", " · ligado") : t(" · off", " · desligado")}
            </Label>
            <Switch
              id="noa-compaction"
              checked={noaCompaction}
              disabled={!loaded}
              onCheckedChange={toggleNoaCompaction}
            />
          </CardContent>
        </Card>

        <Card className="mb-4 break-inside-avoid md:mb-6">
          <CardHeader>
            <CardTitle className="flex items-center gap-2 text-base">
              <SearchIcon className="size-4" />
              {t("Web search", "Busca na web")}
            </CardTitle>
            <CardDescription>
              {t("This is the ", "Esta é a ")}<b>{t("master switch + source settings", "chave geral e a fonte")}</b>{t(" of web search. Only when it is on can you choose, in ", ". Só com ela ligada dá para escolher, na ")}<b>{t("each Agent's settings", "configuração de cada Agent")}</b>{t(", whether to enable ", ", se ele usa a busca ")}
              <b>web_search</b>{t(" (returns title/link/snippet only, no page body; WebFetch fetches pages). Web search does ", " (traz só título/link/resumo; o conteúdo é com o WebFetch). A busca ")}<b>{t("not", "não")}</b>
              {t(" use the recording proxy and is independent of traffic capture.", " passa pelo proxy gravador e independe da captura de tráfego.")}
              <br />
              {t("Sources: ", "Fontes: ")}<b>{t("DuckDuckGo (ddgs)", "DuckDuckGo (ddgs)")}</b>{t(" (no key), ", " (sem Key), ")}<b>{t("Brave (free tier)", "Brave (plano grátis)")}</b>{t(" (needs a Brave API Key), ", " (exige API Key do Brave), ")}{" "}
              <b>Tavily</b>{t(" (needs a Tavily API Key) or ", " (exige API Key do Tavily) ou ")}<b>DeepSeek</b>{t(" (reuses the current LLM config). With the master switch off, Agents cannot enable web search.", " (reusa a config de LLM atual). Com a chave geral desligada, nenhum Agent ativa a busca.")}
            </CardDescription>
          </CardHeader>
          <CardContent className="flex flex-col gap-4">
            <div className="flex items-center justify-between gap-4">
              <Label htmlFor="web-search" className="text-sm font-normal text-muted-foreground">
                {webSearch ? t("Master switch on · enable it per Agent in their settings", "Chave geral ligada · ative em cada Agent") : t("Off · Agents cannot enable web search", "Desligada · Agents não podem ativar a busca")}
              </Label>
              <Switch
                id="web-search"
                checked={webSearch}
                disabled={!loaded || saving}
                onCheckedChange={(v) => {
                  setWebSearch(v); // optimistic
                  saveWebSearch({ web_search_enabled: v });
                }}
              />
            </div>

            {webSearch && (
              <div className="flex items-center justify-between gap-4">
                <Label className="text-sm font-normal text-muted-foreground">{t("Search source", "Fonte de busca")}</Label>
                <Select
                  value={backend}
                  disabled={!loaded || saving}
                  onValueChange={(v) => {
                    setBackend(v); // optimistic
                    saveWebSearch({ web_search_backend: v });
                  }}
                >
                  <SelectTrigger className="w-48 shrink-0">
                    <SelectValue placeholder={t("Choose a source", "Escolha a fonte")} />
                  </SelectTrigger>
                  <SelectContent>
                    <SelectItem value="ddgs">{t("DuckDuckGo (ddgs · free, no key)", "DuckDuckGo (ddgs · grátis, sem Key)")}</SelectItem>
                    <SelectItem value="brave-free">{t("Brave (free tier · key required)", "Brave (grátis · exige Key)")}</SelectItem>
                    <SelectItem value="tavily">{t("Tavily (key required)", "Tavily (exige Key)")}</SelectItem>
                    <SelectItem value="deepseek">{t("DeepSeek (official)", "DeepSeek (oficial)")}</SelectItem>
                  </SelectContent>
                </Select>
              </div>
            )}

            {webSearch && backend === "deepseek" && (
              <div className="border-border/60 bg-muted/30 flex flex-col gap-2 rounded-md border p-3">
                <p className="text-sm font-medium">{t("Official DeepSeek web search", "Busca web oficial do DeepSeek")}</p>
                <p className="text-muted-foreground text-xs leading-relaxed">
                  {t("This source reuses the ", "Esta fonte usa a ")}<b>{t("currently active LLM config", "config de LLM ativa")}</b>{t(". So it ", ". Por isso ")}
                  <b>{t("supports only official DeepSeek models", "só funciona com modelos oficiais do DeepSeek")}</b>{t(", and that config ", ", e essa config ")}<b>{t("must use the anthropic protocol", "precisa usar o protocolo anthropic")}</b>
                  {t(": DeepSeek's OpenAI-protocol endpoint has no server-side search. Changing the LLM config may break this source.", ": o endpoint OpenAI do DeepSeek não faz busca no servidor. Trocar a config de LLM pode quebrar esta fonte.")}
                </p>
                <p className="text-muted-foreground text-xs leading-relaxed">
                  {t("Unlike the other sources, search is ", "Diferente das outras, a busca é ")}<b>{t("executed by DeepSeek's servers", "executada nos servidores do DeepSeek")}</b>{t(": each search costs an extra model call (tokens), and search requests ", ": cada busca gasta uma chamada extra (tokens), e as requests de busca ")}<b>{t("do not use the egress proxy above", "não passam pelo proxy de saída acima")}</b>{t(", and ", ", nem ")}<b>{t("are not recorded in traffic", "entram no registro de tráfego")}</b>{t("; results ", "; o retorno ")}<b>{t("have titles and links only", "traz só títulos e links")}</b>
                  {t(" (no snippet); WebFetch fetches the page when needed.", " (sem resumo); o WebFetch busca o texto quando precisar.")}
                </p>
                <p className="text-muted-foreground text-xs leading-relaxed">
                  {t("Checking these conditions is up to you, the system does not block; use \"Test search\" below to try it.", "Conferir essas condições é por sua conta, o sistema não bloqueia; use \"Testar busca\" para validar.")}
                </p>
              </div>
            )}

            {webSearch && backend === "brave-free" && (
              <div className="flex flex-col gap-2">
                <Label htmlFor="brave-key" className="text-sm font-normal text-muted-foreground">
                  Brave Search API Key
                  {braveKeySet && <span className="ml-2 text-xs text-emerald-500">{t("Configured", "Configurado")}</span>}
                </Label>
                <div className="flex items-center gap-2">
                  <Input
                    id="brave-key"
                    type="password"
                    autoComplete="off"
                    placeholder={braveKeySet ? t("Configured (empty keeps it)", "Configurada (vazio mantém)") : t("Enter the Brave API Key", "Informe a API Key do Brave")}
                    value={braveKeyInput}
                    disabled={!loaded || savingKey}
                    onChange={(e) => setBraveKeyInput(e.target.value)}
                  />
                  <Button
                    type="button"
                    onClick={saveBraveKey}
                    disabled={!loaded || savingKey || braveKeyInput.trim() === ""}
                  >
                    {t("Save", "Salvar")}
                  </Button>
                </div>
                {braveNeedsKey && (
                  <p className="text-xs text-amber-500">
                    {t("Brave is selected but no key is set: the search tool stays off until you save one.", "Brave selecionado sem Key: a busca só liga depois de salvar a Key.")}
                  </p>
                )}
                <p className="text-muted-foreground text-xs">
                  {t("The free tier is about 2,000 queries/month. Get a key at https://brave.com/search/api/.", "O plano grátis dá cerca de 2.000 buscas/mês. Pegue a Key em https://brave.com/search/api/.")}
                </p>
              </div>
            )}

            {webSearch && backend === "tavily" && (
              <div className="flex flex-col gap-2">
                <Label htmlFor="tavily-key" className="text-sm font-normal text-muted-foreground">
                  Tavily Search API Key
                  {tavilyKeySet && <span className="ml-2 text-xs text-emerald-500">{t("Configured", "Configurado")}</span>}
                </Label>
                <div className="flex items-center gap-2">
                  <Input
                    id="tavily-key"
                    type="password"
                    autoComplete="off"
                    placeholder={tavilyKeySet ? t("Configured (empty keeps it)", "Configurada (vazio mantém)") : t("Enter the Tavily API Key (tvly-…)", "Informe a API Key do Tavily (tvly-…)")}
                    value={tavilyKeyInput}
                    disabled={!loaded || savingTavilyKey}
                    onChange={(e) => setTavilyKeyInput(e.target.value)}
                  />
                  <Button
                    type="button"
                    onClick={saveTavilyKey}
                    disabled={!loaded || savingTavilyKey || tavilyKeyInput.trim() === ""}
                  >
                    {t("Save", "Salvar")}
                  </Button>
                </div>
                {webSearch && backend === "tavily" && !tavilyKeySet && (
                  <p className="text-xs text-amber-500">
                    {t("Tavily is selected but no key is set: the search tool stays off until you save one.", "Tavily selecionado sem Key: a busca só liga depois de salvar a Key.")}
                  </p>
                )}
                <p className="text-muted-foreground text-xs">{t("Sign up at https://tavily.com to get an API Key.", "Cadastre-se em https://tavily.com para obter a API Key.")}</p>
              </div>
            )}

            {webSearch && (
              <div className="flex flex-col gap-2">
                <Label htmlFor="ws-proxy" className="text-sm font-normal text-muted-foreground">
                  {t("Egress proxy (optional)", "Proxy de saída (opcional)")}
                </Label>
                <div className="flex items-center gap-2">
                  <Input
                    id="ws-proxy"
                    autoComplete="off"
                    placeholder={t("http://host:port or socks5://host:port (empty = direct)", "http://host:port ou socks5://host:port (vazio = direto)")}
                    value={proxyInput}
                    disabled={!loaded || savingProxy}
                    onChange={(e) => setProxyInput(e.target.value)}
                  />
                  <Button type="button" onClick={saveProxy} disabled={!loaded || savingProxy}>
                    {t("Save", "Salvar")}
                  </Button>
                </div>
                <p className="text-muted-foreground text-xs">
                  {t("Separate egress proxy used only to reach the search endpoint (VPN/SOCKS etc.), unrelated to the recording MITM proxy.", "Proxy de saída só para o endpoint de busca (VPN/SOCKS etc.), sem relação com o proxy MITM gravador.")}
                </p>
              </div>
            )}

            {webSearch && (
              <div className="flex items-center justify-between gap-4 border-t pt-4">
                <p className="text-muted-foreground text-xs">
                  {t("Run one real search for \"test\" with the current settings (source + proxy + key) to verify it works.", "Faz uma busca real por \"test\" com a config atual (fonte + proxy + Key) para validar.")}
                </p>
                <Button
                  type="button"
                  variant="outline"
                  onClick={runTest}
                  disabled={!loaded || testing}
                  className="shrink-0"
                >
                  {testing ? t("Testing…", "Testando…") : t("Test search", "Testar busca")}
                </Button>
              </div>
            )}
          </CardContent>
        </Card>

        <Card className="mb-4 break-inside-avoid md:mb-6">
          <CardHeader>
            <CardTitle className="flex items-center gap-2 text-base">
              <RadioTowerIcon className="size-4" />
              {t("Custom scripts · Python interpreter", "Scripts personalizados · interpretador Python")}
            </CardTitle>
            <CardDescription>
              {t("Custom ", "Tools personalizadas do tipo ")}<b>script</b>{t(" tools run Python with it. It is detected at startup (python3 first); you can enter the absolute path of a venv or a specific version, or leave it empty to detect at runtime.", " rodam Python com ele. É detectado ao iniciar (python3 primeiro); pode informar o caminho de um venv ou versão específica, ou deixar vazio.")}
            </CardDescription>
          </CardHeader>
          <CardContent className="flex flex-col gap-3">
            <div className="flex items-center gap-2">
              <Input
                className="font-mono text-sm"
                placeholder={t("/usr/bin/python3 (empty = auto-detect)", "/usr/bin/python3 (vazio = detectar)")}
                value={pyInterp}
                disabled={!loaded || saving}
                onChange={(e) => setPyInterp(e.target.value)}
              />
              <Button variant="outline" onClick={detectPython} disabled={!loaded || saving}>
                {t("Detect again", "Detectar de novo")}
              </Button>
              <Button onClick={savePython} disabled={!loaded || saving}>
                {t("Save", "Salvar")}
              </Button>
            </div>
          </CardContent>
        </Card>

        <Card className="mb-4 break-inside-avoid md:mb-6">
          <CardHeader>
            <CardTitle className="flex items-center gap-2 text-base">
              <CpuIcon className="size-4" />
              {t("Concurrency · Work Agents", "Concorrência · Work Agents")}
            </CardTitle>
            <CardDescription>
              {t("Work agents running concurrently per task (default 3). More means more parallel probing and more cost. Changes ", "Work agents rodando ao mesmo tempo por tarefa (padrão 3). Mais agents, mais sondagem em paralelo e mais custo. A mudança ")}
              <b>{t("apply to tasks started afterwards", "vale para tarefas iniciadas depois")}</b>{t("; running tasks are unaffected.", "; as em execução não mudam.")}
            </CardDescription>
          </CardHeader>
          <CardContent className="flex flex-col gap-3">
            <div className="flex items-center gap-2">
              <Input
                type="number"
                min={1}
                className="w-32 font-mono text-sm"
                placeholder="3"
                value={workers}
                disabled={!loaded || savingWorkers}
                onChange={(e) => setWorkers(e.target.value)}
              />
              <Button onClick={saveWorkers} disabled={!loaded || savingWorkers}>
                {t("Save", "Salvar")}
              </Button>
            </div>
          </CardContent>
        </Card>

        <Card className="mb-4 break-inside-avoid md:mb-6">
          <CardHeader>
            <CardTitle className="flex items-center gap-2 text-base">
              <KeyboardIcon className="size-4" />
              {t("Chat input send key", "Tecla de envio no chat")}
            </CardTitle>
            <CardDescription>
              {t("Shared by the chat page and the main Agent input in task details; applies at once, no save needed.", "Vale para o chat e para o Agent principal na tarefa; aplica na hora, sem salvar.")}
              <br />
              {t("This preference ", "Essa preferência ")}<b>{t("is stored in this browser only", "fica só neste navegador")}</b>{t(", not synced with the account; set it again after switching browsers or clearing site data.", ", não vai junto com a conta; configure de novo ao trocar de navegador ou limpar os dados.")}
            </CardDescription>
          </CardHeader>
          <CardContent className="flex items-center justify-between gap-4">
            <Label htmlFor="chat-send-mode" className="text-sm font-normal text-muted-foreground">
              {t("Send with", "Enviar com")}
            </Label>
            <Select value={sendMode} onValueChange={(v) => setChatSendMode(v as ChatSendMode)}>
              <SelectTrigger id="chat-send-mode" className="w-72">
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                {CHAT_SEND_MODE_OPTIONS.map((option) => (
                  <SelectItem key={option.value} value={option.value}>
                    {option.label}
                  </SelectItem>
                ))}
              </SelectContent>
            </Select>
          </CardContent>
        </Card>
      </div>
    </div>
  );
}
