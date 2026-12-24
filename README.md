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
> A malicious target may be able to manipulate an agent into running code. By default, only the Docker container separates that code from your machine, which is enough for a disposable lab. **For production, large scale, client work, shared servers or targets you do not trust, turn on the [command isolation](#command-isolation)** and give each task an allowlist.

## How it works

1. The **Planner** reads what is already known and proposes a direction (an *intent*).
2. A **Worker** runs that one intent with real tools and writes back facts, assets and findings.
3. The new information wakes the Planner, and the cycle repeats until the goal is proven or nothing is left to test.

You can talk to the **Main Agent** while the task runs. Two linked graphs hold the state: the asset graph shows what the target is, and the exploration graph shows what was tested and where each conclusion came from.

Also included: traffic recording as evidence, command interception rules with approval, retests, reports, MCP servers and skills.

**Task scope guides the agents but does not block the network.** What blocks is the allowlist of the task: see [Network blocking](#network-blocking).

## Screenshots

A run against a local OWASP Juice Shop. More in [screenshots/](screenshots/).

<table>
<tr>
<td width="50%"><a href="screenshots/graph.webp"><img src="screenshots/graph.webp" alt="Exploration graph: directions tested, findings and goals"></a><br>Exploration graph: directions tested, findings and goals</td>
<td width="50%"><a href="screenshots/findings.webp"><img src="screenshots/findings.webp" alt="Findings with severity, status and retest"></a><br>Findings with severity, status and retest</td>
</tr>
<tr>
<td width="50%"><a href="screenshots/code.webp"><img src="screenshots/code.webp" alt="Code analysis (SAST)"></a><br>Code analysis (SAST)</td>
<td width="50%"><a href="screenshots/report.webp"><img src="screenshots/report.webp" alt="Task report"></a><br>Task report</td>
</tr>
</table>

## Without an API key: Claude Code, Codex and other assistants

There are two ways to give Echis a model:

- **API key**: register an LLM in **System → LLM** and the agents of Echis run the task.
- **The account you already have**: Claude Code, Codex or OpenCode connects to Echis through MCP and runs the task itself.

For the second one, open **System → LLM → Claude Code / Codex**, create the token and copy the settings of your assistant. Then ask it, for example: "Use Echis to test my lab at http://10.0.0.5 and get access to the admin panel". You can also create the task in Echis, choose the assistant in **Who runs it**, and ask the assistant to open it by its number.

The assistant works with the same tools as the agents, so command isolation, blocking rules, approvals, the record of each step and the findings also apply. The targets given when it creates the task become the allowlist of the task. Keep in mind:

- Isolation and rules cover only the tools of Echis. The assistant still has its own terminal on your machine; it is told not to test with it, but only the permissions of the assistant can prevent that.
- What the tools return, including content of the target, goes to the provider of the assistant.
- The token gives access to the tasks run by assistants, with their commands and findings, but not to the panel. Treat it like a password.
- The MCP servers registered in Echis are not offered to the assistant, which has its own.
- The model decides whether it accepts a security test. Antigravity connects and reads the tasks, but in our checks Gemini refused to run a test, even against a local lab.

## Project status

Early stage. The interface is available in English (default) and Portuguese; messages from the server, reports and notifications follow the chosen language. It is built and tested on Kali Linux in WSL2, directly and with Docker, and the image is also tested on Ubuntu 24.04, on x86-64 and ARM machines. Docker Desktop has not been tested yet.

## Install with Docker

You need Docker with Compose. The image has the scanners and the browser that the agents use and takes about 3 GB.

```bash
git clone https://github.com/rayllanls/echis.git
cd echis
cp .env.example .env      # change POSTGRES_PASSWORD
docker compose up -d
```

If there is no published image, Compose builds it from this folder, which takes a few minutes. Open <http://localhost:8787> and set the password right away: whoever opens it first chooses it. The username is `ECHIS`.

- The page only answers on this machine. To use it from others, see [Open it to the network](#open-it-to-the-network).
- On Windows, clone it inside WSL (such as `~/echis`) and not in `/mnt/c`, where reading files is much slower.
- Inside the container, `localhost` is the container itself. To test something that runs on the host, use `host.docker.internal`, and the service must listen beyond localhost.
- The files of the tasks are in `data/`; the database, the login key and the repositories cloned by the code analysis are in Docker volumes. `docker compose down -v` deletes the volumes.
- The commands of the agents share the container with Echis. For anything beyond a disposable lab, turn on the [command isolation](#command-isolation).
- To update: `git pull`, `docker compose pull` and `docker compose up -d`.

### Open it to the network

By default, only this machine opens the page. To use Echis from other computers:

1. Open <http://localhost:8787> and set the password first: whoever opens the page first chooses it.
2. In `.env`, set `ECHIS_BIND` to the address of this machine on your network, such as `ECHIS_BIND=192.168.0.10`, or to `0.0.0.0` for all of its networks.
3. Run `docker compose up -d` again.
4. On the other computer, open `http://192.168.0.10:8787`, with the address of your machine.

To close it again, go back to `ECHIS_BIND=127.0.0.1` and repeat step 3.

- Do this only on a network you trust, never on the internet: the page uses HTTP, so the password travels without encryption.
- Ports opened by Docker are not blocked by `ufw`. Prefer the address of one network to `0.0.0.0`.
- With Docker inside WSL2, Windows also has to forward the port to WSL2.
- Safer, if you have SSH access: leave `.env` as it is, run `ssh -L 8787:localhost:8787 user@192.168.0.10` on the other computer and open <http://localhost:8787> there.

## Build from source

You need Linux (on Windows, use WSL2) with Git, Node.js, Go, PostgreSQL, bubblewrap and passt.

```bash
git clone https://github.com/rayllanls/echis.git
cd echis
cd web && npm ci && npm run build:static && cd ..
mkdir -p server/webui && cp -r web/out server/webui/dist
CGO_ENABLED=0 go build -tags embedui -o echis ./cmd/echis
cp config.example.json config.json   # set the database connection
./start.sh
```

Open <http://localhost:8787> and set the password right away: whoever opens it first chooses it. The username is `ECHIS`. Here the page is open to your network by default; to keep it on this machine, start with `./start.sh -addr 127.0.0.1:8787`.

## Command isolation

It is **off by default**, so that Echis starts on any machine without extra steps. Choose by the use:

| Use | Isolation |
| --- | --- |
| Study, a lab, a disposable machine | Off is enough |
| Production, large scale or many tasks at the same time | **On** |
| Client work, or data of more than one client | **On** |
| Server shared with other people or services | **On** |
| Target you do not trust | **On** |

With it off, a command can read and change the files of Echis and of the other tasks, including the key of the logins, and the allowlist of a task is only checked in the text of the command: a script that puts the address together while it runs can leave the scope. The blocking rules, the approvals and the record of the commands work in both cases. **System status**, in the Dashboard, shows whether it is on.

### Turn it on

With Docker, remove the `#` from this line of `.env` and run `docker compose up -d`:

```bash
COMPOSE_FILE=docker-compose.yml:docker-compose.sandbox.yml
```

Without Docker, start Echis with `ECHIS_SANDBOX=on ./start.sh`. `./install.sh` asks and does it for you.

In Docker, the isolation needs permissions that Docker removes by default, so `docker-compose.sandbox.yml` turns off three protections of the container (seccomp, AppArmor and the hidden system paths). The commands stay inside the isolated area, but Echis itself has a less protected container.

### Ubuntu

Only for the isolation: Ubuntu 24.04 and later forbid ordinary programs from making the isolated area. Before turning it on, install the profile that allows this for Echis only:

```bash
sudo install -m 644 echis.apparmor /etc/apparmor.d/echis
sudo apparmor_parser -r /etc/apparmor.d/echis
```

With Docker, also set `ECHIS_APPARMOR=echis` in `.env`. Without Docker, start Echis with `ECHIS_SANDBOX=on aa-exec -p echis -- ./start.sh`.

### What changes

Each command, script, file tool and local MCP server used by an agent runs in an area made with [bubblewrap](https://github.com/containers/bubblewrap):

- It can write only in the folder of its task or chat, and in a `/tmp` of its own.
- It can read the system's programs, the skills and the files attached to the task. The configuration, the login key, your home folder and the other tasks do not exist there.
- It has no root. `apt` and `sudo` do not work, and nmap uses the scans that need no root (`-sT`). `pip`, `npm` and `go install` install in the folder of the task.
- Without an allowlist in the task, the network is shared: services that listen on this machine are reachable too, so protect them with a password.

If the area cannot be made, commands are refused and the server log says why. Two variables control this:

| Variable | Effect |
| --- | --- |
| `ECHIS_SANDBOX_READ` | More folders the commands may read, separated by `:`, such as tools installed in your home |
| `ECHIS_SANDBOX=on` | Turns the isolation on. In Docker, use `docker-compose.sandbox.yml`, which already sets it |

## Network blocking

It works with the [command isolation](#command-isolation) on. In a task with an allowlist, the commands, the scanners and the local MCP servers only reach what is in it, even when the target is put together while the command runs:

- Other addresses are unreachable, including this machine and the local network. If `localhost` or `127.0.0.1` is a target, its ports open, except the one of Echis. A URL rule opens only its port.
- Only names in the allowlist are resolved, and the way to their addresses opens at that moment. The other names never leave the machine.
- The proxy that records the traffic checks the target too.
- Rules changed during the task apply within seconds. IP and CIDR blocking rules win over the allowlist.
- Downloads from other sites, such as `pip install`, also fail. Add the site to the allowlist if the task needs it.

Limits: the network sees addresses, not pages. The path of a URL rule is only checked in the text of the commands, and other sites hosted at an allowed address can be reached. A task without an allowlist is not limited, and blocking rules alone do not close the network. Reading pages with WebFetch is outside this, because the agents use it for documentation.

It needs [passt](https://passt.top) (which brings `pasta`), `iproute2` and `/dev/net/tun`. Without them, the commands of tasks with an allowlist are refused. `ECHIS_NETWORK_BLOCK=off` turns the blocking off and leaves only the check of the text.

## Scanners

The agents use Nuclei and ffuf when they are installed (`nuclei` and `ffuf` in the PATH, and the [templates](https://github.com/projectdiscovery/nuclei-templates) in `/opt/nuclei-templates` or in the folder given by `ECHIS_NUCLEI_TEMPLATES`). The versions tested are in the [Dockerfile](Dockerfile). These two tools refuse a target that is not in the scope of the task; a command typed by the agent in the terminal is only checked against the blocking rules.

Three more tools start turned off, because misusing them does more harm. Turn on the ones you need in **System → Tools**; tasks opened from then on have them. They need the program installed (`hydra`, `john`, `sqlmap`):

| Tool | What it does | Limits |
| --- | --- | --- |
| `hydra_login` | Tries passwords on SSH, FTP, RDP, databases and others | Host in the scope. 5 passwords per account every 30 minutes, or 1,000 if the agent states that the account does not lock |
| `john_crack` | Finds the password of hashes, on this machine | Up to 2 hours |
| `sqlmap_test` | Checks a request for SQL injection | URL in the scope, `level` up to 3, `risk` up to 2, 10 requests per second. It does not read data or run commands on the target |

Two blocking rules, which you can change in **System → Blocking rules**, keep the agents from doing the same in the terminal without these limits.

Larger wordlists (SecLists and rockyou) are downloaded in **System → Wordlists** and stay in `data/wordlists`.

## Choose the model

The agents only work once an LLM is configured, in the **LLM** page or with `ANTHROPIC_API_KEY` or `OPENAI_API_KEY`. With a hosted provider, task data is sent to that provider.

### Local model with Ollama

A model on your machine or local network needs no API key, and the task data stays there. Echis does not install Ollama: install it from [ollama.com](https://ollama.com/download), then:

```bash
OLLAMA_CONTEXT_LENGTH=64000 ollama serve
ollama pull <model>   # choose one marked "tools" in the Ollama library
```

In **System → LLM**, create a config, click **Use Ollama**, load the list of models, test the connection and activate it. The test tells you if the model cannot call tools or if the context is too small: Ollama cuts what does not fit without an error, and the agents need at least 32,000 tokens. Small models follow the instructions of the agents poorly, so expect weaker results than with a large hosted model.

If Echis runs in Docker and Ollama on the host, the address is `http://host.docker.internal:11434/v1`, and Ollama must listen beyond localhost (`OLLAMA_HOST=0.0.0.0`; keep the port closed to the rest of the network, since Ollama has no password). LM Studio, llama.cpp and vLLM work the same way through their OpenAI-format address.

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

What is planned: [ROADMAP.md](ROADMAP.md) (in Portuguese).

## License and disclaimer

[AGPL-3.0](LICENSE). If you modify Echis and offer it over a network, you must offer the source code to its users. Provided "as is", without warranty. Whoever runs it is responsible for how it is used.

## Credits

Echis is derived from ARTEX, by [Autumn-27](https://github.com/Autumn-27) and contributors, with modifications from December 2026. It uses the [Norma](https://github.com/Autumn-27/norma) SDK, and its approval detail view follows the structure of [AegisHook](https://github.com/RuoJi6/AegisHook).
