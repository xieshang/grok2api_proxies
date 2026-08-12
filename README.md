# Grok2API (proxies branch)

> **Built-in Proxy Pool** — latency-tested, subscription-driven egress nodes with dedicated local ports.

Source: https://gitea.xieshang.ren/tools/grok2api/src/branch/proxies

[简体中文](./README.zh-CN.md)

## Features

- **Proxy Pool** — async refresh + test-all jobs
- **Blacklist** — nodeKey blacklist with pagination
- **Stability rebalance** — after test-all, push stable nodes into the front 200 ports
- **Subscription sync** — built-in pool + external feeds (optional fetch proxy)
- **Quality Guard** — optional egress health sidecar

## Foolproof install (Docker)

> Requires Docker Desktop / Docker Engine with `docker compose`.

### 1. Get this branch

```bash
git clone -b proxies https://gitea.xieshang.ren/tools/grok2api.git
cd grok2api
```

Or download ZIP from:  
https://gitea.xieshang.ren/tools/grok2api/src/branch/proxies

### 2. Config file

```bash
# Linux / macOS
cp config.example.yaml config.yaml

# Windows PowerShell
Copy-Item config.example.yaml config.yaml
```

Edit `config.yaml` — **must change** these fields:

```yaml
secrets:
  # min 32 chars: openssl rand -hex 32
  jwtSecret: "replace-me"
  # 32-byte base64: openssl rand -base64 32
  # keep forever after first credentials are stored
  credentialEncryptionKey: "replace-me"

bootstrapAdmin:
  username: "admin"
  password: "replace-with-strong-password"
```

Generate secrets:

```bash
openssl rand -hex 32
openssl rand -base64 32
```

### 3. Choose image

**A. Upstream image (fastest)**

```bash
echo GROK2API_IMAGE=ghcr.io/chenyme/grok2api:latest > .env
echo GROK2API_PORT=8000 >> .env
```

**B. Build this proxies branch (recommended)**

```bash
# Windows
build-backend.cmd

# or
docker build -t grok2api:local .
```

`.env`:

```env
GROK2API_IMAGE=grok2api:local
GROK2API_PORT=8000
```

### 4. Start

```bash
docker compose up -d

# with quality-guard sidecar
docker compose --profile quality-guard up -d
```

### 5. Open admin UI

```text
http://127.0.0.1:8000
```

Login with `bootstrapAdmin` credentials.

### 6. Use built-in proxy pool

1. Admin UI → **Proxy Pool**
2. Add Clash/URI subscription
3. **Refresh** to pull + probe
4. **Test all** when needed (auto-rebalances front 200 ports by stability)
5. Attach the built-in pool as an egress subscription source if desired

### 7. Ops cheatsheet

```bash
docker compose ps
docker logs -f grok2api

# rebuild + recreate after code changes
build-backend.cmd
docker compose --profile quality-guard up -d --force-recreate

docker compose --profile quality-guard down
```

## Notes

- Never rotate `credentialEncryptionKey` after accounts/proxies are stored.
- Keep `config.yaml` / `.env` out of git.
- Data lives in volume `grok2api-data`.
- Change `GROK2API_PORT` if 8000 is taken.

## Links

- Chinese guide: `README.zh-CN.md`
- Upstream: https://github.com/chenyme/grok2api
- This branch: https://gitea.xieshang.ren/tools/grok2api/src/branch/proxies
