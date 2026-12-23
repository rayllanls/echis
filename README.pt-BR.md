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
> Os comandos dos agentes rodam no mesmo ambiente do servidor. Um alvo malicioso pode conseguir manipular um agente para executar código ali. Até isso ser resolvido (SEG-10 no [roadmap](ROADMAP.md)), use uma máquina descartável e isolada, sem dados sensíveis nem credenciais.

## Como funciona

1. O **Planner** lê o que já se sabe e propõe uma direção (um *intent*).
2. Um **Worker** executa só aquele intent, com ferramentas reais, e registra fatos, ativos e findings.
3. A informação nova acorda o Planner, e o ciclo se repete até o objetivo ser provado ou não haver mais o que testar.

Você pode conversar com o **Main Agent** durante a tarefa. Dois grafos ligados guardam o estado: o de ativos mostra o que o alvo é, e o de exploração mostra o que foi testado e de onde veio cada conclusão.

Também inclui: gravação de tráfego como evidência, regras de interceptação de comandos com aprovação, retest, relatórios, servidores MCP e skills.

**O escopo da tarefa orienta os agentes, mas não bloqueia a rede.** Para impedir de fato que uma ferramenta saia do laboratório, use firewall ou uma rede sem saída para a internet.

## Estado do projeto

Em fase inicial. A interface está em inglês (padrão) e português nas telas principais; algumas páginas ainda estão sendo traduzidas. O servidor em Go ainda não foi compilado nem testado neste repositório.

## Compilar a partir do código

Você precisa de Git, Node.js, Go e PostgreSQL. Estes passos ainda não foram verificados.

```bash
git clone https://github.com/rayllanls/echis.git
cd echis
cd web && npm ci && npm run build:static && cd ..
cp -r web/out server/webui/dist
CGO_ENABLED=0 go build -tags embedui -o artex ./cmd/artex
cp config.example.json config.json   # preencha a conexão do banco
./start.sh
```

Abra <http://localhost:8787> e defina logo a senha: quem abre primeiro é quem a escolhe. O usuário é `ARTEX`. Restrinja o acesso à porta 8787 com o firewall.

Ainda não use o `docker-compose.yml` nem o `install.sh`: eles baixam a imagem do projeto de origem, não este código.

## Escolher o modelo

Os agentes só trabalham depois que um LLM é configurado, na página **LLM** ou com `ANTHROPIC_API_KEY` ou `OPENAI_API_KEY`. Com um provedor externo, os dados da tarefa são enviados a ele.

## Estrutura

| Caminho | Conteúdo |
| --- | --- |
| `agent/` | Planner, Workers, Main Agent e prompts |
| `server/` | API, autenticação e motor das tarefas |
| `web/` | Interface |
| `intercept/`, `guard/` | Regras e aprovação antes de uma ferramenta rodar |
| `skills/` | Skills disponíveis para os agentes |
| `adapters/mcp/` | Servidor MCP para consultar tarefas e findings em assistentes de código |

Nomes internos como o binário `artex` e as variáveis `ARTEX_*` foram mantidos por enquanto. O que está planejado: [ROADMAP.md](ROADMAP.md).

## Licença e isenção

[AGPL-3.0](LICENSE). Se você modificar o Echis e oferecê-lo pela rede, precisa oferecer o código-fonte a quem usa. Fornecido "no estado em que se encontra", sem garantia. A responsabilidade pelo uso é de quem executa.

## Créditos

O Echis é derivado do [ARTEX](https://github.com/Autumn-27/ARTEX), de Autumn-27 e colaboradores, com modificações a partir de dezembro de 2026. Usa o SDK [Norma](https://github.com/Autumn-27/norma), e a tela de detalhe de aprovação segue a estrutura do [AegisHook](https://github.com/RuoJi6/AegisHook).
