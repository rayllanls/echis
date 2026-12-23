---
name: web-fuzzing
description: Find hidden paths, files and parameters of a web application with ffuf_fuzz and choose the wordlist. Use it when the task needs content discovery, parameter discovery or a small check of common passwords.
---

# Web fuzzing

Use the `ffuf_fuzz` tool, not the command line: it checks the scope of the task and limits the speed.

## Before

1. The host has to be in the scope of the task.
2. Read what the application already gives: links, `robots.txt`, `sitemap.xml`, JavaScript files, API documentation.
3. Request one path that surely does not exist. If it answers 200, note its size and pass it in `filter_size`.

## Wordlists

| `wordlist` | Contents | Lines |
|---|---|---|
| `paths` | Common files and folders | 4,750 |
| `parameters` | Parameter names | 6,450 |
| `passwords` | Most used passwords | 1,000 |

They come from SecLists 2026.2 (MIT, see `wordlists/LICENSE`). For anything else, write a file in your working folder and pass its path. A short list made from the words of the target itself (product, routes, field names) usually finds more than a large generic one.

The user may have downloaded larger ones: `ls "$ECHIS_WORDLISTS"` shows them. Pass `rockyou`, or the path inside SecLists, such as `seclists/Discovery/Web-Content/raft-medium-directories.txt`. Look at the size first (`wc -l`): at 50 requests per second, 30 minutes are 90,000 lines.

If the list you need is not there, do not download it: say in the fact which one is missing and why, so that the user can download it in System → Wordlists.

## Examples

```json
{"url": "https://app.lab/FUZZ", "wordlist": "paths", "extensions": ".php,.bak"}
{"url": "https://app.lab/api/users?FUZZ=1", "wordlist": "parameters"}
{"url": "https://app.lab/login", "wordlist": "passwords", "method": "POST", "headers": ["Content-Type: application/json"], "body": "{\"user\":\"admin\",\"password\":\"FUZZ\"}", "rate": 5}
```

## Care

- Before trying passwords, check that the task allows it and whether the account is locked after failed attempts. Use a low `rate`.
- 429, 503 or slower answers mean the target is suffering: lower `rate` or stop.
- Never fuzz an address that deletes, sends or pays something.
- Open each result by hand before recording it. A 403 shows that the path exists, not that it is vulnerable.
- When the time runs out, part of the list was not tried. Say so in the fact instead of concluding that nothing exists.
