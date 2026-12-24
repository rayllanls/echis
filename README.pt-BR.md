<div align="center">

<img src="brand/echis-cobra.png" alt="Logo do Echis" width="260">

# Echis

Agentes de IA que fazem o pentest do seu laboratório

[echis.app](https://echis.app/pt-br/) · [English](README.md) · Português

</div>

O Echis coordena agentes de LLM que planejam, executam e registram testes de segurança em um laboratório isolado. Você define o alvo e o objetivo. Cada passo guarda a própria evidência, para você revisar como se chegou a cada finding.

> [!WARNING]
> Só para estudo, pesquisa e validação em ambiente local isolado. Não use contra sites, serviços online ou redes de produção. Veja [Licença e isenção](#licença-e-isenção).

> [!IMPORTANT]
> Um alvo malicioso pode conseguir manipular um agente para executar código. Por padrão, só o container do Docker separa esse código da sua máquina, o que basta para um laboratório descartável. **Para produção, grande escala, trabalho de cliente, servidores compartilhados ou alvos em que você não confia, ligue o [isolamento dos comandos](#isolamento-dos-comandos)** e dê a cada tarefa uma lista permitida (allowlist).

## Como funciona

1. O **Planner** lê o que já se sabe e propõe uma direção (um *intent*).
2. Um **Worker** executa só aquele intent, com ferramentas reais, e registra fatos, ativos e findings.
3. A informação nova acorda o Planner, e o ciclo se repete até o objetivo ser provado ou não haver mais o que testar.

Você pode conversar com o **Main Agent** durante a tarefa. Dois grafos ligados guardam o estado: o de ativos mostra o que o alvo é, e o de exploração mostra o que foi testado e de onde veio cada conclusão.

Também inclui: gravação de tráfego como evidência, regras de interceptação de comandos com aprovação, retest, relatórios, servidores MCP e skills.

**O escopo da tarefa orienta os agentes, mas não bloqueia a rede.** Quem bloqueia é a allowlist da tarefa: veja [Bloqueio de rede](#bloqueio-de-rede).

## Telas

Uma execução contra um OWASP Juice Shop local. Mais em [screenshots/pt-br/](screenshots/pt-br/).

<table>
<tr>
<td width="50%"><a href="screenshots/pt-br/graph.webp"><img src="screenshots/pt-br/graph.webp" alt="Grafo de exploração: caminhos testados, findings e objetivos"></a><br>Grafo de exploração: caminhos testados, findings e objetivos</td>
<td width="50%"><a href="screenshots/pt-br/findings.webp"><img src="screenshots/pt-br/findings.webp" alt="Findings com severidade, status e retest"></a><br>Findings com severidade, status e retest</td>
</tr>
<tr>
<td width="50%"><a href="screenshots/pt-br/code.webp"><img src="screenshots/pt-br/code.webp" alt="Análise de código (SAST)"></a><br>Análise de código (SAST)</td>
<td width="50%"><a href="screenshots/pt-br/report.webp"><img src="screenshots/pt-br/report.webp" alt="Relatório da tarefa"></a><br>Relatório da tarefa</td>
</tr>
</table>

## Sem API key: Claude Code, Codex e outros assistentes

Há duas formas de dar um modelo ao Echis:

- **API key**: cadastre uma LLM em **Sistema → LLM** e os agentes do Echis executam a tarefa.
- **A conta que você já tem**: o Claude Code, o Codex ou o OpenCode conecta no Echis pelo MCP e executa a tarefa ele mesmo.

Para a segunda, abra **Sistema → LLM → Claude Code / Codex**, crie o token e copie a configuração do seu assistente. Depois peça, por exemplo: "Use o Echis para testar meu lab em http://10.0.0.5 e conseguir acesso ao painel admin". Você também pode criar a tarefa no Echis, escolher o assistente em **Quem executa** e pedir para ele abrir a tarefa pelo número.

O assistente usa as mesmas ferramentas dos agentes, então o isolamento dos comandos, as regras de bloqueio, as aprovações, o registro de cada passo e os findings também valem. Os alvos informados quando ele cria a tarefa viram a lista permitida dela. Atenção:

- O isolamento e as regras cobrem só as ferramentas do Echis. O assistente continua tendo o próprio terminal na sua máquina; ele é orientado a não testar por lá, mas só as permissões do assistente podem impedir.
- O que as ferramentas devolvem, inclusive conteúdo do alvo, vai para o provedor do assistente.
- O token dá acesso às tarefas feitas por assistentes, com os comandos e findings delas, mas não ao painel. Trate como uma senha.
- Os servidores MCP cadastrados no Echis não são oferecidos ao assistente, que tem os dele.
- Quem decide se aceita um teste de segurança é o modelo. O Antigravity conecta e lê as tarefas, mas nas nossas conferências o Gemini se recusou a executar um teste, mesmo contra um laboratório local.

## Estado do projeto

Em fase inicial. A interface está em inglês (padrão) e português; as mensagens do servidor, os relatórios e as notificações seguem o idioma escolhido. O projeto é compilado e testado no Kali Linux, no WSL2, direto e com Docker, e a imagem também é testada no Ubuntu 24.04, em máquinas x86-64 e ARM. O Docker Desktop ainda não foi testado.

## Instalar com Docker

Você precisa do Docker com o Compose. A imagem traz os scanners e o navegador que os agentes usam e ocupa cerca de 3 GB.

```bash
git clone https://github.com/rayllanls/echis.git
cd echis
cp .env.example .env      # troque POSTGRES_PASSWORD
docker compose up -d
```

Se não houver imagem publicada, o Compose gera uma a partir desta pasta, o que leva alguns minutos. Abra <http://localhost:8787> e defina logo a senha: quem abre primeiro é quem a escolhe. O usuário é `ECHIS`.

- A página só responde nesta máquina. Para usar de outras, veja [Abrir para a rede](#abrir-para-a-rede).
- No Windows, clone dentro do WSL (como em `~/echis`), e não em `/mnt/c`, onde a leitura dos arquivos é bem mais lenta.
- Dentro do container, `localhost` é o próprio container. Para testar algo que roda no host, use `host.docker.internal`; o serviço precisa escutar além do localhost.
- Os arquivos das tarefas ficam em `data/`; o banco, a chave dos logins e os repositórios clonados pela análise de código ficam em volumes do Docker. `docker compose down -v` apaga os volumes.
- Os comandos dos agentes dividem o container com o Echis. Para qualquer uso além de um laboratório descartável, ligue o [isolamento dos comandos](#isolamento-dos-comandos).
- Para atualizar: `git pull`, `docker compose pull` e `docker compose up -d`.

### Abrir para a rede

Por padrão, só esta máquina abre a página. Para usar o Echis de outros computadores:

1. Abra <http://localhost:8787> e defina a senha antes: quem abre a página primeiro é quem a escolhe.
2. No `.env`, coloque em `ECHIS_BIND` o endereço desta máquina na sua rede, como `ECHIS_BIND=192.168.0.10`, ou `0.0.0.0` para todas as redes dela.
3. Rode `docker compose up -d` de novo.
4. No outro computador, abra `http://192.168.0.10:8787`, com o endereço da sua máquina.

Para fechar de novo, volte para `ECHIS_BIND=127.0.0.1` e repita o passo 3.

- Faça isso só em uma rede em que você confia, nunca na internet: a página usa HTTP, então a senha trafega sem criptografia.
- As portas abertas pelo Docker não são bloqueadas pelo `ufw`. Prefira o endereço de uma rede a `0.0.0.0`.
- Com o Docker dentro do WSL2, o Windows também precisa encaminhar a porta para o WSL2.
- Mais seguro, se você tem acesso por SSH: deixe o `.env` como está, rode `ssh -L 8787:localhost:8787 usuario@192.168.0.10` no outro computador e abra <http://localhost:8787> nele.

## Compilar a partir do código

Você precisa de Linux (no Windows, use o WSL2) com Git, Node.js, Go, PostgreSQL, bubblewrap e passt.

```bash
git clone https://github.com/rayllanls/echis.git
cd echis
cd web && npm ci && npm run build:static && cd ..
mkdir -p server/webui && cp -r web/out server/webui/dist
CGO_ENABLED=0 go build -tags embedui -o echis ./cmd/echis
cp config.example.json config.json   # preencha a conexão do banco
./start.sh
```

Abra <http://localhost:8787> e defina logo a senha: quem abre primeiro é quem a escolhe. O usuário é `ECHIS`. Aqui a página fica aberta para a sua rede por padrão; para deixar só nesta máquina, inicie com `./start.sh -addr 127.0.0.1:8787`.

## Isolamento dos comandos

Vem **desligado por padrão**, para o Echis iniciar em qualquer máquina sem passos extras. Escolha pelo uso:

| Uso | Isolamento |
| --- | --- |
| Estudo, laboratório, máquina descartável | Desligado basta |
| Produção, grande escala ou muitas tarefas ao mesmo tempo | **Ligado** |
| Trabalho de cliente, ou dados de mais de um cliente | **Ligado** |
| Servidor compartilhado com outras pessoas ou serviços | **Ligado** |
| Alvo em que você não confia | **Ligado** |

Com ele desligado, um comando pode ler e alterar os arquivos do Echis e das outras tarefas, inclusive a chave dos logins, e a allowlist da tarefa só é conferida no texto do comando: um script que monta o endereço durante a execução pode sair do escopo. As regras de bloqueio, as aprovações e o registro dos comandos funcionam nos dois casos. O **Status do sistema**, no Dashboard, mostra se ele está ligado.

### Ligar

Com Docker, tire o `#` desta linha do `.env` e rode `docker compose up -d`:

```bash
COMPOSE_FILE=docker-compose.yml:docker-compose.sandbox.yml
```

Sem Docker, inicie o Echis com `ECHIS_SANDBOX=on ./start.sh`. O `./install.sh` pergunta e faz isso por você.

No Docker, o isolamento precisa de permissões que o Docker retira por padrão, então o `docker-compose.sandbox.yml` desliga três proteções do container (seccomp, AppArmor e os caminhos ocultos do sistema). Os comandos ficam dentro da área isolada, mas o próprio Echis fica em um container menos protegido.

### Ubuntu

Só para o isolamento: o Ubuntu 24.04 e os posteriores proíbem programas comuns de criar a área isolada. Antes de ligá-lo, instale o perfil que libera isso só para o Echis:

```bash
sudo install -m 644 echis.apparmor /etc/apparmor.d/echis
sudo apparmor_parser -r /etc/apparmor.d/echis
```

Com Docker, coloque também `ECHIS_APPARMOR=echis` no `.env`. Sem Docker, inicie o Echis com `ECHIS_SANDBOX=on aa-exec -p echis -- ./start.sh`.

### O que muda

Cada comando, script, ferramenta de arquivo e servidor MCP local usado por um agente roda em uma área criada com o [bubblewrap](https://github.com/containers/bubblewrap):

- Só escreve na pasta da própria tarefa ou conversa, e em um `/tmp` só dela.
- Lê os programas do sistema, as skills e os arquivos anexados à tarefa. A configuração, a chave de login, a sua pasta pessoal e as outras tarefas não existem ali.
- Não tem root. `apt` e `sudo` não funcionam, e o nmap usa as varreduras que não precisam de root (`-sT`). `pip`, `npm` e `go install` instalam na pasta da tarefa.
- Sem allowlist na tarefa, a rede é compartilhada: os serviços abertos nesta máquina também ficam ao alcance dos agentes; proteja-os com senha.

Se a área não puder ser criada, os comandos são recusados e o log do servidor diz o motivo. Duas variáveis controlam isso:

| Variável | Efeito |
| --- | --- |
| `ECHIS_SANDBOX_READ` | Mais pastas que os comandos podem ler, separadas por `:`, como ferramentas instaladas na sua pasta pessoal |
| `ECHIS_SANDBOX=on` | Liga o isolamento. No Docker, use o `docker-compose.sandbox.yml`, que já a define |

## Bloqueio de rede

Funciona com o [isolamento dos comandos](#isolamento-dos-comandos) ligado. Em uma tarefa com allowlist, os comandos, os scanners e os servidores MCP locais só alcançam o que está nela, mesmo quando o alvo é montado durante a execução:

- Os outros endereços ficam inalcançáveis, inclusive esta máquina e a rede local. Se `localhost` ou `127.0.0.1` for um alvo, as portas dele abrem, menos a do Echis. Uma regra de URL abre só a porta dela.
- Só os nomes da allowlist são resolvidos, e o caminho até os endereços deles abre nessa hora. Os outros nomes nem saem da máquina.
- O proxy que grava o tráfego também confere o alvo.
- Regras alteradas durante a tarefa valem em segundos. Regras de bloqueio de IP e CIDR vencem a allowlist.
- Downloads de outros sites, como `pip install`, também falham. Coloque o site na allowlist se a tarefa precisar dele.

Limites: a rede enxerga endereços, não páginas. O caminho de uma regra de URL só é conferido no texto dos comandos, e outros sites hospedados em um endereço permitido podem ser alcançados. Tarefa sem allowlist não é limitada, e regras de bloqueio sozinhas não fecham a rede. A leitura de páginas pelo WebFetch fica fora disso, porque os agentes a usam para documentação.

Precisa do [passt](https://passt.top) (que traz o `pasta`), do `iproute2` e de `/dev/net/tun`. Sem eles, os comandos das tarefas com allowlist são recusados. `ECHIS_NETWORK_BLOCK=off` desliga o bloqueio e deixa só a conferência do texto.

## Scanners

Os agentes usam o Nuclei e o ffuf quando estão instalados (`nuclei` e `ffuf` no PATH, e os [templates](https://github.com/projectdiscovery/nuclei-templates) em `/opt/nuclei-templates` ou na pasta indicada por `ECHIS_NUCLEI_TEMPLATES`). As versões testadas estão no [Dockerfile](Dockerfile). Essas duas ferramentas recusam alvo fora do escopo da tarefa; um comando que o agente digita no terminal só passa pelas regras de bloqueio.

Outras três ferramentas começam desligadas, porque o mau uso delas causa mais estrago. Ligue as que precisar em **Sistema → Tools**; as tarefas abertas a partir daí já as têm. Elas precisam do programa instalado (`hydra`, `john`, `sqlmap`):

| Ferramenta | O que faz | Limites |
| --- | --- | --- |
| `hydra_login` | Testa senhas em SSH, FTP, RDP, bancos de dados e outros | Host dentro do escopo. 5 senhas por conta a cada 30 minutos, ou 1.000 se o agente afirmar que a conta não trava |
| `john_crack` | Descobre a senha de hashes, nesta máquina | Até 2 horas |
| `sqlmap_test` | Verifica SQL injection em uma requisição | URL dentro do escopo, `level` até 3, `risk` até 2, 10 requisições por segundo. Não lê dados nem executa comandos no alvo |

Duas regras de bloqueio, que você pode mudar em **Sistema → Regras de bloqueio**, impedem os agentes de fazer o mesmo pelo terminal sem esses limites.

As wordlists maiores (SecLists e rockyou) são baixadas em **Sistema → Wordlists** e ficam em `data/wordlists`.

## Escolher o modelo

Os agentes só trabalham depois que um LLM é configurado, na página **LLM** ou com `ANTHROPIC_API_KEY` ou `OPENAI_API_KEY`. Com um provedor externo, os dados da tarefa são enviados a ele.

### Modelo local com Ollama

Um modelo na sua máquina ou na rede local não precisa de API key, e os dados da tarefa ficam nela. O Echis não instala o Ollama: instale por [ollama.com](https://ollama.com/download) e depois:

```bash
OLLAMA_CONTEXT_LENGTH=64000 ollama serve
ollama pull <modelo>   # escolha um marcado com "tools" na biblioteca do Ollama
```

Em **Sistema → LLM**, crie uma config, clique em **Usar Ollama**, carregue a lista de modelos, teste a conexão e ative. O teste avisa se o modelo não faz tool calls ou se o contexto é pequeno demais: o Ollama corta o que não cabe sem dar erro, e os agentes precisam de pelo menos 32.000 tokens. Modelos pequenos seguem mal as instruções dos agentes, então espere resultados piores que os de um modelo grande hospedado.

Se o Echis roda no Docker e o Ollama no host, o endereço é `http://host.docker.internal:11434/v1`, e o Ollama precisa escutar além do localhost (`OLLAMA_HOST=0.0.0.0`; mantenha a porta fechada para o resto da rede, porque o Ollama não tem senha). LM Studio, llama.cpp e vLLM funcionam do mesmo jeito, pelo endereço no formato OpenAI.

## Estrutura

| Caminho | Conteúdo |
| --- | --- |
| `agent/` | Planner, Workers, Main Agent e prompts |
| `server/` | API, autenticação e motor das tarefas |
| `web/` | Interface |
| `intercept/`, `guard/` | Regras e aprovação antes de uma ferramenta rodar |
| `sandbox/` | Isolamento dos comandos dos agentes |
| `skills/` | Skills disponíveis para os agentes |
| `adapters/mcp/` | Servidor MCP separado, só para consultar e controlar tarefas; para executar, use o que já vem no Echis |

O que está planejado: [ROADMAP.md](ROADMAP.md).

## Licença e isenção

[AGPL-3.0](LICENSE). Se você modificar o Echis e oferecê-lo pela rede, precisa oferecer o código-fonte a quem usa. Fornecido "no estado em que se encontra", sem garantia. A responsabilidade pelo uso é de quem executa.

## Créditos

O Echis é derivado do ARTEX, de [Autumn-27](https://github.com/Autumn-27) e colaboradores, com modificações a partir de dezembro de 2026. Usa o SDK [Norma](https://github.com/Autumn-27/norma), e a tela de detalhe de aprovação segue a estrutura do [AegisHook](https://github.com/RuoJi6/AegisHook).
