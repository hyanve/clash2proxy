<div align="center">
  <img src="web/public/logo.png" alt="clash2proxy logo" width="84" height="84" style="border-radius: 18px;" />
  <h1>clash2proxy</h1>
  <p><strong>将 Clash 订阅转化为面向爬虫与程序化调用的高性能动态代理池网关</strong></p>
  <p><strong>中文</strong> · <a href="README_EN.md">English</a></p>
  <p>
    <img src="https://img.shields.io/badge/Go-1.25+-00ADD8?style=flat-square&logo=go&logoColor=white" alt="Go" />
    <img src="https://img.shields.io/badge/Core-Mihomo%20(Clash.Meta)-1677ff?style=flat-square" alt="Mihomo" />
    <img src="https://img.shields.io/badge/UI-React%2019%20%2B%20Ant%20Design%20v6-13c2c2?style=flat-square&logo=react&logoColor=white" alt="React + Ant Design v6" />
    <img src="https://img.shields.io/badge/Crypto-AES--256--GCM-52c41a?style=flat-square" alt="AES-256-GCM" />
    <img src="https://img.shields.io/badge/Deploy-Single%20Binary%20%2F%20Docker-2496ED?style=flat-square&logo=docker&logoColor=white" alt="Docker" />
  </p>
</div>

---

## 简介

`clash2proxy` 是一个内嵌 **Mihomo (Clash.Meta)** 协议栈的轻量级动态代理池网关。你可以直接导入 Clash YAML 订阅链接、本地 YAML 文件、通用分享链接或二维码图片，系统会自动完成节点解析入库、连通性测活与真实出口 IP 识别，并对外暴露支持**多账号鉴权**、**按地区动态轮换 IP**、**粘性会话 IP** 以及**拨号失败透明重试**的标准代理服务（HTTP / HTTPS CONNECT / SOCKS5 + 可选入口 TLS）。

```mermaid
flowchart LR
    Client["爬虫 / 外部程序"] --> Listener["混合监听端口 (HTTP / HTTPS / SOCKS5 / TLS)"]
    Listener --> Auth["账密鉴权 & 来源 IP 白名单 & 并发/流量配额"]
    Auth --> Guard["内置 SSRF 内网防护 & REJECT 黑名单"]
    Guard --> Dispatcher["动态调度 (出口 IP 去重轮换 / Sticky 会话 / 严防串区)"]
    Dispatcher --> Retry["拨号透明重试 & 被动熔断器"]
    Retry --> Mihomo["内嵌 Mihomo Outbound 协议栈"]
    Mihomo --> Target["目标站点"]
    Probe["CF Trace 探针 (测活 / 延迟 / 出口IP / 地区)"] -.-> Dispatcher
```

---

## 界面预览

### 总览大盘（流量雷达、实时速率、内核监控与 24h 分时流量）
![Dashboard](docs/screenshots/dashboard.png)

### 节点列表（多条件筛选、批量页面测试与 Cloudflare 盾检测）
![Nodes](docs/screenshots/nodes.png)

### 代理账号与连接串生成器（暗色主题）
![Accounts Dark Mode](docs/screenshots/accounts-dark.png)

### 首次启动初始化向导
![Setup Wizard](docs/screenshots/setup.png)

---

## 核心特性

- **内嵌 Mihomo 核心，单二进制零外部依赖**：原生支持 Shadowsocks / VMess / VLESS / Trojan / Hysteria2 / TUIC / HTTP / SOCKS5 等协议，前端通过 `go:embed` 打包进单个静态可执行文件。
- **多源订阅与节点导入**：
  - 支持 Clash YAML 订阅链接（自动伪装 `User-Agent: clash.meta`、读取 `Subscription-Userinfo` 剩余流量与到期时间、定时增量 Diff 更新）、本地 YAML 文件、Base64/单节点 URI 粘贴、以及**二维码图片上传/拖拽/剪贴板粘贴解码**。
  - 订阅拉取支持 **直连 / 通过池内其他健康节点 / 自定义上游代理** 三种方式，解决机场订阅链接本身需代理拉取的问题。
  - 内置假节点过滤正则（自动屏蔽 `剩余流量`、`到期`、`官网`、`建议` 等提示节点），支持订阅级自定义包含/排除正则与单节点启停。
- **商业级动态用户名路由（全语言 URL 免转义）**：
  - **动态轮换（Rotating IP）**：按**真实落地出口 IP 去重**轮换，避免中转机场多节点共享同一落地 IP 导致的“伪轮换”。
  - **粘性会话（Sticky IP）**：按会话 ID 与自定义时长分钟数锁定同一节点；支持 `-strict` 严格防漂移模式。
  - **严格防串区**：指定地区无健康节点时直接返回错误，绝不静默跨区降级。
- **探针、目标页面测试与 Cloudflare 盾检测**：
  - 后台探针通过 `cp.cloudflare.com/cdn-cgi/trace`（支持 `generate_204` 降级）单次请求同时完成测活、测延迟、获取真实出口 IP 与真实国家/地区代码。
  - 支持**单节点与批量指定 URL 测试**（可自定义 User-Agent），自动检测 `cf-mitigated`、Turnstile、JS Challenge、`Just a moment...` 及 Cloudflare WAF 拦截。
- **安全防护与防拖库加密**：
  - 订阅 URL、自定义拉取代理、节点原始配置 JSON、代理账号密码、TLS 证书私钥全部采用 **AES-256-GCM** 字段级加密落盘，主密钥独立存放于环境变量或 `0600` 密钥文件，数据库被拖库也无法还原明文。
  - 预置 9 条不可删除的内网/环回/云元数据 CIDR 网段防 SSRF，支持自定义域名后缀/通配符/IP CIDR 黑名单与批量导入。
  - 代理账号随机生成高强度用户名与密码，支持来源 IP 白名单强校验、总流量限额与最大并发连接控制。
- **流量雷达与实时运行监控**：
  - 内置零外部依赖的离线像素风 **流量雷达**，支持 **3D 地球 / 2D 地图** 自由切换，实时呈现请求从本机起点经出口节点流向目标国家的轨迹，并提供目标国家 Top 排行、请求路由与活跃连接列表；支持可选本地 `GeoLite2-Country.mmdb` 离线查询。
  - 秒级采样展示**实时上/下行速率**与 **60 秒速率趋势图**、**内核堆内存占用**（InUse / Alloc / Sys / GC）、协程数、已加载 Mihomo 适配器数及运行时长，极低 CPU 与内存占用。
- **现代化悬浮胶囊 Web 管理面板（React 19 + Ant Design v6）**：采用悬浮胶囊侧栏（支持紧凑图标栏/展开侧栏切换）与悬浮顶栏，支持**中英双语切换**、**明暗主题切换**、全球 ISO 国家/地区国旗映射、实时请求流水与面向未来的 `Repository`（SQLite -> PostgreSQL）/ `StateStore`（内存 -> Redis）可插拔抽象。

---

## 快速开始

### 方式一：Docker Compose（推荐，拉取 GHCR 预构建镜像）

支持 `linux/amd64` 与 `linux/arm64`，低配服务器无需本地编译：

```bash
# 1. 下载 docker-compose.yml 与环境变量模板（或克隆仓库）
cp .env.example .env
# 可选：用 openssl rand -hex 32 生成 CLASH2PROXY_MASTER_KEY 和 CLASH2PROXY_JWT_SECRET 填入 .env

# 2. 拉取最新镜像并后台启动
docker compose pull && docker compose up -d
```

启动后访问 `http://<宿主机IP>:9090` 完成首次初始化向导，默认混合代理端口为 `:10800`。

### 方式二：本地自建镜像或源码编译单二进制

```bash
# 本地构建 Docker 镜像并通过 docker-compose 启动
docker build -t clash2proxy:latest .
CLASH2PROXY_IMAGE=clash2proxy:latest docker compose up -d

# 或直接编译单二进制（需要 Go 1.25+ 与 Node.js 22+）
cd web && npm install && cd ..
make build
./bin/clash2proxy
```

---

## 动态代理调用语法

同一混合端口同时支持 **HTTP / HTTPS (CONNECT 隧道) / SOCKS5**，无需修改客户端代码即可通过用户名参数控制路由策略：

| 模式 | 用户名格式 | 说明 |
| :--- | :--- | :--- |
| 全局轮换 IP | `<user>` | 在账号允许的所有健康节点中按真实出口 IP 分散轮换 |
| 指定地区轮换 IP | `<user>-region-<CODE>` | 仅在指定国家/地区（如 `US`、`HK`、`JP`）健康节点中轮换 |
| 粘性会话 IP | `<user>-region-<CODE>-sid-<ID>-t-<MIN>` | 在 `<MIN>` 分钟内为会话 `<ID>` 固定同一出口节点 |
| 严格粘性模式 | `<user>-region-<CODE>-sid-<ID>-t-<MIN>-strict` | 绑定的节点故障时直接报错，不自动漂移到其他节点 |

### 调用示例

```bash
# 1. 动态轮换美国节点（HTTP/HTTPS）
curl -x "http://u_demo01:YourPass@127.0.0.1:10800" https://cp.cloudflare.com/cdn-cgi/trace
curl -x "http://u_demo01-region-US:YourPass@127.0.0.1:10800" https://cp.cloudflare.com/cdn-cgi/trace

# 2. 粘性会话固定日本节点 10 分钟（SOCKS5）
curl -x "socks5h://u_demo01-region-JP-sid-job01-t-10:YourPass@127.0.0.1:10800" https://cp.cloudflare.com/cdn-cgi/trace
```

```python
import requests

proxies = {
    "http": "http://u_demo01-region-US-sid-task42-t-15:YourPass@127.0.0.1:10800",
    "https": "http://u_demo01-region-US-sid-task42-t-15:YourPass@127.0.0.1:10800",
}
print(requests.get("https://cp.cloudflare.com/cdn-cgi/trace", proxies=proxies, timeout=10).text)
```

---

## 环境变量

| 变量名 | 默认值 | 说明 |
| :--- | :--- | :--- |
| `CLASH2PROXY_DATA_DIR` | `./data` | SQLite 数据文件与默认密钥文件目录 |
| `CLASH2PROXY_ADMIN_ADDR` | `:9090` | Web 管理面板与 REST API 监听地址 |
| `CLASH2PROXY_MASTER_KEY` | 自动生成 | 数据库敏感字段 AES-256-GCM 加密主密钥（建议生产环境独立传入） |
| `CLASH2PROXY_JWT_SECRET` | 自动生成 | 管理后台 JWT 签名密钥 |

---

## 开发与测试

```bash
# 运行全部后端单元测试（含加密落盘、调度重试、鉴权白名单、CF 盾检测与 API 流程）
make test

# 仅构建前端 / 仅构建 Go 单二进制
make build-web
make build-go
```
