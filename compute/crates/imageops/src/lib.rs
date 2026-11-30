//! Applies an [`ImageOptions`] output intent to an encoded image with libvips.
//!
//! Decoding, EXIF auto-rotation, resizing, color conversion, metadata handling
//! and encoding are all libvips; this crate only maps the options onto it and
//! guards the cases libvips would get wrong (HDR labels) or that need limits.
//! The exceptions are `cjxl`, for bit-exact JPEG → JXL recompression, and
//! libavif for the final AVIF encode (see `avif.rs`) unless the worker
//! selects libvips for it ([`AvifEncoder`]).

mod avif;
mod bypass;
mod encode;
mod probe;

pub use bypass::check_cjxl;
pub use compute_types::ImageOptions;
use compute_types::image_options::{ColorIntent, Fit, Resize};
use rs_vips::enums::BandFormat;
use rs_vips::{
    Vips, VipsImage,
    voption::{Setter, VOption},
};
use std::sync::OnceLock;

/// Per-worker settings, the same for every job.
#[derive(Debug, Clone, Copy)]
pub struct Settings {
    /// Sources larger than this, or whose output would be, are rejected
    /// before full decoding.
    pub max_pixels: u64,
    pub avif_encoder: AvifEncoder,
}

impl Default for Settings {
    fn default() -> Self {
        Self {
            max_pixels: 100_000_000,
            avif_encoder: AvifEncoder::default(),
        }
    }
}

/// The library that encodes AVIF. libvips `heifsave` is kept as a fallback
/// should libavif misbehave, and for comparisons; it is also what the browser
/// sandbox uses.
#[derive(Debug, Clone, Copy, Default, PartialEq, Eq)]
pub enum AvifEncoder {
    #[default]
    Libavif,
    Libvips,
}

impl std::str::FromStr for AvifEncoder {
    type Err = String;

    fn from_str(s: &str) -> Result<Self, Self::Err> {
        match s {
            "libavif" => Ok(Self::Libavif),
            "libvips" => Ok(Self::Libvips),
            _ => Err(format!(
                "unknown AVIF encoder {s:?}, expected libavif or libvips"
            )),
        }
    }
}

#[derive(Debug)]
pub struct Output {
    pub bytes: Vec<u8>,
    pub mime: &'static str,
    pub width: u32,
    pub height: u32,
}

/// Decoded, oriented, resized, color-converted image materialized in memory so
/// callers can run multiple encodes without re-decoding when libvips cache is
/// disabled.
pub struct PreparedImage {
    image: VipsImage,
    has_gain_map: bool,
}

impl PreparedImage {
    pub fn width(&self) -> u32 {
        self.image.get_width() as u32
    }

    pub fn height(&self) -> u32 {
        self.image.get_height() as u32
    }
}

#[derive(Debug, Clone, PartialEq, Eq)]
pub enum Error {
    /// The options themselves are invalid.
    Invalid(String),
    /// The input cannot be processed as requested (unknown format, too large,
    /// HDR that would be mislabeled).
    Unsupported(String),
    /// libvips or cjxl failed while processing a supported request.
    Failed(String),
}

impl std::fmt::Display for Error {
    fn fmt(&self, f: &mut std::fmt::Formatter<'_>) -> std::fmt::Result {
        match self {
            Self::Invalid(m) => write!(f, "invalid options: {m}"),
            Self::Unsupported(m) => write!(f, "unsupported input: {m}"),
            Self::Failed(m) => write!(f, "processing failed: {m}"),
        }
    }
}

impl std::error::Error for Error {}

/// Wraps a libvips failure with the library's own error text.
pub(crate) fn vips_error(context: &str, err: rs_vips::error::Error) -> Error {
    let detail = Vips::error_buffer().unwrap_or_default();
    Vips::error_clear();
    Error::Failed(format!("{context}: {err} {}", detail.trim()))
}

/// Large enough to never constrain a side the request leaves open.
const UNBOUNDED: i32 = 10_000_000;

fn init() {
    static INIT: OnceLock<()> = OnceLock::new();
    INIT.get_or_init(|| {
        Vips::init("compute-imageops").expect("libvips failed to initialize");
        // Inputs are untrusted uploads: refuse the loaders libvips marks
        // unsafe (PDF, SVG, OpenEXR, FITS, …). libjxl is on that list too, but
        // JPEG XL is a supported format, so its loader and saver are re-allowed.
        unsafe {
            rs_vips::bindings::vips_block_untrusted_set(1);
            for class in [c"VipsForeignLoadJxl", c"VipsForeignSaveJxl"] {
                rs_vips::bindings::vips_operation_block_set(class.as_ptr(), 0);
            }
        }
        Vips::cache_set_max(0);
    });
}

fn inspect(
    input: &[u8],
    resize: Option<&Resize>,
    settings: &Settings,
) -> Result<(VipsImage, String, bool), Error> {
    init();

    // Header only: libvips decodes lazily, so size checks happen before pixels.
    let source = VipsImage::new_from_buffer(input, "")
        .map_err(|_| Error::Unsupported("unrecognized or corrupt image".into()))?;
    let (width, height) = (source.get_width(), source.get_height());
    let (Ok(width @ 1..), Ok(height @ 1..)) = (u32::try_from(width), u32::try_from(height)) else {
        return Err(Error::Unsupported(format!(
            "{width}×{height} image has no pixels"
        )));
    };
    check_pixels("source", width.into(), height.into(), settings.max_pixels)?;
    // Upscaling can make a small source into a huge output, so the limit also
    // applies to what `decode` would produce.
    let orientation = source.get_int("orientation").unwrap_or(1);
    let (out_width, out_height) = output_size(width, height, orientation, resize);
    check_pixels("output", out_width, out_height, settings.max_pixels)?;

    let loader = source.get_string("vips-loader").unwrap_or_default();
    if probe::has_hdr_transfer(input, &loader) {
        // libvips decodes PQ/HLG code values but writes them back as sRGB.
        return Err(Error::Unsupported(
            "HDR (PQ/HLG) sources are not supported yet".into(),
        ));
    }
    let has_gain_map = source.get_typeof("gainmap-data").unwrap_or(0) != 0;
    Ok((source, loader, has_gain_map))
}

fn check_pixels(what: &str, width: u64, height: u64, max_pixels: u64) -> Result<(), Error> {
    match width.checked_mul(height) {
        Some(pixels) if pixels <= max_pixels => Ok(()),
        _ => Err(Error::Unsupported(format!(
            "{what} of {width}×{height} pixels exceeds the limit of {max_pixels}"
        ))),
    }
}

/// The size [`decode`] produces from a `width` × `height` source (as stored,
/// before its EXIF `orientation` is applied), following the same rules as
/// [`thumbnail`] and [`resize_full_depth`]: auto-rotate first, then fit the box,
/// a side left open counting as [`UNBOUNDED`]. Sides round to the nearest pixel
/// and never drop below one. `web/app/lib/vips-ops.ts` has the same function.
pub(crate) fn output_size(
    width: u32,
    height: u32,
    orientation: i32,
    resize: Option<&Resize>,
) -> (u64, u64) {
    let (width, height) = if (5..=8).contains(&orientation) {
        (height, width)
    } else {
        (width, height)
    };
    let Some(resize) = resize else {
        return (width.into(), height.into());
    };
    let open = f64::from(UNBOUNDED);
    let tw = resize.width.map_or(open, f64::from);
    let th = resize.height.map_or(open, f64::from);
    if resize.fit == Fit::Fill {
        return (tw as u64, th as u64);
    }
    let (iw, ih) = (f64::from(width), f64::from(height));
    let scale = if resize.fit == Fit::Cover {
        (tw / iw).max(th / ih)
    } else {
        (tw / iw).min(th / ih)
    };
    let scale = if resize.enlarge {
        scale
    } else {
        scale.min(1.0)
    };
    let side = |v: f64| (v.round() as u64).max(1);
    let (w, h) = (side(iw * scale), side(ih * scale));
    if resize.fit == Fit::Cover {
        (w.min(tw as u64), h.min(th as u64))
    } else {
        (w, h)
    }
}

/// Runs the JPEG → JXL lossless `cjxl` bypass if source and options qualify.
pub fn try_jpeg_to_jxl_bypass(
    input: &[u8],
    options: &ImageOptions,
    settings: &Settings,
) -> Result<Option<Output>, Error> {
    let options = options
        .clone()
        .canonicalize()
        .map_err(|e| Error::Invalid(e.0))?;
    let (source, loader, has_gain_map) = inspect(input, options.resize.as_ref(), settings)?;
    bypass::jpeg_to_jxl(input, &source, &loader, has_gain_map, &options)
}

/// Decodes, auto-rotates, resizes, color-converts, and renders pixels into
/// memory once so callers can encode repeatedly without re-decoding.
pub fn prepare(
    input: &[u8],
    options: &ImageOptions,
    settings: &Settings,
) -> Result<PreparedImage, Error> {
    options.validate().map_err(|e| Error::Invalid(e.0))?;
    let (source, _loader, has_gain_map) = inspect(input, options.resize.as_ref(), settings)?;
    let image = decode(input, &source, options)?
        .copy_memory()
        .map_err(|e| vips_error("render image", e))?;
    Ok(PreparedImage {
        image,
        has_gain_map,
    })
}

/// Encodes an already prepared in-memory image using `options`.
pub fn encode(
    prepared: &PreparedImage,
    options: &ImageOptions,
    settings: &Settings,
) -> Result<Output, Error> {
    let options = options
        .clone()
        .canonicalize()
        .map_err(|e| Error::Invalid(e.0))?;
    let bytes = encode::save(
        &prepared.image,
        &options,
        prepared.has_gain_map,
        settings.avif_encoder,
    )?;
    Ok(Output {
        bytes,
        mime: encode::mime(options.format),
        width: prepared.width(),
        height: prepared.height(),
    })
}

/// Processes `input` according to `options`.
pub fn process(input: &[u8], options: &ImageOptions, settings: &Settings) -> Result<Output, Error> {
    let options = options
        .clone()
        .canonicalize()
        .map_err(|e| Error::Invalid(e.0))?;
    let (source, loader, has_gain_map) = inspect(input, options.resize.as_ref(), settings)?;

    if let Some(output) = bypass::jpeg_to_jxl(input, &source, &loader, has_gain_map, &options)? {
        return Ok(output);
    }

    let image = decode(input, &source, &options)?;
    let bytes = encode::save(&image, &options, has_gain_map, settings.avif_encoder)?;
    Ok(Output {
        bytes,
        mime: encode::mime(options.format),
        width: image.get_width() as u32,
        height: image.get_height() as u32,
    })
}

/// Decodes, auto-rotates, resizes and color-converts.
fn decode(input: &[u8], source: &VipsImage, options: &ImageOptions) -> Result<VipsImage, Error> {
    // `thumbnail` always produces 8-bit output, so deeper sources take the
    // explicit path to keep their precision.
    if matches!(source.get_format(), Ok(BandFormat::Uchar)) {
        thumbnail(input, options)
    } else {
        full_depth(input, options)
    }
}

/// One libvips call for 8-bit sources, which also lets JPEG and WebP shrink
/// while decoding.
fn thumbnail(input: &[u8], options: &ImageOptions) -> Result<VipsImage, Error> {
    let resize = options.resize.unwrap_or_default();
    let width = resize.width.map_or(UNBOUNDED, |w| w as i32);
    let height = resize.height.map_or(UNBOUNDED, |h| h as i32);
    let size = match (options.resize, resize.fit, resize.enlarge) {
        (None, ..) => "down",
        (Some(_), Fit::Fill, _) => "force",
        (Some(_), _, true) => "both",
        (Some(_), _, false) => "down",
    };
    let mut opts = VOption::new()
        .set("height", height)
        .set("size", size)
        .set("fail_on", "error");
    if resize.fit == Fit::Cover && options.resize.is_some() {
        opts = opts.set("crop", "centre");
    }
    if options.color == ColorIntent::Srgb {
        // Untagged sources are assumed to already be sRGB.
        opts = opts
            .set("input_profile", "srgb")
            .set("output_profile", "srgb");
    }
    VipsImage::thumbnail_buffer_with_opts(input, width, opts)
        .map_err(|e| vips_error("decode and resize", e))
}

/// The same geometry and color steps as [`thumbnail`], at the source's depth.
fn full_depth(input: &[u8], options: &ImageOptions) -> Result<VipsImage, Error> {
    let image = VipsImage::new_from_buffer(input, "fail_on=error")
        .and_then(|image| image.autorot())
        .map_err(|e| vips_error("decode", e))?;
    let image = match &options.resize {
        Some(resize) => resize_full_depth(image, resize)?,
        None => image,
    };
    if options.color != ColorIntent::Srgb {
        return Ok(image);
    }
    image
        .icc_transform_with_opts(
            "srgb",
            VOption::new()
                .set("input_profile", "srgb")
                .set("embedded", true)
                .set("depth", 16),
        )
        .map_err(|e| vips_error("convert to sRGB", e))
}

fn resize_full_depth(image: VipsImage, resize: &Resize) -> Result<VipsImage, Error> {
    let (iw, ih) = (image.get_width() as f64, image.get_height() as f64);
    // An open side is UNBOUNDED, as in `thumbnail`, so both paths agree with
    // `output_size`.
    let tw = resize.width.map_or(f64::from(UNBOUNDED), f64::from);
    let th = resize.height.map_or(f64::from(UNBOUNDED), f64::from);
    let failed = |e| vips_error("resize", e);
    if resize.fit == Fit::Fill {
        return image
            .resize_with_opts(tw / iw, VOption::new().set("vscale", th / ih))
            .map_err(failed);
    }
    let scale = if resize.fit == Fit::Cover {
        (tw / iw).max(th / ih)
    } else {
        (tw / iw).min(th / ih)
    };
    let scale = if resize.enlarge {
        scale
    } else {
        scale.min(1.0)
    };
    let image = if scale == 1.0 {
        image
    } else {
        image.resize(scale).map_err(failed)?
    };
    if resize.fit != Fit::Cover {
        return Ok(image);
    }
    let (w, h) = (image.get_width(), image.get_height());
    let (cw, ch) = ((tw as i32).min(w), (th as i32).min(h));
    image
        .extract_area((w - cw) / 2, (h - ch) / 2, cw, ch)
        .map_err(failed)
}

#[cfg(test)]
mod tests;
