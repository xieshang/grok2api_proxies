# Grok2API 内置代理池功能说明

## 概述
将 easy-proxies 的 Clash 订阅能力集成到 grok2api，提供独立管理页与出口代理对接。

目标能力：
1. 自动测试延时，提取有效节点
2. 有效节点维护，每个节点占用一个独立本地端口
3. 维护黑名单；结合质量守护隔离，对接端口被隔离后自动加入黑名单
4. 代理列表仍走现有订阅管理；订阅页增加“内置代理池”选项，选中后拉取目标为内置代理集

## 设计约束
- grok2api 出口（egress）仍只消费 HTTP/HTTPS/SOCKS（`NormalizeProxyURL`）
- **内置代理池已内嵌 sing-box 协议栈**（真学习 easy-proxies multi-port 方案，非 sidecar 对接）
- Clash/URI 订阅支持完整协议：vmess/vless/trojan/ss/hysteria2/tuic/anytls/http/socks 等
- 每个有效节点在本机 `127.0.0.1:<port>` 暴露 **mixed** 入站；`GenerateSubscription` 对外仍输出 `http://ExportHost:port`
- 内置出口源标记：`builtin://pool`（落库加密）
- 内置同步不走 `fetchProxySubscription`（会拦私网 IP），改为 `proxyPool.GenerateSubscription`
- 质量守护隔离路径：禁用节点（`UpdateManyEnabled(..., false)`）时钩子写入黑名单
- 构建 tags：`with_clash_api with_utls with_quic`（与 easy-proxies 一致；CGO_ENABLED=0）
- 协议构建/解析代码源自 easy-proxies（MIT），见 `backend/internal/application/proxypool/sbox/`

## 目录与关键文件

### 后端
| 路径 | 作用 |
|------|------|
| `backend/internal/application/proxypool/` | 代理池服务：解析、测速、端口分配、监听、黑名单、HTTP API |
| `backend/internal/application/proxypool/sbox/` | 内嵌 sing-box：Clash→URI、outbound 构建、临时测速、multi-port Runtime |
| `backend/internal/domain/proxypool/types.go` | 领域类型 |
| `backend/internal/application/egress/sync.go` | 内置池订阅同步 |
| `backend/internal/application/egress/service.go` | `SetProxyPool` / `ProxyPool()`；隔离时黑名单钩子 |
| `backend/internal/application/egress/operations.go` | 订阅源 `IsBuiltInPool` 创建/校验 |
| `backend/internal/infra/persistence/relational/models.go` | `proxy_pool_*` 表模型 |
| `backend/internal/infra/persistence/relational/schema.go` | AutoMigrate 注册 |
| `backend/internal/app/application.go` | 启动装配：创建 pool、LoadConfig、RestartListeners、注入 egress |
| `backend/internal/transport/http/server.go` | 注册 `/api/admin/v1/proxy-pool/*` |

### 前端
| 路径 | 作用 |
|------|------|
| `frontend/src/features/proxy-pool/` | 独立管理页与 API 客户端 |
| `frontend/src/features/settings/egress-operations.tsx` | 订阅页“内置代理池”开关 |
| `frontend/src/features/settings/settings-api.ts` | `isBuiltInPool` DTO/解码 |
| `frontend/src/app/router.tsx` | 路由 `/proxy-pool` |
| `frontend/src/app/app-shell.tsx` | 导航入口 |
| `frontend/src/app/deferred-pages.tsx` | 懒加载页面 |
| `frontend/src/shared/i18n/index.ts` | 中英文案 |

## 数据模型（表）
- `proxy_pool_sources`：上游 Clash/URI 订阅源
- `proxy_pool_nodes`：测速后的有效节点（含加密上游 URL、端口、延时、健康/黑名单）
- `proxy_pool_blacklist`：按 `node_key` 拉黑（可带 TTL）
- `proxy_pool_config`：单行配置（basePort、maxLatency、concurrency、export host/scheme、blacklist TTL）
- 出口订阅源表字段：`is_built_in_pool`；内置源 URL 固定为加密后的 `builtin://pool`

## 运行时流程

### 1) 订阅刷新与有效节点
1. 管理页或定时逻辑调用 `RefreshAll` / `RefreshSource`
2. 拉取订阅（HTTP/HTTPS）
3. 解析 Clash YAML / base64 / URI 行（**全协议** → 标准 URI，由 `sbox.ParseSubscriptionContent`）
4. 过滤黑名单 `node_key`（上游 URI 的 sha256）
5. 并发探测延时：为每个 URI 起临时 sing-box mixed 入站，经本地端口访问 probe URL（默认 `https://www.gstatic.com/generate_204`（超时 12s；曾用 Cloudflare /cdn-cgi/trace 但对高延迟住宅代理易超时））
6. 按 `MaxLatencyMS` 筛选健康节点
7. 端口分配：尽量保留已有 `node_key -> port`；否则从 `BasePort` 递增；加密存 URI
8. 写回 `proxy_pool_nodes`，并 `RestartListeners`

### 2) 端口监听（multi-port sing-box）
- `sbox.Runtime.Restart` 构建**一个** sing-box 实例：
  - 每节点：协议 outbound + `mixed` inbound（`127.0.0.1:<port>`）+ route inbound→outbound
  - Final：`direct`
- `GenerateSubscription` 优先输出 `http://ExportHost:port`；端口未在 Runtime 中监听时回退上游 URI（仅当上游本身是 http/socks 时 egress 可用）

### 3) 出口订阅对接
1. 设置页创建/编辑出口订阅源，打开“内置代理池”
2. 后端将源标记 `IsBuiltInPool=true`，URL 固定 `builtin://pool`
3. 同步该源时调用 `proxyPool.GenerateSubscription`，再走现有 `parseProxySubscription`
4. 生成的出口节点进入 egress 节点池，供账号/请求调度使用

### 4) 质量守护 -> 黑名单
1. 质量守护隔离会批量 `UpdateManyEnabled(ids, false)`
2. 钩子 `blacklistIsolatedPoolNodes`：
   - 若有 `SourceKey`，按 key 拉黑
   - 若节点代理是 `127.0.0.1/localhost:port`，再按端口反查池节点拉黑
3. 原因标记：`quality-guard isolation`
4. 后续刷新会跳过黑名单节点，避免再次晋升

## 管理 API（需管理员鉴权）
前缀：`/api/admin/v1`

| 方法 | 路径 | 说明 |
|------|------|------|
| GET | `/proxy-pool/sources` | 订阅源列表 |
| POST | `/proxy-pool/sources` | 创建订阅源 |
| DELETE | `/proxy-pool/sources/:id` | 删除订阅源及节点 |
| GET | `/proxy-pool/nodes` | 节点列表（不含密钥） |
| POST | `/proxy-pool/refresh` | 全量刷新测速 |
| GET | `/proxy-pool/blacklist` | 黑名单 |
| POST | `/proxy-pool/blacklist` | 加入黑名单 |
| DELETE | `/proxy-pool/blacklist/:key` | 移出黑名单 |
| GET | `/proxy-pool/subscription` | 纯文本内置订阅内容 |
| GET | `/proxy-pool/config` | 当前池配置 |

## 默认配置
- BasePort: `24000`
- MaxLatencyMS: `3000`
- Concurrency: `16`
- ExportHost: `127.0.0.1`
- ExportScheme: `http`
- BlacklistTTL: `24h`
- 单源最大晋升节点：`200`

## 页面入口
- 管理页：`/proxy-pool`
- 出口订阅：设置 -> 出口/订阅，开关“内置代理池”

## Docker 部署注意
当前 compose 使用本地镜像标签：
```env
GROK2API_IMAGE=grok2api:local
```
更新步骤：
```bash
docker compose build grok2api
# 或
docker build -t grok2api:local .
docker compose up -d grok2api
```
说明：
- 代理池在主进程内运行，不额外加 sidecar
- 若使用本地端口导出，容器内监听的是容器网络 `127.0.0.1`；主服务与出口客户端同容器时可用
- 端口范围需避免与宿主机/其他服务冲突（如 resin 的 2300-2399）
- 数据在 volume `grok2api-data` / 数据库中，重建镜像不丢库内节点与黑名单

## 排障清单
1. **编译失败**
   - 检查 `backend/internal/application/proxypool` 是否缺常量/import（`nodeKey`、`probeURL`、`proxyConnectTimeout`）
   - 检查 `application.go` / `server.go` 是否注入 `ProxyPool`
2. **内置订阅同步失败**
   - 确认 egress 服务已 `SetProxyPool`
   - 确认源 `isBuiltInPool=true`，且池内有 healthy 节点
3. **节点测速全失败**
   - 上游协议是否被 sing-box 支持；节点 URI 是否解析成功
   - 容器出网、DNS、probe URL 是否可达
   - 调大 `MaxLatencyMS` / 降低并发观察
4. **端口未监听**
   - `RestartListeners` 是否在 refresh 后调用
   - 端口是否被占用；看节点 `lastError` / 进程日志
5. **隔离未进黑名单**
   - 是否走 `UpdateManyEnabled(false)`
   - 节点是否来自内置池（本地端口或可匹配 SourceKey）
   - 查 `proxy_pool_blacklist` 与节点 `blacklisted`
6. **前端看不到开关/页面**
   - DTO 是否带 `isBuiltInPool`
   - 路由/nav/i18n 是否注册
   - 前端是否随镜像重建

## 已知限制
- 协议栈已内嵌 sing-box：vmess/vless/trojan/ss/hysteria2/tuic/anytls/http/socks 等均可解析、测速、出站
- 对外仍导出 http://ExportHost:port（mixed 入站），因 egress NormalizeProxyURL 只消费 HTTP/HTTPS/SOCKS
- 导出优先本地端口，与质量守护/黑名单的 key 映射依赖 SourceKey 或本地端口反查
- 本地 Windows 直接 go build 可能受 Go 1.26 toolchain 下载限制；优先 Docker 多阶段构建
- 管理页配置目前以只读展示为主（改配置需改库/服务默认值，视后续是否补保存 API）
- **依赖兼容**：tls-client 需要 quic-go/qpack v0.6 API，sagernet/quic-go 需要 v0.5 API；仓库用 backend/third_party/qpack dual-compat shim + replace 同时满足两端（保留 with_quic）

## 建议验证路径
1. `/proxy-pool` 添加 Clash HTTP/SOCKS 订阅
2. 点击刷新，确认节点出现且分配端口
3. 设置页新建内置代理池出口源并同步
4. 出口节点列表出现对应代理
5. 质量守护隔离某节点后，黑名单出现对应项，再次刷新不再晋升

## 变更记录
- 2026-08-08：完成 easy-proxies Clash/代理池能力并入 grok2api 的设计落地说明归档，便于后续排障与 Docker 更新对照。

- 2026-08-09：真学习 easy-proxies multi-port，内嵌 sing-box 全协议；引入 third_party/qpack dual-compat 解决 tls-client 与 sagernet/quic-go 的 qpack API 冲突，保留 with_clash_api with_utls with_quic。

