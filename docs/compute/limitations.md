# HDR 与已知限制

本页列出当前**明确不支持**或**行为与直觉不同**的地方。做过的取舍见[决定记录](/decisions)。

## HDR

当前只处理 SDR 管线，HDR 分两类对待：

| 源图 | 例子 | 行为 |
| :--- | :--- | :--- |
| 单层 HDR（传递函数为 PQ 或 HLG） | HDR AVIF/HEIC、带 `cICP` 的 PNG | **拒绝**（`unsupported_input`），`dynamic_range` 为 `keep` 或 `sdr` 都一样 |
| SDR 基础图 + gain map | UltraHDR JPEG（含 Apple/Google 手机照片） | 输出 JPEG 且 `dynamic_range=keep`：保留 gain map，随缩放同步缩放；其他格式或 `sdr`：输出 SDR 基础图 |
| 带 gain map 的 AVIF/HEIC | iPhone HEIC、AVIF `tmap` | libvips 只读主图像：基础图是 SDR 时按 SDR 输出（gain map 丢失）；基础图本身是 PQ/HLG 时按上一行拒绝 |

拒绝 PQ/HLG 的原因：libvips 读取 HEIF/AVIF 与 PNG 时不保留 CICP，PQ/HLG 码值会被当成 sRGB 写出，产物"成功"但颜色完全错误。在有色调映射之前，明确报错比静默出错好。

探测只读取携带传递函数的结构：PNG 逐块读到 `IDAT` 为止，只看 `cICP` 块；HEIF/AVIF 读取主图像（`pitm`）经 `ipma` 关联到的 `colr`（`nclx`）属性；文件没写这些关联时，看 `ipco` 里所有的 `nclx`。Exif、XMP 或像素数据里碰巧出现的相同字节不影响判断。

## 像素上限

上限（默认 1 亿像素，worker 用 `WORKER_MAX_PIXELS` 调整，浏览器沙盒固定 1 亿）**按源图和输出分别计算**，任一超过就拒绝（`unsupported_input`）。输出尺寸在解码前按实际处理的规则算出：先按 EXIF 转正，再按 `fit`/`enlarge` 缩放；`inside` 只给一边时，另一边视为 1000 万。所以小图也不能靠放大绕过上限，例如 1×1 源图 `fill` 到 16384×16384（约 2.7 亿像素）会被拒绝，而 100×100 放大到 2000×2000 照常处理。宽或高为 0 的源图同样拒绝。

## 服务端

- **元数据**：`metadata=keep` 保留 EXIF、XMP、IPTC；方向一律烘焙进像素。不支持只保留其中一部分。
- **JPEG 输出**：总是 8-bit；带 alpha 的源铺在白底上。
- **PNG 输出**：位深跟随源图（8 或 16），不能指定。
- **JXL 位深**：只能指定 8 或 16，不能指定 10 或 12（libvips 8.18 的 `jxlsave` 在这两档写出的像素偏暗）。浮点源不指定位深时输出 32-bit 浮点；指定 8 或 16 时转成整数，0–1 以外的值（超出 SDR 的高光）被截断，带 ICC 的浮点源按 scRGB 处理。
- **12-bit AVIF/HEIC**：需要 AV1 Professional profile 或 HEVC 范围扩展，很多解码器（含硬件解码与 Apple 的 HEIC）只支持 8 与 10 bit。
- **动图**：只处理第一帧。
- **JPEG → JXL 直接转码**：只在"无损、不缩放、`color=keep`"时走 `cjxl`；其他组合是普通的像素编码。只有再加上 `metadata=keep`（默认是 `strip`）才可逐字节还原；UltraHDR 源在 `dynamic_range=sdr` 时也不可还原。
- **AVIF 的 Exif**：服务端 AVIF 写入源图 Exif 时只把方向改为 1，不像 libvips 那样更新尺寸字段，也不会给没有 Exif 的源图补一个。
- **UltraHDR → JXL**：JXL 只显示 SDR 基础图；gain map 只存在于重构数据里，用 `djxl` 还原成 JPEG 后才回来。

## 浏览器沙盒

沙盒用 wasm-vips（与服务端同一个 libvips），差异来自 wasm 构建本身：

| 限制 | 影响 |
| :--- | :--- |
| 需要跨源隔离（`SharedArrayBuffer`） | 全站响应头为 COOP `same-origin` + COEP `credentialless`。Safari 不支持 `credentialless`，沙盒在 Safari 中不可用 |
| 没有 HEVC 编解码器 | HEIC 既不能读也不能写；沙盒不提供 HEIC 输出，文件选择器不接受 HEIC |
| JXL 解码器拒绝带 Exif/XMP box 的文件 | 这类 JXL 无法作为沙盒输入（报 `JxlDecoderProcessInput`） |
| 没有 `cjxl` | JPEG → JXL 无损会重新编码像素，结果无损但不可逐字节还原 |
| AVIF 用 libvips `heifsave` 编码 | 服务端用 libavif。像素一致，但截图类 AVIF 在沙盒里大 13%–40%；不填 `effort` 时沙盒为 speed 5，服务端为 speed 6 |
| 首次使用需要下载 wasm | 核心约 2.0 MB，AVIF/HEIF 模块 1.25 MB，JXL 模块 0.8 MB（gzip） |

以上差异在 `scripts/consistency.ts` 中登记为预期失败；wasm-vips 补上某项后，测试会提示更新代码与本页。
