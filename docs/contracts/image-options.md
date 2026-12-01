# ImageOptions 契约

`ImageOptions` 描述一次图像任务的**输出意图**，由 Web、API、MCP、worker 和浏览器沙盒共用。源图的色彩空间、位深、方向、HDR 等一律由程序探测，不出现在参数里。

| 位置 | 作用 |
| :--- | :--- |
| `compute/crates/types/src/image_options.rs` | 唯一定义（Rust），含跨字段校验与规范化 |
| `docs/contracts/schemas/image-options.schema.json` | 由 Rust 类型生成的 JSON Schema |
| `docs/contracts/fixtures/image-options.json` | Rust 与 Go 共同运行的用例：合法输入的规范化结果、必须拒绝的输入 |
| `docs/contracts/fixtures/compression-target.json` | 体积目标 `target`（`{max_bytes}`）的同类用例，Rust（`compute/crates/types/tests`）与 Go（`server/internal/compression`）共同运行 |
| `server/internal/imageoptions` | Go 侧解码、校验、规范化与产物键 |
| `web/app/lib/types/image-options.ts` | 由 Schema 生成的 TS 类型 |

修改规则时同时更新 Rust 类型与 fixtures，然后执行 `task gen:types`；`task check` 会检查 Schema 与 TS 类型是否为最新。

## 字段

| 字段 | 取值 | 默认 | 说明 |
| :--- | :--- | :--- | :--- |
| `format` | `avif` `jxl` `webp` `jpeg` `png` `heic` | 必填 | |
| `quality` | 1–100 | AVIF/HEIC 60，JXL/WebP 80，JPEG 82（给了 `distance` 时不填） | 不能与 `lossless` 同用；PNG 没有该项 |
| `distance` | 0.1–25，最多两位小数 | 不填 | 仅 JXL：直接指定 libjxl 的 Butteraugli distance，越小越清晰，1.0 约为视觉无损。不能与 `quality`、`lossless` 同用（distance 0 即无损，用 `lossless` 表示）。`quality` 本身也是经 libvips 按 libjxl 的公式换算成 distance 的（Q ≥ 30 时为 `0.1 + (100 − Q) × 0.09`，Q100 为 0 即无损），所以 Q80 与 distance 1.9 编出的文件逐字节相同 |
| `lossless` | bool | `false` | JPEG 不可用 |
| `effort` | 1–10 | 编码器自身的默认 | 1 最快，10 体积最小；JPEG 没有该项。不填时不传给编码器，各格式的默认见[转码链路](/compute/pipeline#每种格式由谁编码) |
| `resize` | `{width?, height?, fit, enlarge}` | 不缩放 | 宽高 1–16384，至少给一个；`fit` 为 `inside`（默认）/`cover`/`fill`，后两者需同时给宽高；`enlarge` 默认 `false` |
| `color` | `keep` `srgb` | `keep` | `keep` 保留源 ICC、不转换像素；`srgb` 转换并标记为 sRGB |
| `dynamic_range` | `keep` `sdr` | `keep` | `keep`：输出格式能携带 gain map 时保留（目前是 UltraHDR JPEG → JPEG），否则输出 SDR 基础图；`sdr`：总是去掉 gain map。PQ/HLG 源图两种取值都会被拒绝，见[已知限制](/compute/limitations#hdr) |
| `metadata` | `keep` `strip` | `strip` | EXIF、XMP 与 IPTC；ICC 由 `color` 决定。方向一律烘焙进像素 |
| `chroma` | `420` `444` | 自动 | 仅 AVIF/HEIC/JPEG，不能与 `lossless` 同用 |
| `bit_depth` | AVIF/HEIC：`8` `10` `12`；JXL：`8` `16` | 跟随源图（AVIF/HEIC：8-bit 源 → 8，更高位深 → 10；JXL：8-bit 整数、16-bit 整数或 32-bit 浮点，与源相同） | 仅 AVIF/HEIC/JXL。对 JXL 的浮点源指定位深会转成整数，0–1 以外的值被截断 |

键名区分大小写，必须与上表完全一致（`FORMAT`、`Quality` 都是未知字段）；同一个键出现两次也会被拒绝。未知字段、默认字段写成 `null` 都会被拒绝；可选字段（`quality`、`distance`、`effort`、`resize`、`chroma`、`bit_depth`）写 `null` 等同于未填写。这些规则对 `resize` 内部、以及 `target`（`max_bytes` 必须是正整数，不能为 `null`）同样适用。Go 侧用 `server/internal/pkg/strictjson` 按 Rust（serde 的 `deny_unknown_fields`）的行为解码。

## 规范化与产物键

规范化会先校验，再把所有默认值显式填上，因此"省略默认值"和"显式写出默认值"得到相同结果。`effort` 例外：它的默认是编码器自己的，规范化后仍为未填写，显式写出的任何值都是另一种意图。`distance` 原样保留，不与 `quality` 互相换算：给了 `distance` 就不再补默认 `quality`。它在各实现内部以百分位整数保存，JSON 中整数值写成 `2` 而不是 `2.0`，以保证 Rust 与 Go 写出相同的字节。存库和派发给 worker 的都是规范化后的参数。

产物键只在 Go 侧计算：

```text
sha256("image-options/v2\n" + 源标识 + "\n" + 规范化参数的 JSON)
```

源标识必须指向内容本身：目前用源文件 ID（相同内容上传时会合并为同一文件记录）；客户端上报但未经校验的哈希不能使用。

同一用户、同一源图、同一意图的任务据此复用已有产物。规范化规则或默认值发生变化时，需要提升前缀中的版本号（v2：`effort` 不再默认填 5）。
