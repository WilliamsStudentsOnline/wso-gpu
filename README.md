# WSO-GPU

Server running on our GPU machine. Powers LLM- and embedding model-based services called from our Go boxes (prod, dev).

Each service is a package under `services/` with its own route group, all served by one binary.

## Local development

```sh
ollama serve
ollama pull qwen3.5:4b-q4_K_M
make run-dev
curl -X POST localhost:8090/api/v1/dining/summaries --data-binary @dining.json
```

Development mode needs no token. `make test` runs unit tests (no model needed).

## Adding a service

1. Add `services/<name>/` with a `SetupRouter(group, cfg, llm, log)`
2. Register it in `server/router.go` under `/api/v1`
3. Put its model name in config

All model calls share one queue in `lib/llm`, so only one generation runs on the GPU at a time.

## The box

- GTX 1660 with 6GB VRAM; models need to fit at ~4B params, 4-bit, with `num_ctx` 2048
- Ollama listens on `127.0.0.1:11434` and is shared with other users of the box
- `ufw` allows port 8090 only from `wso` (137.165.30.30) and `wso-dev` (137.165.30.31)
