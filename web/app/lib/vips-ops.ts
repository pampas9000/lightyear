// Browser twin of compute/crates/imageops: applies ImageOptions with
// wasm-vips. Keep the two in step; both follow docs/contracts/image-options.md.
// Differences (checked by scripts/consistency.ts):
// - there is no cjxl here, so lossless JPEG -> JXL re-encodes pixels instead of
//   repacking the JPEG;
// - wasm-vips has no HEVC codec: HEIC can be neither read nor written;
// - its JPEG XL decoder rejects files carrying an Exif or XMP box.
import type VipsModule from 'wasm-vips'
import type { ImageOptions, OutputFormat, Resize } from '~/lib/types/image-options'
import { DEFAULT_QUALITY, FORMATS } from '~/lib/image-options'

type Vips = Awaited<ReturnType<typeof VipsModule>>
type Image = InstanceType<Vips['Image']>

export interface ProcessResult {
    bytes: Uint8Array
    mime: string
    width: number
    height: number
}

export interface Probe {
    width: number
    height: number
    format: string
}

export const MAX_PIXELS = 100_000_000
export const BROWSER_FORMATS = FORMATS.filter((f) => f !== 'heic')
const UNBOUNDED = 10_000_000
const KEEP = { exif: 1, xmp: 2, iptc: 4, icc: 8, gainmap: 32 }

const MIME: Record<OutputFormat, string> = {
    avif: 'image/avif',
    heic: 'image/heic',
    jxl: 'image/jxl',
    webp: 'image/webp',
    jpeg: 'image/jpeg',
    png: 'image/png',
}

/** libvips errors arrive as `WebAssembly.Exception` with `message: [type, text]`. */
export function errorMessage(err: unknown): string {
    const message = (err as { message?: unknown } | null)?.message
    if (Array.isArray(message)) return String(message[1] ?? message[0]).trim()
    return typeof message === 'string' ? message : String(err)
}

/** CICP transfer characteristics: SMPTE ST 2084 (PQ) and ARIB STD-B67 (HLG). */
const HDR_TRANSFERS = [16, 18]
const PNG_SIGNATURE = [0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a]

/**
 * Whether the source carries a PQ or HLG transfer, which libvips would write
 * back as sRGB. Reads only the structure that carries it: the PNG `cICP`
 * chunk, and the HEIF `colr` (`nclx`) property of the primary item. Mirrors
 * compute/crates/imageops/src/probe.rs; keep the two in step.
 */
export function hasHdrTransfer(input: Uint8Array, loader: string): boolean {
    let transfers: number[] = []
    if (loader.startsWith('heifload')) {
        transfers = heifTransfers(input)
    } else if (loader.startsWith('pngload')) {
        const transfer = pngTransfer(input)
        if (transfer !== undefined) transfers = [transfer]
    }
    return transfers.some((t) => HDR_TRANSFERS.includes(t))
}

/**
 * The transfer of the `cICP` chunk: primaries u8, transfer u8, matrix u8,
 * range u8. The chunk must precede `IDAT`, so the walk stops there.
 */
function pngTransfer(input: Uint8Array): number | undefined {
    if (input.length < 8 || PNG_SIGNATURE.some((b, i) => input[i] !== b)) return undefined
    let rest = input.subarray(8)
    for (;;) {
        // Length u32, type, data, CRC u32.
        const length = readU32(rest, 0)
        if (length === undefined || rest.length < 8) return undefined
        const kind = fourCC(rest, 4)
        const end = length + 12
        if (end > rest.length) return undefined
        const data = rest.subarray(8, end - 4)
        if (kind === 'cICP') return data[1]
        if (kind === 'IDAT' || kind === 'IEND') return undefined
        rest = rest.subarray(end)
    }
}

/**
 * The transfers of the `colr` boxes of type `nclx` in `meta/iprp/ipco` that
 * belong to the primary item (`pitm`, through `ipma`); of all of them when
 * the file does not say which properties the primary item has.
 */
function heifTransfers(input: Uint8Array): number[] {
    // `meta` is a full box: version and flags come first.
    const meta = child(input, 'meta')?.subarray(4)
    const iprp = meta && child(meta, 'iprp')
    const ipco = iprp && child(iprp, 'ipco')
    if (!meta || !iprp || !ipco) return []
    const primary = primaryProperties(meta, iprp)
    const transfers: number[] = []
    // `ipma` numbers the properties from 1.
    boxes(ipco).forEach(([kind, body], i) => {
        if (primary && !primary.includes(i + 1)) return
        if (kind !== 'colr' || body.length < 4 || fourCC(body, 0) !== 'nclx') return
        // nclx: primaries u16, transfer u16, matrix u16, full range bit.
        const transfer = readU16(body, 6)
        if (transfer !== undefined) transfers.push(transfer)
    })
    return transfers
}

/**
 * The `ipco` indices (from 1) associated with the primary item, or undefined
 * when `pitm` or the item's `ipma` entry is missing.
 */
function primaryProperties(meta: Uint8Array, iprp: Uint8Array): number[] | undefined {
    const pitm = child(meta, 'pitm')
    const ipma = child(iprp, 'ipma')
    if (!pitm || !ipma || pitm.length < 1 || ipma.length < 4) return undefined
    const primary = pitm[0] === 0 ? readU16(pitm, 4) : readU32(pitm, 4)
    if (primary === undefined) return undefined
    const version = ipma[0]!
    const wideIndices = (ipma[3]! & 1) === 1
    const entries = readU32(ipma, 4)
    if (entries === undefined) return undefined
    let at = 8
    for (let e = 0; e < entries; e++) {
        const item = version < 1 ? readU16(ipma, at) : readU32(ipma, at)
        at += version < 1 ? 2 : 4
        const count = ipma[at]
        at += 1
        if (item === undefined || count === undefined) return undefined
        const indices: number[] = []
        for (let k = 0; k < count; k++) {
            // The top bit marks the property essential.
            const index = wideIndices ? readU16(ipma, at) : ipma[at]
            at += wideIndices ? 2 : 1
            if (index === undefined) return undefined
            indices.push(index & (wideIndices ? 0x7fff : 0x7f))
        }
        if (item === primary) return indices
    }
    return undefined
}

/** The body of the first box of type `kind` among the boxes in `bytes`. */
function child(bytes: Uint8Array, kind: string): Uint8Array | undefined {
    return boxes(bytes).find(([k]) => k === kind)?.[1]
}

/**
 * The ISOBMFF boxes laid end to end in `bytes`, as [type, body], up to the
 * first one that does not fit.
 */
function boxes(bytes: Uint8Array): [string, Uint8Array][] {
    const found: [string, Uint8Array][] = []
    let rest = bytes
    for (;;) {
        const size32 = readU32(rest, 0)
        if (size32 === undefined || rest.length < 8) return found
        let header = 8
        let size = size32
        if (size32 === 0) {
            // Extends to the end of the enclosing data.
            size = rest.length
        } else if (size32 === 1) {
            const high = readU32(rest, 8)
            const low = readU32(rest, 12)
            if (high === undefined || low === undefined) return found
            header = 16
            size = high * 2 ** 32 + low
        }
        if (size < header || size > rest.length) return found
        found.push([fourCC(rest, 4), rest.subarray(header, size)])
        rest = rest.subarray(size)
    }
}

function fourCC(bytes: Uint8Array, offset: number): string {
    return String.fromCharCode(...bytes.subarray(offset, offset + 4))
}

function readU16(bytes: Uint8Array, offset: number): number | undefined {
    if (offset + 2 > bytes.length) return undefined
    return (bytes[offset]! << 8) | bytes[offset + 1]!
}

function readU32(bytes: Uint8Array, offset: number): number | undefined {
    if (offset + 4 > bytes.length) return undefined
    return ((bytes[offset]! << 24) >>> 0) + ((bytes[offset + 1]! << 16) | (bytes[offset + 2]! << 8) | bytes[offset + 3]!)
}

export function probe(vips: Vips, input: Uint8Array): Probe {
    using image = vips.Image.newFromBuffer(input)
    const loader = image.getString('vips-loader')
    return { width: image.width, height: image.height, format: loader.replace(/load.*$/, '') }
}

/**
 * Spreads the shared 1-10 effort over an encoder's own range, as the option
 * `name`; an unset effort passes nothing, leaving libvips' own default.
 */
function effort(name: string, o: ImageOptions, low: number, high: number) {
    if (o.effort == null) return {}
    const e = Math.min(10, Math.max(1, o.effort))
    return { [name]: low + Math.floor(((e - 1) * (high - low) + 4) / 9) }
}

export function process(vips: Vips, input: Uint8Array, o: ImageOptions): ProcessResult {
    using source = vips.Image.newFromBuffer(input)
    if (!(source.width >= 1 && source.height >= 1)) {
        throw new Error(`${source.width}×${source.height} image has no pixels`)
    }
    checkPixels('source', source.width, source.height)
    // Upscaling can make a small source into a huge output, so the limit also
    // applies to what thumbnail/fullDepth would produce.
    const orientation = source.getTypeof('orientation') !== 0 ? source.getInt('orientation') : 1
    const [outWidth, outHeight] = outputSize(source.width, source.height, orientation, o.resize)
    checkPixels('output', outWidth, outHeight)
    const loader = source.getString('vips-loader')
    if (hasHdrTransfer(input, loader)) throw new Error('HDR (PQ/HLG) sources are not supported yet')
    const hasGainMap = source.getTypeof('gainmap-data') !== 0
    // thumbnail always produces 8-bit, so deeper sources keep their precision
    // through the explicit path.
    using image = source.format === 'uchar' ? thumbnail(vips, input, o) : fullDepth(vips, input, o)
    const bytes = save(image, o, hasGainMap)
    return { bytes, mime: MIME[o.format], width: image.width, height: image.height }
}

function checkPixels(what: string, width: number, height: number) {
    const pixels = width * height
    if (!Number.isSafeInteger(pixels) || pixels > MAX_PIXELS) {
        throw new Error(`${what} of ${width}×${height} pixels exceeds the limit of ${MAX_PIXELS}`)
    }
}

/**
 * The size thumbnail/fullDepth produce from a `width` × `height` source (as
 * stored, before its EXIF `orientation` is applied): auto-rotate first, then
 * fit the box, a side left open counting as UNBOUNDED. Sides round to the
 * nearest pixel and never drop below one. Same as `output_size` in
 * compute/crates/imageops/src/lib.rs.
 */
export function outputSize(width: number, height: number, orientation: number, r?: Resize | null): [number, number] {
    const [w, h] = orientation >= 5 && orientation <= 8 ? [height, width] : [width, height]
    if (!r) return [w, h]
    const tw = r.width ?? UNBOUNDED
    const th = r.height ?? UNBOUNDED
    if (r.fit === 'fill') return [tw, th]
    let scale = r.fit === 'cover' ? Math.max(tw / w, th / h) : Math.min(tw / w, th / h)
    if (!r.enlarge) scale = Math.min(scale, 1)
    // Rust's f64::round: halves away from zero (sides are positive).
    const side = (v: number) => Math.max(1, Math.round(v))
    const [sw, sh] = [side(w * scale), side(h * scale)]
    return r.fit === 'cover' ? [Math.min(sw, tw), Math.min(sh, th)] : [sw, sh]
}

function thumbnail(vips: Vips, input: Uint8Array, o: ImageOptions): Image {
    const r = o.resize
    const size = !r ? 'down' : r.fit === 'fill' ? 'force' : r.enlarge ? 'both' : 'down'
    return vips.Image.thumbnailBuffer(input, r?.width ?? UNBOUNDED, {
        height: r?.height ?? UNBOUNDED,
        size,
        fail_on: 'error',
        ...(r && r.fit === 'cover' ? { crop: 'centre' } : {}),
        ...(o.color === 'srgb' ? { input_profile: 'srgb', output_profile: 'srgb' } : {}),
    })
}

function fullDepth(vips: Vips, input: Uint8Array, o: ImageOptions): Image {
    let image = vips.Image.newFromBuffer(input, '', { fail_on: 'error' }).autorot()
    const r = o.resize
    if (r) {
        // An open side is UNBOUNDED, as in thumbnail, so both paths agree with outputSize.
        const tw = r.width ?? UNBOUNDED
        const th = r.height ?? UNBOUNDED
        if (r.fit === 'fill') {
            image = image.resize(tw / image.width, { vscale: th / image.height })
        } else {
            let scale = r.fit === 'cover'
                ? Math.max(tw / image.width, th / image.height)
                : Math.min(tw / image.width, th / image.height)
            if (!r.enlarge) scale = Math.min(scale, 1)
            if (scale !== 1) image = image.resize(scale)
            if (r.fit === 'cover') {
                const cw = Math.min(tw, image.width)
                const ch = Math.min(th, image.height)
                image = image.extractArea(Math.floor((image.width - cw) / 2), Math.floor((image.height - ch) / 2), cw, ch)
            }
        }
    }
    if (o.color === 'srgb') {
        image = image.iccTransform('srgb', { input_profile: 'srgb', embedded: true, depth: 16 })
    }
    return image
}

/**
 * Pixels for jxlsave, which writes the depth it is given: 8-bit, 16-bit or
 * float. A requested depth rescales the samples; none keeps the source's.
 * jxlsave's own `bitdepth` option is not used: libvips 8.18 writes 10 and 12
 * bits 64 and 16 times too dark.
 */
function jxlPixels(image: Image, depth: number | null | undefined): Image {
    if (!depth) return image
    const sixteen = depth === 16
    if (image.format === (sixteen ? 'ushort' : 'uchar')) return image
    const mono = image.interpretation === 'b-w' || image.interpretation === 'grey16'
    return image.colourspace(mono ? (sixteen ? 'grey16' : 'b-w') : sixteen ? 'rgb16' : 'srgb')
}

function save(image: Image, o: ImageOptions, hasGainMap: boolean): Uint8Array {
    const keepGainMap = hasGainMap && (o.dynamic_range ?? 'keep') === 'keep'
    let keep = KEEP.icc
    if (o.metadata === 'keep') keep |= KEEP.exif | KEEP.xmp | KEEP.iptc
    if (keepGainMap) keep |= KEEP.gainmap
    const distance = o.format === 'jxl' && !o.lossless ? (o.distance ?? undefined) : undefined
    const quality =
        o.lossless || o.format === 'png' || distance != null ? undefined : o.quality ?? DEFAULT_QUALITY[o.format] ?? undefined
    const common = { keep, ...(quality != null ? { Q: quality } : {}) }
    const deep = image.format === 'ushort' || image.format === 'float'
    const subsample = o.chroma === '420' ? 'on' : o.chroma === '444' ? 'off' : 'auto'
    switch (o.format) {
        case 'avif':
        case 'heic':
            return image.heifsaveBuffer({
                ...common,
                compression: o.format === 'avif' ? 'av1' : 'hevc',
                lossless: !!o.lossless,
                ...effort('effort', o, 0, 9),
                bitdepth: o.bit_depth ?? (deep ? 10 : 8),
                subsample_mode: subsample,
            })
        case 'jxl':
            return jxlPixels(image, o.bit_depth).jxlsaveBuffer({
                ...common,
                ...(distance != null ? { distance } : {}),
                lossless: !!o.lossless,
                ...effort('effort', o, 1, 9),
            })
        case 'webp':
            return image.webpsaveBuffer({ ...common, lossless: !!o.lossless, ...effort('effort', o, 0, 6) })
        case 'png':
            return image.pngsaveBuffer({ keep, ...effort('compression', o, 0, 9), bitdepth: deep ? 16 : 8 })
        case 'jpeg':
            if (keepGainMap) return image.uhdrsaveBuffer(common)
            return image.jpegsaveBuffer({ ...common, subsample_mode: subsample, optimize_coding: true, background: [255] })
    }
}
