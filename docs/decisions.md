# 决定记录

本页只记**做过的决定**：做了什么、为什么、放弃了哪些做法。其他页面描述现状；计划、进度与已知问题不在仓库里跟踪（见下文 2026-11-27 的决定）。

「来源」是做决定的日期，或原路线图的条目号（`N.M`，原文在 git 历史的 `docs/roadmap.md` 里）。改变一个决定时新增一行写新决定与理由，并在旧行注明被哪一行取代，不删旧行。

## 目标架构

```text
API / MCP ─▶ API 服务 ─▶ Postgres（唯一事实来源）◀── Orchestrator（领任务 / 派发 / 收结果 / 恢复）
                                                     │ XADD q:<class>          ▲ q:results
                                                     ▼                         │
                     image worker（Rust + libvips）· 以后：gpu / provider worker

浏览器 ──Web Worker──▶ wasm-vips（同一个 libvips，按需加载 AVIF/HEIF、JXL 模块）
```

- **Postgres 是唯一事实来源**；Redis Stream 只负责投递，worker 不连数据库，按执行类型分池、独立扩缩容。
- **执行所有权只看数据库 lease**：worker 收到即 ACK；没收到 RUNNING 心跳就原样重发同一 attempt，lease 过期就新建 attempt。产物按 attempt 隔离，重复执行无害。
- **一份参数规范 `ImageOptions`**：Web、API、MCP、worker、浏览器共用，只描述输出意图，源图信息由程序探测。规范化与产物键（hash(源文件 ID + 规范化参数)）只在 Go 侧计算，worker 收到的已是规范化参数。
- **前期只做异步**：`POST /v1/tasks` 返回 202，下游轮询或接收 webhook。
- **服务端与浏览器用同一个 libvips**：worker 用 Rust + [`rs-vips`](https://crates.io/crates/rs-vips)，浏览器用 wasm-vips。两端各有一份很薄的 `ImageOptions → libvips` 映射，用同一批素材做一致性测试。

## 范围与工程流程

| 来源 | 决定 | 依据与权衡 |
|---|---|---|
| 2026-10 | 线上无运行：不做灰度、不写数据迁移，直接重建表 | 只有本地开发。12.21 去掉旧的文件状态时同样没写迁移 |
| 2026-10 | 前期只做异步任务；CDN 式取图、AI 能力以后再加 | 负担小，结构已预留 |
| 2026-10 | Rust 工具链保持 nightly | 项目决定 |
| 7.2、7.4 | 工具缺失时失败而不是跳过：`task doctor` 检查 libvips ≥ 8.17、`cjxl`/`djxl`、Node ≥ 23.6 的版本；测试缺 `cjxl`/`djxl` 时失败 | 被跳过的测试看起来和通过一样，环境问题会被掩盖 |
| 12.18 | `AUTO_MIGRATE` 默认关闭，迁移只经 `task migrate`（`cmd/migrate`）显式执行 | 进程启动时不改表；开发配置指向共享的云端数据库 |
| 2026-11-27 | 计划、进度与已知问题改在 Linear 跟踪（项目 lightyear，团队 STA）：批次是有先后的里程碑，依赖用 blocked by 表示，需要用户拍板的项标 `Decision`。仓库里删除路线图的工作项文件与生成脚本，文档只描述现状，本页只记决定 | 仓库公开，全仓审查发现的未修复漏洞细节不能出现在公开的 issue 或文档里；Linear 自带状态、依赖、里程碑与看板，不用再自己维护校验与生成脚本，进度变化也不再产生提交。放弃：GitHub Issues（公开仓库的 issue 公开）；继续用仓库内工作项文件（同样公开，且要维护生成脚本） |

## 参数规范与产物键

| 来源 | 决定 | 依据与权衡 |
|---|---|---|
| 2.2、2.3 | Rust 类型是 `ImageOptions` 的唯一定义：由它生成 JSON Schema，TS 类型由 Schema 生成，`task check` 检查是否最新；Go 侧是手写镜像，与 Rust 跑同一份 fixtures | 参数规范只有一份来源；Go 的严格校验靠共享 fixtures 与 Rust 保持一致 |
| 4.1 | job 的输入先用单个 `source_file_id` 列，多输入的 AI 操作出现时再加 | 现有操作都只有一个输入 |
| 4.7 | 同一用户、同一源文件、同一规范化参数直接复用已有产物；产物键带 `image-options/vN` 前缀，默认值或规范化变了就升前缀 | 不重复计算；升前缀让旧参数语义下的产物不被误用 |
| 10.9 | `bit_depth`：AVIF/HEIC 可选 8/10/12，JXL 可选 8/16；未填时的默认不变，产物键前缀不变。JPEG → JXL 的 `cjxl` 旁路只在未指定或指定 8 时使用 | 12-bit 的解码支持有限（见[已知限制](/compute/limitations)），只在显式指定时输出 |
| 10.10 | JXL 暂不开放 10/12-bit | libvips 8.18 的 `jxlsave bitdepth` 写出的像素偏暗（10-bit 暗 64 倍，12-bit 暗 16 倍）。可选做法：等 libvips 修复，或像 AVIF 一样加 libjxl 的 C 包装层（浏览器沙盒无法同步） |

## 处理核心与编码

| 来源 | 决定 | 依据与权衡 |
|---|---|---|
| 2026-10 | 处理核心换成 libvips，退役自研 engine / CLI 编排 | 自研部分重写了 libvips 已有能力，且是缺陷集中处 |
| 2026-10 | worker 保留 Rust，绑定用 `rs-vips` | `libvips` crate 2.3.0 未生成 `jxlsave`、`uhdrload` 等操作；`rs-vips` 0.7（基于 libvips 8.18.1）冒烟测试通过：UltraHDR 缩略图保留 gain map、JXL、10-bit AVIF |
| 2026-10 | `dynamic_range=keep` 在输出格式无法携带 gain map 时输出 SDR 基础图，而不是报错 | 否则最常见的"手机照片转 AVIF"默认会失败；PQ/HLG 源图仍一律拒绝 |
| 3.3 | 启用 libvips 的 untrusted 拦截（PDF、SVG、OpenEXR、FITS 等加载器一律拒绝），单独放行 JXL；解码前按像素数拒绝，`fail_on=error` | 未受信任的解析器是攻击面；libjxl 也被标为 untrusted，但 JXL 是支持的格式 |
| 3.4 | JPEG → JXL 走 `cjxl` 无损旁路，`cjxl` 是 worker 必装项、启动时检查；`metadata=strip` 与 UltraHDR 源也走旁路 | 像素不重新编码，可逐字节还原原 JPEG（已用 `djxl` 验证）；UltraHDR 的 gain map 在重构数据里保留，`dynamic_range=sdr` 时不带 |
| 3.5 | PQ/HLG 源图（HEIF/AVIF `nclx`、PNG `cICP`）在入口一律拒绝；色调映射归入以后的 HDR 通道 | libvips 读取 HEIF/AVIF 与 PNG 时不保留 CICP，会把 PQ/HLG 码值当成 sRGB 写出，产物"成功"但颜色错误；明确报错比静默出错好 |
| 2026-10-27 | 编码平时走 libvips；服务端 AVIF 改为直接调用 libavif。默认速度档跟随实际调用的编码器：走 libvips 用 libvips 默认，走 libavif 用 libavif 默认（speed 6），走 libjxl 用 libjxl 默认（effort 7）；用户未填 `effort` 时不传 | [编码器对比](/engineering-notes/encoder-comparison)：JXL 经 libvips 与 `cjxl` 逐字节相同，没有理由绕开；AVIF 照片与 `avifenc` 持平，但 libvips `heifsave` 固定关闭 intrabc，截图大 13%–40%。默认值不自造映射，与所用库的文档一致 |
| 10.2 | 不限制 libavif 的最坏编码时间，保持 libavif 默认 | intrabc 在 speed 0–2 时开销大（2560×1392 截图 speed 1 为 16 秒，关闭 intrabc 为 4 秒，10 线程），但默认 speed 6 低于 1 秒，只有显式 `effort` 9–10 会进入这几档；超时由执行上限（12.2）兜底 |
| 10.7 | worker 级开关 `WORKER_AVIF_ENCODER=libavif\|libvips`（默认 libavif）只用于回退与对比，不进 `ImageOptions`、不开放给用户 | 实测 libavif 在照片上与 libvips 持平、截图上更小，JXL 两条路径逐字节相同，让用户选只会多出更差或相同的选项 |
| 12.9 | 每个 job 在 worker 自己启动的子进程里计算，取消或超出执行上限时杀掉整个进程组、等回收完再读下一条派发 | libvips 的 kill 标志停不下 libavif/aom 等编码器本身；端到端验证中一个被判超时的 AVIF 编码在后台又跑了 3 分 20 秒。代价是每个 job 多约 70 ms 的进程启动，需要时可预先启动下一个子进程 |
| 2026-12-01 | HDR 探测按容器结构读取：PNG 逐块读到 `IDAT` 为止，只看 `cICP` 块；HEIF/AVIF 读 `meta` 里 `pitm` 指定的主图像，经 `ipma` 找到它在 `ipco` 里的 `colr`（`nclx`）。文件没写主图像或它的属性关联时，`ipco` 里任一 `nclx` 是 PQ/HLG 就拒绝。服务端与浏览器两份实现逐条对应 | 原先在整个文件里搜 `cICP`、`colrnclx` 子串，要扫最大 200 MB，Exif、XMP 或像素数据里碰巧出现这些字节时会误拒；不采用只取 `ipco` 里第一个 `nclx` 的做法，因为带 gain map 等多图像的文件里，第一个属性不一定属于 libvips 解码的主图像；结构缺失时宁可多拒绝，也不把 PQ/HLG 当 sRGB 输出 |

## 浏览器沙盒

| 来源 | 决定 | 依据与权衡 |
|---|---|---|
| 2026-10 | 浏览器用 wasm-vips（0.0.19：核心 2.0 MB，AVIF/HEIF 1.25 MB，JXL 0.8 MB，gzip） | 与服务端同一个 libvips；需要跨源隔离，全站启用 COOP/COEP（`credentialless`），客户端路由进入沙盒时才是隔离状态 |
| 2026-10-12 | 浏览器沙盒暂不支持 HEIC（读写都不做），HEIC 只走服务端 | 官方 wasm-vips 以 `WITH_LIBDE265=OFF` 构建；自编带 libde265 的 wasm-vips 需维护构建且有 HEVC 专利风险；libheif-js 只出 8-bit，ICC/Exif/XMP 要自己从 ISOBMFF 解析透传，与服务端难以一致 |
| 6.7 | 浏览器端的已知缺口在 `task test:consistency` 里登记为预期失败 | wasm-vips 补上后测试会提示更新登记，缺口不会被遗忘 |
| 10.5 | 沙盒 AVIF 仍用 wasm-vips 编码：一致性测试不比较体积，有损 AVIF 的像素平均差阈值放宽到 3，无损 AVIF 要求完全相同 | 两个独立的有损 AV1 编码在 Q60 下彼此平均差约 2（各自与源图差约 2.8，无色偏）；服务端的 libavif 包装层是原生 C 代码，浏览器里没有对应物。两端 AVIF 体积不同登记在[已知限制](/compute/limitations#浏览器沙盒) |

## 压缩目标与多输出

| 来源 | 决定 | 依据与权衡 |
|---|---|---|
| 2026-11-13 | 压缩能力不进 `ImageOptions`，而是在 `image.convert` 上与 `options` 并列加可选 `target`（`max_bytes` / `min_ssimu2`）；格式必须由用户指定，不做多格式择优，按 `Accept` 协商留给以后的 CDN 式取图；搜索放在 `compute-imageops` 之外的新 crate（`compute-optimize`），结果回传 `resolved_options` | `ImageOptions` 保持单轮确定性指令，浏览器沙盒与 `test:consistency` 不受影响；最终产物必须与 `process(源图, resolved_options)` 逐字节相同 |
| 2026-11-13 | 一次任务支持"一份文件多种输出"（`outputs` 数组），每份输出对应一个普通 `image.convert` job，预设 `Workflow` 同步保存整组输出 | 复用现有产物复用、单 job 重试、取消、`PARTIALLY_FAILED` 聚合与并行 worker；单源图重复解码（主要是 HEIC）初期可接受，需要时再做单次解码多输出合并 |
| 2026-12-11 | 保存下来的输出方案只有一种对象 `Workflow`：单份输出就是 `outputs` 只有一项的 Workflow，以后的多步流程（STA-127）也在 Workflow 上扩展，不另设 Preset。界面、文档与 API 说明用同一个名字，不再混用"预设"与 Workflow（中文译名在清理写死文案时定下，全站只用这一个词）。控制台的参数表单只能表达单份输出，套用表单表达不了的 Workflow 时只显示摘要、按整个 Workflow 提交，不截取其中一份放进表单 | 只有一份输出的 Workflow 与 Preset 等价。单独的 Preset 只在"一份参数被多个 Workflow 引用"时有用，这个需求不存在，内联复制一份参数的代价很小；引用反而会让改一个 Preset 悄悄改变所有引用它的 Workflow，还得引入修订号与锁定。放弃：把现有对象改名为 Preset、以后另做 Workflow（多输出的 Preset 与一层的 Workflow 是同一件事的两种写法）；Preset 与 Workflow 并存、由 Workflow 引用 Preset（多一个概念，还要处理引用的版本） |
| 2026-11-13 | `target` 规则：给了 `quality`、`distance` 或 `lossless: true` 时不搜索、只检查；`format: png` 带 `target` 报 400；`max_bytes` 与 `min_ssimu2` 同在且都能满足时取刚达标的最小体积，冲突时体积优先；达不到目标时交付最小结果并标 `target_met: false`；`larger_than_source` 无条件按字节对比打标，不退回原图 | 避免隐式退回原图泄露默认 `strip` 的元数据或违背格式/缩放意图；保证与 `ratio`、`saved_ratio` 口径一致 |
| 2026-11-13 | 队列协议在 `v2` 上新增可选字段（`target`、`resolved_options`、`target_met`、`achieved`、`encode_rounds`、`compute_ms`）；第 1 期搜索任务共用 `q:image`，`Attempt` 记队列名、编码轮数与耗时 | 尚无线上运行，可直接在 `v2` 上向后兼容扩字段；`Attempt` 已按次记录队列，做 `min_ssimu2` 或出现队头阻塞时只需按配置改投独立队列 |
| 11.4 | 不搜索的 job 与普通转换共用 `image-options/v2` 产物；需要搜索的 job 用新前缀，哈希源文件 + 规范化参数 + `target` + 搜索算法版本 | 不搜索的结果与普通转换完全相同，可以共用；搜索算法改了就不会复用旧的搜索结果 |
| 11.7 | 搜索二分 `quality`（1–100，约 7 轮）或 JXL `distance`（0.1–25，精度 0.05，约 9 轮），从所有试过的结果里挑最优；JPEG → JXL 满足旁路条件（无缩放、`color=keep`、位深 ≤ 8）时先试 `cjxl` 无损旁路，命中则 `resolved_options` 记 `lossless: true` | 轮数决定成本，与配额预占（7 / 9 单位）对应；旁路命中时无损且不必搜索 |

## 调度、队列与可靠性

| 来源 | 决定 | 依据与权衡 |
|---|---|---|
| 4.5 | 取消只是尽力而为：提交后经 `cancel:attempt:<id>` 通知 worker，迟到的结果因任务已不在 PROCESSING 而被忽略 | 执行所有权只看数据库 lease，Redis 只负责通知 |
| 2026-11-23 | 把 outbox 从 `attempts` 拆成独立的 `outbox_messages`：首次派发和 `StartTimeout` 重发都在事务中写一条消息，由每秒运行的投递循环补发；`attempts` 删掉 `dispatched_at`，保留 `payload` 作为该次执行派发内容的记录（取代 4.3 中"attempt 行充当 outbox"） | 一个 attempt 只有一个 `dispatched_at`，表示不了"又要发一次但还没发出"，所以重发不经过 outbox，一次失败就要再等 10 分钟；拆开后两类发送有同样的保证，发送记录可查，未发送消息的扫描与 attempts 的历史量无关，以后别的消息（如 webhook）可以复用同一条路径 |
| 2026-11-25 | 队列与会话只支持标准 Redis，不再为 Upstash 等兼容实现确认或适配命令差异 | 12.13 等依赖 Streams 的完整语义（如 `XINFO GROUPS` 的 `last-delivered-id`）；为兼容实现逐条确认与降级的成本高于部署标准 Redis |
| 12.1 | 按用户公平派发：每个用户同时 `PROCESSING` 的 job 数有上限（默认 8），领取时在用户之间轮询；按用户的部分索引与 advisory lock 保证多实例下不超限、不重复派发 | 一个用户的大批量任务不能占满所有 worker。交互与批量优先级留作后续 |
| 12.2 | 单个 attempt 有执行上限：普通 10 分钟、搜索 30 分钟，从 `started_at` 起算，心跳续租不越过上限 | 卡住或过慢的编码不会无限期占用 worker；搜索要跑多轮，上限更长 |
| 12.13 | `StartTimeout` 到期时先判断派发是否仍在排队（`XRANGE` 加 `XINFO GROUPS` 的 `last-delivered-id`），仍在排队只续租不重发；Redis 出错时也只续租 | 积压不等于丢失，积压时重发只会让队列更长。剩余：积压超过 10 万条时被 `MAXLEN` 裁掉的派发要等下一个 `StartTimeout` 才重发 |
| 12.14 | 同一 attempt 的副本不覆盖已发布的产物：`COMPLETED` 提交后写取消标记，不做条件写 | 未开始的副本跳过、运行中的约 3 秒内被杀。接受的剩余窗口：副本在标记写入前已传完，或在队列里等了超过标记的 24 小时 |
| 12.20 | job 状态转换只有一份实现：所有转换都经 `jobstate.Run`/`Tx`，检查起始状态与 task 锁，写回前用 `jobstate.Check` 校验字段规则 | 起始状态、字段规则与 task 聚合只在一处，测试结束时对库里全部 job 跑 `Check` |
| 12.22 | 周期任务（存储清理）放在 orchestrator，API 只处理请求；有测试保证 `cmd/api` 不引入 `lifecycle`/`orchestrator` 包 | API 可以随请求量扩缩，不会每个实例都跑一份清理。已知：多个 orchestrator 实例各跑一份清理，可以并发，只是重复劳动 |

## 对外 API 与 MCP

| 来源 | 决定 | 依据与权衡 |
|---|---|---|
| 9.5 | URL 作为源：只允许 `http`/`https`；在 HTTP 客户端的 resolver 里按 IP 白名单检查（默认只放行全局可路由的公网单播地址，另放行 `WORKER_FETCH_ALLOW_CIDRS`），连接只用检查过的地址；重定向最多 3 跳，每跳同样检查 | 防 SSRF，且 DNS rebinding 无效。私有桶的图用预签名 URL。暂不做：域名白名单、存储连接器、私有网络接入、按内容哈希复用 URL 源产物（有需求再加） |
| 9.10 | 有未结束 job 的任务删除时返回 409，不自动取消；产物按 job 引用计数，仍被其他任务复用的保留；源文件不随任务删除 | 删除不可撤销，取消只是尽力而为，调用方应显式先取消 |
| 2026-11-18 | MCP 只支持 API Key（`Authorization: Bearer`），OAuth 另立一项 | 主流 Agent / Harness 都能给 MCP 服务器配置请求头，不支持的是少数；API Key 已有 scope、吊销与只存哈希，OAuth 要做授权服务器、同意页与客户端注册，等出现只支持 OAuth 的重要客户端再做 |
| 2026-11-18 | MCP 用官方 Go SDK，挂在 API 进程的 `/mcp`，工具直接调用 task / upload 服务与 `/v1` 的错误映射，不另起进程、不加业务逻辑 | SDK 负责协议版本协商与 JSON-RPC；鉴权用它的 `RequireBearerToken` 接 apikey 服务；与 `/v1` 共用限流桶、配额与幂等键，只是另一个入口 |
| 2026-11-18 | MCP 无状态、只回 JSON（不用 SSE、不做进度通知与 tasks 扩展）；`get_task` 的 `wait_seconds`（0–30，默认 0）在服务端每秒读一次库，任务结束或等满即返回 | 多实例不需要会话粘滞；30 秒低于常见客户端的工具调用超时；等待的代价只是每秒一次按主键查询 |
| 2026-11-18 | MCP 工具结果用 `structuredContent` + `outputSchema`（即 `/v1` 的表示）并附 JSON 文本；`options` 的 Schema 嵌入生成的 ImageOptions JSON Schema（Go 侧嵌入副本，`task gen:types` 同步、`task check` 检查），输入 Schema 去掉可为 `null` 的类型数组与 Rust 整数 `format` | 参数规范只有一份；单一类型方言（如 Gemini 函数声明）的客户端也能用 |
| 2026-11-18 | MCP 不提供 resources 与 prompts；错误作为工具结果（`isError` + `/v1` 的 `code`、`message`、`details`，限流的等待秒数放在 `details.retry_after`），不用 JSON-RPC 错误 | 三个工具覆盖整个流程；工具结果里的错误 Agent 能读到并自行处理，JSON-RPC 错误多半只显示给用户 |
| 2026-11-18 | MCP 没有上传 complete 这一步：`submit_task` 遇到 `UPLOADING` 的文件时从存储确认对象（分片须从 1 连续且总大小等于申报值）再完成 | 少一次工具调用，Agent 也不必记录分片 ETag；对象不完整时返回 `error.param.invalid`，补传后重提即可 |
| 2026-11-25 | `/v1` 与 `/api` 共用同一个响应信封，不改用 RFC 9457；成功码只有 `ok`，错误靠 `error.*` 码区分；列表统一用页码分页 | 一套信封让前端、`/v1` 调用方与 MCP 的错误字段（`code`、`message`、`details`）保持一致；成功时接口与 HTTP 状态已说明结果，细分成功码没有调用方使用；草稿最多保留 7 天、任务列表按页翻，页码分页足够 |
| 2026-12-01 | service 错误到 HTTP 状态、错误码与 `details` 的映射只在 `server/internal/api/apierr` 写一份，`/api`、`/v1`、`/mcp` 都调用它；`/api` 因此改用 `/v1` 的码：幂等冲突 `409 error.idempotency.conflict`、重试未结束的 job `409 error.task.conflict`、上传 `key` 或 `uploadId` 不符 `404 error.file.not_found`（原为 `403`）。`status` 与 `filename` 的校验移进 task 与 upload service | 两份 switch 已经漂移（同一错误在两条路由上码不同，`/api` 漏掉 `status` 与 `filename` 校验），前端与 `/v1` 调用方看到的错误应当一样；只有一份时，新增 service 错误不会在一条路由上掉成 500；`404` 不暴露别人的上传是否存在。放弃：`handlers` 直接调用 `v1` 的映射（`/api` 会依赖 `/v1` 的表示）；保留两份并加一致性测试（仍要改两处） |
| 2026-12-01 | 客户端能看到的错误码（信封的 `error.*` 码与 job 的 `error_code`）只在 Go 的 `server/internal/api/errorcodes` 列一份：码、HTTP 状态、类别、是否可重试；Web 端的 `web/app/lib/types/error-codes.ts` 由它生成并进 `task gen:types` / `task check`。删掉从未发出的 `error.param.malformed`、`error.queue.enqueue_failed`、`error.database.unavailable`、`error.queue.unavailable` | 前端手写的表已经漂移（指向已删除的码、`internal_error` 的可重试标记与后端相反）；Go 一侧有测试把表与发出错误的代码对上（API 码按调用点的状态与码，job 码按 `error.rs` 与 orchestrator），生成后前端漏写某个码的文案会在类型检查时失败；这张表也是对外错误码文档（STA-104）的来源。放弃：以 Rust 为源（API 码在 Go）；手写 TS 表加一致性测试（仍要改两处）；保留未发出的码（客户端无从遇到，只会误导） |
| 12.25 | 唯一约束冲突按 SQLSTATE 23505 判断（`pkg/dberr.IsUniqueViolation`），Redis 错误用 go-redis 的 `HasErrorPrefix`，不比较错误字符串；不开 GORM 的 `TranslateError` | 错误字符串随驱动与版本变化；按错误码判断只匹配真正的那类错误 |

## 项目与任务分层

| 来源 | 决定 | 依据与权衡 |
|---|---|---|
| 2026-12-03 | 在 Task 之上加长期存在、没有结束的 `Project`：`Project 1:N Task 1:N Job`，每个 Task 必须属于一个项目，`tasks.project_id` 创建后不可变；每个用户有唯一的默认项目（部分唯一索引保证，注册与 OAuth 首次登录时创建），不能删除；只能删除没有任务、且没有未吊销 API Key 指向的项目。取代 2026-11-18 "不引入组织 / 项目层级"中的项目部分，配额仍只按 `User` | API 与 MCP 调用方常常一张图提交一个 task，且断断续续，没有"一批"的开始和结束；只靠 task 无法整理，任务列表会被单图 task 刷满。放弃：task 上加 `label` 字符串（打错字就多一组，不能重命名，绑不到 key 上）；有开始和结束的 Batch（断续流量没有结束）；task 可追加 items（幂等、聚合状态、重试、删除都要重写）；页面按来源与时间折叠（靠猜，`/v1` 拿不到分组）；只调高 100 项上限（解决不了断续流量）；第一期就做归档（以后加可空的 `archived_at` 即可，向后兼容） |
| 2026-12-03 | 分层的含义：Task 是提交单位（一次请求、一个 ID、幂等、聚合状态、取消与删除），保持不可变；Job 是一次算子执行（0..N 个输入加一份参数，产出 0..M 个结果，`image.convert` 是一进一出的特例），调度、重试、复用、计费都按 Job；页面上的一行是请求里的一项，Job 记 `item_index`（提交时 `items` 的下标）。以后的流水线只放在 Task 内部、只用于提交时确定的流程，不做跨 Task 的自动编排；需要人工挑选再继续处理时，用选中的产物文件新建 Task | 单图 task 多不是问题：页面不按 task 呈现，每张图只多一行，调度按 job。`item_index` 事后无法还原（指纹会对 items 排序），同一文件在一次请求里出现两次也只能靠它分行；一行按 `(task_id, source_file_id)` 定义的话，合成与生图不成立。跨 Task 编排会让 Task 失去"一次提交、一个完整生命周期"，等待人工挑选的 Task 会长期占着预占配额与文件 |
| 2026-12-03 | 提交任务的项目依次取请求里的 `project_id`、API Key 的 `default_project_id`、用户的默认项目；幂等指纹包含解析后的 `project_id`；Task 记录来源（`web` / `api` / `mcp`）与 `api_key_id`，`usage_records` 记录 `project_id`。Key 只带默认项目，不限制访问其他项目；秒传与产物复用仍按用户 | 指纹不含项目时，同一个幂等键换项目提交会返回旧项目的 task。来源、key 与用量的项目在任务物理删除后无法补记，所以写入时就记下；`jobs.project_id` 能从 task 推出，不冗余。放弃：第一期就让绑定项目的 key 只能访问该项目（权限检查要覆盖所有接口，以后作为单独的选项加）；文件按项目归属、秒传与复用按项目隔离（同一张图存两份、扣两次存储配额，上传时就得选定项目）；`?updated_after=` 增量轮询（时钟差、事务提交乱序与物理删除会漏数据） |

## 计量、配额与限流

| 来源 | 决定 | 依据与权衡 |
|---|---|---|
| 2026-11-18 | 计量单位是"处理单位"，一次成功处理按实际 `encode_rounds` 计（普通转换为 1）；创建时按估算预占（体积目标搜索 7、JXL 搜索 9、其余 1，给了 `quality`/`distance`/`lossless` 的目标只检查，按 1），完成后按实际轮数结算 | 编码是主要成本，搜索的成本随轮数变化，固定按 8 算会多收或少收；预占让并发提交和长时间运行的搜索也受上限约束 |
| 2026-11-18 | 复用已有产物、失败的 attempt、URL 下载都记录但不计单位；下载的文件计入存储 | 复用和失败没有给用户带来新产物；下载成本主要是存储，已由存储配额覆盖 |
| 2026-11-18 | 用量记成一事件一行的 `usage_records`，`(attempt_id, kind)` 唯一、无外键，暂时永久保留；不做按天汇总表 | 能幂等写入、能对账；按天和按月都是查询时汇总，量大了再加汇总表 |
| 9.7 | 用量只记产物像素，不记源图像素 | 源图像素要改队列协议才能回传，暂不需要 |
| 2026-11-18 | 配额只按 `User`，不引入组织 / 项目层级；全局默认值加按用户覆盖列（存储 10 GiB、每月 10000 单位，本地开发同样启用），月份按 UTC 自然月，job 算在完成的月份 | 目前没有多人协作的需求，加层级前先看实际用法。项目层级部分已被 2026-12-03 引入 `Project` 一行取代，配额仍只按 `User` |
| 2026-11-18 | 超出配额返回 `403 error.quota.exceeded`（`details` 带 `quota`、`limit`、`used`、`reserved`、`requested`），限流返回 `429 error.rate_limit.exceeded` + `Retry-After`；已接受的任务照常跑完 | 配额不会因等待而恢复，限流等几秒即可，客户端需要区分；中途停掉已接受的任务对用户更糟 |
| 2026-11-18 | 限流按用户（不是按 key）、按请求次数，只限 `/v1` 的写入口；Redis 只计数，不可用时放行 | 防止一个用户换 key 绕过；用量的事实来源是 Postgres，限流失效不影响计量和配额 |
| 2026-11-18 | 存储配额是软限制：上传按"已用 + 申报大小"检查，产物不检查，已满后拒绝新的上传与任务 | 产物大小在处理前未知；中途因存储失败的任务比略超配额更难处理 |
| 2026-11-30 | 上传大小上限 `MAX_UPLOAD_BYTES`，默认 200 MiB（与 worker 的 `WORKER_MAX_SOURCE_BYTES` 相同），超出返回 `400 error.param.invalid`；`0` 或非法值也用默认，不表示不限。上传 `init` 在同一个事务里先取按用户的配额锁（与创建任务的配额检查同一把），再检查存储配额、写 `UPLOADING` 占位行和草稿，提交后才调存储；签名失败时经 `services/lifecycle` 删掉占位文件 | 检查和占用不在同一把锁里时，同一用户的并发 `init` 读到同一个"已用"，都能通过。存储调用放在提交之后，锁只在几条 SQL 期间持有，不会被网络往返拖住。超过 worker 下载上限的文件反正处理不了；有了上限，一次 `init` 最多签 40 个分片。放弃的做法：按需签分片（属于"简化上传"，STA-105）；像配额那样用 `0` 表示不限（上限约束的是单次 `init` 的工作量和溢出）；用 `SERIALIZABLE` 隔离代替锁（要处理重试，且与任务的配额检查不互斥） |

## 认证与安全

| 来源 | 决定 | 依据与权衡 |
|---|---|---|
| 12.10 | 所有 500 只返回 `details.request_id`，内部错误只写日志 | 内部错误可能包含 S3 响应或 SQL 错误 |
| 12.11 | OAuth 只按 `(provider, provider_account_id)` 找绑定，不按邮箱合并账号；没有绑定且邮箱已被占用时拒绝。GitHub 只取已验证邮箱，Google 要求 `email_verified` | 密码注册不验证邮箱，按邮箱合并会让人先用别人的邮箱注册、再等对方 OAuth 登录时接管账号。代价：没有手动绑定第三方账号的入口 |
| 12.12 | 会话 ID 只放在 HttpOnly 的 `session_id` cookie，登录响应不带 token，`/api` 不接受 Bearer 会话；`/api` 的写请求要求 `Origin` 与 `FRONTEND_URL` 严格相等；`/v1`、`/mcp` 不检查 `Origin` | 页面脚本拿不到会话 ID；cookie 认证需要防 CSRF，API Key 认证不需要 |

## 存储与文件

| 来源 | 决定 | 依据与权衡 |
|---|---|---|
| 12.3 | 源文件与产物默认保留 30 天，可按用户覆盖；复用产物与秒传只选剩余保留期过半的文件 | 避免复用到马上要被删的文件 |
| 12.21 | 文件删除只有一套模型：删除文件、草稿、任务产物与中止上传都经 `services/lifecycle`，先改为 `DELETED` 再删对象，失败重试 | 只有一条路径会删对象；数据库先标记，对象删除失败也能重试 |

## 前端

| 来源 | 决定 | 依据与权衡 |
|---|---|---|
| 2026-11-25 | 前端的服务端数据用 TanStack Query；日期时间只用 Temporal、禁止 `Date`，运行环境没有原生 Temporal 时才动态加载 polyfill；虚拟滚动只用于可能超过约 500 行的列表 | 任务列表、详情与首页共用任务数据，需要按状态轮询、后台暂停与写操作后统一失效；统一用 Temporal 避免 `Date` 的解析与时区歧义，按需加载让已支持 Temporal 的环境不多下载 polyfill；现有列表要么分页、要么不超过 200 行 |
| 2026-12-11 | 项目是一级导航：侧边栏顶部（logo 与「新建任务」之间）放当前项目切换器，只有一个项目时也显示；当前项目决定任务页、新建任务与概览，存在 cookie 里，服务端渲染与浏览器一致，指向已删除或别人的项目时回落到默认项目；项目管理在 `/projects`，不在账户菜单里。本地转码与用量不受当前项目影响 | 项目是任务的容器，大多数用户只有一个项目，切换器藏起来就等于在主流程里看不到项目。放弃：项目管理放在账户菜单里（与 API Keys、用量并列，像一个无关紧要的账户设置）；只有一个项目时隐藏切换器（单项目用户永远看不到项目）；任务页与新建任务页各自带项目选择（两处状态不一致，概览无处可选） |
| 12.26 | Nitro 代理的后端地址在运行时读取（`NUXT_API_BASE`），用服务端路由转发而不是构建时固定的路由规则；原样转发 `Origin` 与 Cookie，重定向交给浏览器 | 改后端地址不用重新构建；API 的 `Origin` 检查与 OAuth 回调的 303 都依赖原样转发 |
