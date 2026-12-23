# api-recon — Reference manual

Grep recipes, the `config.json` template and troubleshooting. Every grep runs on the `js/` directory. If the bundle is a single line, you can run `js-beautify` or `sed 's/}/}\n/g'` first; a raw grep with a context window is usually enough.

## About the scripts

Every file in `scripts/` is a **reference template** and must be adapted to the target site before it runs. Typical changes:

| Script | What usually has to change |
|---|---|
| `harvest_static.py` | endpoint regex, webpack/Vite manifest parsing, micro-frontend publicPath, retries/concurrency |
| `runtime_harvest.js` | neutralize field names and success value, stub matching rules and body structure, where routes come from, WS recording, `waitUntil`/`routeTimeout`/`proxy` |
| `preload.js` | `loginPathRe`, L1 stubs, `neutralize.fields`, `apiPattern`, whether L3 is on, `recordDetail`, `observe.*`, `neutralizeVueRouter` |
| `spider_mpa.py` | `--exclude` for destructive links, cookie, depth/max, same-domain filter |
| `extract_route_map.py` | `routeMap` / `routeLink` regex, KEY naming pattern |
| `build_perm_tree.py` | `userRouteAuth` parsing, `ROOTS`/`PREFIX_PARENT` hierarchy heuristics, outer field names of the stubs |
| `config.json` | the single place for all the site-specific parameters above |

Keep the adapted files in the task's working directory (e.g. `recon/`) and state in the report what was changed against the reference scripts.

---

## A. Reversing the three gates

### A1. Render gate — "How does it decide you are logged in?"

```bash
grep -rhoaE '.{0,40}(isLogin|isAuthenticated|loggedIn|hasLogin|requireAuth)\b.{0,80}' js | head
grep -rhoaE 'function (getUser|getToken|getAuth)[0-9]?\([^)]*\)\{.{0,200}' js | head
grep -rhoaE '(localStorage|sessionStorage)\.getItem\("[^"]+"\)' js | sort -u
grep -rhoaE '(Cookies?|cookie)\.(get|load)\("[^"]+"\)' js | sort -u
grep -rhoaE '\batob\(|JSON\.parse\(|jwt|decode' js | head
```

Find the chain `isLogin = f(getUser())` → `getUser = decode(storage.read(KEY))` and determine the **storage key**, the **container** (Cookie vs localStorage) and the **encoding**:

| Encoding | How to forge it in config |
|---|---|
| Plain string / `"1"` / token | `"value": "anything-truthy"` |
| `JSON.parse(x)` | `"value": "json:{\"id\":1,\"username\":\"admin\"}"` |
| `JSON.parse(atob(x))` | `"value": "b64json:{\"id\":1,\"username\":\"admin\"}"` |
| JWT | unsigned/`alg:none` JWT, or signed with a key found in the bundle |
| Encrypted (SM2/AES/RSA) | look for a hardcoded key; forge it when the render gate only needs a decodable blob; otherwise fall back to static |

→ Write to `cookies` / `localStorage`.

### A2. Interceptor gate — "What triggers the jump to /login?"

```bash
grep -rhoaE '.{0,60}(interceptors\.response|axios|request\.use).{0,120}' js | head
grep -rhoaE '.{0,40}(response_code|errcode|errno|\bcode\b|\bret\b|\bstatus\b)\s*[=!]==?\s*[\-0-9]{1,4}.{0,60}' js | head -20
grep -rhoaiE '.{0,40}(not logged in|log ?in again|session (has )?expired|login expired|unauthorized|unauthenticated|token.{0,10}invalid).{0,40}' js | head   # add the same messages in the language of the target site
grep -rhoaE '.{0,30}(location\.href|router\.(push|replace)|navigate)\([^)]*login[^)]*\)' js | head
```

Determine the **field name**, the **success value** (usually `0` or `200`) and the **failure values that trigger the jump**. Verify with a junk session:

```bash
curl -sk -X POST -H 'Cookie: <fakekey>=junk' https://target/api/<protected> -d '{}' -H 'Content-Type: application/json'
```

→ Write to `neutralize.fields` + `neutralize.success`.

### A3. Content gate — "Where do menus/permissions come from?"

```bash
grep -rhoaE '"/api[^"]*(permission|perm|role|menu|acl|resource|nav)[^"]*"' js | sort -u
grep -rhoaE '.{0,30}(menus|permissions|menuList|routeList|authList|role_permissions)\b.{0,120}' js | head
grep -rhoaE 'userRouteAuth|getResultTree|routeMap|routeLink|hasPermission|checkAuth' js | head
grep -rhoaE '([A-Z_][A-Z0-9_]*):\{name:"[^"]*",link:"/[^"]+"\}' js | head
```

**Two layers of data** (common in enterprise admin panels):

| API | Typical payload | Consumer |
|---|---|---|
| `.../role_permissions` | `{ permissions: string[], role_type }` | route guard, button-level ACL |
| `.../permissions/all` | `tree[{ code, position, children }]` | sidebar menu rendering |
| `userRouteAuth` in the bundle | `{ CODE: { url, name? } }` | code → frontend path |
| `routeMap` in the bundle | `{ KEY: { name, link } }` | alias resolution (webpack `o.DASHBOARD`) |

Read the consumer code to confirm how `getResultTree(tree, permissions)` filters and which field `v-if` / `hasAuth(code)` checks.

**Forging by hand** (small sites): build a permissive payload → `stubs`.

**Rebuilding the full permission tree** (large sites where the sidebar/submodules are still blank): see **section I**.

---

## B. config.json template

```json
{
  "baseUrl": "https://target/",
  "runtimeMode": "both",
  "chromium": "/usr/bin/chromium",

  "cookies": [
    { "name": "auth", "value": "b64json:{\"id\":1,\"username\":\"admin\",\"role\":\"admin\",\"func\":{},\"permissions\":[\"*\"]}" }
  ],
  "localStorage": { "token": "faketoken", "isLogin": "1" },

  "neutralize": {
    "fields": ["response_code", "code", "errno", "ret", "status"],
    "success": 0,
    "flags": { "success": true, "message": "ok" }
  },
  "forward": true,
  "loginUrlPattern": "/login",
  "apiPattern": "/api/|/rest/|/graphql",

  "mockTier": "L1+L2",
  "recordDetail": true,
  "observe": {
    "storageReads": false,
    "cookieReads": false,
    "xhrHeaders": true
  },
  "neutralizeVueRouter": true,
  "stubs": [
    {
      "match": "permissions/all|/menu|role_permissions",
      "body": {
        "response_code": 0, "code": 0,
        "data": {
          "permissions": ["*"],
          "menus": [
            { "name": "dashboard", "path": "/dashboard", "show": true, "children": [] },
            { "name": "alert", "path": "/alert", "show": true, "children": [] }
          ]
        }
      }
    }
  ],

  "explore": {
    "clickTabs": true,
    "clickTables": true,
    "pushStateFallback": true,
    "maxMenuItems": 50
  },

  "routes": ["/dashboard", "/alert", "/asset", "/device", "/report", "/config", "/system"],
  "waitMs": 1500, "perRouteMs": 900, "headless": true,
  "waitUntil": "domcontentloaded",
  "routeTimeout": 12000,
  "proxy": "",

  "captureResponses": true, "recordWs": true, "respMax": 600
}
```

Fields:
- `runtimeMode`: `depth` (Puppeteer), `coverage` (browser MCP), `both`
- `cookies[].value` prefixes: `b64json:` → base64(JSON); `json:` → raw JSON; no prefix → literal
- `forward: true` forwards the real request and rewrites the code fields; `false` stubs completely offline
- `mockTier`: tiers enabled by preload in coverage mode, e.g. `L1+L2`, `L1+L2+L3`
- `routes` comes from `routes.txt`; after forging the menu the harness appends `<a href>` automatically
- `captureResponses` / `recordWs` only work in depth mode
- `waitUntil`: use `domcontentloaded` on large SPAs so `networkidle2` does not hang
- `routeTimeout`: `page.goto` timeout per route (milliseconds)
- `proxy`: Puppeteer `--proxy-server`; `HTTP_PROXY` / `HTTPS_PROXY` also work

### B1. Double stub template (role_permissions + permissions/all)

```json
"stubs": [
  {
    "match": "role_permissions",
    "body": {
      "response_code": 0,
      "data": {
        "permissions": ["MONITOR", "MONITOR_ALERT", "THREAT", "ASSETS_RISK"],
        "role_type": "SUPER_ADMIN"
      }
    }
  },
  {
    "match": "permissions/all",
    "body": {
      "response_code": 0,
      "data": [
        {
          "code": "MONITOR",
          "position": 1,
          "children": [
            { "code": "MONITOR_ALERT", "position": 1, "children": [] }
          ]
        }
      ]
    }
  }
]
```

The outer field names (`response_code` / `code` / `data`) must match the A2 interceptor gate; `permissions` must cover every leaf code in the tree.

---

## C. Coverage mode: preload settings

Edit the `CONFIG` object at the top of `scripts/preload.js`, or replace it before injecting through CDP:

```javascript
const CONFIG = {
  loginPathRe: /\/(login|signin)(\/|$|\?)/i,
  mockTier: 'L1+L2',
  forward: true,
  recordDetail: true,
  extractUrlsFromResponse: true,
  neutralizeVueRouter: true,
  observe: { storageReads: false, cookieReads: false, xhrHeaders: true },
  neutralize: { fields: ['response_code', 'code'], success: 0 },
  stubs: [ /* same as stubs in config.json */ ],
  apiPattern: /\/(api|apis|v\d+|dev|internal|graphql)\//i,
};
```

Check: `window.__API_RECON_PRELOAD__ === true` and the pathname is stable.

Export the recording:

```javascript
JSON.stringify({
  apis: [...window.__API_RECON_LOG__],
  detail: window.__API_RECON_DETAIL__,
  routes: [...(window.__API_RECON_ROUTES__ || [])],
  observe: window.__API_RECON_OBSERVE__,
}, null, 2)
```

---

## D. Hook capabilities of preload / runtime

Browser hooks built into preload (coverage) and runtime_harvest (depth), and what they cover:

| Hook | Value for API discovery | Coverage |
|---|---|---|
| Hook fetch / XHR.open | records request URL/method | ✅ `recordDetail` + `__API_RECON_LOG__` |
| Hook XHR.setRequestHeader | finds headers such as Authorization | ✅ `observe.xhrHeaders` |
| Hook localStorage/cookie reads | confirms session key names | ⚠️ optional `observe.storageReads/cookieReads` |
| Get Vue routes | completes frontendRoutes | ✅ `__API_RECON_ROUTES__` (loaded routes) |
| Neutralize Vue route guards / block login redirects | opens modules so they call APIs | ✅ `neutralizeVueRouter` + native navigation neutralized |
| Get React routes | completes the routes | ⚠️ static + clicks; no dedicated hook |
| Block page navigation (login path) | stays on the page for analysis | ⚠️ blocks only the login path, so business navigation still works |
| Hook crypto libraries (CryptoJS/SM etc.) | encrypted parameters → plaintext API body | ❌ hook the encryption function input by hand; write the conclusion to config |
| Anti-debugging bypass | without it runtime records no APIs | ❌ handle by hand; static still works |

---

## E. Endpoint extraction regex (when static finds too little)

Loosen `extract_endpoints` in `harvest_static.py`, or by hand:

```bash
grep -rhoaE '"/[a-z][A-Za-z0-9_/\-]{3,}"' js | sort -u
grep -rhoaE '/api/[a-zA-Z0-9_./-]+' js | sort -u
```

---

## F. Troubleshooting

| Symptom | Cause → fix |
|---|---|
| Few static APIs | endpoint dialect does not match → loosen the regex (section E) |
| Number of chunks ≪ manifest | CSS-only chunks or chunks not deployed; 404s were already retried |
| Runtime still shows the login page | wrong render gate → recheck A1: key name, container, encoding, domain |
| Inside the shell but modules are blank | content gate → forge the menu (A3); the paths in `routes` may be wrong |
| Each route only has bootstrap/locale | incomplete permission codes → rebuild the permission tree (section I); check the double stub `role_permissions` + `permissions/all` |
| Sidebar has the item but the subpage is blank | the tree lacks an intermediate node, or the code does not match `userRouteAuth` |
| Every API jumps to login | interceptor gate → check `neutralize`; nested fields need the walk logic extended |
| 0 WS frames | it subscribes only after user interaction; increase `perRouteMs` |
| Empty response body | only `forward: true` gives real responses |
| Chromium missing | install chromium or set `config.chromium` / `CHROMIUM` |
| Many mocks and still back at login | hook too late or no `location.href` setter → document-start + preload |
| All lists empty | empty arrays from L3 are normal; keep clicking tabs/settings/details |
| Redux actions mistaken for routes | filter internal paths containing get/set/change/clear/toggle/upload |
| Vue still jumps to login | preload not at document-start → change when it is injected; or clear the guards by hand when `neutralizeVueRouter: false` |
| A URL is in a response but not in the log | turn on `extractUrlsFromResponse`, or extract it by hand from `__API_RECON_DETAIL__` |
| Authorization header name unknown | turn on `observe.xhrHeaders` or look at the request headers in DevTools |
| Runtime very slow / times out | use `waitUntil: domcontentloaded`; lower `routeTimeout`; do not use `networkidle2` |
| Proxy connection fails | check `proxy` / environment variables; Puppeteer and curl must use the same proxy port |

---

## G. Hardened targets

When the server validates the session step by step (signed cookies that cannot be forged, server-rendered menus that cannot be stubbed), runtime gets stuck at the shell. Expected behavior:

- **Static is enough to enumerate endpoints** — module paths are in the code
- If the authorization allows it, run the same harness with a **real session**: `forward: true`, no neutralize, capturing real methods/params/responses

---

## H. Task checklist

1. Confirm the authorized scope
2. **Read** `scripts/harvest_static.py` → adapt to the target → run → review `api_static.txt`, `routes.txt`
3. **Phase 1b**: path anchor window expansion + binding layer → `param_candidates.json` (section J)
4. Reverse A1/A2/A3 → write a site-specific `config.json`
5. **Read and adapt** `runtime_harvest.js` / `preload.js` before running them
6. `runtimeMode=depth`: `npm install` → run the adapted harvest script
7. `runtimeMode=coverage/both`: inject the adapted preload at document-start → dynamic enumeration with the browser MCP + **parameter trigger matrix**
8. Modules do not render → **rebuild the permission tree (section I)** → patch stubs → run again
9. Multi-sample parameter diff + error inference → `params_merged.json`
10. Merge → `site_map.json` + `api_merged.txt`, stating honestly the coverage, the gaps and what was changed in the scripts

---

## I. Rebuilding the permission tree (Phase 4 in depth)

Use this when a simple forged `menus: [{ path, show: true }]` does not work and submodules still do not mount.

### I1. Locate the auth module

```bash
grep -l 'userRouteAuth' js/*.js
grep -l 'routeMap\|routeLink' js/*.js
grep -rhoaE 'getResultTree|role_permissions|permissions/all' js | head
```

Write down: the **permission API path**, the **response field names** and the **file name of the consumer chunk**.

### I2. Extract routeMap

```bash
python3 scripts/extract_route_map.py recon/js recon/
# produces recon/route_map.json
```

If you get `[!] no routeMap pattern found`: loosen the regex in `extract_route_map.py`, or grep by hand:

```bash
grep -rhoaE '([A-Z_][A-Z0-9_]*):\{name:"[^"]*",link:"/[^"]+"\}' js | head -20
```

### I3. Build the permission tree + stubs

```bash
python3 scripts/build_perm_tree.py recon/js recon/ --config recon/config.json
```

What the script does:
1. Parses `userRouteAuth={MONITOR:{url:...},...}` (including webpack aliases such as `He=o.DASHBOARD`)
2. Uses `route_map.json` to resolve alias → real path
3. Infers the parent from the code prefix (`MONITOR_ALERT` → `MONITOR`)
4. Writes `permissions_tree.json`, `permissions_all_stub.json`, `role_permissions_stub.json`
5. With `--config`, writes the `stubs` and the extended `routes` to `config.json`

**Adapt to the target** (at the top of the script):
- `DEFAULT_ROOTS`: list of top-level module codes
- `DEFAULT_PREFIX_PARENT`: `PREFIX_` → parent map
- `DEFAULT_EXTRA_PARENT`: orphan nodes not related by prefix

### I4. Check that the stubs are consistent

```bash
# the number of permissions should be ≈ the number of userRouteAuth entries
wc -l recon/perm_codes_all.txt
# routes should cover every link in route_map
python3 -c "import json; m=json.load(open('recon/route_map.json')); r=set(json.load(open('recon/config.json'))['routes']); print('missing', [v['link'] for v in m.values() if v['link'] not in r])"
```

### I5. Run runtime again and compare

```bash
node recon/runtime_harvest.js recon/config.json
# compare the number of entries in runtime_api.json before and after forging; check whether /attack, /asset etc. now show module APIs
```

| Before forging | After forging (success) |
|---|---|
| The same 3–5 bootstrap calls on every route | different routes trigger different module APIs |
| Only `/api/locale/language` | module endpoints `/api/web/...` appear |
| A handful of routes in `routes.txt` | 80–110+ `routes` from route_map |

### I6. If it still fails

- **coverage mode**: click the sidebar + tabs; permission gating may only make requests after interaction
- **Stub fields**: compare the nesting of the real API (curl + real session) with the stub
- **Extra guards**: grep button-level checks such as `hasPermission|checkRole|func.` and extend `role_permissions.permissions`
- **Static fallback**: module API paths are still in `api_static.txt`; runtime only adds METHOD/body; for parameters keep `param_candidates.json` + the recorded samples

---

## J. Parameter reverse engineering (Phase 1b / 5b / 5c)

**A methodology, not a generic script.** Find paths with regex; find parameters with anchor window expansion + UI binding chain + multi-sample diff + error inference.

### J1. Anchor window expansion — from the path to the payload object

```bash
# use a path known from Phase 1 as the anchor
grep -n '"/api/user/list"' js/*.js
grep -rhoaE '.{0,120}("/api[^"]+").{0,200}' js | head
grep -rhoaE '(params|data|body|payload)\s*:\s*\{' js | head
grep -rhoaE '(get|post|put|delete|patch)\([^,]+,\s*\{' js | head
```

### J2. Wrappers and transport form

```bash
# axios / shared request helper
grep -rhoaE '(axios|request)\.(get|post|put|delete|patch)\(' js | head
grep -rhoaE 'interceptors\.(request|response)' js | head

# GraphQL
grep -rhoaE '(query|mutation)\s+\w+|gql`|graphql\(' js | head
grep -rhoaE '\$[a-zA-Z_]+\s*:\s*(Int|String|Boolean|\[)' js | head

# FormData / multipart
grep -rhoaE 'FormData|\.append\(' js | head

# path parameters
grep -rhoaE 'path:\s*"/[^"]*:[^"]+"' js | head
grep -rhoaE 'useParams|route\.params|\$route\.params' js | head
```

### J3. Validation gate — required / format / enum

```bash
grep -rhoaE '(required|message|pattern|enum|validator)\s*:' js | head
grep -rhoaE 'yup\.|zod\.|async-validator|Form\.Item|a-form-item|el-form-item' js | head
grep -rhoaE 'rules\s*:\s*\[|name:\s*["\'][a-zA-Z_]+["\']' js | head
grep -rhoaE 'label.*value|options\s*:\s*\[' js | head
```

### J4. Binding layer — form → API

```bash
grep -rhoaE 'onFinish|handleSubmit|getFieldsValue|validateFields' js | head
grep -rhoaE '(pick|omit|transform|dayjs|moment)\(' js | head
```

To complete it at runtime: DevTools → Network → request → **Initiator** (call stack), then go up from `fetch`/`send` to the function that builds the payload.

### J5. Encrypted parameters

```bash
grep -rhoaE 'encrypt|decrypt|sign|CryptoJS|sm2|sm3|sm4|RSA|AES' js | head
```

**Do not guess fields from ciphertext**: hook the **input** of the encryption function and record the plaintext payload before encryption; write the conclusion to `config.json` / `param_candidates.json`.

### J6. Parameter trigger matrix (mandatory in Phase 3)

In each module record each action once and diff the request body/query:

| Action | Look at |
|---|---|
| First load of a list | pagination defaults |
| Search | keyword, filters |
| Advanced filter | optional fields |
| New/edit | the full entity |
| Bulk/export | `ids[]`, `exportType` |
| Sort/page | `sortField`, `order` |

Produces `param_samples.json`: `[{ "path", "method", "action": "search", "body", "query", "headers" }]`

### J7. Confidence rules

| Confidence | Condition |
|---|---|
| **High** | static callsite + ≥2 consistent runtime samples |
| **Medium** | static only, or a single runtime sample |
| **Low** | inferred from a response/error, not verified again |
| **Not triggered** | field known from static, but the UI/permission was never reached |

### J8. Quick recipes by scenario

| Scenario | Order |
|---|---|
| REST list page | J1 payload object → J6 four diffs → J3 rules |
| New/edit form | J3 Form name → J4 submit chain → submit at runtime + leave fields empty on purpose to see the 400 |
| GraphQL | J2 variables declaration → record the variables of each operation at runtime |
| Encrypted body | J5 hook the input → the fields before encryption are the real params |

### J9. Mapping to the api-recon phases

| api-recon | Parameter recon |
|---|---|
| Phase 1 static | J1 anchor window expansion |
| Phase 2 A2 interceptor | globally injected fields (tenantId, sign) |
| Phase 3 runtime | J6 trigger matrix + `param_samples.json` |
| Phase 4 permission tree | forms differ by module → enough permissions are needed to trigger every field |
| Phase 5 merge | `params_merged.json` + confidence; never decide required from a single sample |

### J10. Troubleshooting

| Symptom | What to do |
|---|---|
| Static has the field name but runtime never shows it | mark it "not triggered"; complete the permission tree / click the advanced filter / go through each option of linked selects |
| Same path, different body shapes | normal: record one entry per `action`, do not force them into one schema |
| The stub response is fake but you want the params | **look at the outbound request** body/headers; do not infer from the stub response |
| A 400 mentions a nested field | watch the outer wrapper `data`/`bizData`/`variables` |
| GraphQL only shows the operation name | expand the `variables` JSON; look for `$var: Type` in static |

---
