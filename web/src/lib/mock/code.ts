// Demo data of the code analysis page. It lives in memory and never runs a scanner.
import type { CodeAlert, CodeScan, CodeScannerResult } from "../types";

const at = (minutes: number) => new Date(Date.now() - minutes * 60_000).toISOString();

const results: CodeScannerResult[] = [
  { scanner: "semgrep", status: "ok", alerts: 3, warnings: 1, seconds: 41.2 },
  { scanner: "gitleaks", status: "ok", alerts: 1, warnings: 0, seconds: 1.8 },
  { scanner: "trufflehog", status: "ok", alerts: 0, warnings: 0, seconds: 3.6 },
  { scanner: "trivy", status: "ok", alerts: 2, warnings: 0, seconds: 12.4 },
];

const base = {
  scan_id: 1,
  triage: "new",
  note: "",
  finding_id: null,
  area: "app",
  package: "",
  version: "",
  fixed_version: "",
} as const;

const alerts: CodeAlert[] = [
  {
    ...base,
    id: 1,
    scanner: "trivy",
    rule_id: "CVE-2022-25845",
    category: "dependency",
    severity: "critical",
    title: "CVE-2022-25845 · com.alibaba:fastjson 1.2.24",
    message: "fastjson: autoType shutdown restriction bypass leads to deserialization",
    file: "pom.xml",
    line: 0,
    end_line: 0,
    cwe: "CWE-502",
    package: "com.alibaba:fastjson",
    version: "1.2.24",
    fixed_version: "1.2.83",
  },
  {
    ...base,
    id: 2,
    scanner: "gitleaks",
    rule_id: "generic-api-key",
    category: "secret",
    severity: "high",
    title: "Generic api key",
    message: "Detected a Generic API Key, potentially exposing access to various services and sensitive operations.",
    file: "config.php",
    line: 12,
    end_line: 12,
    cwe: "CWE-798",
  },
  {
    ...base,
    id: 3,
    triage: "likely",
    note: "Matches the SQL injection found on /search.",
    scanner: "semgrep",
    rule_id: "php.lang.security.injection.tainted-sql-string",
    category: "code",
    severity: "high",
    title: "Tainted sql string",
    message: "User data flows into this manually constructed SQL string. Use prepared statements instead.",
    file: "src/search.php",
    line: 14,
    end_line: 14,
    cwe: "CWE-89",
  },
  {
    ...base,
    id: 4,
    scanner: "semgrep",
    rule_id: "php.lang.security.injection.echoed-request",
    category: "code",
    severity: "high",
    title: "Echoed request",
    message:
      "`Echo`ing user input risks cross-site scripting vulnerability. Use `htmlentities()` when showing data to users.",
    file: "src/search.php",
    line: 17,
    end_line: 17,
    cwe: "CWE-79",
  },
  {
    ...base,
    id: 5,
    scanner: "trivy",
    rule_id: "DS-0002",
    category: "config",
    severity: "high",
    title: "Image user should not be 'root'",
    message: "Specify at least 1 USER command in Dockerfile with non-root user as argument",
    file: "Dockerfile",
    line: 0,
    end_line: 0,
    cwe: "",
  },
  {
    ...base,
    id: 6,
    triage: "false_positive",
    note: "Only used as a cache key.",
    scanner: "semgrep",
    rule_id: "php.lang.security.weak-crypto",
    category: "code",
    severity: "medium",
    title: "Weak crypto",
    message: "Detected usage of weak crypto function. Consider using stronger alternatives.",
    file: "src/cache.php",
    line: 8,
    end_line: 8,
    cwe: "CWE-328",
  },
];

const source: Record<number, string[]> = {
  3: ['$q = $_GET["q"];', "", "$rows = $db->query(\"SELECT * FROM products WHERE name LIKE '%$q%'\");", "", "?>"],
  4: ["?>", "", '<h1>Results for <?php echo $_GET["q"]; ?></h1>', "", "<ul>"],
  6: ["function cache_key($path) {", "  // not a password", "  return md5($path);", "}", ""],
};

function counts(list: CodeAlert[]): CodeScan["counts"] {
  const out: CodeScan["counts"] = {};
  for (const a of list) out[a.severity] = (out[a.severity] ?? 0) + 1;
  return out;
}

let scans: CodeScan[] = [
  {
    id: 1,
    source_kind: "git",
    source: "https://git.example.com/acme/web",
    commit: "9f2c1ab47de05c3b8a6612f04e7d9b35c8a1f0e2",
    status: "completed",
    error: "",
    verify_secrets: false,
    scanners: results,
    counts: counts(alerts),
    created_at: at(95),
    started_at: at(95),
    finished_at: at(94),
  },
];

// Answers the requests under /code; undefined means that the path is unknown.
export function mockCode(m: string, seg: string[], q: URLSearchParams, b: Record<string, unknown>): unknown {
  const id = Number(seg[2]);
  if (seg[1] === "alerts") {
    const alert = alerts.find((a) => a.id === id);
    if (!alert) throw new Error("alert not found");
    if (m === "PATCH") return Object.assign(alert, { triage: b.triage, note: String(b.note ?? "").trim() });
    return { lines: (source[id] ?? []).map((text, i) => ({ number: alert.line - 2 + i, text })) };
  }
  if (seg[1] !== "scans") return undefined;
  if (seg.length === 2 && m === "GET") {
    for (const scan of scans) {
      if (scan.status !== "running" || Date.now() - Date.parse(scan.created_at) < 4000) continue;
      // The demo has no scanner: say so instead of showing a clean result.
      scan.status = "failed";
      scan.error = "The demo does not run scanners";
      scan.finished_at = new Date().toISOString();
    }
    return { scans: structuredClone(scans), folders: [] };
  }
  if (seg.length === 2 && m === "POST") {
    const now = new Date().toISOString();
    const scan: CodeScan = {
      id: Math.max(0, ...scans.map((s) => s.id)) + 1,
      source_kind: b.kind as CodeScan["source_kind"],
      source: String(b.source ?? ""),
      commit: "",
      status: "running",
      error: "",
      verify_secrets: b.verify_secrets === true,
      scanners: [],
      counts: {},
      created_at: now,
      started_at: now,
      finished_at: null,
    };
    scans = [scan, ...scans];
    return structuredClone(scan);
  }
  const scan = scans.find((s) => s.id === id);
  if (!scan) throw new Error("scan not found");
  if (seg[3] === "stop") {
    scan.status = "stopped";
    return { ok: true };
  }
  if (seg[3] === "alerts") {
    const query = (q.get("q") ?? "").toLowerCase();
    const list = alerts.filter(
      (a) =>
        a.scan_id === id &&
        ["severity", "category", "triage", "area"].every((k) => !q.get(k) || a[k as "severity"] === q.get(k)) &&
        `${a.title} ${a.file} ${a.rule_id} ${a.message}`.toLowerCase().includes(query),
    );
    for (const a of list) if (source[a.id]) a.code = source[a.id][2]?.trim();
    return { alerts: structuredClone(list), total: list.length };
  }
  if (m === "DELETE") {
    scans = scans.filter((s) => s.id !== id);
    return { ok: true };
  }
  return structuredClone(scan);
}
