# Several traffic records as evidence of a finding

"Linked traffic" in the finding detail supports selection across pages, role and note, ordering and unlinking. The traffic page can also select several records and link them to an existing finding at once. Evidence of findings inherited by a task is read-only; change it in the source task.

"Agent binds traffic automatically" in the system settings is off by default and is read and changed as `agent_traffic_binding` in `/api/settings`. Turning it on spends more tokens, since agents read requests/responses, call more tools and get longer prompts; the next agent run uses the new setting. While off, the automatic binding parameters and the late binding tool are hidden, no binding guidance is injected, and automatic bindings submitted by sessions already running are refused. Binding by hand, traffic capture, reading stored evidence and exports are unaffected.

When on, the default flow is: finding stored → report Agent triggered → traffic checked and bound → report written from the latest evidence version. The reporter keeps the verification command, the key output and the existing real traffic IDs with their role in `evidence`. The report Agent checks them against the finding and the run records with `traffic_search` / `traffic_get`, calls `bind_finding_traffic`, and then reads the latest `version` to save the report. When off, the report Agent gets no extra tools to search/read raw traffic and binds nothing by itself; it can still read the snapshots bound by hand and write the report.

Existing callers keep working: `traffic_refs` / `evidence_hint_id` of `report_finding` can still bind explicitly at once. Binding is optional: for findings outside HTTP (TCP, for example), or when nothing was captured or no exact record is found, leave the references out and report as usual. Keep other verifiable evidence, such as command output or logs, and preferably say why nothing was bound; no field became required. Every submitted ID must be valid with a complete body. Any failure rolls back the whole binding, and a failed explicit binding rolls back the whole report. Adding the same snapshot again neither duplicates the binding nor overwrites its note.

## Agent ids and report version

`report_finding` has a new optional parameter; the array order is the initial order of the evidence:

```json
{
  "traffic_refs": [
    {"traffic_id": "real traffic ID", "role": "baseline", "note": "request from a normal account"},
    {"traffic_id": "another real traffic ID", "role": "proof", "note": "reproduction request"}
  ]
}
```

Roles are `baseline` (normal comparison), `proof` (proof of the finding), `verification` (extra check) and `supporting` (auxiliary evidence, the default). Check the real records with `traffic_search` / `traffic_get` first; domain and time only narrow down candidates and never prove which task a record belongs to.

The prompts take [CyberStrikeAI's guidance for its reporting tool](https://github.com/RuoJi6/CyberStrikeAI/blob/54d56774b8bd285817d16d48b70a4a5e6e0963f7/internal/app/vulnerability_tools.go) as a reference, adapted to optional binding here: there is no required reason for a missing capture. IDs must not be guessed, and nothing should be probed again only to get a capture.

The first line returned is `finding recorded: <exploration node ID> (exploration node ID; its finding_id is <finding record ID>)`; the JSON after it has the standalone finding record `finding_id`, the exploration node `finding_node_id` and a summary of the bindings.

- `get_finding_traffic(finding_id)` takes the **standalone finding record ID** and returns the ordered list and `version`. With `binding_id`, `side=request|response`, `offset` and `length` it reads in chunks of up to 8192 bytes.
- `finding_id` of `update_finding_report` **is still the exploration node ID**. The new `evidence_version` takes the version really read; if the evidence changed meanwhile, writing with the old version is refused and the report must be read and generated again.
- An old report call without a version does not claim to cover existing traffic evidence. After a change in bindings, notes, roles or order, an existing report is flagged as out of date.

With automatic binding on, `add_hint` / `add_task_hint` can store `traffic_refs` in a single hint or in each element of a batch of `hints`. A planner reporting on behalf of someone may pass `evidence_hint_id` to choose the references of a hint of its own task; inherited hints cannot be referenced. The system never guesses a binding from domain, time or browsing records. A failed submission leaves no partial finding and does not trigger the report early.

Inside a task, `get_finding_traffic`, `bind_finding_traffic`, `link_code_alert` and `update_finding` also accept the exploration node ID when no finding of the task has that number as its record ID.

An existing finding without its binding can get it with `bind_finding_traffic(finding_id, traffic_refs)`, without being registered again. `list_findings` / `list_task_findings` / `node_detail` / `get_task_node_detail` return explicit `finding_id` and `finding_node_id`; the old `id` still means the exploration node.

On startup, old tool schemas only gain the optional properties, and the original default traffic tool bindings are extended to the report Agent, which also gets the late binding tool by default. Custom binding lists, prompts, descriptions and enabled states are kept. The guidance is added after the final tools are assembled: the reporter hands over existing evidence, and the report Agent checks, binds and writes. A platform conversation without a task context should hand over to the task's Agent through a structured hint instead of reporting directly. Existing evidence should be handed over before a task is judged complete; a missing capture never forces a wait. A failed `report_finding` does not trigger the report Agent.

## API

Base path: `/api/exploration/findings/{finding_id}/traffic`, with the standalone finding ID. Authentication is the usual one; `context_task` checks that the task may see it and that inherited evidence stays read-only.

| Method / relative path | Request / response |
| --- | --- |
| `GET` | ordered summary, evidence version, version used by the report |
| `POST` | `{"traffic_refs":[...]}` adds the whole batch |
| `PATCH /{binding_id}` | `{"version":1,"role":"proof","note":"note"}` |
| `DELETE /{binding_id}` | `{"version":1}` |
| `PUT /order` | `{"version":1,"binding_ids":["2","1"]}`, must be the full list |
| `GET /{binding_id}` | snapshot metadata and a bounded body preview |
| `GET /{binding_id}/body` | `side`, `offset`, `length`; `download=1` downloads the full original bytes |

A version/order conflict or a write during archiving returns `409`; writing to inherited evidence `403`; a binding that does not exist or belongs to another finding `404`; failures to read or verify traffic/attachments return an explicit error.

## Storage and migration

Startup migrates PostgreSQL idempotently: it adds `traffic_evidence_snapshots`, `finding_traffic_bindings` and `findings.evidence_version` / `report_evidence_version` (0 by default). Bindings are never guessed from old text.

A snapshot stores the original traffic ID, capture time, URL, method, status, request/response headers, body length and SHA-256. Bodies are stored by hash in `<data>/evidence/blobs/<first two digits>/<hash>.bin`, apart from `data/traffic`, which can be cleaned; several findings can share a snapshot/body. Snapshots have no endpoint to change their content, and a failed check makes reads and exports fail.

The full body is read under the write lock of the original traffic, including large body blobs and old directory records. Files are stored and verified first, then a single PostgreSQL transaction writes the exploration node, intent relations, finding, snapshots and bindings; the planner is only notified after the commit. A failure may leave unreferenced files but never partial records.

The PostgreSQL advisory lock `7337741004` coordinates evidence files and SQL references; a task row lock forbids changing evidence once archiving is queued. A restore holds the evidence lock from installing the bodies to committing the metadata. Deleting a finding cascades to its bindings.

The cleaner runs every hour and only removes content that is unreferenced and not in use, after at least 24 hours. Ordinary traffic cleaning never touches the evidence directory. Back up PostgreSQL and `data/evidence` together.

## Export and archive

Markdown has the ordered evidence list and its version; JSON has the metadata; CSV gains the count and the binding IDs. `md-zip` keeps the finding's Markdown and adds:

```text
evidence/<finding_id>/<binding_id>/
  manifest.json
  request.http
  response.http
  request.bin
  response.bin
```

The Markdown refers to the messages with relative links. Copying the attachments, checking hashes, compressing, syncing to disk and verifying the CRC of every ZIP entry all finish before the download is sent; anything missing or corrupted fails the whole download. Full attachments keep the original bytes.

Archive v3 collects snapshots and bodies from the finding's bindings, without depending on the original traffic or on domains. Hot data is only cleaned after the package is verified, and shared evidence is kept. A restore verifies and installs the bodies first and then restores metadata and bindings in a transaction, and can be retried. v1/v2 can still be restored, with the missing new fields set to 0.

## Tests and limits

Give each tested package its own new PostgreSQL database through `ARTEX_PG_DSN`, so leftover task/model fixtures do not start background runs. Run the full tests of the related packages and make sure none was skipped for lack of settings:

```sh
# Before each package, point ARTEX_PG_DSN at its own test database; a wrong setting must fail.
go test ./<package> -count=1
go test -race -p 1 ./evidence ./db ./agent ./server -run 'TestEvidence|TestFindingTraffic|TestFindingEvidence|TestReportFindingAtomicContract|TestTaskArchive'
```

For the frontend, run `npx tsc --noEmit`, Biome on the affected files and the static export with `NEXT_EXPORT=1`.

Evidence uses one global lock, so other evidence operations may wait during a large batch of bindings/exports or a slow attachment download. Without a recorded entry or a complete body, evidence cannot be made up. This feature does not change the capture switch and does not deal with certificate problems of HTTPS straight to an IP.
