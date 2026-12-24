# Changelog

Changes made in Echis. The format follows [Keep a Changelog](https://keepachangelog.com/en/1.1.0/).

Echis is derived from ARTEX, by Autumn-27 and contributors, starting from its state of 2026-10-01 (after version 0.3.14). ARTEX's own changelog up to that point, in Chinese, is kept in this repository's history: [CHANGELOG.md at 9ff7e6f](https://github.com/rayllanls/echis/blob/9ff7e6f/CHANGELOG.md).

## [Unreleased]

## [0.1.3] - 2026-12-24

### Fixed

- Any password works for the database in Docker. With characters such as `@` or `/`, Echis looked for the database at a wrong address, kept restarting and the page did not open. `./install.sh` and `./reset-password.sh` accept them too.
- An invalid database address no longer shows its password in the log.
- In Docker, the repositories that the code analysis clones now stay in a volume, and no longer in `data/` on the host. Analyses made before still list their alerts, but without the lines of code: run them again to see those.
- Code analysis and the agents can use Git when `data/` belongs to another user, such as in a copy of Echis on a Windows disk (`/mnt/c`). Git refused the repository with "detected dubious ownership".

## [0.1.2] - 2026-12-24

### Changed

- Everything is now named `echis`: the packages (`echis-<version>-linux-amd64.zip`), the program inside them and in the image, the variables (`ECHIS_*`) and what the interface keeps in the browser. Up to 0.1.1 they still had the name of ARTEX. Existing setups keep working: the old variables are accepted, and the session and preferences of the browser are carried over. If you start the program by its path, use `./echis` instead of `./artex`.

## [0.1.1] - 2026-12-24

### Changed

- The isolation of the commands is now optional and **off by default**, so that Echis starts on any machine without extra steps. Turn it on for production, large scale, client work, shared servers or targets you do not trust: see "Command isolation" in the README. If you come from 0.1.0, where it was always on, remove the `#` from `COMPOSE_FILE` in `.env` to keep it.
- With the isolation off, the container keeps all the protections of Docker. The exceptions that the isolation needs are now in `docker-compose.sandbox.yml`.
- The Dashboard shows whether the isolation is on, and `./install.sh` asks about it.

### Fixed

- The interactive shell tools and the notices of background commands reach the agents in English. They were in Chinese in the Norma SDK, of which the project now has its own copy in `third_party/`.
- `hydra_login` finds passwords of PostgreSQL on a port other than 5432. The Hydra of Debian ignored the port and answered that no password worked. The image now has Hydra 9.9, which also fixes flaws that a malicious target could use; with an older one installed, the tool explains the problem.

## [0.1.0] - 2026-12-24

First version of Echis.

### Added

- Interface in English (default) and Portuguese, with a language selector. Messages from the server, reports and notifications follow it too.
- Code analysis (SAST): Semgrep, Gitleaks, TruffleHog and Trivy on a Git repository or a folder, with triage of the alerts and reports in PDF, CSV and SARIF. Checking whether a secret still works is optional and off by default.
- Agents can read the code analysis alerts and tie each one to the finding that proves it.
- `wstg-checklist` skill: tracks which tests of the OWASP Web Security Testing Guide were done, were not done or do not apply.
- `nuclei_scan` and `ffuf_fuzz` tools: Nuclei and ffuf with the target checked against the scope of the task and limits of speed and time. The `web-fuzzing` skill brings three small wordlists from SecLists.
- Tasks run by Claude Code, Codex, OpenCode or another assistant through MCP, with the account it already has and no API key in Echis. The assistant uses the tools of the agents, with the same isolation, blocking rules, approvals and records. Settings and token in System → LLM.
- An assistant can correct a finding it recorded (`update_finding`): text, severity and evidence, in the list and in the graph.
- System → Wordlists: SecLists 2026.2 and rockyou with one click, with the size shown, integrity check and removal. The agents use them in `ffuf_fuzz` and in their commands.
- Optional tools, off until you turn them on in System → Tools: `hydra_login` (at most 5 passwords per account every 30 minutes), `john_crack` and `sqlmap_test` (only detects the injection).
- Local models without an API key: Ollama, LM Studio, vLLM and others on this machine or on the local network. The connection test warns when the Ollama model cannot call tools or was loaded with a small context.
- MCP server to look up tasks and findings (`adapters/mcp`), with instructions for Claude Code, Codex, OpenCode and Antigravity. The password can stay in a file, out of the settings of the assistant.
- Docker image of Echis, for x86-64 and ARM, with the tools of the agents, John the Ripper "jumbo" and the browser. The page only answers on the same machine unless `ECHIS_BIND` says otherwise.

### Changed

- Echis name and visual identity; the login user is now `ECHIS`.
- English is the source language of the code, prompts, tool descriptions, skills, scripts and documentation.
- Code analysis: each alert says if it is in the application, in tests and examples or in infrastructure and CI files, judged by the path, with a filter for it. The list shows the line of code. Agents see the application by default, with the number of alerts left out.
- When the allowlist blocks a call, the agent is told that nothing was sent, that this does not mean the target is safe, and how to test redirects and similar cases with an allowed address.
- An empty traffic search explains that it covers only the requests already made by the task.
- Tools that ask for a `finding_id` also accept the number of the finding in the graph.
- Dependencies updated: Go, interface and the `api-recon` skill, which now needs Node.js 22.12 or later. The image and the automated builds use Node.js 24. Dependabot proposes new versions.

### Security

- A task finds in the recorded traffic only its own requests and the ones of the tasks linked to it. Before, any task that tested the same host could read the requests of the others, with their passwords and tokens. Chats and the Reporter still see everything. Traffic recorded before this version has no task, so it only appears in the panel and in chats.
- Commands, scripts, file tools and local MCP servers of the agents run isolated from the machine with bubblewrap: they can write only in the folder of their task and cannot see the server's files. Without bubblewrap, commands are refused. See "Command isolation" in the README.
- In a task with an allowlist, commands, scanners and local MCP servers only reach what is in it, now at the network level: other addresses are unreachable and other names are not resolved. Needs `passt`. See "Network blocking" in the README.
- Two new blocking rules: guessing passwords in the terminal, and extracting data or running commands on the target with sqlmap.
- The recording proxy no longer lets a WebSocket request leave the tunnel it came in and reach another host.
- The file manager and the uploads no longer follow links left by a command in the folder of a task.
- The database password and the LLM keys given as environment variables are no longer visible to the commands of the agents.
- The blocking rules now apply to the planner and the main agent too, not only to workers and chat.
- Asset blocking rules are also checked against the targets written in commands.
- When a task has an allowlist, the URLs, addresses and ranges written in commands must be in it.
- A blocking rule that is broken or cannot be read now blocks the call instead of letting it through.
- Other sites open in the browser of a signed-in user, including a target on the same machine, can no longer read data from Echis, act through the session or choose the first password. Before, any page could.
- Signing in and changing the password accept 10 attempts per minute from each address. New passwords need at least 8 characters.
- Changing the password ends the other sessions. Before, they went on for up to 7 days.
- The first password can only be set once even when two people try at the same moment, and only from a page opened by IP address or local name.
- The page cannot be shown inside another site, and `/api/health` only tells the version to who is signed in.
- The Docker image has Gitleaks, Nuclei and ffuf built from the source of their latest releases with current libraries, because the ready-made files carry known flaws.
- `echis.apparmor`: lets Ubuntu 24.04 and later make the isolated area for Echis only, without turning off the protection of the whole system.
- Fixed versions of the Go libraries for HTTP and compression, in which known vulnerabilities affected the server.

### Fixed

- The browser MCP uses the Chromium already on the machine. Before, it needed Google Chrome and, inside the isolated area, was downloaded at each use.
- The packages of the `api-recon` skill came from a third-party mirror, which recent versions of npm refuse. They now come from the official registry.
- The targets given by an assistant when it creates a task are now the scope of the task. Before, the scanners refused them until the assistant registered them.
- With an LLM on the same machine, other services of that machine can be a target; only the address and port of the LLM are kept out.
- When the server crashes, the commands of the agents end with it instead of going on unrecorded.
- The error of a scanner now shows its cause instead of only the end of its help.
- The report of a task counts only the assets of that task, not of the whole database, uses the name of the task as title and leaves out the findings marked as false positive, ignored or duplicate.
- Live updates of the interface work on any address and port. Before, they always went to port 8787.
- In a task with an allowlist, the address in an `Origin` or `Referer` header no longer blocks the command: it is not where the request goes.
- An IP address is no longer registered as a root domain.
- The recording proxy passes on and records what a faulty server sent, such as one with a wrong `Content-Length`. Before, it answered 502 and lost the response.
- When a variable is part of the address in a command, the refusal of the allowlist says why and how to write it.
- In a task run by an assistant, the page no longer offers what only the Agents of Echis do.
- Findings show the name of the task, the tool execution list shows the arguments in one line, and the asset coverage map follows the dark theme.

### Removed

- The Chinese language.
- Packages for macOS and Windows: the commands of the agents need Linux. Use Docker or WSL2.
- Automatic update, turned off because it still pointed at ARTEX's releases.
