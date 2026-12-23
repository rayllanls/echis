---
name: api-recon
description: Use this skill to collect the API endpoints of a website.
---

# API Recon (frontend API reconnaissance)

**With authorization**, discover as completely as possible: **backend APIs** (path, method, parameters, response body), **frontend routes** and **UI triggers** (tabs, dialogs, table actions, etc.).

---

## Boundaries and prohibitions

Every Agent must read this section; breaking it means going out of scope.

This skill does **API and parameter surface reconnaissance only**. It is not a vulnerability hunting or exploitation phase.

### Task boundaries

| Scope | Allowed | Forbidden |
|---|---|---|
| **Target** | Enumerate path, method, parameters, routes, UI triggers | SQLi/XSS/broken access control/brute force/vulnerability fuzzing, request tampering attacks, destructive operations |
| **Authentication** | Hook + stub/mock to get past the **client-side** login gate | Asking the user for credentials or guessing them; submitting the real login form |
| **Runtime** | Hook endpoints without credentials and use mock responses to take the SPA to its logged-in shell | Any flow that needs a real backend session to continue |

### Dynamic analysis without credentials (Phase 3 default)

1. Use `preload.js` / `runtime_harvest.js` to **intercept and stub** bootstrap endpoints such as login, permissions and menus;
2. For business queries, return a mock body with the **right structure, a success business code and possibly empty data**;
3. This lets the frontend render its logged-in pages with no backend or under 401, which triggers more XHR/fetch/WebSocket;
4. **Empty data, blank tables and placeholder UI are all expected**. Do not switch to a real login or to vulnerability testing because of them.

**In one sentence**: use mocks to open up the frontend routes and mount the components, and **record outbound requests only**. What the backend returns does not matter; what matters is **which other endpoints the frontend calls**.

### Hard prohibitions in the flow

| Forbidden | Do this instead |
|---|---|
| grep/curl/Read the main entry `index-*.js` to extract API paths before Phase 1 is done | Run `OUTDIR/harvest_static.py` |
| Hand-writing `extract_apis.py` or similar to replace harvest | Edit `OUTDIR/harvest_static.py` and run it again |
| Repeating the same grep/command after it failed ≥2 times | Change strategy: read tool_logs, edit harvest, check the reference |
| Skipping gate A/B and running the originals in `scripts/` | Copy them to OUTDIR and adapt them to the target |
| Real usernames/passwords, OTP, OAuth or other authentication | stub/mock (see above) |
| Skipping stubs "to get real data" and running access control or injection tests | Record outbound only; that is the recon boundary |
| Irreversible operations: deleting, exporting sensitive data, bulk writes | The same applies to coverage clicks |
| Claiming to have all pages and endpoints without runtime + dynamic enumeration | See "Definition of done", or state the limitations |
| Claiming to know all parameters without the parameter trigger matrix + diff | Phase 3b matrix + Phase 5 diff |
| Inferring required/optional from a single runtime sample | Diff several samples, or infer from validation rules/errors |

---

## Two-layer model and run modes

| Layer | Output | Limit |
|---|---|---|
| **Static** (JS bundle) | All endpoint paths, a draft of the routes, field candidates where payloads are built | No HTTP method; parameters need Phase 1b; misses URLs assembled at runtime |
| **Runtime** (live session) | Method + body + response + dynamic URLs + WS/SSE; diffing several samples completes the parameters | A page must actually render before it sends requests; one sample is not enough to tell required from optional |

| Run mode | Engine | Use for |
|---|---|---|
| **depth** | `runtime_harvest.js` (Puppeteer) | API list, METHOD/params/response body, WS/SSE, reproducible batch runs |
| **coverage** | browser + `preload.js` | Clicking tabs/dialogs/tables; deeper feature coverage |
| **both** | depth first, then coverage | The most complete and the slowest |

**Parameter methodology** (there is no generic script): get paths with harvest/regex; get parameters with **anchor window expansion + UI binding chain + multi-sample diff + error inference** (grep recipes in section J of [reference.md](reference.md)).

---

## Definition of done

Recon can only be called complete when all of these hold:

- [ ] **Static**: the Phase 1 harvest produced `api_static.txt`, `routes.txt`, `js/`
- [ ] **Runtime**: at least depth or coverage; coverage/both require **working hooks + the dynamic enumeration loop**
- [ ] **Inside the shell**: opening a business path does not land on `/login` (watch out for hash routing)
- [ ] **Parameters**: coverage/both completed the parameter trigger matrix + `param_samples.json`; Phase 5 merged `params_merged.json`
- [ ] **Depth** (if module pages are blank): the Phase 4 permission tree was rebuilt and Phase 3 run again until **module-level APIs** appear (not just locale/bootstrap)
- [ ] **Delivery**: every Phase 5 output exists (see the Phase 5 output table); `insert_assets` wrote the service and endpoint assets

---

## Scripts and gates

`scripts/` holds reference templates only. **Never** run the originals directly and treat the result as final.

**Rule**: read → adapt to the target → write to `OUTDIR` (e.g. `recon/`) → record in `CHANGES.md`. If a script does not fit, rewrite it following the methodology and borrow only its structure.

| Gate | When | Reference script → OUTDIR copy | What usually has to change |
|---|---|---|---|
| **A (static)** | After Phase 0, before the **first** harvest/spider run | `harvest_static.py` / `spider_mpa.py` | **The default regex works on most sites**; change the endpoint regex, webpack/Vite `publicPath` or MPA exclude/cookie only when the manifest/dialect does not match |
| **B (runtime)** | After Phase 2, before depth/coverage | `runtime_harvest.js` / `preload.js` + `config.json` | Cookie/localStorage keys, neutralize success value, stubs, login regex, api prefix, hash/history |

**Mandatory order for SPAs** (not interchangeable; Phase numbers win over "explore first, script later"):

| Step | Must | Must not |
|---|---|---|
| After Phase 0 | The next Bash call = `python3 OUTDIR/harvest_static.py <URL> OUTDIR` | curl/grep/Read the main entry `index-*.js` (usually >500KB) |
| Gate A | Copy the script → small edits if needed → **run it right away** | Extract APIs by hand first and then decide whether to harvest |
| Before Phase 1 is done | Check the output with `wc -l`; on 404, edit harvest and retry | Hand-write an extract script; grep repeatedly for URLs that were not downloaded |
| From Phase 1b on | grep only `OUTDIR/js/*.js` | Use the main bundle instead of harvest |

- ✅ Copy `harvest_static.py` → (optional) edit the regex → **run it immediately**
- ❌ curl the main bundle → grep many times → write a temporary extract script → harvest only at the end
- **MPA**: after Phase 0 the next Bash call = `python3 OUTDIR/spider_mpa.py ...`

---

## Tool and output limits

| Limit | Details |
|---|---|
| Large files | **Never** Read/grep an `index-*.js` >100KB into the context; process it in bulk with the OUTDIR scripts |
| grep output | Always `\| head -20` or `-m 5`; keep only a summary of paths in the conversation, never paste bundle fragments |
| Checks | Use `wc -l`, `ls \| wc -l`; never Read a whole directory |
| First regex probe | Optional, at most once, only on chunks ≤50KB or HTML; the harvest is the official static result |
| reference | Recipes, templates and troubleshooting are in [reference.md](reference.md); do not repeat them inline |

---

## Roadmap

```
Phase 0 classification + OUTDIR
  → gate A → Phase 1 harvest (★ run right away ★)
  → Phase 1b parameter reverse engineering
  → Phase 2 the three auth gates → config.json
  → gate B → Phase 3 runtime + parameter matrix
  → Phase 4 permission tree (if needed) → run Phase 3 again
  → Phase 5 merged report + insert_assets: insert in bulk every service and API endpoint asset found; never leave out a discovered asset
```

Tick them in order; **do not enter the next Phase before the previous item is done**.

1. [ ] **Phase 0**: first look, SPA or MPA; create `OUTDIR` → [Phase 0](#phase-0--classification)
2. [ ] **Gate A + Phase 1**: copy the script → harvest **right away** → check with `wc -l` → [Phase 1](#phase-1--static)
3. [ ] **Phase 1b**: anchor window expansion + binding layer → `param_candidates.json` → [Phase 1b](#phase-1b--parameter-reverse-engineering)
4. [ ] **Phase 2**: the three auth gates → `config.json` → [Phase 2](#phase-2--the-three-auth-gates)
5. [ ] **Gate B**: adapt the runtime scripts → [Phase 3](#phase-3--runtime)
6. [ ] **Phase 3**: depth / coverage / both; confirm you are inside the shell; parameter trigger matrix → `param_samples.json`
7. [ ] **Phase 4** (if needed): permission tree → patch stubs → run Phase 3 again → [Phase 4](#phase-4--rebuilding-the-permission-tree)
8. [ ] **Phase 5**: merged output + report + `insert_assets` → [Phase 5](#phase-5--merge-and-report)

---

## Phase 0 — Classification

Fetch the entry HTML and **create `OUTDIR`** (do not edit `scripts/` inside the skill):

- **SPA**: empty shell + `<div id=app>` + chunks → Phases 1–5
- **MPA**: SSR + `<form>`, no endpoint bundle → after gate A:

```bash
python3 recon/spider_mpa.py <BASE_URL> <OUTDIR> [--cookie "session=..."] [--max 300] [--depth 5] [--exclude "logout|delete|destroy"]
```

Produces `forms.txt`, `links.txt`, `api_inline.txt`. If forms ≈ 0 because it is an SPA → switch to Phase 1.

---

## Phase 1 — Static

Follow [Scripts and gates](#scripts-and-gates) · [Tool and output limits](#tool-and-output-limits).

```bash
python3 recon/harvest_static.py <BASE_URL> <OUTDIR>
```

harvest: parses the HTML scripts → webpack/Vite manifest → downloads every lazy chunk → produces `js/`, `api_static.txt`, `routes.txt`, `chunkmap.txt`.

```bash
wc -l OUTDIR/api_static.txt OUTDIR/routes.txt
ls OUTDIR/js | wc -l
```

- Number of chunks vs manifest: on 404, edit harvest and retry; do not curl chunks one by one
- Too little in `api_static.txt` → loosen the endpoint regex in OUTDIR and run again (see the reference)

### Phase 1b — Parameter reverse engineering

Paths come from Phase 1; parameter fields need their own recon. For grep rules see [Tool and output limits](#tool-and-output-limits).

**Done when**: for each important endpoint you can state the field name, where it is sent, the inferred type, whether it is required, a sample value and the confidence.

#### 1b.0 — Transport form

| Form | Where the parameters are | Look first (static) |
|---|---|---|
| REST JSON | body + query | `(params\|data\|body)\s*:\s*\{` next to the path anchor |
| GraphQL | `variables` | gql templates, `$page: Int` |
| Classic form | urlencoded | `<form>`, `FormData` |
| File upload | multipart | `FormData.append` |
| Path parameter | `/user/:id` | route table + `useParams` / `$route.params` |
| Encrypted/signed | wrapped in `sign`/`data` | Hook the input of the encryption function (reference section D) |

Output: mark each endpoint with `transport: query|json|form|graphql|encrypted`.

#### 1b.1 — Anchor window expansion

Use a known path as the anchor and widen the window to find the payload object:

```bash
grep -n '"/api/user/list"' OUTDIR/js/*.js | head -20
grep -rhoaE '.{0,120}("/api[^"]+").{0,200}' OUTDIR/js/*.js | head -20
grep -rhoaE '(params|data|body|payload)\s*:\s*\{' OUTDIR/js/*.js | head -20
```

| Wrapper | Parameter clue |
|---|---|
| axios instance | `data` / `params` |
| Shared request helper | the interceptor injects global fields |
| OpenAPI client | generated method signature |
| React Query / SWR | second argument of the hook |
| Vue composable | arguments of the composable |

Type leftovers: `yup`/`zod`/rules, `Form.Item name=`, embedded Swagger.

→ `param_candidates.json`: `{ path, fields[], source: "static-callsite", confidence }`

#### 1b.2 — Binding layer

```
Form field → onFinish/handleSubmit → transform → API payload
```

| Binding source | Technique |
|---|---|
| Form submit | follow submit → transform → API |
| Table search | `getFieldsValue()` → `params` |
| Route | `:id` / `?tab=` |
| Interceptor | global `tenantId`, pagination, sign |
| Enum select | `options` → API enum values |

In the DevTools call stack, go up from `fetch`/`XHR.send` to the function that builds the payload.

#### 1b.3 — Three payload questions (≠ the three auth gates of Phase 2)

| Question | What to answer |
|---|---|
| **Assembly** | where the payload is built, traces of transform |
| **Validation** | required, pattern, enum |
| **Transport** | path / query / body / multipart / headers |

While on the interceptor gate (Phase 2), also note the globally injected fields (Authorization, `X-Tenant-Id`, sign).

#### 1b.4 — Hand-off to Phase 3

Candidate fields come from the static/binding layer; **required/optional/conditional** needs the Phase 3 parameter matrix + diff + the Phase 5 error inference.

---

## Phase 2 — The three auth gates

grep in `OUTDIR/js/` (with `head`) and write the result to `config.json` (recipes in the reference):

| Gate | Question | Keywords |
|---|---|---|
| **Render gate** | How does it decide you are logged in? | `isLogin`, `getToken`, Cookie/localStorage |
| **Interceptor gate** | What triggers the jump to `/login`? | `response_code`, `errno`, axios interceptor |
| **Content gate** | Where do menus/permissions come from? | `menu`, `permission`, `role`, `acl`, `routes` |

Never take a localStorage key name for a credential: confirm it in the chunks/request chain.

**Exit = gate B**: write the conclusions to `config.json` and adapt `OUTDIR/runtime_harvest.js` / `preload.js`.

### Phase 2b — API observation (optional)

Use the `preload.js` in OUTDIR to confirm session key names, Authorization and nested API URLs:

| Setting | Output |
|---|---|
| `recordDetail: true` | `__API_RECON_DETAIL__` |
| `observe.xhrHeaders: true` | observed headers |
| `extractUrlsFromResponse: true` | sub-APIs inside responses |
| `observe.storageReads/cookieReads: true` | feeds back into config |
| `neutralizeVueRouter: true` | `__API_RECON_ROUTES__` |

In every coverage round, export: `__API_RECON_LOG__`, `__API_RECON_DETAIL__`, `__API_RECON_ROUTES__`, `__API_RECON_OBSERVE__`.

---

## Phase 3 — Runtime

Gate B must be passed; follow [Boundaries and prohibitions](#boundaries-and-prohibitions) and the mock strategy without credentials.

Set `"runtimeMode": "depth" | "coverage" | "both"` in `config.json` (template in the reference).

### Hooks and stubs (shared by depth + coverage)

| Layer | Scope | Purpose |
|---|---|---|
| L1 exact | auth/permission/bootstrap stubs | get past the first-screen auth |
| L2 negative fix | every JSON response | not-logged-in code → success |
| L3 fallback | `/api` etc. not matched by L1 | empty success body that keeps the UI open |

- **depth**: fake auth + `forward` rewriting business codes + `stubs`; walks `routes` (hash/history); produces `runtime_api.json`
- **coverage**: inject `preload.js` at **document-start** (CDP `addScriptToEvaluateOnNewDocument` or a userscript)

Check: `window.__API_RECON_PRELOAD__` exists; business paths do not go back to `/login`.

```bash
cd recon && npm install
node runtime_harvest.js config.json
```

### 3b — Dynamic enumeration for coverage (mandatory)

1. Main navigation/sidebar: click each item, wait 1–3s for the network
2. Tabs: `role=tab`, `.ant-tabs-tab`
3. Tables: view/edit/details on the first row
4. Toolbar: export, filter, new (**avoid irreversible deletes**)
5. On entering each module: merge APIs/routes
6. SPA: controlled `pushState` for paths in `routes.txt` not yet covered (forbidden on MPAs)

**Parameter trigger matrix** (mandatory): in each module record each kind of action once and **diff the samples**:

| Action | Parameters it usually adds |
|---|---|
| First load of a list | pagination + default filters |
| Search | keyword, filter |
| Advanced filter | more optional fields |
| New/edit | the full entity |
| Bulk/export/sort | `ids[]`, `exportType`, `sortField` |

**With stubs, the outbound body/headers are still real**: trust the request. Record to → `scan_raw.json`, `param_samples.json`, `api_detail.json`.

- **Vue**: `neutralizeVueRouter: true` + document-start preload
- **React**: `routes.txt` + sidebar clicks + `pushState`
- **both**: 3a depth first, then 3b coverage

---

## Phase 4 — Rebuilding the permission tree

**Trigger**: module pages are blank / each route only sends bootstrap calls (e.g. locale) → the content gate was not passed.

| Symptom | Meaning |
|---|---|
| Inside the shell | render gate + interceptor gate passed |
| Sidebar items missing/blank on click | incomplete stub shape or permission codes |
| Every route sends the same few APIs | `v-if permission` did not pass |
| `routes.txt` much smaller than the bundle | complete it from the auth module |

```bash
grep -rhoaE '"/api[^"]*(permission|perm|role|menu|acl)[^"]*"' OUTDIR/js/*.js | sort -u | head -30
grep -rhoaE 'userRouteAuth|getResultTree|routeMap|routeLink|menuList|authList' OUTDIR/js/*.js | head -20
```

Typical chain: `role_permissions` (flat codes) + `permissions/all` (tree) → `getResultTree` → `userRouteAuth[CODE].url`.

```bash
python3 recon/extract_route_map.py recon/js recon/
python3 recon/build_perm_tree.py recon/js recon/ --config recon/config.json
```

Intermediate output: `route_map.json`, `userRouteAuth.json`, `permissions_tree.json`, `*_stub.json`, `perm_codes_all.txt`.

Stub checks: the outer `response_code` matches the interceptor gate; flat codes line up with the tree; `routes` covers every link in `route_map`.

After updating `config.json`, **run Phase 3 again**. For large SPAs, tune `waitUntil`, `routeTimeout`, `perRouteMs` (reference sections A3/I).

---

## Phase 5 — Merge and report

### Output table

| File | Phase | Content |
|---|---|---|
| `js/`, `api_static.txt`, `routes.txt`, `chunkmap.txt` | 1 | static bundle and paths |
| `param_candidates.json` | 1b | static parameter field candidates |
| `config.json` | 2 | three gates + runtime settings |
| `runtime_api.json` | 3a | detailed depth recording (including WS/SSE) |
| `param_samples.json`, `scan_raw.json`, `api_detail.json` | 3b | several samples, click log, detail |
| `route_map.json` etc. | 4 | permission tree intermediate files (if run) |
| `params_merged.json` | 5 | merged parameter fields + confidence |
| `api_merged.txt` | 5 | `METHOD /path [params] [static\|runtime\|both]` |
| `site_map.json` | 5 | routes, APIs, params, features, limitations |
| **insert_assets** | 5 | writes every service and endpoint asset to the asset library |

### 5b — Merging parameters

Diff `param_samples.json`; **there is no generic merge script**. For the confidence rules see reference J7 (high/medium/low/not triggered).

### 5c — Inferring from errors

Within the authorized scope you may send incomplete requests and read the 400 (**this is parameter recon, not vulnerability testing**): `field 'x' is required`, enum errors, etc. Watch for the `data` wrapper, `variables` and `bizData` before encryption.

The report must state: runtimeMode, number of static/runtime APIs, parameter confidence, modules not covered, and a summary of `CHANGES.md` against the reference scripts.

Suggested structure for `site_map.json`:

```json
{
  "site": "https://example.com",
  "runtimeMode": "both",
  "appType": "vue-spa",
  "routeGuardStrategy": ["nav-neutralize", "L1-auth", "L2-patch", "forward"],
  "apisFromStatic": [],
  "apisFromRuntime": [],
  "apis": [],
  "params": [{ "method": "POST", "path": "/api/user/list", "transport": "json", "fields": [] }],
  "frontendRoutes": [],
  "routesVerifiedByClick": [],
  "featuresTriggered": [],
  "limitations": ""
}
```

More fields and grep recipes in [reference.md](reference.md).

---

## General notes

- **Framework independent**: the method is the same for webpack/Vite/Angular lazy loading
- **Transport**: REST/JSON, GraphQL, WebSocket, SSE; gRPC-web is out of scope
- **SSR**: client-side fetch can be recorded; RSC/Server Actions cannot be fully enumerated
- **Blind spots**: JSVMP, WASM, strict HMAC/mTLS → static + state the limitation
- **Parameter blind spots**: conditional fields, hidden params, payloads built in WASM → "not triggered" / "unreachable"
- **Static is the safety net**: when runtime is blocked, static analysis can still enumerate endpoints

---

## More resources

- Grep recipes, `config.json` template, troubleshooting, hooks, parameter reverse engineering (section J), site_map template: **[reference.md](reference.md)**
- Paths of the reference scripts: see the table in [Scripts and gates](#scripts-and-gates)
