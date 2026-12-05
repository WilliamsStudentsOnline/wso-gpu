# WSO-GPU

Server running on our GPU machine. Powers LLM- and embedding model-based services called from our Go boxes (prod, dev).

Only wso-go calls it, from `wso` and `wso-dev`. Each service is a package under `services/` with its own route group, all served by one binary that mirrors wso-go's layout (`server/`, `config/`, `services/`).

## Services

| Route | Input | Output |
| --- | --- | --- |
| `POST /api/v1/dining/summaries` | `dining.json` | `{"summaries": {hall: {meal: summary}}}` |
| `GET /health` | | `{"ok": true, "ollama": true}` |

Dining summaries cover the homepage halls (Driscoll, Mission, Whitman's), skip late night, and drop condiment, bakeshop, and salad-bar stations. A meal whose summary fails is left out, and wso-go shows the full menu instead.

## Local development

```sh
ollama serve
ollama pull qwen3.5:4b-q4_K_M
make run-dev
curl -X POST localhost:8090/api/v1/dining/summaries --data-binary @dining.json
```

Development mode needs no token. `make test` runs the unit tests (no model needed).

## Adding a service

1. Add `services/<name>/` with a `SetupRouter(group, cfg, llm, log)`
2. Register it in `server/router.go` under `/api/v1`
3. Put its model name in config

All model calls share one queue in `lib/llm`, so only one generation runs on the GPU at a time.

## Deploying

Merging to `master` runs `.github/workflows/deploy.yml` on the box's self-hosted runner: test, build, install to `/opt/wso-gpu`, restart the `wso-gpu` systemd unit, then hit `/health`.

- Config: `deploy/production.yaml` (copied on each deploy)
- Secrets: `/etc/wso-gpu/secrets.yaml` on the box (`token:` for wso-go's bearer token), never in the repo
- Unit: `deploy/wso-gpu.service`, installed by hand into `/etc/systemd/system/`
- Logs: `journalctl -u wso-gpu`

## The box

- GTX 1660 with 6GB VRAM; models need to fit at ~4B params, 4-bit, with `num_ctx` 2048
- Ollama listens on `127.0.0.1:11434` and is shared with other users of the box
- `ufw` allows port 8090 only from `wso` (137.165.30.30) and `wso-dev` (137.165.30.31)
