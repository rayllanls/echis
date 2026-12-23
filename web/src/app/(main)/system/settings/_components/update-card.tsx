"use client";

import { t } from "@/i18n";
import * as React from "react";

import {
  CheckCircle2Icon,
  DownloadIcon,
  ExternalLinkIcon,
  RefreshCwIcon,
  RotateCcwIcon,
  TriangleAlertIcon,
} from "lucide-react";
import { toast } from "sonner";

import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card";
import { Progress } from "@/components/ui/progress";
import { api, sseUrl } from "@/lib/api";
import { UPDATES_ENABLED } from "@/lib/updates";
import type { UpdateCheck, UpdateProgress } from "@/lib/types";

/** 等待新版本上线的最长时间。一次升级要经过三次进程启动（暂存 → 换装 → 新版），
 *  每次都是秒级，三分钟足够覆盖慢磁盘和 Docker 容器重建。 */
const RESTART_TIMEOUT_MS = 180_000;

function humanSize(n?: number): string {
  if (!n || n <= 0) return "";
  const units = ["B", "KB", "MB", "GB"];
  let v = n;
  let i = 0;
  while (v >= 1024 && i < units.length - 1) {
    v /= 1024;
    i++;
  }
  return `${v.toFixed(i === 0 ? 0 : 1)} ${units[i]}`;
}

const sleep = (ms: number) => new Promise((r) => setTimeout(r, ms));

export function UpdateCard() {
  return UPDATES_ENABLED ? <ActiveUpdateCard /> : <DisabledUpdateCard />;
}

function DisabledUpdateCard() {
  return (
    <Card className="mb-4 break-inside-avoid md:mb-6">
      <CardHeader>
        <CardTitle className="text-base">{t("Version and updates", "Versão e atualizações")}</CardTitle>
        <CardDescription>
          {t(
            "Automatic updates are disabled: Echis has no releases of its own yet. To update, get the new source code and build it again.",
            "A atualização automática está desativada: o Echis ainda não tem versões próprias. Para atualizar, baixe o código novo e compile de novo.",
          )}
        </CardDescription>
      </CardHeader>
    </Card>
  );
}

function ActiveUpdateCard() {
  const [info, setInfo] = React.useState<UpdateCheck | null>(null);
  const [checking, setChecking] = React.useState(true);
  const [progress, setProgress] = React.useState<UpdateProgress | null>(null);
  // 与 progress 分开：暂存完成后进程就没了，SSE 会断，此时要切到轮询 /api/health。
  const [restarting, setRestarting] = React.useState(false);
  const [busy, setBusy] = React.useState(false);

  // quiet 同时决定要不要绕过后端缓存：进页面时的自动检查用缓存（顶栏刚查过），
  // 用户手动点「检查更新」则强制回源，否则刚发布的版本要等缓存过期才看得到。
  const check = React.useCallback((quiet = false) => {
    setChecking(true);
    api
      .checkUpdate(!quiet)
      .then((r) => {
        setInfo(r);
        if (!quiet) {
          if (r.error) toast.error(t("Update check failed: ", "Falha ao verificar atualização: ") + r.error);
          else if (r.has_update) toast.success(t(`New version ${r.latest} available`, `Nova versão ${r.latest} disponível`));
          else if (r.comparable) toast.success(t("You are on the latest version", "Você está na versão mais recente"));
        }
      })
      .catch((e) => {
        if (!quiet) toast.error(t("Update check failed: ", "Falha ao verificar atualização: ") + (e as Error).message);
      })
      .finally(() => setChecking(false));
  }, []);

  React.useEffect(() => {
    check(true);
  }, [check]);

  // 轮询 /api/health 直到版本号变化。
  //
  // 判据必须是"版本变了"而不是"能连上了"：换装过程中旧版本会短暂地重新起来一次
  // （那一次只负责把 artex.new 换上去然后立刻退出），只看连通性会误判成功。
  const waitForNewVersion = React.useCallback(async (fromVersion: string) => {
    setRestarting(true);
    const deadline = Date.now() + RESTART_TIMEOUT_MS;
    while (Date.now() < deadline) {
      await sleep(2000);
      try {
        const r = await fetch("/api/health", { cache: "no-store" });
        if (r.ok) {
          const j = (await r.json()) as { version?: string };
          if (j.version && j.version !== fromVersion) {
            toast.success(t(`Updated to ${j.version}, reloading the page`, `Atualizado para ${j.version}, recarregando a página`));
            await sleep(800);
            window.location.reload();
            return;
          }
        }
      } catch {
        // 重启窗口内连不上是预期的，继续轮询。
      }
    }
    setRestarting(false);
    toast.error(t("Timed out waiting for the restart. Check the backend log, or confirm artex was started with start.sh / start.bat.", "Tempo esgotado esperando o reinício. Veja o log do backend ou confirme que o artex foi iniciado por start.sh / start.bat."));
  }, []);

  // 订阅更新进度。SSE 不走 Next 的 /api 重写（那层会缓冲，事件推不出来）。
  const openStream = React.useCallback(
    (fromVersion: string) => {
      const es = new EventSource(sseUrl("/api/update/stream"));
      es.onmessage = (ev) => {
        let p: UpdateProgress;
        try {
          p = JSON.parse(ev.data) as UpdateProgress;
        } catch {
          return;
        }
        setProgress(p);
        if (p.phase === "failed") {
          es.close();
          setBusy(false);
          toast.error(t("Update failed: ", "Falha ao atualizar: ") + (p.error || p.message));
          return;
        }
        if (p.phase === "staged") {
          es.close();
          void waitForNewVersion(fromVersion);
        }
      };
      es.onerror = () => {
        // 进程退出时 SSE 必然断开。如果已经进入等待重启，这属于正常现象，
        // 交给 /api/health 轮询继续判定即可。
        es.close();
      };
      return es;
    },
    [waitForNewVersion],
  );

  const doUpdate = () => {
    if (!info) return;
    const from = info.current;
    const ok = window.confirm(
      t(`Update to ${info.latest}?

`, `Atualizar para ${info.latest}?

`) +
        t("Updating restarts the program and interrupts running tasks.\n", "A atualização reinicia o programa e interrompe tarefas em execução.\n") +
        (info.mode === "docker"
          ? t("\nNote: inside a container only the program is replaced, not tools such as playwright / nmap in the image; ", "\nAtenção: em container só o programa é trocado, não as tools da imagem (playwright / nmap); ") +
            t("if the new version needs new tools, use docker compose pull.", "se a versão nova exigir tools novas, use docker compose pull.")
          : ""),
    );
    if (!ok) return;

    setBusy(true);
    setProgress({ phase: "downloading", percent: 0, message: t("Preparing…", "Preparando…") });
    const es = openStream(from);
    api.applyUpdate().catch((e) => {
      es.close();
      setBusy(false);
      setProgress(null);
      toast.error(t("Could not start the update: ", "Falha ao iniciar a atualização: ") + (e as Error).message);
    });
  };

  const doRollback = () => {
    if (!info) return;
    if (
      !window.confirm(
        t("Roll back to the previous version?\n\nThe program restarts and running tasks are interrupted.\nNote: the database schema is not rolled back, so the old version may not understand newer data.", "Voltar para a versão anterior?\n\nO programa reinicia e as tarefas em execução são interrompidas.\nAtenção: o schema do banco não volta, a versão antiga pode não entender dados novos."),
      )
    )
      return;
    const from = info.current;
    setBusy(true);
    api
      .rollbackUpdate()
      .then(() => {
        toast.success(t("Switched to the previous version, restarting…", "Versão anterior ativada, reiniciando…"));
        void waitForNewVersion(from);
      })
      .catch((e) => {
        setBusy(false);
        toast.error(t("Rollback failed: ", "Falha no rollback: ") + (e as Error).message);
      });
  };

  const phase = progress?.phase;
  const showProgress = busy || restarting;
  // 只有下载阶段拿得到真实百分比（按 Content-Length 算）。校验/解压/等待重启都是
  // 时长不可知的阶段，进度条填满并加个脉冲动画表示"在忙但说不准还要多久"。
  const downloading = !restarting && phase === "downloading";
  const pct = downloading ? Math.max(progress?.percent ?? 0, 0) : 100;

  return (
    // 设置页是多列瀑布流布局，卡片自己负责行间距并禁止跨列断开（见 page.tsx 的注释）。
    <Card className="mb-4 break-inside-avoid md:mb-6">
      <CardHeader>
        <CardTitle className="flex items-center gap-2 text-base">
          <DownloadIcon className="size-4" />
          {t("Version and updates", "Versão e atualizações")}
        </CardTitle>
        <CardDescription>{t("Check GitHub and install new versions. Updating restarts the program and interrupts running tasks.", "Verifica o GitHub e instala versões novas. A atualização reinicia o programa e interrompe tarefas.")}</CardDescription>
      </CardHeader>
      <CardContent className="space-y-4">
        <div className="flex flex-wrap items-center gap-2 text-sm">
          <span className="text-muted-foreground">{t("Current version", "Versão atual")}</span>
          <Badge variant="secondary" className="font-mono">
            {info?.current ?? "…"}
          </Badge>
          {info && (
            <>
              <Badge variant="outline" className="font-mono">
                {info.os}/{info.arch}
              </Badge>
              <Badge variant="outline">{info.mode === "docker" ? "Docker" : t("Standalone program", "Programa standalone")}</Badge>
            </>
          )}
          {info?.latest && (
            <>
              <span className="text-muted-foreground">{t("Latest version", "Versão mais recente")}</span>
              <Badge variant={info.has_update ? "default" : "secondary"} className="font-mono">
                {info.latest}
              </Badge>
            </>
          )}
          {info?.html_url && (
            <a
              href={info.html_url}
              target="_blank"
              rel="noreferrer"
              className="inline-flex items-center gap-1 text-xs text-muted-foreground underline-offset-4 hover:underline"
            >
              {t("Changelog ", "Changelog ")}<ExternalLinkIcon className="size-3" />
            </a>
          )}
        </div>

        {info?.boot_notice && (
          <p className="flex items-start gap-2 rounded-md border border-amber-500/40 bg-amber-500/10 p-2 text-xs text-amber-700 dark:text-amber-400">
            <TriangleAlertIcon className="mt-0.5 size-3.5 shrink-0" />
            {info.boot_notice}
          </p>
        )}

        {info?.error && (
          <p className="flex items-start gap-2 rounded-md border border-destructive/40 bg-destructive/10 p-2 text-xs text-destructive">
            <TriangleAlertIcon className="mt-0.5 size-3.5 shrink-0" />
            {t("Cannot reach GitHub: ", "Sem acesso ao GitHub: ")}{info.error}
            {t(" ", " ")}{t("Set a global proxy above and try again.", "Configure um proxy global acima e tente de novo.")}
          </p>
        )}

        {info && !info.comparable && info.reason && <p className="text-xs text-muted-foreground">{info.reason}</p>}

        {info?.has_update && info.asset_available === false && (
          <p className="flex items-start gap-2 rounded-md border border-destructive/40 bg-destructive/10 p-2 text-xs text-destructive">
            <TriangleAlertIcon className="mt-0.5 size-3.5 shrink-0" />
            {info.latest}{t(" has no ", " não tem ")}{info.os}/{info.arch}{t(" release package (missing ", "pacote para este sistema (falta ")}{info.asset}{t("), so it cannot update automatically.", "), então não dá para atualizar automaticamente.")}
          </p>
        )}

        {info?.has_update && info.asset_available !== false && (
          <p className="text-xs text-muted-foreground">
            {t("Downloads ", "Vai baixar ")}<span className="font-mono">{info.asset}</span>
            {info.size ? t(` (${humanSize(info.size)})`, ` (${humanSize(info.size)})`) : ""}{t(", verifies SHA256 and smoke-tests before replacing; on failure the current version is kept.", ", confere o SHA256 e testa antes de substituir; se falhar, a versão atual é mantida.")}
          </p>
        )}

        {info && !info.has_update && info.comparable && !info.error && (
          <p className="flex items-center gap-2 text-xs text-muted-foreground">
            <CheckCircle2Icon className="size-3.5 text-emerald-600" />
            {t("You are on the latest version.", "Você está na versão mais recente.")}
          </p>
        )}

        {info?.mode === "docker" && info.has_update && (
          <p className="text-xs text-muted-foreground">
            {t("Updating under Docker only replaces the program, not the image tools such as playwright / nmap, and ", "No Docker a atualização só troca o programa, não as tools da imagem (playwright / nmap), e ")}
            <span className="font-mono"> docker compose up -d </span>
            {t(" recreating the container reverts to the image's version. To upgrade the image too, run ", " recriar o container volta à versão da imagem. Para atualizar a imagem também, rode ")}
            <span className="font-mono"> docker compose pull artex &amp;&amp; docker compose up -d artex</span>{t(".", ".")}
          </p>
        )}

        {showProgress && (
          <div className="space-y-1.5">
            <Progress value={pct} className={downloading ? undefined : "animate-pulse"} />
            <p className="text-xs text-muted-foreground">
              {restarting ? t("Restarting to apply the new version, please wait (the page reloads by itself)…", "Reiniciando para aplicar a nova versão, aguarde (a página recarrega sozinha)…") : progress?.message}
            </p>
          </div>
        )}

        <div className="flex flex-wrap gap-2">
          <Button variant="outline" size="sm" onClick={() => check(false)} disabled={checking || busy || restarting}>
            <RefreshCwIcon className={checking ? "size-4 animate-spin" : "size-4"} />
            {t("Check for updates", "Verificar atualização")}
          </Button>
          <Button
            size="sm"
            onClick={doUpdate}
            disabled={busy || restarting || !info?.has_update || info?.asset_available === false}
          >
            <DownloadIcon className="size-4" />
            {info?.has_update ? t(`Update to ${info.latest}`, `Atualizar para ${info.latest}`) : t("Update now", "Atualizar agora")}
          </Button>
          {info?.has_backup && (
            <Button variant="ghost" size="sm" onClick={doRollback} disabled={busy || restarting}>
              <RotateCcwIcon className="size-4" />
              {t("Roll back to previous version", "Voltar para a versão anterior")}
            </Button>
          )}
        </div>

        <p className="text-xs text-muted-foreground">
          {t("One-click update relies on the supervisor script to restart the program. Start ARTEX with ", "A atualização em um clique depende do script supervisor para reiniciar. Inicie o ARTEX com ")}<span className="font-mono">start.sh</span>{t(" (on Windows ", " (no Windows ")}
          <span className="font-mono"> start.bat</span>{t("); if you run the artex binary directly it is not restarted after exiting.", "); rodando o binário artex direto, ele não é reiniciado ao sair.")}
        </p>
      </CardContent>
    </Card>
  );
}
