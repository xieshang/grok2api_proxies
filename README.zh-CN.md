# Grok2API（proxies 分支）

> **内置代理池** — 延迟测速、订阅驱动的出口节点，每个节点独占本地端口。

源码：https://gitea.xieshang.ren/tools/grok2api/src/branch/proxies

## 特性

- **代理池** — 内置代理池，异步刷新 + 全量测速任务
- **黑名单** — 按 nodeKey 拉黑，支持分页
- **稳定性重排** — 测速结束后，不稳定节点移出前 200 端口，稳定节点顶到前面
- **订阅同步** — 内置池 + 外部订阅；外部订阅支持经代理拉取
- **质量守护** — 可选 quality-guard sidecar 监控出口健康

## 傻瓜安装（Docker）

> 前提：已安装 Docker Desktop / Docker Engine，并支持 `docker compose`。

### 1. 下载本分支

```bash
git clone -b proxies https://gitea.xieshang.ren/tools/grok2api.git
cd grok2api
```

没有 git 时，也可在网页下载 zip 后解压进入目录：  
https://gitea.xieshang.ren/tools/grok2api/src/branch/proxies

### 2. 准备配置文件

```bash
# Linux / macOS
cp config.example.yaml config.yaml

# Windows PowerShell
Copy-Item config.example.yaml config.yaml
```

编辑 `config.yaml`，**必须改**下面三项（不改无法安全启动）：

```yaml
secrets:
  # 至少 32 字符。生成：openssl rand -hex 32
  jwtSecret: "请替换成随机长字符串"
  # Base64 的 32 字节密钥。生成：openssl rand -base64 32
  # 写入账号后切勿更换，否则凭据全部解不开
  credentialEncryptionKey: "请替换成 base64 密钥"

bootstrapAdmin:
  username: "admin"
  # 首次启动管理员密码；创建成功后建议删掉本段
  password: "请换成强密码"
```

快速生成密钥示例：

```bash
openssl rand -hex 32
openssl rand -base64 32
```

### 3. 选择镜像方式

**方式 A：直接用上游镜像（最快）**

```bash
# 可选：写 .env
echo GROK2API_IMAGE=ghcr.io/chenyme/grok2api:latest > .env
echo GROK2API_PORT=8000 >> .env
```

**方式 B：本仓库 proxies 代码本地构建（推荐，含代理池增强）**

```bash
# Windows
build-backend.cmd

# 或通用
docker build -t grok2api:local .
```

然后 `.env`：

```env
GROK2API_IMAGE=grok2api:local
GROK2API_PORT=8000
```

### 4. 启动

```bash
# 仅主服务
docker compose up -d

# 同时启用质量守护 sidecar
docker compose --profile quality-guard up -d
```

### 5. 打开管理端

浏览器访问：

```text
http://127.0.0.1:8000
```

用 `bootstrapAdmin` 里的用户名密码登录。

### 6. 使用内置代理池（本分支重点）

1. 管理端进入 **代理池 / Proxy Pool**
2. 添加订阅源（Clash/URI）
3. 点 **刷新** 拉取并测速入库
4. 需要时点 **全量测速**（结束后自动按稳定性重排前 200 端口）
5. 在 **出口代理 / 订阅** 中可挂载「内置代理池」源，同步到 egress 节点

### 7. 常用运维命令

```bash
# 看状态
docker compose ps
docker logs -f grok2api

# 改代码后重建并重启（本地镜像）
build-backend.cmd
docker compose --profile quality-guard up -d --force-recreate

# 停止
docker compose --profile quality-guard down
```

## 注意

- `credentialEncryptionKey` 一旦有账号/代理入库就不要换，换了只能重导数据。
- `config.yaml`、`.env` 含密钥，不要提交到 git。
- 数据默认在 Docker volume `grok2api-data`，删 volume 等于清库。
- 端口冲突时改 `.env` 的 `GROK2API_PORT`。

## 文档

- 英文摘要：`README.md`
- 上游项目：https://github.com/chenyme/grok2api
- 本分支：https://gitea.xieshang.ren/tools/grok2api/src/branch/proxies
