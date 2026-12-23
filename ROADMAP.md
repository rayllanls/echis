# Roadmap do Echis

O Echis é derivado do ARTEX e distribuído sob AGPL-3.0.

**Ordem de trabalho:** 1) compilar a base; 2) isolar a execução de comandos; 3) só então as ferramentas novas.

## Feito
- [x] Marca Echis no login, no menu e no título
- [x] Telas da interface em inglês (padrão) e português, com termos técnicos no original. Conferidas só em parte, com dados de demonstração.
- [x] README próprio em inglês e português, com crédito ao ARTEX e a licença
- [x] Atualização automática desativada: ela ainda apontava para as versões do ARTEX
- [x] Análise de código (SAST) na interface: Semgrep, Gitleaks e Trivy sobre um repositório Git ou uma pasta, com revisão dos alertas e relatórios em PDF, CSV e SARIF
- [x] Servidor MCP do Echis para consulta de tarefas e achados (`adapters/mcp`), testado só com servidor simulado

## 1. Base
- [ ] **BASE-01 · Compilar e testar o servidor em Go.** Compila e roda (Kali no WSL2, PostgreSQL 18). Falta corrigir um teste que já falhava no código original (`TestGraphOverviewExpandsAssociatedCompanyScope`: o resumo do grafo não informa o escopo da empresa) e conferir as telas com uma tarefa real.
- [ ] **BASE-02 · Inglês como padrão, português como opção.** Pronto: mensagens, erros, logs, relatórios, notificações, prompts, descrições de tools e dados da demonstração estão em inglês no código, e `locale/catalog.json` traz o português. O chinês saiu de tudo o que aparece para as pessoas e para os modelos. Falta passar para inglês os comentários do código, os scripts e os documentos herdados do ARTEX.
- [ ] **BASE-03 · Publicar imagem própria.** O `docker-compose.yml` e os scripts ainda apontam para a imagem e as versões do ARTEX.
- [ ] **BASE-04 · Versões próprias do Echis.** Depois disso, apontar a atualização para o repositório do Echis e reativá-la (`selfupdate/github.go` e `web/src/lib/updates.ts`).
- [ ] **BASE-05 · Corrigir a tela de notificações no modo demonstração**, que quebra porque faltam os dados de exemplo dela.

## 2. Segurança
- [ ] **SEG-10 · Isolar a execução de comandos dos Agents (risco de RCE pelo alvo).** Há relatos públicos, de pesquisadores (NebuSec e Baldur Security), de que um alvo consegue levar o ARTEX a executar código dele dentro do contêiner da ferramenta. A revisão de código em 23/12/2026 mostrou que esta base tem as mesmas condições; não foi feito teste de exploração. Usar só em laboratório isolado até resolver.
- [ ] **SEG-11 · Regras de escopo com bloqueio quando uma regra falhar.**

## 3. Ferramentas e recursos
- [ ] **PROD-16 · Nuclei na imagem, com os templates.** Versões fixas e alvo limitado ao escopo da tarefa.
- [ ] **PROD-17 · Fuzzing com ffuf.** Versão fixa, limite de requisições e alvo restrito ao escopo.
- [ ] **PROD-18 · Checklist de testes.** Skill própria baseada no OWASP WSTG, marcando testado, não testado ou não se aplica.
- [ ] **PROD-19 · Teste de senhas (opcional, desligado por padrão).** Hydra para SSH, FTP, RDP e bancos de dados; John the Ripper para hashes. Só com escopo definido e limite de tentativas para não travar contas.
- [ ] **PROD-20 · Wordlists sob demanda pela interface web.** A imagem leva só três listas pequenas (diretórios e arquivos comuns, nomes de parâmetros e mil senhas mais usadas). SecLists e rockyou são baixados por um botão, já prontos para uso, com tamanho visível, opção de remover, fonte e versão fixas, conferência de integridade e gravação no volume de dados. Quando faltar uma lista, a skill avisa a IA e o usuário.
- [ ] **PROD-21 · sqlmap (opcional, desligado por padrão).** Só com escopo definido, `level` e `risk` moderados e limite de requisições; extração de dados e execução de comandos no alvo bloqueadas por padrão.
- [ ] **PROD-11 · Ligar o SAST aos Agents.** A análise já funciona na interface. Falta os Agents lerem os alertas, confirmarem no alvo e registrarem como finding só o que for provado.
- [ ] **PROD-01 · LLM local com Ollama.**
- [ ] **PROD-22 · Configurar e conferir o MCP com Claude Code, Codex, Antigravity e OpenCode.**
- [ ] **PROD-23 · Estabilidade, instalador para Windows e testes automáticos.**
- [ ] **PROD-24 · Demo em `echis.app/demo`.** Página estática dentro do site (repositório `echis_site`), em inglês e português, que reproduz passo a passo uma execução gravada contra o OWASP Juice Shop em laboratório. Sem Agent real, sem backend e sem LLM; revisar a gravação para não conter chaves, tokens nem endereços internos, e avisar na tela que é uma demonstração. Depende do servidor compilado, para gravar a execução. Pronto quando: a página abrir em `echis.app/demo` e percorrer a execução inteira.
