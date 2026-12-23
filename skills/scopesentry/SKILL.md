---
name: scopesentry-mcp
description: Manage a ScopeSentry security scanning platform through its MCP (projects, tasks, templates, assets, nodes). Use when the user mentions ScopeSentry, its MCP, its API Key, scan tasks or asset queries.
---

# ScopeSentry MCP guide

For users with a **ScopeSentry instance already deployed**. Connect to the platform from Cursor (or another MCP client); no local source code is needed.

## 1. Preparation

### 1.1 Check that the service is reachable

- Default web interface: `http://<host>`
- MCP endpoint: `http://<host>/mcp` (behind a reverse proxy or a frontend proxy, use the actual `/mcp` address)

### 1.2 Create an API Key

1. Log in to the ScopeSentry web interface in the browser
2. Open the **API Key** page and create a key (or use the endpoint given by the administrator)
3. Save the returned `ssk_...` string (**shown only once**)

### 1.3 Configure the MCP in Cursor

Cursor → Settings → MCP → add a server:

```json
{
  "mcpServers": {
    "scopesentry": {
      "url": "http://<your-host>:8082/mcp",
      "headers": {
        "X-API-Key": "ssk_your_key"
      }
    }
  }
}
```

`Authorization: Bearer ssk_your_key` also works.

Then restart the MCP or reload Cursor and check that `list_projects`, `list_assets` and the others appear in the tool list.

---

## 2. Tools


| Tool                   | Purpose           |
| ---------------------- | ----------------- |
| `list_projects`        | Project tree grouped by tag (includes project IDs) |
| `list_projects_data`   | Paginated project list, searchable by name |
| `get_project`          | Project details   |
| `create_project`       | Create a project  |
| `list_tasks`           | Scan task list    |
| `get_task`             | Task details      |
| `list_scan_templates`  | Scan template list |
| `get_scan_template`    | Template details  |
| `list_plugin_modules`  | Module names of the scan pipeline |
| `list_plugins`         | Available plugins (with hash and default parameters) |
| `create_scan_template` | Create a scan template |
| `create_scan_task`     | Create a scan task |
| `list_assets`          | Query any kind of asset (paginated list) |
| `count_assets`         | Count assets (`/api/assets/common/total`) |
| `get_asset_detail`     | Asset or vulnerability details |
| `add_asset_tag`        | Add a tag to an asset |
| `list_nodes`           | Scan node list    |


The MCP tool description (schema) is the authority on each tool's parameters. `list_assets` and `count_assets` share the same search and filter syntax; read the `list_assets` description before querying assets.

When you need to know "how many in total", use `count_assets` (the same endpoint the web pagination uses) instead of paging through `list_assets` to count.

---

## 3. Common workflows

### 3.1 Query assets by project

When the user or the context **already gives a project**, add `filter.project` first to narrow the scope, so that data from other projects does not slow the response down. With no clear project, the filter is not required.

1. Get the **ObjectID** of the target project from `list_projects` or `list_projects_data` (`id` / `children[].value`)
2. Pass `filter.project` to `list_assets` (**it must be the ID, never the project's display name**)

```json
{
  "asset_type": "asset",
  "pageIndex": 1,
  "pageSize": 20,
  "search": "domain=^example.com",
  "filter": {
    "project": ["<project ObjectID>"]
  }
}
```

### 3.2 Create a scan task

1. Get the names of the online nodes from `list_nodes`
2. Get the template **ObjectID** from `list_scan_templates` or `create_scan_template`
3. `create_scan_task`: `name` and `node` are required, and `template` takes the template ID (not its name)

**Target source `targetSource` (same as in the web interface):**

| targetSource | Meaning | Required parameters |
| --- | --- | --- |
| `general` | Targets typed in directly | `target` |
| `project` | Targets read from projects | `project` (array of project ObjectIDs) |
| `asset` | Search in the web asset library | `search`; optional `project`, `filter`, `targetNumber` |
| `RootDomain` | Search in the root domain library | `search`; optional `project`, `filter`, `targetNumber` |
| `subdomain` | Search in the subdomain library | `search`; optional `project`, `filter`, `targetNumber` |
| `UrlScan` | Search in the URL scan results | `search`; optional `project`, `filter`, `targetNumber` |
| `*Source` (e.g. `subdomainSource`) | Created from "selected/search" on an asset page | with `targetTp=search` use `search`; with `targetTp=select` use `targetIds` |

**Example — scan root domains directly:**

```json
{
  "name": "example-subdomains",
  "node": ["node-1"],
  "template": "<template ObjectID>",
  "targetSource": "general",
  "target": "example.com\nfoo.com",
  "project": ["<project ObjectID>"]
}
```

**Example — continue from the subdomain library (filtered by the previous task's name):**

```json
{
  "name": "example-ports-and-vulns",
  "node": ["node-1"],
  "template": "<ObjectID of the template with the later modules>",
  "targetSource": "subdomain",
  "search": "task==\"example-subdomains\"",
  "project": ["<project ObjectID>"]
}
```

### 3.3 Full information gathering on a root domain (two stages recommended)

When the input is a **root domain** and you want **full information gathering**, split it into two scans instead of running the whole pipeline at once.

**Why:** distributed tasks are handed out per **single target**. If the root domain is the target, the node that receives it also runs the later modules for every subdomain it finds, which leads to uneven load, slow scans and errors.

**Best practice:**

1. **Stage 1 — subdomain collection only**
   - `targetSource`: `general`
   - `target`: all root domains (one per line)
   - Template: only `SubdomainScan` and `SubdomainSecurity` (subdomain scan + subdomain takeover)
   - Wait for the task to finish with `get_task`

2. **Stage 2 — later modules**
   - `targetSource`: `subdomain`
   - `search`: `task=="<name of the stage 1 task>"` (exact match on the task name)
   - Optional `project` to narrow the scope
   - Template: port scan, asset mapping, vulnerability scan, etc. (SubdomainScan can be left out)
   - Each subdomain is handed to the nodes as its own target, so the work runs in parallel more efficiently

You can also filter by task name on the "Subdomain" asset page of the web interface and use "create task from subdomains"; the result is the same.

```mermaid
flowchart LR
  A[Root domain list] --> B[Stage 1: general + SubdomainScan]
  B --> C[Subdomains stored]
  C --> D[Stage 2: subdomain + task==stage 1 task name]
  D --> E[Port/asset/vulnerability modules]
```

### 3.4 Create a scan template

1. `list_plugin_modules` → list of module names
2. `list_plugins` (can be filtered by `module`) → `hash` and default `parameter` of each plugin
3. `create_scan_template`: use `modules` to map "module → array of plugin hashes"

---

## 4. Asset queries (`list_assets` / `count_assets`)

`count_assets` takes the same `asset_type`, `search` and `filter` as `list_assets` and returns `{ "total": N }`, the same as `/api/assets/common/total` in the web interface.

```json
{
  "asset_type": "subdomain",
  "search": "task==\"some task name\"",
  "filter": {"project": ["<project ObjectID>"]}
}
```

**Performance (both `list_assets` and `count_assets`):** when there is a project, narrow the scope with `filter.project` first; in `search`, use `==` or the `^` prefix match on indexed fields whenever possible (see [4.3](#43-search-expressions)) and avoid broad `=` fuzzy queries, which slow the response down. Without a project in the context, the filter is not required.

The types that support `filter.project` are in the table in [4.4](#44-exact-filtering-with-filter).

### 4.1 Asset types (`asset_type`)

`asset`, `RootDomain`, `subdomain`, `app`, `mp`, `UrlScan`, `SensitiveResult`, `DirScanResult`, `crawler`, `vulnerability`, `PageMonitoring`, `IPAsset`, `SubdomainTakerResult`

Alias examples: `web`→asset, `vuln`→vulnerability, `ip`→IPAsset, `url`→UrlScan

### 4.2 Parameters


| Parameter                | Meaning                                 |
| ------------------------ | --------------------------------------- |
| `pageIndex` / `pageSize` | Pagination, default 1 / 20              |
| `search`                 | Search expression (see the next section) |
| `filter`                 | Exact filter in JSON (see below)        |
| `sort`                   | Only UrlScan and DirScanResult can sort by `length` |
| `sid`                    | Only SensitiveResult: name of the sensitive-data rule |


`search` and `filter` **can be used together**.

### 4.3 search expressions

A custom DSL (**not SQL**):


| Operator | Meaning | Index | Example                    |
| ---- | ---- | ---- | --------------------------- |
| `=`  | Fuzzy match (regex) | not indexed | `domain=example`            |
| `==` | Exact match | **indexed** | `port==443`                 |
| `!=` | Exclude | — | `port!="80"`                |
| `&&` | And  | — | `domain==example.com && port==443` |
| `||` | Or   | — | `title=admin || body=login` |


**Indexes and operators:** `domain`, `ip`, `port`, `title` and other fields are indexed, but only **`==`** or a **prefix match with a value starting with `^`** (e.g. `domain=^example.com`) uses the index. **`=` becomes a fuzzy regex match and cannot use the index**, so it gets slow on large data.

**search fields common to every type:** `tag`, `task` (task name), `rootDomain`

**project cannot go in search** (it has no effect, or fails when combined with `&&`). To filter by project use `filter.project`.

**Common search fields by type:**


| asset_type           | Fields                                                                              |
| -------------------- | ----------------------------------------------------------------------------------- |
| asset                | domain, ip, port, service, app, title, statuscode, icon, banner, type, body, header |
| RootDomain           | domain, icp, company                                                                |
| subdomain            | domain, ip, type, value                                                             |
| app                  | name, icp, company, category, description, url, apk                                 |
| mp                   | name, icp, company, category, description, url                                      |
| UrlScan              | url, input, source, resultId, type                                                  |
| SensitiveResult      | url, sname, body, info, md5                                                         |
| DirScanResult        | url, statuscode, redirect, length                                                   |
| vulnerability        | url, vulname, matched, request, response, level                                     |
| crawler              | url, method, body, resultId                                                         |
| PageMonitoring       | url, hash, diff, response                                                           |
| IPAsset              | ip, domain, port, service, webServer, app                                           |
| SubdomainTakerResult | domain, value, type, response                                                       |


**search examples:**

- `domain==www.example.com && port==443` (exact, indexed)
- `domain=^example.com` (prefix, indexed)
- `ip==192.168.1.1`
- `task=="some task name"`
- `level==high` (vulnerability)
- `statuscode==200` (DirScanResult)

Use `=` only when you need a fuzzy "contains", e.g. `title=admin` (not indexed; narrow the scope with a project or another condition).

### 4.4 Exact filtering with filter

A JSON object: several values under one key are **OR**, different keys are **AND**.

**When there is a project, use `project` first:** if the user or the context names the project and the asset_type supports `project`, add it to narrow the scope. Without project information it is not required.


| filter key   | Meaning  | Values                                                   |
| ------------ | -------- | -------------------------------------------------------- |
| `project`    | Project  | **ObjectID**, from `list_projects` / `list_projects_data` |
| `task`       | Source task | **Task name**, the `name` from `list_tasks`           |
| `port`       | Port     | e.g. `"443"`                                             |
| `service`    | Service/protocol | e.g. `"https"`                                   |
| `app`        | Application fingerprint | e.g. `"Nginx"`                            |
| `icon`       | Icon hash |                                                         |
| `statuscode` | HTTP status code | mainly for asset                                 |
| `status`     | Status   | HTTP code for UrlScan/DirScan; handling status for vulnerabilities/sensitive data |
| `level`      | Severity | critical / high / medium / low / info                    |
| `type`       | Type     | e.g. subdomain record type A, CNAME                      |
| `color`      | Color of the sensitive-data rule | SensitiveResult                  |
| `sname`      | Name of the sensitive-data rule | SensitiveResult                   |
| `tags`       | Tags     |                                                          |


**filter keys available by type:**


| asset_type                            | filter key                                                      |
| ------------------------------------- | --------------------------------------------------------------- |
| asset                                 | project, port, service, app, icon, statuscode, type, task, tags |
| RootDomain                            | project, tags                                                   |
| subdomain                             | project, type, task, tags                                       |
| app / mp                              | project, tags                                                   |
| UrlScan                               | status, tags                                                    |
| DirScanResult                         | status, tags                                                    |
| SensitiveResult                       | status, color, sname, tags                                      |
| crawler                               | project, task, tags                                             |
| vulnerability                         | project, level, status, task, tags                              |
| PageMonitoring / SubdomainTakerResult | tags                                                            |
| IPAsset                               | project, port, service, app                                     |


**filter example:**

```json
{"project": ["<project ObjectID>"], "port": ["443"]}
```

**Combined query example:**

```json
{
  "asset_type": "asset",
  "search": "domain=^baidu && port==443",
  "filter": {"project": ["<project ObjectID>"]},
  "pageIndex": 1,
  "pageSize": 10
}
```

**Notes:**

- When there is a project, add `filter.project` first (where supported); without one it is not required
- Never put the project's display name in `filter.project`
- Use `==` for known values and `^` for prefixes; avoid overusing `=` fuzzy matches on large tables
- For the HTTP status of UrlScan use `filter.status`; for DirScanResult you can use `statuscode==200` in search
- For SensitiveResult by rule name: `sname=<rule name>` in `search`, or `filter.sname`

### 4.5 Sorting with sort

Only **UrlScan** and **DirScanResult** support it:

```json
{"length": "ascending"}
```

Other types ignore `sort` and use the default order by time.

---

## 5. Module names for scan templates

`TargetHandler`, `SubdomainScan`, `SubdomainSecurity`, `PortScanPreparation`, `PortScan`, `PortFingerprint`, `AssetMapping`, `AssetHandle`, `URLScan`, `WebCrawler`, `URLSecurity`, `DirScan`, `VulnerabilityScan`, `PassiveScan`

---

## 6. Troubleshooting


| Symptom   | What to do                                         |
| --------- | -------------------------------------------------- |
| MCP shows no tools | Check the URL, the API Key and whether ScopeSentry is running |
| 401 / 403 | Create the API Key again or use another one        |
| Assets not found | Check that `filter.project` is an ObjectID; do not put project in search |
| Template/task creation fails | `template` must be the template ObjectID; `node` takes the name of an online node |
| Query slow/stuck | Add `filter.project` when there is a project; on indexed fields use `==` or the `^` prefix in search and avoid `=`; lower `pageSize` |
