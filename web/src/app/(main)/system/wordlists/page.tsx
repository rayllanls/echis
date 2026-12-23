"use client";

import { dateLocale, t } from "@/i18n";
import * as React from "react";

import { DownloadIcon, ExternalLinkIcon, Trash2Icon, XIcon } from "lucide-react";
import { toast } from "sonner";

import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Card, CardContent } from "@/components/ui/card";
import { Progress } from "@/components/ui/progress";
import { api } from "@/lib/api";
import type { Wordlist } from "@/lib/types";

const ABOUT: Record<Wordlist["id"], string> = {
  seclists: t(
    "Thousands of lists for paths, subdomains, parameters, user names and passwords.",
    "Milhares de listas de caminhos, subdomínios, parâmetros, usuários e senhas.",
  ),
  rockyou: t("14 million leaked passwords, for cracking hashes.", "14 milhões de senhas vazadas, para quebrar hashes."),
};

function size(bytes: number) {
  const [value, unit] = bytes >= 1e9 ? [bytes / 1e9, "GB"] : [bytes / 1e6, "MB"];
  return `${value.toLocaleString(dateLocale, { maximumFractionDigits: 1 })} ${unit}`;
}

export default function WordlistsPage() {
  const [lists, setLists] = React.useState<Wordlist[]>([]);
  const [asking, setAsking] = React.useState("");

  const load = React.useCallback(
    () =>
      api
        .wordlists()
        .then(setLists)
        .catch((e: Error) => toast.error(e.message)),
    [],
  );
  const downloading = lists.some((l) => l.downloading);
  React.useEffect(() => {
    void load();
    if (!downloading) return;
    const timer = setInterval(load, 1000);
    return () => clearInterval(timer);
  }, [load, downloading]);

  async function run(action: Promise<unknown>) {
    setAsking("");
    try {
      await action;
    } catch (e) {
      toast.error((e as Error).message);
    }
    await load();
  }

  return (
    <div className="flex flex-col gap-4">
      <div>
        <h1 className="font-semibold text-xl">Wordlists</h1>
        <p className="text-muted-foreground text-sm">
          {t(
            "Larger lists for the agents to use. Echis already comes with three small ones (paths, parameters and common passwords).",
            "Listas maiores para os agentes usarem. O Echis já vem com três pequenas (caminhos, parâmetros e senhas comuns).",
          )}
        </p>
      </div>
      <div className="grid gap-4 lg:grid-cols-2">
        {lists.map((l) => (
          <Card key={l.id}>
            <CardContent className="grid gap-3">
              <div className="flex items-center gap-2">
                <h2 className="font-medium">{l.name}</h2>
                {l.installed && <Badge variant="outline">{t("Installed", "Instalada")}</Badge>}
              </div>
              <p className="text-muted-foreground text-sm">{ABOUT[l.id]}</p>
              <p className="text-sm">
                {t(`Download ${size(l.download)}, takes ${size(l.size)} on disk`, `Download de ${size(l.download)}, ocupa ${size(l.size)} no disco`)}
              </p>
              <a className="flex w-fit items-center gap-1 text-muted-foreground text-xs hover:underline" href={l.source} target="_blank" rel="noreferrer">
                {t("Source:", "Fonte:")} {l.version}
                <ExternalLinkIcon className="size-3" />
              </a>
              {l.downloading && (
                <div className="grid gap-1">
                  <Progress value={Math.min(100, (100 * l.done) / l.download)} />
                  <span className="text-muted-foreground text-xs">
                    {l.done < l.download ? `${size(l.done)} / ${size(l.download)}` : t("Checking the files…", "Conferindo os arquivos…")}
                  </span>
                </div>
              )}
              {l.error && !l.downloading && (
                <p className="text-destructive text-sm">
                  {t("The download failed:", "O download falhou:")} {l.error}
                </p>
              )}
              <div className="flex flex-wrap items-center gap-2">
                {l.downloading ? (
                  <Button size="sm" variant="outline" onClick={() => run(api.removeWordlist(l.id))}>
                    <XIcon />
                    {t("Cancel", "Cancelar")}
                  </Button>
                ) : !l.installed ? (
                  <Button size="sm" onClick={() => run(api.downloadWordlist(l.id))}>
                    <DownloadIcon />
                    {t("Download", "Baixar")}
                  </Button>
                ) : asking === l.id ? (
                  <>
                    <Button size="sm" variant="destructive" onClick={() => run(api.removeWordlist(l.id))}>
                      {t(`Delete ${size(l.size)}`, `Excluir ${size(l.size)}`)}
                    </Button>
                    <Button size="sm" variant="outline" onClick={() => setAsking("")}>
                      {t("Keep", "Manter")}
                    </Button>
                  </>
                ) : (
                  <Button size="sm" variant="outline" onClick={() => setAsking(l.id)}>
                    <Trash2Icon />
                    {t("Remove", "Remover")}
                  </Button>
                )}
              </div>
            </CardContent>
          </Card>
        ))}
      </div>
    </div>
  );
}
