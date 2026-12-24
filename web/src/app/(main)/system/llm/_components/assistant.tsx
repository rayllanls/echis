"use client";

import { t } from "@/i18n";
import * as React from "react";

import { KeyRoundIcon } from "lucide-react";
import { toast } from "sonner";

import { CopyButton } from "@/components/copy-button";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Card, CardContent } from "@/components/ui/card";
import { Tabs, TabsContent, TabsList, TabsTrigger } from "@/components/ui/tabs";
import { api } from "@/lib/api";

// The tools can take minutes (scans, calls waiting for approval), more than some assistants wait.
const TIMEOUT_S = 1800;

function setups(url: string, token: string) {
  return [
    {
      id: "claude",
      name: "Claude Code",
      where: t("Run in the terminal:", "Rode no terminal:"),
      text: `claude mcp add --scope user --transport http echis ${url} --header "Authorization: Bearer ${token}"`,
    },
    {
      id: "codex",
      name: "Codex",
      where: t("Add to ~/.codex/config.toml:", "Adicione em ~/.codex/config.toml:"),
      text: `[mcp_servers.echis]\nurl = "${url}"\nhttp_headers = { Authorization = "Bearer ${token}" }\ntool_timeout_sec = ${TIMEOUT_S}`,
    },
    {
      id: "opencode",
      name: "OpenCode",
      where: t("Add to ~/.config/opencode/opencode.json:", "Adicione em ~/.config/opencode/opencode.json:"),
      text: JSON.stringify(
        {
          mcp: {
            echis: { type: "remote", url, headers: { Authorization: `Bearer ${token}` }, oauth: false, timeout: TIMEOUT_S * 1000 },
          },
        },
        null,
        2,
      ),
    },
    {
      id: "antigravity",
      name: "Antigravity",
      where: t(
        "Run in the terminal. Antigravity connects, but Gemini may refuse to run a security test:",
        "Rode no terminal. O Antigravity conecta, mas o Gemini pode se recusar a executar um teste de segurança:",
      ),
      text: `agy mcp add --header "Authorization: Bearer ${token}" echis ${url}`,
    },
  ];
}

// AssistantPanel connects an assistant that already has its own account, as an alternative to an API key.
export function AssistantPanel() {
  const [enabled, setEnabled] = React.useState<boolean | null>(null);
  const [token, setToken] = React.useState("");
  const [busy, setBusy] = React.useState(false);
  const [url, setUrl] = React.useState("");

  React.useEffect(() => {
    setUrl(`${window.location.origin}/mcp`);
    api
      .assistantStatus()
      .then((s) => setEnabled(s.enabled))
      .catch((e: Error) => toast.error(e.message));
  }, []);

  async function run(action: () => Promise<void>) {
    setBusy(true);
    try {
      await action();
    } catch (e) {
      toast.error((e as Error).message);
    } finally {
      setBusy(false);
    }
  }
  const create = () =>
    run(async () => {
      setToken((await api.assistantNewToken()).token);
      setEnabled(true);
    });
  const remove = () =>
    run(async () => {
      await api.assistantDropToken();
      setToken("");
      setEnabled(false);
    });

  return (
    <Card>
      <CardContent className="grid gap-6">
        <div className="grid gap-1">
          <h2 className="font-medium">{t("Use the account you already have, without an API key", "Use a conta que você já tem, sem API key")}</h2>
          <p className="text-muted-foreground text-sm">
            {t(
              "Claude Code, Codex and other assistants connect through MCP and run the test themselves. Echis provides the tools, isolates the commands, applies the rules and records the findings.",
              "O Claude Code, o Codex e outros assistentes conectam pelo MCP e fazem o teste eles mesmos. O Echis fornece as ferramentas, isola os comandos, aplica as regras e registra os findings.",
            )}
          </p>
        </div>

        <div className="grid gap-2">
          <h3 className="flex items-center gap-2 font-medium text-sm">
            {t("1. Create the token", "1. Crie o token")}
            {enabled && <Badge variant="outline">{t("Active", "Ativo")}</Badge>}
          </h3>
          <div className="flex flex-wrap gap-2">
            <Button size="sm" onClick={create} disabled={busy || enabled === null}>
              <KeyRoundIcon />
              {enabled ? t("Create a new token", "Criar novo token") : t("Create token", "Criar token")}
            </Button>
            {enabled && (
              <Button size="sm" variant="outline" onClick={remove} disabled={busy}>
                {t("Remove access", "Remover acesso")}
              </Button>
            )}
          </div>
          <p className="text-muted-foreground text-xs">
            {token
              ? t("The token is in the settings below. It is only shown now; copy it before leaving.", "O token está na configuração abaixo. Ele só aparece agora; copie antes de sair.")
              : enabled
                ? t("The current token cannot be shown again. A new one replaces it and disconnects the assistants that use it.", "O token atual não pode ser mostrado de novo. Um novo substitui ele e desconecta os assistentes que o usam.")
                : t("It gives access only to the tasks run by assistants, not to this panel.", "Ele dá acesso só às tarefas feitas por assistentes, não a este painel.")}
          </p>
        </div>

        <div className="grid gap-2">
          <h3 className="font-medium text-sm">{t("2. Connect the assistant", "2. Conecte o assistente")}</h3>
          <Tabs defaultValue="claude">
            <TabsList>
              {setups(url, "").map((s) => (
                <TabsTrigger key={s.id} value={s.id}>
                  {s.name}
                </TabsTrigger>
              ))}
            </TabsList>
            {setups(url, token || "TOKEN").map((s) => (
              <TabsContent key={s.id} value={s.id} className="grid gap-2 pt-2">
                <div className="flex items-center justify-between gap-2">
                  <span className="text-muted-foreground text-sm">{s.where}</span>
                  <CopyButton text={token && s.text} />
                </div>
                <pre className="overflow-x-auto whitespace-pre-wrap break-all rounded-md border bg-muted/50 p-3 font-mono text-xs">{s.text}</pre>
              </TabsContent>
            ))}
          </Tabs>
        </div>

        <div className="grid gap-2">
          <h3 className="font-medium text-sm">{t("3. Ask for the test", "3. Peça o teste")}</h3>
          <p className="text-muted-foreground text-sm">
            {t(
              "In the assistant, say the target and the goal, for example: “Use Echis to test my lab at http://10.0.0.5 and get access to the admin panel”. You can also create the task here, choosing the assistant as who runs it, and ask it to open the task by its number.",
              "No assistente, diga o alvo e o objetivo, por exemplo: “Use o Echis para testar meu lab em http://10.0.0.5 e conseguir acesso ao painel admin”. Você também pode criar a tarefa aqui, escolhendo o assistente como quem executa, e pedir para ele abrir a tarefa pelo número.",
            )}
          </p>
        </div>
      </CardContent>
    </Card>
  );
}
