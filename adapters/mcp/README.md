# Servidor MCP do Echis

Permite que um assistente de código consulte o Echis: tarefas e achados. Criar, pausar e retomar tarefas fica desligado até você liberar.

## Preparar

Requer Node.js 22+ e o servidor rodando, já com a senha definida.

```sh
cd adapters/mcp
npm ci
```

| Variável | Uso |
| --- | --- |
| `ECHIS_URL` | Endereço do servidor. Padrão `http://127.0.0.1:8787`. Fora do localhost, só `https`. |
| `ECHIS_PASSWORD` ou `ECHIS_TOKEN` | Credencial. Defina uma delas. |
| `ECHIS_ALLOW_WRITES` | `true` libera criar e controlar tarefas. |

## Ligar

Use o caminho absoluto. As variáveis precisam chegar ao processo; confira como cada ferramenta as repassa.

```sh
# Claude Code
claude mcp add --transport stdio echis -- node /caminho/adapters/mcp/src/index.js

# Codex
codex mcp add echis -- node /caminho/adapters/mcp/src/index.js
```

A configuração no OpenCode e no Antigravity ainda não foi conferida.

## Cuidados

Achados contêm texto vindo do alvo testado, que pode tentar dar ordens ao assistente. Mantenha a escrita desligada quando só for consultar.

## Testar

```sh
npm test
```

Os testes usam um servidor falso. Falta validar com o servidor real.
