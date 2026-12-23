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
> Agent commands run inside the same environment as the server. A malicious target may be able to manipulate an agent into running code there. Until this is fixed (see SEG-10 in the [roadmap](ROADMAP.md)), use a disposable, isolated machine with no sensitive data or credentials.

## How it works

1. The **Planner** reads what is already known and proposes a direction (an *intent*).
2. A **Worker** runs that one intent with real tools and writes back facts, assets and findings.
3. The new information wakes the Planner, and the cycle repeats until the goal is proven or nothing is left to test.

You can talk to the **Main Agent** while the task runs. Two linked graphs hold the state: the asset graph shows what the target is, and the exploration graph shows what was tested and where each conclusion came from.

Also included: traffic recording as evidence, command interception rules with approval, retests, reports, MCP servers and skills.

**Task scope guides the agents but does not block the network.** To actually stop a tool from leaving the lab, use a firewall or a network with no route to the internet.

## Project status

Early stage. The interface is available in English (default) and Portuguese on the main screens; some pages are still being translated. The Go server has not yet been built or tested in this repository.

## Build from source

You need Git, Node.js, Go and PostgreSQL. These steps have not been verified yet.

```bash
git clone https://github.com/rayllanls/echis.git
cd echis
cd web && npm ci && npm run build:static && cd ..
cp -r web/out server/webui/dist
CGO_ENABLED=0 go build -tags embedui -o artex ./cmd/artex
cp config.example.json config.json   # set the database connection
./start.sh
```

Open <http://localhost:8787> and set the password right away: whoever opens it first chooses it. The username is `ARTEX`. Restrict access to port 8787 with a firewall.

Do not use `docker-compose.yml` or `install.sh` yet: they still pull the upstream image, not this code.

## Choose the model

The agents only work once an LLM is configured, in the **LLM** page or with `ANTHROPIC_API_KEY` or `OPENAI_API_KEY`. With a hosted provider, task data is sent to that provider.

## Layout

| Path | Contents |
| --- | --- |
| `agent/` | Planner, Workers, Main Agent and prompts |
| `server/` | API, authentication and task engine |
| `web/` | Interface |
| `intercept/`, `guard/` | Rules and approval before a tool runs |
| `skills/` | Skills available to the agents |
| `adapters/mcp/` | MCP server to read tasks and findings from coding assistants |

Internal names such as the `artex` binary and the `ARTEX_*` variables are kept for now. What is planned: [ROADMAP.md](ROADMAP.md) (in Portuguese).

## License and disclaimer

[AGPL-3.0](LICENSE). If you modify Echis and offer it over a network, you must offer the source code to its users. Provided "as is", without warranty. Whoever runs it is responsible for how it is used.

## Credits

Echis is derived from [ARTEX](https://github.com/Autumn-27/ARTEX), by Autumn-27 and contributors, with modifications from December 2026. It uses the [Norma](https://github.com/Autumn-27/norma) SDK, and its approval detail view follows the structure of [AegisHook](https://github.com/RuoJi6/AegisHook).
