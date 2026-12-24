# Roadmap do Echis

O Echis é derivado do ARTEX e distribuído sob AGPL-3.0.

**Ordem de trabalho:** 1) compilar a base; 2) isolar a execução de comandos; 3) só então as ferramentas novas.

## Feito
- [x] Marca Echis no login, no menu e no título
- [x] Telas da interface em inglês (padrão) e português, com termos técnicos no original. Conferidas só em parte, com dados de demonstração.
- [x] README próprio em inglês e português, com crédito ao ARTEX e a licença
- [x] Atualização automática desativada: ela ainda apontava para as versões do ARTEX
- [x] Análise de código (SAST) na interface: Semgrep, Gitleaks, TruffleHog e Trivy sobre um repositório Git ou uma pasta, com revisão dos alertas e relatórios em PDF, CSV e SARIF
- [x] Servidor MCP do Echis para consulta de tarefas e achados (`adapters/mcp`)
- [x] Tarefas executadas pelo Claude Code, Codex e outros assistentes pelo MCP, sem API key: tela em Sistema → LLM e escolha "Quem executa" na criação da tarefa

## 1. Base
- [x] **BASE-01 · Compilar e testar o servidor em Go.** Compila e roda (Kali no WSL2, PostgreSQL 18). Todos os testes passam. As telas foram conferidas com uma tarefa real, conduzida pelo Claude Code em um alvo de teste local.
- [x] **BASE-02 · Inglês como padrão, português como opção.** Código, comentários, scripts, documentos, mensagens, prompts, skills e dados da demonstração estão em inglês, e `locale/catalog.json` traz o português. O chinês saiu do projeto.
- [ ] **BASE-03 · Publicar imagem própria.** O `Dockerfile` gera a imagem a partir do código e o `docker-compose.yml` já aponta para `ghcr.io/rayllanls/echis`. Conferida nesta máquina: instalação do zero, isolamento e bloqueio de rede dentro do container, scanners, navegador e uma tarefa completa. A cada mudança, o GitHub a testa no Ubuntu 24.04, em x86-64 e ARM. É publicada pelo `release.yml` a cada versão. Falta conferir no Docker Desktop.
- [ ] **BASE-04 · Versões próprias do Echis.** A atualização já aponta para o repositório do Echis. Falta testá-la de uma versão para a outra e reativá-la (`selfupdate/github.go` e `web/src/lib/updates.ts`).
- [x] **BASE-05 · Corrigir a tela de notificações no modo demonstração**, que quebrava porque faltavam os dados de exemplo dela.

## 2. Segurança
- [x] **SEG-10 · Isolar a execução de comandos dos Agents (risco de RCE pelo alvo).** Pesquisadores (NebuSec e Baldur Security) relataram que um alvo consegue levar o ARTEX a executar código dele. Agora comandos, scripts, ferramentas de arquivo e servidores MCP locais rodam em uma área do `bubblewrap`: só escrevem na pasta da própria tarefa e não enxergam o `config.json`, a `jwt.key`, a pasta pessoal nem as outras tarefas. Sem o `bubblewrap`, os comandos são recusados. A rede é limitada quando a tarefa tem lista permitida (ver SEG-11). Conferido também dentro do Docker.
- [x] **SEG-11 · Regras de escopo com bloqueio quando uma regra falhar.** Regra quebrada ou ilegível bloqueia em vez de liberar; o planner e o agente principal também passam pelas regras; os alvos escritos nos comandos são conferidos. Quando a tarefa tem lista permitida, o bloqueio também é na rede (`pasta`, do pacote `passt`): outros endereços ficam inalcançáveis e outros nomes não são resolvidos, mesmo que o alvo seja montado durante a execução. Tarefa sem lista permitida continua com a rede aberta. Conferido também dentro do Docker.
- [x] **SEG-12 · Separar o tráfego gravado por tarefa.** Cada tarefa grava por um endereço próprio e só encontra as próprias requisições e as das tarefas vinculadas como origem, na busca e ao ligar evidências. Antes, tarefas com o mesmo alvo liam as requisições umas das outras, inclusive senhas. O chat do painel e o Reporter continuam vendo tudo.

## 3. Ferramentas e recursos
- [x] **PROD-16 · Nuclei na imagem, com os templates.** Ferramenta `nuclei_scan` para o Worker: Nuclei 3.11.1 e templates 10.5.4, alvo conferido com o escopo da tarefa, limite de velocidade e de tempo, sem templates de negação de serviço. Está na imagem Docker.
- [x] **PROD-17 · Fuzzing com ffuf.** Ferramenta `ffuf_fuzz` e skill `web-fuzzing`: ffuf 2.3.0, alvo conferido com o escopo da tarefa, no máximo 200 requisições por segundo e 30 minutos.
- [x] **PROD-18 · Checklist de testes.** Skill própria baseada no OWASP WSTG, marcando testado, não testado ou não se aplica. Uma checklist por tarefa, com os 97 testes da versão 4.2, dividida entre todos os Agents. Falta ver um Agent real usando.
- [x] **PROD-19 · Teste de senhas (opcional, desligado por padrão).** `hydra_login` (SSH, FTP, RDP, bancos de dados e outros), só com alvo no escopo e no máximo 5 senhas por conta a cada 30 minutos; `john_crack` para hashes. Testado de verdade com FTP, PostgreSQL e md5crypt; SSH, RDP e os outros bancos ainda não.
- [x] **PROD-20 · Wordlists sob demanda pela interface web.** Tela Sistema → Wordlists: SecLists 2026.2 e rockyou com um botão, tamanho visível, remoção, versão fixa, conferência de integridade e gravação na pasta de dados. Os Agents usam no `ffuf_fuzz` e nos comandos.
- [x] **PROD-21 · sqlmap (opcional, desligado por padrão).** `sqlmap_test`: alvo no escopo, `level` até 3, `risk` até 2 e no máximo 10 requisições por segundo. Só detecta; extração de dados e execução de comandos no alvo são bloqueadas, também no terminal.
- [x] **PROD-11 · Ligar o SAST aos Agents.** Os Agents leem as análises e os alertas, com o trecho do código e sem o valor dos segredos, e ligam o alerta ao finding que o comprova. Conferido com tarefas reais em um alvo local: o Claude Code comprovou 8 alertas em 5 findings e o OpenCode, com um modelo gratuito, 9 alertas em 6 findings; todos os findings foram repetidos à mão. Alertas de testes, exemplos e infraestrutura ficam separados dos da aplicação.
- [x] **PROD-01 · LLM local com Ollama.** Perfil de LLM sem API key quando o endereço é da máquina ou da rede local, botão "Usar Ollama" na tela Sistema → LLM e aviso de modelo sem tool calls ou com contexto pequeno. Conferido com um Ollama real e um modelo mínimo (`qwen3:0.6b`); falta medir o resultado de uma tarefa com um modelo capaz.
- [x] **PROD-22 · Configurar e conferir o MCP com Claude Code, Codex, Antigravity e OpenCode.** Os quatro conectaram em um servidor Echis real; o passo a passo está na tela Sistema → LLM. O MCP embutido (`/mcp`) executa a tarefa inteira: o Claude Code (5 findings) e o OpenCode com um modelo gratuito (1 finding) testaram um alvo local do início ao resumo. O Codex só teve a conexão conferida. O Antigravity conecta e lê as tarefas, mas o Gemini se recusou a executar o teste, então ele não serve hoje para pentest.
- [ ] **PROD-23 · Estabilidade, instalador para Windows e testes automáticos.** Já feito: os testes rodam no GitHub a cada push, com detector de race conditions; depois de uma queda do servidor, a tarefa volta de onde estava e nenhum comando continua rodando. O instalador fica por último, com a imagem Docker (BASE-03), depois de tudo conferido.
- [x] **PROD-24 · Demo em `echis.app/demo`.** No ar em inglês e português (repositório `echis_site`): reproduz passo a passo uma execução real do Claude Code contra o OWASP Juice Shop em laboratório, sem Agent, backend nem LLM, com aviso de que é uma gravação. `scripts/gravar-demo.py`, naquele repositório, gera a gravação e recusa a que ainda tiver tokens ou dados pessoais.
- [ ] **PROD-25 · Usar a API do OpenCode (Zen) como LLM.** Botão "Usar OpenCode" na tela Sistema → LLM, como o do Ollama: preenche o endereço (`https://opencode.ai/zen/v1`), pede só a API key e lista os modelos com o contexto e o preço que a própria API informa, incluindo os gratuitos. Conferir o formato que cada modelo aceita (OpenAI ou Anthropic) e rodar uma tarefa completa com os Agents do Echis em um alvo de teste. Avisar, na tela, que os dados da tarefa saem da máquina.
