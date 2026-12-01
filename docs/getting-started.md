# 快速开始

## 前置依赖

| 工具 | 用途 |
| :--- | :--- |
| Bun 1.0+ | Web 依赖、文档站、类型生成 |
| Node ≥ 23.6 | 服务端/浏览器一致性测试（TypeScript 类型擦除） |
| Go 1.26+ | API 与 orchestrator |
| Rust nightly | 由 `rust-toolchain.toml` 指定（edition 2024） |
| [`task`](https://taskfile.dev) | 仓库任务入口 |
| libvips ≥ 8.17 + `pkg-config` | worker 处理核心；需带 libheif（HEIC）、libjxl、libultrahdr |
| libavif ≥ 1.1（带 aom）+ 头文件 | 服务端 AVIF 编码 |
| `cjxl` / `djxl`（libjxl 工具） | JPEG → JXL 无损重新打包，worker 必装（启动时检查）；测试需要 `djxl` |
| PostgreSQL、Redis、S3 兼容存储 | 运行时依赖 |

macOS（Homebrew 的 vips 已包含 libheif、libjxl、libultrahdr；libavif 也会作为依赖装上）：

```bash
brew install vips libavif jpeg-xl pkgconf go-task
```

Linux 发行版自带的 libvips 往往低于 8.17，需要从源码构建或使用较新的发行版；libavif 需安装开发包（如 `libavif-dev`）且编译时启用 aom；`vips --vips-config` 中 `UHDR`、`JXL`、`HEIC/AVIF` 三项应为 `true`。

`task doctor` 会打印各工具版本，缺少任何一项都会报错。

## 首次运行

```bash
task bootstrap                         # bun install + go work sync + cargo fetch
cp .env.example .env                   # 填写 DATABASE_URL、REDIS_URL、S3_*
task migrate                           # 建表（go run ./server/cmd/migrate）
task dev                               # API + orchestrator + worker + Web
```

打开 `http://localhost:3000`。

API 启动时默认不迁移（`AUTO_MIGRATE` 默认 `false`），`task dev` 也不会替你迁移：拉取到改了数据模型的代码后，先运行一次 `task migrate`。`.env` 指向的是哪个数据库，迁移的就是哪个，运行前确认。只在一次性的本地库上图省事时，才设 `AUTO_MIGRATE=true` 让 API 启动时迁移。

::: warning 表结构不兼容时
数据模型改动后迁移无法处理已有数据（例如新增的非空列）。开发库可以直接重建：

```bash
go run ./server/cmd/migrate -reset     # 删除全部应用表后重建，数据全部丢失
```

`-reset` 使用 `.env` 中的 `DATABASE_URL`，执行前确认它指向开发库。
:::

## 仓库布局

```text
.
├── server/                     # Go
│   ├── cmd/api/                # HTTP API
│   ├── cmd/worker/             # orchestrator（派发 / 收结果 / 恢复）
│   ├── cmd/migrate/            # 建表；-reset 重建
│   └── internal/
│       ├── api/                # 路由、handlers、中间件、响应封装
│       ├── compression/        # 压缩目标 target、多输出、搜索任务的产物键
│       ├── imageoptions/       # ImageOptions 的 Go 镜像、规范化、产物键
│       ├── models/ schema/     # GORM 模型与迁移
│       ├── services/           # auth / task / job / workflow / orchestrator / storage
│       ├── task/               # 队列契约（v2）
│       └── config/ pkg/s3/     # 配置与 S3 客户端
├── compute/                    # Rust
│   ├── crates/types/           # compute-types：ImageOptions 唯一定义、队列协议
│   ├── crates/imageops/        # compute-imageops：libvips 处理核心
│   ├── crates/optimize/        # compute-optimize：为压缩目标搜索 quality / distance
│   └── worker/                 # compute-worker：Redis/S3 消费者
├── web/                        # Nuxt 4（app/ 目录结构），沙盒用 wasm-vips
├── docs/                       # 本文档站（VitePress）；contracts/ 下有 Schema 与 fixtures
├── scripts/                    # 一致性测试与素材
└── Taskfile.yml
```

## 常用命令

```bash
task --list            # 全部任务
task dev               # API + orchestrator + worker + Web
task dev:backend       # 只启动后端三个进程
task check             # Go 编译、cargo check、vue-tsc、契约是否最新
task test              # go test + cargo test + vue-tsc
task test:fixtures     # 全部素材 × 六种格式（release 构建）
task test:consistency  # 服务端与浏览器产物一致性
task gen:types         # 修改 ImageOptions 后重新生成 Schema 与 TS 类型
task docs              # 文档站
```

Go 的数据库测试需要一个可丢弃的库：

```bash
TEST_DATABASE_URL='postgres://postgres@127.0.0.1:5432/lightyear_test?sslmode=disable' go test ./server/...
```

未设置时这些测试会跳过。

## 端口与配置

| 服务 | 默认地址 | 说明 |
| :--- | :--- | :--- |
| API | `http://localhost:8080` | `SERVER_ADDR` 优先于 `PORT` |
| Web | `http://localhost:3000` | Nitro 把 `/api/**` 代理到 `NUXT_API_BASE`（默认 `http://localhost:8080`，只取 scheme、主机与端口；运行时读取，改了不用重新构建；设在 Web 进程的环境变量或 `web/.env` 里） |
| PostgreSQL | `DATABASE_URL` | |
| Redis | `REDIS_URL`，默认 `redis://localhost:6379/0` | 会话、队列、取消标记 |
| S3 / R2 | `S3_ENDPOINT`、`S3_ACCESS_ID`、`S3_ACCESS_KEY`、`S3_BUCKET`、`S3_REGION`（空为 `auto`） | API 与 orchestrator（存储清理）都要；缺 `S3_BUCKET`、`S3_ACCESS_ID` 或 `S3_ACCESS_KEY` 时两者都拒绝启动 |
| 存储保留期 | `SOURCE_RETENTION_DAYS`、`OUTPUT_RETENTION_DAYS`，默认 30 天 | `0` 为永久保留，见[保留期与删除](/architecture/overview#保留期与删除) |
| 配额 | `QUOTA_STORAGE_BYTES`（默认 10 GiB）、`QUOTA_MONTHLY_UNITS`（默认 10000） | 每个用户的存储与每月处理单位，`0` 为不限，见[用量与配额](/contracts/http-api#用量与配额) |
| `/v1` 写请求限流 | `RATE_LIMIT_WRITE_PER_MINUTE`（默认 60）、`RATE_LIMIT_WRITE_BURST`（默认 30） | 每个用户的令牌桶，计数放在 Redis；`0` 关闭，见[限流](/contracts/http-api#限流) |

API 与 orchestrator 从 `server/.env`（没有则用根目录 `.env`）和环境变量读取配置；worker 读取当前目录的 `.env` 与环境变量，另有 `WORKER_MAX_SOURCE_BYTES`（默认 200 MB）、`WORKER_MAX_PIXELS`（默认 1 亿）与 `WORKER_AVIF_ENCODER`（`libavif` 或 `libvips`，默认 `libavif`）。完整列表见 `.env.example`。

URL 源由 worker 抓取，相关配置：

| 变量 | 默认 | 说明 |
| :--- | :--- | :--- |
| `WORKER_FETCH_ALLOW_CIDRS` | 空 | 逗号分隔的网段，额外允许抓取的地址（默认只允许公网地址）；非空时 worker 启动打 warning。`task dev` 默认设为 `127.0.0.0/8`，方便抓取本机起的测试服务；它只影响 URL 抓取，不影响 worker 访问 `S3_ENDPOINT` |
| `WORKER_FETCH_CONNECT_TIMEOUT_SECS` | `10` | 抓取的连接超时 |
| `WORKER_FETCH_READ_TIMEOUT_SECS` | `30` | 抓取时两次读到数据之间的最长间隔 |
| `WORKER_FETCH_TOTAL_TIMEOUT_SECS` | `120` | 整次抓取（含重定向与读取）的最长时间，超时按可重试的 `fetch_failed` 回报 |

抓取的大小上限沿用 `WORKER_MAX_SOURCE_BYTES`。

worker 收到 SIGTERM 或 SIGINT 后不再领取新 job，正在执行的 job 有 `WORKER_SHUTDOWN_GRACE_SECS`（默认 `30`）秒完成，超时则中止并以可重试的 `worker_shutdown` 回报，见[可靠性设计](/architecture/reliability#worker-侧)。API 与 orchestrator 也在这两个信号下退出：API 停止接受新连接，最多等 10 秒让进行中的请求完成；orchestrator 停止派发、结果处理与存储清理的循环，等正在进行的一轮结束后退出。

## 下一步

- [架构总览](/architecture/overview) · [请求链路](/architecture/request-flows) · [可靠性设计](/architecture/reliability)
- [ImageOptions](/contracts/image-options) · [处理核心](/compute/imageops) · [已知限制](/compute/limitations)
