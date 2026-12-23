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
> Um alvo malicioso pode conseguir manipular um agente para executar código. Esse código roda isolado da máquina e não lê os arquivos dela, mas compartilha a rede. Veja [Isolamento dos comandos](#isolamento-dos-comandos).

## Como funciona

1. O **Planner** lê o que já se sabe e propõe uma direção (um *intent*).
2. Um **Worker** executa só aquele intent, com ferramentas reais, e registra fatos, ativos e findings.
3. A informação nova acorda o Planner, e o ciclo se repete até o objetivo ser provado ou não haver mais o que testar.

Você pode conversar com o **Main Agent** durante a tarefa. Dois grafos ligados guardam o estado: o de ativos mostra o que o alvo é, e o de exploração mostra o que foi testado e de onde veio cada conclusão.

Também inclui: gravação de tráfego como evidência, regras de interceptação de comandos com aprovação, retest, relatórios, servidores MCP e skills.

**O escopo da tarefa orienta os agentes, mas não bloqueia a rede.** Para impedir de fato que uma ferramenta saia do laboratório, use firewall ou uma rede sem saída para a internet.

## Estado do projeto

Em fase inicial. A interface está em inglês (padrão) e português; as mensagens do servidor, os relatórios e as notificações seguem o idioma escolhido. O projeto é compilado e testado no Kali Linux, no WSL2; a imagem Docker ainda não foi gerada.

## Compilar a partir do código

Você precisa de Linux (no Windows, use o WSL2) com Git, Node.js, Go, PostgreSQL e bubblewrap.

```bash
git clone https://github.com/rayllanls/echis.git
cd echis
cd web && npm ci && npm run build:static && cd ..
cp -r web/out server/webui/dist
CGO_ENABLED=0 go build -tags embedui -o artex ./cmd/artex
cp config.example.json config.json   # preencha a conexão do banco
./start.sh
```

Abra <http://localhost:8787> e defina logo a senha: quem abre primeiro é quem a escolhe. O usuário é `ECHIS`. Restrinja o acesso à porta 8787 com o firewall.

Ainda não use o `docker-compose.yml` nem o `install.sh`: eles baixam a imagem do projeto de origem, não este código.

## Isolamento dos comandos

Cada comando, script, ferramenta de arquivo e servidor MCP local usado por um agente roda em uma área criada com o [bubblewrap](https://github.com/containers/bubblewrap):

- Só escreve na pasta da própria tarefa ou conversa, e em um `/tmp` só dela.
- Lê os programas do sistema, as skills e os arquivos anexados à tarefa. A configuração, a chave de login, a sua pasta pessoal e as outras tarefas não existem ali.
- Não tem root. `apt` e `sudo` não funcionam, e o nmap usa as varreduras que não precisam de root (`-sT`). `pip`, `npm` e `go install` instalam na pasta da tarefa.
- A rede é compartilhada, porque os agentes precisam alcançar o alvo. Os serviços abertos nesta máquina também ficam ao alcance deles; proteja-os com senha.

Se a área não puder ser criada, os comandos são recusados e o log do servidor diz o motivo. Duas variáveis mudam isso:

| Variável | Efeito |
| --- | --- |
| `ECHIS_SANDBOX_READ` | Mais pastas que os comandos podem ler, separadas por `:`, como ferramentas instaladas na sua pasta pessoal |
| `ECHIS_SANDBOX=off` | Desliga o isolamento. Use só em máquina descartável, sem dados sensíveis |

## Scanners

Os agentes usam o Nuclei e o ffuf quando estão instalados (`nuclei` e `ffuf` no PATH, e os [templates](https://github.com/projectdiscovery/nuclei-templates) em `/opt/nuclei-templates` ou na pasta indicada por `ECHIS_NUCLEI_TEMPLATES`). As versões testadas estão no [Dockerfile](Dockerfile). Essas duas ferramentas recusam alvo fora do escopo da tarefa; um comando que o agente digita no terminal só passa pelas regras de bloqueio.

## Escolher o modelo

Os agentes só trabalham depois que um LLM é configurado, na página **LLM** ou com `ANTHROPIC_API_KEY` ou `OPENAI_API_KEY`. Com um provedor externo, os dados da tarefa são enviados a ele.

## Estrutura

| Caminho | Conteúdo |
| --- | --- |
| `agent/` | Planner, Workers, Main Agent e prompts |
| `server/` | API, autenticação e motor das tarefas |
| `web/` | Interface |
| `intercept/`, `guard/` | Regras e aprovação antes de uma ferramenta rodar |
| `sandbox/` | Isolamento dos comandos dos agentes |
| `skills/` | Skills disponíveis para os agentes |
| `adapters/mcp/` | Servidor MCP para consultar tarefas e findings em assistentes de código |

Nomes internos como o binário `artex` e as variáveis `ARTEX_*` foram mantidos por enquanto. O que está planejado: [ROADMAP.md](ROADMAP.md).

## Licença e isenção

[AGPL-3.0](LICENSE). Se você modificar o Echis e oferecê-lo pela rede, precisa oferecer o código-fonte a quem usa. Fornecido "no estado em que se encontra", sem garantia. A responsabilidade pelo uso é de quem executa.

## Créditos

O Echis é derivado do [ARTEX](https://github.com/Autumn-27/ARTEX), de Autumn-27 e colaboradores, com modificações a partir de dezembro de 2026. Usa o SDK [Norma](https://github.com/Autumn-27/norma), e a tela de detalhe de aprovação segue a estrutura do [AegisHook](https://github.com/RuoJi6/AegisHook).
