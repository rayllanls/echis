"use client";

import * as React from "react";

import Link from "next/link";

import {
  ChevronLeftIcon,
  ChevronRightIcon,
  FileDownIcon,
  FolderOpenIcon,
  Loader2Icon,
  SearchIcon,
  SquareIcon,
  Trash2Icon,
} from "lucide-react";
import { toast } from "sonner";

import {
  AlertDialog,
  AlertDialogAction,
  AlertDialogCancel,
  AlertDialogContent,
  AlertDialogFooter,
  AlertDialogHeader,
  AlertDialogTitle,
} from "@/components/ui/alert-dialog";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Card } from "@/components/ui/card";
import { Checkbox } from "@/components/ui/checkbox";
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
} from "@/components/ui/dropdown-menu";
import { Input } from "@/components/ui/input";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
import { Sheet, SheetContent, SheetDescription, SheetHeader, SheetTitle } from "@/components/ui/sheet";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table";
import { Tabs, TabsList, TabsTrigger } from "@/components/ui/tabs";
import { Textarea } from "@/components/ui/textarea";
import { dateLocale, t } from "@/i18n";
import { api } from "@/lib/api";
import type { CodeAlert, CodeLine, CodeScan, CodeScannerResult, CodeTriage } from "@/lib/types";
import { cn } from "@/lib/utils";

const SEVERITIES = ["critical", "high", "medium", "low"] as const;
const CATEGORIES = ["code", "secret", "dependency", "config"] as const;
const TRIAGES = ["new", "likely", "unlikely", "false_positive"] as const;
const AREAS = ["app", "test", "infra"] as const;
const PAGE_SIZE = 50;
// Installed or generated content is not the project's own code. Dependencies are read from lock files.
const SKIPPED_FOLDERS = new Set([".git", "node_modules", ".venv", "venv", "__pycache__", ".next", ".gradle"]);
const MAX_FILE_BYTES = 50 * 1024 * 1024;

const SEVERITY_CLASS = {
  critical: "bg-rose-600 text-white",
  high: "bg-red-500/15 text-red-700 dark:text-red-400",
  medium: "bg-amber-500/15 text-amber-700 dark:text-amber-400",
  low: "bg-slate-500/15 text-slate-700 dark:text-slate-300",
};
const STATUS_CLASS: Record<CodeScan["status"], string> = {
  queued: "bg-muted text-muted-foreground",
  running: "bg-blue-500/15 text-blue-700 dark:text-blue-400",
  completed: "bg-emerald-500/15 text-emerald-700 dark:text-emerald-400",
  partial: "bg-amber-500/15 text-amber-700 dark:text-amber-400",
  failed: "bg-red-500/15 text-red-700 dark:text-red-400",
  stopped: "bg-muted text-muted-foreground",
};
const SCANNER_NAME = { semgrep: "Semgrep", gitleaks: "Gitleaks", trufflehog: "TruffleHog", trivy: "Trivy" };
const SCANNER_LABEL = {
  semgrep: t("Vulnerable code", "Código vulnerável"),
  gitleaks: t("Secrets", "Segredos"),
  trufflehog: t("Secrets, by service", "Segredos, por serviço"),
  trivy: t("Dependencies and configuration", "Dependências e configuração"),
};

const LABEL = {
  queued: t("Queued", "Na fila"),
  running: t("Running", "Rodando"),
  completed: t("Completed", "Concluída"),
  partial: t("Incomplete", "Incompleta"),
  failed: t("Failed", "Falhou"),
  stopped: t("Stopped", "Parada"),
  critical: t("Critical", "Crítica"),
  high: t("High", "Alta"),
  medium: t("Medium", "Média"),
  low: t("Low", "Baixa"),
  code: t("Code", "Código"),
  secret: t("Secret", "Segredo"),
  dependency: t("Dependency", "Dependência"),
  config: t("Configuration", "Configuração"),
  app: t("Application", "Aplicação"),
  test: t("Test or example", "Teste ou exemplo"),
  infra: t("Infrastructure or CI", "Infraestrutura ou CI"),
  new: t("Not reviewed", "Não revisado"),
  likely: t("Likely real", "Provável"),
  unlikely: t("Unlikely", "Improvável"),
  false_positive: t("False positive", "Falso positivo"),
};

const unfinished = (scan: CodeScan) => scan.status === "queued" || scan.status === "running";
const message = (error: unknown) => (error instanceof Error ? error.message : String(error));
const place = (alert: CodeAlert) => (alert.line > 0 ? `${alert.file}:${alert.line}` : alert.file);

export default function CodePage() {
  "use no memo";
  const [scans, setScans] = React.useState<CodeScan[] | null>(null);
  const [folders, setFolders] = React.useState<string[]>([]);
  const [selectedID, setSelectedID] = React.useState<number | null>(null);
  const [error, setError] = React.useState("");

  const load = React.useCallback(async () => {
    try {
      const r = await api.codeScans();
      setScans(r.scans ?? []);
      setFolders(r.folders ?? []);
      setError("");
    } catch (e) {
      setError(message(e));
    }
  }, []);

  const active = scans?.some(unfinished) ?? false;
  React.useEffect(() => {
    void load();
    const timer = setInterval(() => document.visibilityState === "visible" && void load(), active ? 2000 : 15000);
    return () => clearInterval(timer);
  }, [load, active]);

  const selected = scans?.find((s) => s.id === selectedID) ?? scans?.[0] ?? null;

  return (
    <div className="flex flex-col gap-4 md:gap-6">
      <div>
        <h1 className="font-semibold text-xl tracking-tight">
          {t("Code analysis (SAST)", "Análise de código (SAST)")}
        </h1>
        <p className="text-muted-foreground text-sm">
          {t(
            "Scan source code for vulnerable patterns, exposed secrets, vulnerable dependencies and insecure configuration.",
            "Procura no código-fonte padrões vulneráveis, segredos expostos, dependências vulneráveis e configuração insegura.",
          )}{" "}
          {t(
            "Alerts are leads to review, not confirmed findings.",
            "Os alertas são pistas para revisar, não findings confirmados.",
          )}
        </p>
      </div>
      <NewScan
        folders={folders}
        onStarted={(scan) => {
          setSelectedID(scan.id);
          void load();
        }}
      />
      {error && <p className="text-destructive text-sm">{error}</p>}
      {scans === null && !error && <Loader2Icon className="mx-auto my-8 size-5 animate-spin text-muted-foreground" />}
      {scans?.length === 0 && (
        <p className="rounded-lg border border-dashed p-10 text-center text-muted-foreground text-sm">
          {t(
            "No scan yet. Choose a repository or folder above to start.",
            "Nenhuma análise ainda. Escolha um repositório ou uma pasta acima para começar.",
          )}
        </p>
      )}
      {selected && scans && (
        <div className="grid items-start gap-4 lg:grid-cols-[17rem_minmax(0,1fr)]">
          <Card className="gap-1 p-2">
            <h2 className="px-2 py-1 font-medium text-sm">{t("Scans", "Análises")}</h2>
            <div className="max-h-72 overflow-y-auto lg:max-h-[70vh]">
              {scans.map((scan) => (
                <button
                  key={scan.id}
                  type="button"
                  aria-current={scan.id === selected.id}
                  onClick={() => setSelectedID(scan.id)}
                  className={cn(
                    "flex w-full flex-col gap-1 rounded-md px-2 py-2 text-left hover:bg-accent",
                    scan.id === selected.id && "bg-accent",
                  )}
                >
                  <span className="w-full truncate font-medium text-sm" title={scan.source}>
                    {scan.source.replace(/^https:\/\/[^/]+\//, "")}
                  </span>
                  <span className="flex items-center gap-2 text-muted-foreground text-xs">
                    <Badge className={STATUS_CLASS[scan.status]}>{LABEL[scan.status]}</Badge>
                    {new Date(scan.created_at).toLocaleString(dateLocale, {
                      dateStyle: "short",
                      timeStyle: "short",
                    })}
                  </span>
                </button>
              ))}
            </div>
          </Card>
          <ScanDetail key={selected.id} scan={selected} onChanged={load} />
        </div>
      )}
    </div>
  );
}

function NewScan({ folders, onStarted }: { folders: string[]; onStarted: (scan: CodeScan) => void }) {
  const [kind, setKind] = React.useState<"git" | "folder">("git");
  const [address, setAddress] = React.useState("");
  const [folder, setFolder] = React.useState("");
  const [files, setFiles] = React.useState<File[]>([]);
  const picker = React.useRef<HTMLInputElement>(null);
  const [verify, setVerify] = React.useState(false);
  const [busy, setBusy] = React.useState(false);
  const source = kind === "git" ? address.trim() : folder;
  const upload = kind === "folder" && files.length > 0;

  function pick(list: FileList | null) {
    const kept = Array.from(list ?? []).filter(
      (f) => f.size <= MAX_FILE_BYTES && !f.webkitRelativePath.split("/").some((part) => SKIPPED_FOLDERS.has(part)),
    );
    if (list?.length && kept.length === 0)
      toast.error(t("This folder has no file to analyze.", "Esta pasta não tem arquivo para analisar."));
    setFiles(kept);
    setFolder("");
  }

  async function submit(e: React.FormEvent) {
    e.preventDefault();
    setBusy(true);
    try {
      onStarted(await (upload ? api.uploadCodeScan(files, verify) : api.startCodeScan(kind, source, verify)));
      setAddress("");
      setVerify(false);
      setFiles([]);
    } catch (err) {
      toast.error(message(err));
    } finally {
      setBusy(false);
    }
  }

  return (
    <Card className="p-4">
      <form onSubmit={submit} className="flex flex-col gap-3">
        <Tabs value={kind} onValueChange={(v) => setKind(v as "git" | "folder")}>
          <TabsList>
            <TabsTrigger value="git">{t("Git repository", "Repositório Git")}</TabsTrigger>
            <TabsTrigger value="folder">{t("Local folder", "Pasta local")}</TabsTrigger>
          </TabsList>
        </Tabs>
        <div className="flex flex-col gap-2 sm:flex-row">
          {kind === "git" ? (
            <Input
              id="code-address"
              type="url"
              value={address}
              onChange={(e) => setAddress(e.target.value)}
              placeholder={t("https://github.com/owner/project", "https://github.com/dono/projeto")}
              aria-label={t("Git repository", "Repositório Git")}
              autoComplete="off"
              className="flex-1"
            />
          ) : (
            <div className="flex flex-1 flex-col gap-2 sm:flex-row sm:items-center">
              <input
                ref={(el) => {
                  picker.current = el;
                  el?.setAttribute("webkitdirectory", "");
                }}
                id="code-folder"
                type="file"
                multiple
                hidden
                onChange={(e) => {
                  pick(e.target.files);
                  e.target.value = "";
                }}
              />
              <Button type="button" variant="outline" disabled={busy} onClick={() => picker.current?.click()}>
                <FolderOpenIcon />
                {t("Choose folder", "Escolher pasta")}
              </Button>
              {files.length > 0 && (
                <span className="min-w-0 truncate text-sm">
                  {t(
                    `${files[0].webkitRelativePath.split("/")[0]} · ${files.length} files`,
                    `${files[0].webkitRelativePath.split("/")[0]} · ${files.length} arquivos`,
                  )}
                </span>
              )}
              {folders.length > 0 && (
                <Select
                  value={folder}
                  onValueChange={(name) => {
                    setFolder(name);
                    setFiles([]);
                  }}
                >
                  <SelectTrigger
                    className="w-full sm:w-64"
                    aria-label={t("Or a folder on the server", "Ou uma pasta no servidor")}
                  >
                    <SelectValue placeholder={t("Or a folder on the server", "Ou uma pasta no servidor")} />
                  </SelectTrigger>
                  <SelectContent>
                    {folders.map((name) => (
                      <SelectItem key={name} value={name}>
                        {name}
                      </SelectItem>
                    ))}
                  </SelectContent>
                </Select>
              )}
            </div>
          )}
          <Button type="submit" disabled={busy || !(source || upload)}>
            {busy && <Loader2Icon className="animate-spin" />}
            {t("Analyze", "Analisar")}
          </Button>
        </div>
        <p className="text-muted-foreground text-xs">
          {kind === "git"
            ? t(
                "Public https addresses only. The code is copied to this server.",
                "Só endereços https públicos. O código é copiado para este servidor.",
              )
            : t(
                "The code is copied to this server and removed when you delete the scan. Folders such as .git and node_modules are left out.",
                "O código é copiado para este servidor e removido quando você exclui a análise. Pastas como .git e node_modules ficam de fora.",
              )}
        </p>
        <div className="flex items-start gap-2">
          <Checkbox
            id="code-verify"
            checked={verify}
            disabled={busy}
            onCheckedChange={(v) => setVerify(v === true)}
            className="mt-0.5"
          />
          <label htmlFor="code-verify" className="text-sm">
            {t("Check whether the secrets found still work", "Testar se os segredos encontrados ainda funcionam")}
            <span className="block text-muted-foreground text-xs">
              {t(
                "Each secret is sent to its own service, such as GitHub or AWS, which may record the access. Only use it on code you are authorized to test.",
                "Cada segredo é enviado ao próprio serviço, como GitHub ou AWS, que pode registrar o acesso. Use só em código que você tem autorização para testar.",
              )}
            </span>
          </label>
        </div>
      </form>
    </Card>
  );
}

function ScanDetail({ scan, onChanged }: { scan: CodeScan; onChanged: () => Promise<void> }) {
  const [confirming, setConfirming] = React.useState(false);

  async function act(run: () => Promise<unknown>) {
    try {
      await run();
      await onChanged();
    } catch (e) {
      toast.error(message(e));
    }
  }

  return (
    <div className="flex min-w-0 flex-col gap-4">
      <Card className="gap-3 p-4">
        <div className="flex flex-wrap items-center gap-2">
          <h2 className="min-w-0 break-all font-medium">{scan.source}</h2>
          <Badge className={STATUS_CLASS[scan.status]}>
            {unfinished(scan) && <Loader2Icon className="animate-spin" />}
            {LABEL[scan.status]}
          </Badge>
          {scan.commit && <code className="text-muted-foreground text-xs">{scan.commit.slice(0, 10)}</code>}
          <div className="ml-auto flex gap-2">
            {!unfinished(scan) && scan.scanners.some((r) => r.status === "ok") && <ReportMenu scan={scan} />}
            {unfinished(scan) ? (
              <Button variant="outline" size="sm" onClick={() => act(() => api.stopCodeScan(scan.id))}>
                <SquareIcon />
                {t("Stop", "Parar")}
              </Button>
            ) : (
              <Button variant="outline" size="sm" onClick={() => setConfirming(true)}>
                <Trash2Icon />
                {t("Delete", "Excluir")}
              </Button>
            )}
          </div>
        </div>
        {scan.verify_secrets && (
          <p className="text-muted-foreground text-xs">
            {t(
              "This scan checks whether the secrets still work.",
              "Esta análise testa se os segredos ainda funcionam.",
            )}
          </p>
        )}
        {scan.error && <p className="break-words text-destructive text-sm">{scan.error}</p>}
        {scan.status === "partial" && (
          <p className="text-amber-700 text-sm dark:text-amber-400">
            {t(
              "One or more scanners did not finish. The results below do not cover everything.",
              "Um ou mais scanners não terminaram. Os resultados abaixo não cobrem tudo.",
            )}
          </p>
        )}
        {scan.status === "failed" && (
          <p className="text-destructive text-sm">
            {t(
              "No scanner finished. This does not mean the code has no problems.",
              "Nenhum scanner terminou. Isso não quer dizer que o código não tenha problemas.",
            )}
          </p>
        )}
        {scan.scanners.length > 0 && (
          <div className="grid gap-2 sm:grid-cols-2 xl:grid-cols-4">
            {scan.scanners.map((r) => (
              <ScannerCard key={r.scanner} result={r} />
            ))}
          </div>
        )}
      </Card>
      {!unfinished(scan) && scan.scanners.some((r) => r.status === "ok") && <Alerts scan={scan} />}
      <AlertDialog open={confirming} onOpenChange={setConfirming}>
        <AlertDialogContent>
          <AlertDialogHeader>
            <AlertDialogTitle>
              {t("Delete this scan and its alerts?", "Excluir esta análise e os alertas dela?")}
            </AlertDialogTitle>
          </AlertDialogHeader>
          <AlertDialogFooter>
            <AlertDialogCancel>{t("Cancel", "Cancelar")}</AlertDialogCancel>
            <AlertDialogAction onClick={() => act(() => api.deleteCodeScan(scan.id))}>
              {t("Delete", "Excluir")}
            </AlertDialogAction>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>
    </div>
  );
}

function ReportMenu({ scan }: { scan: CodeScan }) {
  const [busy, setBusy] = React.useState(false);

  async function download(format: "pdf" | "csv" | "sarif") {
    setBusy(true);
    try {
      await api.downloadCodeReport(scan.id, format);
    } catch (e) {
      toast.error(message(e));
    } finally {
      setBusy(false);
    }
  }

  return (
    <DropdownMenu>
      <DropdownMenuTrigger asChild>
        <Button size="sm" disabled={busy}>
          {busy ? <Loader2Icon className="animate-spin" /> : <FileDownIcon />}
          {t("Report", "Relatório")}
        </Button>
      </DropdownMenuTrigger>
      <DropdownMenuContent align="end">
        <DropdownMenuItem onSelect={() => download("pdf")}>{t("Report (PDF)", "Relatório (PDF)")}</DropdownMenuItem>
        <DropdownMenuItem onSelect={() => download("csv")}>{t("Spreadsheet (CSV)", "Planilha (CSV)")}</DropdownMenuItem>
        <DropdownMenuItem onSelect={() => download("sarif")}>
          {t("Other tools (SARIF)", "Outras ferramentas (SARIF)")}
        </DropdownMenuItem>
      </DropdownMenuContent>
    </DropdownMenu>
  );
}

function ScannerCard({ result }: { result: CodeScannerResult }) {
  const ok = result.status === "ok";
  return (
    <div className={cn("min-w-0 rounded-md border p-3 text-sm", !ok && "border-destructive/50")}>
      <p className="font-medium">{SCANNER_LABEL[result.scanner]}</p>
      <p className="text-muted-foreground text-xs">{SCANNER_NAME[result.scanner]}</p>
      <p className={cn("mt-2 break-words text-xs", !ok && "text-destructive")}>
        {ok
          ? t(
              `${result.alerts} alerts · ${Math.round(result.seconds)} s`,
              `${result.alerts} alertas · ${Math.round(result.seconds)} s`,
            )
          : result.error}
      </p>
      {ok && result.warnings > 0 && (
        <p className="mt-1 text-amber-700 text-xs dark:text-amber-400">
          {t(
            `${result.warnings} items could not be fully analyzed`,
            `${result.warnings} itens não puderam ser analisados por completo`,
          )}
        </p>
      )}
    </div>
  );
}

function Alerts({ scan }: { scan: CodeScan }) {
  "use no memo";
  const [filters, setFilters] = React.useState({ severity: "", category: "", triage: "", area: "", q: "", page: 0 });
  const [search, setSearch] = React.useState("");
  const [data, setData] = React.useState<{ alerts: CodeAlert[]; total: number } | null>(null);
  const [error, setError] = React.useState("");
  const [version, setVersion] = React.useState(0);
  const [open, setOpen] = React.useState<CodeAlert | null>(null);

  React.useEffect(() => {
    const timer = setTimeout(
      () => setFilters((f) => (f.q === search.trim() ? f : { ...f, q: search.trim(), page: 0 })),
      300,
    );
    return () => clearTimeout(timer);
  }, [search]);

  // biome-ignore lint/correctness/useExhaustiveDependencies: version reloads the page after a review.
  React.useEffect(() => {
    let alive = true;
    api
      .codeAlerts(scan.id, { ...filters, page: String(filters.page), size: String(PAGE_SIZE) })
      .then((r) => {
        if (!alive) return;
        setData({ alerts: r.alerts ?? [], total: r.total ?? 0 });
        setError("");
      })
      .catch((e) => alive && setError(message(e)));
    return () => {
      alive = false;
    };
  }, [scan.id, filters, version]);

  const total = data?.total ?? 0;
  const from = total === 0 ? 0 : filters.page * PAGE_SIZE + 1;
  const to = Math.min((filters.page + 1) * PAGE_SIZE, total);

  return (
    <Card className="gap-3 p-4">
      <div className="flex flex-wrap items-center gap-2">
        <h2 className="mr-2 font-medium">{t("Alerts", "Alertas")}</h2>
        {SEVERITIES.map((s) => (
          <button
            key={s}
            type="button"
            aria-pressed={filters.severity === s}
            onClick={() => setFilters((f) => ({ ...f, severity: f.severity === s ? "" : s, page: 0 }))}
            className={cn(
              "rounded-full border px-2.5 py-1 text-xs hover:bg-accent",
              filters.severity === s && "border-primary bg-accent",
            )}
          >
            {LABEL[s]} <b className="tabular-nums">{scan.counts[s] ?? 0}</b>
          </button>
        ))}
      </div>
      <div className="flex flex-wrap gap-2">
        <div className="relative min-w-48 flex-1">
          <SearchIcon className="absolute top-1/2 left-2.5 size-4 -translate-y-1/2 text-muted-foreground" />
          <Input
            id="code-search"
            value={search}
            onChange={(e) => setSearch(e.target.value)}
            placeholder={t("Search by rule, file or text", "Buscar por regra, arquivo ou texto")}
            aria-label={t("Search by rule, file or text", "Buscar por regra, arquivo ou texto")}
            className="pl-8"
          />
        </div>
        <Filter
          label={t("Type", "Tipo")}
          all={t("All types", "Todos os tipos")}
          value={filters.category}
          options={CATEGORIES.map((c) => [c, LABEL[c]])}
          onChange={(category) => setFilters((f) => ({ ...f, category, page: 0 }))}
        />
        <Filter
          label={t("Place", "Local")}
          all={t("All places", "Todos os locais")}
          value={filters.area}
          options={AREAS.map((v) => [v, LABEL[v]])}
          onChange={(area) => setFilters((f) => ({ ...f, area, page: 0 }))}
        />
        <Filter
          label={t("Review", "Revisão")}
          all={t("All reviews", "Todas as revisões")}
          value={filters.triage}
          options={TRIAGES.map((v) => [v, LABEL[v]])}
          onChange={(triage) => setFilters((f) => ({ ...f, triage, page: 0 }))}
        />
      </div>
      {error && <p className="text-destructive text-sm">{error}</p>}
      <Table>
        <TableHeader>
          <TableRow>
            <TableHead>{t("Severity", "Severidade")}</TableHead>
            <TableHead>{t("Alerts", "Alertas")}</TableHead>
            <TableHead>{t("Type", "Tipo")}</TableHead>
            <TableHead>{t("Review", "Revisão")}</TableHead>
          </TableRow>
        </TableHeader>
        <TableBody>
          {data?.alerts.map((a) => (
            <TableRow key={a.id} className="cursor-pointer" onClick={() => setOpen(a)}>
              <TableCell>
                <Badge className={SEVERITY_CLASS[a.severity]}>{LABEL[a.severity]}</Badge>
              </TableCell>
              <TableCell className="max-w-md whitespace-normal">
                <button type="button" className="text-left font-medium hover:underline" onClick={() => setOpen(a)}>
                  {a.title}
                </button>
                <p className="break-all font-mono text-muted-foreground text-xs">{place(a)}</p>
                {a.code && (
                  <p className="mt-0.5 truncate font-mono text-xs" title={a.code}>
                    {a.code}
                  </p>
                )}
              </TableCell>
              <TableCell>
                {LABEL[a.category]}
                {a.area !== "app" && <p className="text-muted-foreground text-xs">{LABEL[a.area]}</p>}
              </TableCell>
              <TableCell className={cn(a.triage === "new" && "text-muted-foreground")}>{LABEL[a.triage]}</TableCell>
            </TableRow>
          ))}
          {data?.alerts.length === 0 && (
            <TableRow>
              <TableCell colSpan={4} className="py-8 text-center text-muted-foreground">
                {t("No alert matches these filters.", "Nenhum alerta com esses filtros.")}
              </TableCell>
            </TableRow>
          )}
        </TableBody>
      </Table>
      <div className="flex items-center justify-end gap-2 text-muted-foreground text-xs">
        {t(`${from}–${to} of ${total}`, `${from}–${to} de ${total}`)}
        <Button
          variant="outline"
          size="icon"
          aria-label={t("Previous page", "Página anterior")}
          disabled={filters.page === 0}
          onClick={() => setFilters((f) => ({ ...f, page: f.page - 1 }))}
        >
          <ChevronLeftIcon />
        </Button>
        <Button
          variant="outline"
          size="icon"
          aria-label={t("Next page", "Próxima página")}
          disabled={to >= total}
          onClick={() => setFilters((f) => ({ ...f, page: f.page + 1 }))}
        >
          <ChevronRightIcon />
        </Button>
      </div>
      <Sheet open={open !== null} onOpenChange={(v) => !v && setOpen(null)}>
        <SheetContent className="w-full overflow-y-auto sm:max-w-2xl">
          {open && (
            <AlertDetail
              key={open.id}
              alert={open}
              onSaved={() => {
                setOpen(null);
                setVersion((v) => v + 1);
              }}
            />
          )}
        </SheetContent>
      </Sheet>
    </Card>
  );
}

function Filter(props: {
  label: string;
  all: string;
  value: string;
  options: [string, string][];
  onChange: (value: string) => void;
}) {
  return (
    <Select value={props.value || "all"} onValueChange={(v) => props.onChange(v === "all" ? "" : v)}>
      <SelectTrigger aria-label={props.label} className="min-w-40">
        <SelectValue />
      </SelectTrigger>
      <SelectContent>
        <SelectItem value="all">{props.all}</SelectItem>
        {props.options.map(([value, label]) => (
          <SelectItem key={value} value={value}>
            {label}
          </SelectItem>
        ))}
      </SelectContent>
    </Select>
  );
}

function AlertDetail({ alert, onSaved }: { alert: CodeAlert; onSaved: () => void }) {
  const [lines, setLines] = React.useState<CodeLine[]>([]);
  const [triage, setTriage] = React.useState<CodeTriage>(alert.triage);
  const [note, setNote] = React.useState(alert.note);
  const [busy, setBusy] = React.useState(false);

  React.useEffect(() => {
    let alive = true;
    api
      .codeAlertSource(alert.id)
      .then((r) => alive && setLines(r.lines ?? []))
      .catch(() => alive && setLines([]));
    return () => {
      alive = false;
    };
  }, [alert.id]);

  async function save() {
    setBusy(true);
    try {
      await api.triageCodeAlert(alert.id, triage, note);
      toast.success(t("Review saved", "Revisão salva"));
      onSaved();
    } catch (e) {
      toast.error(message(e));
      setBusy(false);
    }
  }

  return (
    <>
      <SheetHeader>
        <SheetTitle className="pr-8">{alert.title}</SheetTitle>
        <SheetDescription className="break-all font-mono text-xs">{place(alert)}</SheetDescription>
      </SheetHeader>
      <div className="flex flex-col gap-4 px-4 pb-6 text-sm">
        <div className="flex flex-wrap gap-2">
          <Badge className={SEVERITY_CLASS[alert.severity]}>{LABEL[alert.severity]}</Badge>
          <Badge variant="outline">{LABEL[alert.category]}</Badge>
          {alert.cwe && <Badge variant="outline">{alert.cwe}</Badge>}
        </div>
        {alert.finding_id && (
          <Link className="text-primary underline" href={`/function/findings/detail?id=${alert.finding_id}`}>
            {t(`Confirmed by finding #${alert.finding_id}`, `Confirmado pelo finding #${alert.finding_id}`)}
          </Link>
        )}
        <p className="whitespace-pre-wrap break-words leading-relaxed">{alert.message}</p>
        {alert.category === "secret" && (
          <p className="text-muted-foreground">
            {t(
              "The value is hidden on purpose. Open the file at the line shown to check it.",
              "O valor fica oculto de propósito. Abra o arquivo na linha indicada para conferir.",
            )}
          </p>
        )}
        {lines.length > 0 && (
          <pre className="overflow-x-auto rounded-md border bg-muted/40 py-2 [font-family:ui-monospace,monospace] text-xs leading-6">
            {lines.map((l) => (
              <div
                key={l.number}
                className={cn(
                  "w-max min-w-full px-3",
                  l.number >= alert.line && l.number <= alert.end_line && "bg-primary/15",
                )}
              >
                <span className="mr-4 inline-block w-10 select-none text-right text-muted-foreground">{l.number}</span>
                {l.text}
              </div>
            ))}
          </pre>
        )}
        <dl className="grid grid-cols-[auto_minmax(0,1fr)] gap-x-4 gap-y-1.5">
          <dt className="text-muted-foreground">{t("Rule", "Regra")}</dt>
          <dd className="break-all font-mono text-xs">
            {alert.scanner} · {alert.rule_id}
          </dd>
          {alert.package && (
            <>
              <dt className="text-muted-foreground">{t("Dependency", "Dependência")}</dt>
              <dd className="break-all">
                {alert.package} {alert.version}
              </dd>
              <dt className="text-muted-foreground">{t("Fixed in", "Corrigido em")}</dt>
              <dd className="break-all">
                {alert.fixed_version || t("No fixed version yet", "Ainda sem versão corrigida")}
              </dd>
            </>
          )}
        </dl>
        <div className="flex flex-col gap-3 border-t pt-4">
          <Select value={triage} onValueChange={(v) => setTriage(v as CodeTriage)}>
            <SelectTrigger aria-label={t("Review", "Revisão")} className="w-full">
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              {TRIAGES.map((v) => (
                <SelectItem key={v} value={v}>
                  {LABEL[v]}
                </SelectItem>
              ))}
            </SelectContent>
          </Select>
          <Textarea
            id="code-note"
            value={note}
            maxLength={4000}
            onChange={(e) => setNote(e.target.value)}
            placeholder={t("Review note (optional)", "Observação da revisão (opcional)")}
            aria-label={t("Review note (optional)", "Observação da revisão (opcional)")}
          />
          <Button onClick={save} disabled={busy} className="self-end">
            {t("Save review", "Salvar revisão")}
          </Button>
        </div>
      </div>
    </>
  );
}
