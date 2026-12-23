<div align="center">

<img src="brand/echis-cobra.png" alt="Echis logo" width="260">

# Echis

AI agents that pentest your lab

[echis.app](https://echis.app) · English · [Português](README.pt-BR.md)

</div>

Echis coordinates LLM agents that plan, run and record security tests in an isolated lab. You set the target and the goal. Every step keeps its evidence, so you can review how each finding was reached.

> [!WARNING]
> For study, research and validation in a locally isolated environment only. Do not use it against websites, online services or production networks. See [License and disclaimer](#license-and-disclaimer).

> [!IMPORTANT]
> A malicious target may be able to manipulate an agent into running code. That code runs isolated from the machine and cannot read its files. Give each task an allowlist, so that it cannot reach the rest of the network either. See [Command isolation](#command-isolation) and [Network blocking](#network-blocking).

## How it works

1. The **Planner** reads what is already known and proposes a direction (an *intent*).
2. A **Worker** runs that one intent with real tools and writes back facts, assets and findings.
3. The new information wakes the Planner, and the cycle repeats until the goal is proven or nothing is left to test.

You can talk to the **Main Agent** while the task runs. Two linked graphs hold the state: the asset graph shows what the target is, and the exploration graph shows what was tested and where each conclusion came from.

Also included: traffic recording as evidence, command interception rules with approval, retests, reports, MCP servers and skills.

**Task scope guides the agents but does not block the network.** What blocks is the allowlist of the task: see [Network blocking](#network-blocking).

## Without an API key: Claude Code, Codex and other assistants

There are two ways to give Echis a model:

- **API key**: register an LLM in **System → LLM** and the agents of Echis run the task.
- **The account you already have**: Claude Code, Codex, OpenCode or Antigravity connects to Echis through MCP and runs the task itself.

For the second one, open **System → LLM → Claude Code / Codex**, create the token and copy the settings of your assistant. Then ask it, for example: "Use Echis to test my lab at http://10.0.0.5 and get access to the admin panel". You can also create the task in Echis, choose the assistant in **Who runs it**, and ask the assistant to open it by its number.

The assistant works with the same tools as the agents, so command isolation, blocking rules, approvals, the record of each step and the findings also apply. The targets given when it creates the task become the allowlist of the task. Keep in mind:

- Isolation and rules cover only the tools of Echis. The assistant still has its own terminal on your machine; it is told not to test with it, but only the permissions of the assistant can prevent that.
- What the tools return, including content of the target, goes to the provider of the assistant.
- The token gives access to the tasks run by assistants, with their commands and findings, but not to the panel. Treat it like a password.
- The MCP servers registered in Echis are not offered to the assistant, which has its own.

## Project status

Early stage. The interface is available in English (default) and Portuguese; messages from the server, reports and notifications follow the chosen language. It is built and tested on Kali Linux in WSL2; the Docker image has not been built yet.

## Build from source

You need Linux (on Windows, use WSL2) with Git, Node.js, Go, PostgreSQL, bubblewrap and passt.

```bash
git clone https://github.com/rayllanls/echis.git
cd echis
cd web && npm ci && npm run build:static && cd ..
cp -r web/out server/webui/dist
CGO_ENABLED=0 go build -tags embedui -o artex ./cmd/artex
cp config.example.json config.json   # set the database connection
./start.sh
```

Open <http://localhost:8787> and set the password right away: whoever opens it first chooses it. The username is `ECHIS`. Restrict access to port 8787 with a firewall.

Do not use `docker-compose.yml` or `install.sh` yet: they still pull the upstream image, not this code.

## Command isolation

Each command, script, file tool and local MCP server used by an agent runs in an area made with [bubblewrap](https://github.com/containers/bubblewrap):

- It can write only in the folder of its task or chat, and in a `/tmp` of its own.
- It can read the system's programs, the skills and the files attached to the task. The configuration, the login key, your home folder and the other tasks do not exist there.
- It has no root. `apt` and `sudo` do not work, and nmap uses the scans that need no root (`-sT`). `pip`, `npm` and `go install` install in the folder of the task.
- Without an allowlist in the task, the network is shared: services that listen on this machine are reachable too, so protect them with a password.

If the area cannot be made, commands are refused and the server log says why. Two variables change this:

| Variable | Effect |
| --- | --- |
| `ECHIS_SANDBOX_READ` | More folders the commands may read, separated by `:`, such as tools installed in your home |
| `ECHIS_SANDBOX=off` | Turns the isolation off. Use it only on a disposable machine with no sensitive data |

## Network blocking

In a task with an allowlist, the commands, the scanners and the local MCP servers only reach what is in it, even when the target is put together while the command runs:

- Other addresses are unreachable, including this machine and the local network. If `localhost` or `127.0.0.1` is a target, its ports open, except the one of Echis. A URL rule opens only its port.
- Only names in the allowlist are resolved, and the way to their addresses opens at that moment. The other names never leave the machine.
- The proxy that records the traffic checks the target too.
- Rules changed during the task apply within seconds. IP and CIDR blocking rules win over the allowlist.
- Downloads from other sites, such as `pip install`, also fail. Add the site to the allowlist if the task needs it.

Limits: the network sees addresses, not pages. The path of a URL rule is only checked in the text of the commands, and other sites hosted at an allowed address can be reached. A task without an allowlist is not limited, and blocking rules alone do not close the network. Reading pages with WebFetch is outside this, because the agents use it for documentation.

It needs [passt](https://passt.top) (which brings `pasta`), `iproute2` and `/dev/net/tun`. Without them, the commands of tasks with an allowlist are refused. `ECHIS_NETWORK_BLOCK=off` turns the blocking off and leaves only the check of the text.

## Scanners

The agents use Nuclei and ffuf when they are installed (`nuclei` and `ffuf` in the PATH, and the [templates](https://github.com/projectdiscovery/nuclei-templates) in `/opt/nuclei-templates` or in the folder given by `ECHIS_NUCLEI_TEMPLATES`). The versions tested are in the [Dockerfile](Dockerfile). These two tools refuse a target that is not in the scope of the task; a command typed by the agent in the terminal is only checked against the blocking rules.

## Choose the model

The agents only work once an LLM is configured, in the **LLM** page or with `ANTHROPIC_API_KEY` or `OPENAI_API_KEY`. With a hosted provider, task data is sent to that provider.

## Layout

| Path | Contents |
| --- | --- |
| `agent/` | Planner, Workers, Main Agent and prompts |
| `server/` | API, authentication and task engine |
| `web/` | Interface |
| `intercept/`, `guard/` | Rules and approval before a tool runs |
| `sandbox/` | Isolation of the commands of the agents |
| `skills/` | Skills available to the agents |
| `adapters/mcp/` | Separate MCP server, only to look up and control tasks; to run them, use the one built into Echis |

Internal names such as the `artex` binary and the `ARTEX_*` variables are kept for now. What is planned: [ROADMAP.md](ROADMAP.md) (in Portuguese).

## License and disclaimer

[AGPL-3.0](LICENSE). If you modify Echis and offer it over a network, you must offer the source code to its users. Provided "as is", without warranty. Whoever runs it is responsible for how it is used.

## Credits

Echis is derived from [ARTEX](https://github.com/Autumn-27/ARTEX), by Autumn-27 and contributors, with modifications from December 2026. It uses the [Norma](https://github.com/Autumn-27/norma) SDK, and its approval detail view follows the structure of [AegisHook](https://github.com/RuoJi6/AegisHook).
