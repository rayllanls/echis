# Echis MCP server

> To have the assistant run the test itself, without an API key, use the MCP server built into Echis: System → LLM → Claude Code / Codex. It needs none of the steps below.

Lets a coding assistant read tasks and findings from Echis. Creating, pausing and resuming tasks stays off until you allow it.

| Tool | What it does |
| --- | --- |
| `list_tasks`, `get_task` | Tasks and their status |
| `list_findings`, `get_finding` | Findings, by task and severity; one finding with its whole evidence |
| `create_task`, `control_task` | Only with `ECHIS_ALLOW_WRITES=true` |

## Prepare

You need Node.js 22 or later and the Echis server running, with the password already set.

```sh
cd adapters/mcp
npm ci
```

Save the password in a file that only you can read. This way it does not stay in the settings of the assistant:

```sh
mkdir -p ~/.config/echis
(umask 077; read -rsp "Echis password: " p; printf '%s' "$p" > ~/.config/echis/password)
```

| Variable | Use |
| --- | --- |
| `ECHIS_URL` | Address of the server. Default `http://127.0.0.1:8787`. Outside localhost, only `https`. |
| `ECHIS_PASSWORD_FILE` | Full path of the file with the password (`~` is not expanded). |
| `ECHIS_PASSWORD` or `ECHIS_TOKEN` | Alternatives to the file. |
| `ECHIS_ALLOW_WRITES` | `true` allows creating and controlling tasks. |

## Connect

Replace `/path` with the full path of this repository and `/home/you` with your home folder.

Claude Code:

```sh
claude mcp add echis -e ECHIS_PASSWORD_FILE=/home/you/.config/echis/password -- node /path/adapters/mcp/src/index.js
```

Codex:

```sh
codex mcp add echis --env ECHIS_PASSWORD_FILE=/home/you/.config/echis/password -- node /path/adapters/mcp/src/index.js
```

Antigravity (the command writes `~/.gemini/config/mcp_config.json`, which the editor reads too):

```sh
agy mcp add --env ECHIS_PASSWORD_FILE=/home/you/.config/echis/password echis -- node /path/adapters/mcp/src/index.js
```

OpenCode 1.x, in `opencode.json`:

```json
{
  "$schema": "https://opencode.ai/config.json",
  "mcp": {
    "echis": {
      "type": "local",
      "command": ["node", "/path/adapters/mcp/src/index.js"],
      "environment": { "ECHIS_PASSWORD_FILE": "/home/you/.config/echis/password" }
    }
  }
}
```

### Assistant on Windows, Echis in WSL2

Start the MCP server inside WSL2, where the repository and the password file are. In Claude Code:

```sh
claude mcp add echis -- wsl.exe -d kali-linux env ECHIS_PASSWORD_FILE=/home/you/.config/echis/password node /path/adapters/mcp/src/index.js
```

In the other assistants use the same command: `wsl.exe`, with the rest as arguments.

## Check

`claude mcp list` and `opencode mcp list` show the status. In Codex and Antigravity, use `/mcp` inside a session: `agy mcp list` says `enabled` even when Echis refuses the token.

Checked on 2026-12-23 against a real Echis server: Claude Code 2.1.357 (Linux and Windows with WSL2), Codex 0.180.0 and OpenCode 1.19.6 connected. Antigravity CLI 1.6.3 connected to the MCP server built into Echis (`/mcp`) and listed the tasks; with this adapter only its settings were checked.

## Care

Findings contain text that came from the tested target, which may try to give orders to the assistant. Keep writing off when you only want to read.

## Test

```sh
npm test
ECHIS_LIVE_TEST=1 ECHIS_PASSWORD_FILE=/home/you/.config/echis/password npm test   # also reads your server
```
