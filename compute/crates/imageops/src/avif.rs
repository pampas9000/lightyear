//! AVIF through libavif (aom) rather than libvips `heifsave`.
//!
//! `heifsave` hard-codes aom's intra block copy off, which makes screenshots
//! 13–40% larger at the same quality (docs/engineering-notes/encoder-comparison.md).
//! libvips still prepares the pixels, exactly as its savers would; only the
//! final encode is libavif's, with libavif's defaults.

use crate::{Error, vips_error};
use compute_types::ImageOptions;
use compute_types::image_options::{Chroma, Metadata};
use rs_vips::VipsImage;
use rs_vips::bindings;
use rs_vips::enums::{BandFormat, Interpretation};
use rs_vips::voption::{Setter, VOption};
use std::ffi::{c_char, c_int};

#[repr(C)]
struct Input {
    pixels: *const u8,
    pixels_len: usize,
    width: u32,
    height: u32,
    row_bytes: usize,
    channels: u32,
    pixel_depth: u32,
    depth: u32,
    yuv444: c_int,
    lossless: c_int,
    quality: c_int,
    speed: c_int,
    threads: c_int,
    icc: *const u8,
    icc_len: usize,
    exif: *mut u8,
    exif_len: usize,
    xmp: *const u8,
    xmp_len: usize,
}

unsafe extern "C" {
    fn ly_avif_encode(
        input: *const Input,
        out: *mut *mut u8,
        out_len: *mut usize,
        err: *mut c_char,
        err_len: usize,
    ) -> c_int;
    fn ly_avif_free(data: *mut u8);
}

/// libavif's default speed (`avifenc -s 6`); its range is 0 (slowest) – 10.
const DEFAULT_SPEED: i32 = 6;

/// Spreads the shared 1–10 effort over libavif's speed 10–0.
fn speed(options: &ImageOptions) -> i32 {
    options
        .effort
        .map_or(DEFAULT_SPEED, |e| 10 - crate::encode::spread(e, 0, 10))
}

pub fn save(image: &VipsImage, options: &ImageOptions, depth: i32) -> Result<Vec<u8>, Error> {
    let image = ready(image)?;
    let pixel_depth = if matches!(image.get_format(), Ok(BandFormat::Ushort)) {
        16
    } else {
        8
    };
    let layout = Layout::new(
        image.get_width(),
        image.get_height(),
        image.get_bands(),
        pixel_depth,
    )?;
    let pixels = Pixels::render(&image, layout.total_bytes)?;

    // The profile always follows the pixels (`color` decides which one it is),
    // but one that does not describe RGB, such as a grey source's, is dropped.
    let icc = image
        .get_blob("icc-profile-data")
        .ok()
        .filter(|icc| compatible_profile(&image, icc));
    let keep = options.metadata == Metadata::Keep;
    let mut exif = keep.then(|| image.get_blob("exif-data").ok()).flatten();
    let xmp = keep.then(|| image.get_blob("xmp-data").ok()).flatten();
    let quality = options.quality.map_or(60, i32::from);
    // libvips' rule for an unspecified chroma, kept for every format.
    let yuv444 = match options.chroma {
        Some(Chroma::Yuv444) => true,
        Some(Chroma::Yuv420) => false,
        None => quality >= 90,
    };

    let (icc_ptr, icc_len) = slice_parts(icc.as_deref());
    let (xmp_ptr, xmp_len) = slice_parts(xmp.as_deref());
    let (exif_ptr, exif_len) = match exif.as_mut() {
        Some(e) => (e.as_mut_ptr(), e.len()),
        None => (std::ptr::null_mut(), 0),
    };
    let input = Input {
        pixels: pixels.data,
        pixels_len: pixels.len,
        width: layout.width,
        height: layout.height,
        row_bytes: layout.row_bytes,
        channels: layout.channels,
        pixel_depth,
        depth: depth as u32,
        yuv444: yuv444 as c_int,
        lossless: options.lossless as c_int,
        quality,
        speed: speed(options),
        threads: std::thread::available_parallelism().map_or(1, |n| n.get() as c_int),
        icc: icc_ptr,
        icc_len,
        exif: exif_ptr,
        exif_len,
        xmp: xmp_ptr,
        xmp_len,
    };
    let mut out = std::ptr::null_mut();
    let mut out_len = 0;
    let mut err = [0 as c_char; 512];
    let status =
        unsafe { ly_avif_encode(&input, &mut out, &mut out_len, err.as_mut_ptr(), err.len()) };
    // Owned from here on, whatever the status, so every return frees it.
    let encoded = unsafe { Encoded::new(out, out_len) };
    if status != 0 {
        let message = unsafe { std::ffi::CStr::from_ptr(err.as_ptr()) };
        return Err(Error::Failed(format!(
            "libavif {}",
            message.to_string_lossy()
        )));
    }
    let encoded = encoded.ok_or_else(|| Error::Failed("libavif returned no output".into()))?;
    Ok(encoded.as_slice().to_vec())
}

/// The pixel buffer shape handed to libavif, computed without overflow.
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
struct Layout {
    width: u32,
    height: u32,
    channels: u32,
    row_bytes: usize,
    total_bytes: usize,
}

impl Layout {
    /// `ready` leaves RGB or RGBA at 8 or 16 bits; anything else is a bug
    /// upstream, refused here rather than misread by libavif.
    fn new(width: i32, height: i32, channels: i32, pixel_depth: u32) -> Result<Self, Error> {
        let bad = |what: String| Err(Error::Failed(format!("AVIF pixels: {what}")));
        let (Ok(width @ 1..), Ok(height @ 1..)) = (u32::try_from(width), u32::try_from(height))
        else {
            return bad(format!("{width}×{height} image"));
        };
        let channels = match channels {
            3 | 4 => channels as u32,
            _ => return bad(format!("{channels} channels, expected 3 or 4")),
        };
        let sample_bytes = match pixel_depth {
            8 => 1,
            16 => 2,
            _ => return bad(format!("{pixel_depth}-bit samples, expected 8 or 16")),
        };
        let row_bytes = (width as usize)
            .checked_mul(channels as usize)
            .and_then(|n| n.checked_mul(sample_bytes))
            // libavif keeps the row stride in a uint32_t.
            .filter(|&n| u32::try_from(n).is_ok());
        let Some(row_bytes) = row_bytes else {
            return bad(format!(
                "rows of {width} × {channels} × {pixel_depth}-bit overflow"
            ));
        };
        let Some(total_bytes) = row_bytes.checked_mul(height as usize) else {
            return bad(format!("{row_bytes} bytes × {height} rows overflow"));
        };
        Ok(Self {
            width,
            height,
            channels,
            row_bytes,
            total_bytes,
        })
    }
}

/// The AVIF file libavif allocated, freed with libavif's own allocator.
struct Encoded {
    data: *mut u8,
    len: usize,
}

impl Encoded {
    /// `None` when libavif handed back no buffer.
    ///
    /// # Safety
    /// `data` must be null or a buffer of `len` bytes from `ly_avif_encode`,
    /// not owned by anything else.
    unsafe fn new(data: *mut u8, len: usize) -> Option<Self> {
        (!data.is_null()).then_some(Self { data, len })
    }

    fn as_slice(&self) -> &[u8] {
        unsafe { std::slice::from_raw_parts(self.data, self.len) }
    }
}

impl Drop for Encoded {
    fn drop(&mut self) {
        unsafe { ly_avif_free(self.data) };
    }
}

fn slice_parts(data: Option<&[u8]>) -> (*const u8, usize) {
    data.map_or((std::ptr::null(), 0), |d| (d.as_ptr(), d.len()))
}

/// The conversions libvips applies before an RGB + alpha saver such as
/// `heifsave` (`vips__foreign_convert_saveable`): CMYK through its profile,
/// everything else to sRGB or RGB16, at most one alpha, 8 or 16 bits.
fn ready(image: &VipsImage) -> Result<VipsImage, Error> {
    let failed = |e| vips_error("prepare pixels", e);
    let sixteen = matches!(image.get_format(), Ok(BandFormat::Ushort));
    let mut image = image.clone();
    if matches!(image.guess_interpretation(), Ok(Interpretation::Cmyk)) && image.get_bands() >= 4 {
        image = image
            .icc_import_with_opts(
                VOption::new()
                    .set("pcs", rs_vips::enums::PCS::Xyz as i32)
                    .set("embedded", true)
                    .set("input_profile", "cmyk"),
            )
            .map_err(failed)?;
    }
    image = image
        .colourspace(if sixteen {
            Interpretation::Rgb16
        } else {
            Interpretation::Srgb
        })
        .map_err(failed)?;
    if image.get_bands() > 4 {
        image = image
            .extract_band_with_opts(0, VOption::new().set("n", 4))
            .map_err(failed)?;
    }
    let format = match image.get_format() {
        Ok(BandFormat::Uchar | BandFormat::Char) => BandFormat::Uchar,
        _ => BandFormat::Ushort,
    };
    if image.get_format().ok() != Some(format) {
        image = image.cast(format).map_err(failed)?;
    }
    Ok(image)
}

/// The rendered pixels, owned by libvips; this is where decoding errors surface.
struct Pixels {
    data: *const u8,
    len: usize,
}

impl Pixels {
    /// Renders `image`, which must come to exactly `expected` bytes.
    fn render(image: &VipsImage, expected: usize) -> Result<Self, Error> {
        let mut len = 0;
        let data = unsafe { bindings::vips_image_write_to_memory(image.as_mut_ptr(), &mut len) };
        if data.is_null() {
            let detail = rs_vips::Vips::error_buffer().unwrap_or_default();
            rs_vips::Vips::error_clear();
            return Err(Error::Failed(format!("decode: {}", detail.trim())));
        }
        // Owned from here, so the mismatch below still frees it.
        let pixels = Self {
            data: data.cast(),
            len,
        };
        if len != expected {
            return Err(Error::Failed(format!(
                "decode: {len} bytes of pixels, expected {expected}"
            )));
        }
        Ok(pixels)
    }
}

impl Drop for Pixels {
    fn drop(&mut self) {
        unsafe { bindings::g_free(self.data as *mut _) };
    }
}

fn compatible_profile(image: &VipsImage, icc: &[u8]) -> bool {
    unsafe {
        bindings::vips_icc_is_compatible_profile(image.as_mut_ptr(), icc.as_ptr().cast(), icc.len())
            != 0
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn layout_counts_bytes_per_sample() {
        let rgb8 = Layout::new(10, 3, 3, 8).unwrap();
        assert_eq!((rgb8.row_bytes, rgb8.total_bytes), (30, 90));
        // 67M × 1 16-bit RGBA: the old u32 `width * channels * 16` overflowed.
        let wide = Layout::new(1 << 26, 1, 4, 16).unwrap();
        assert_eq!((wide.row_bytes, wide.total_bytes), (1 << 29, 1 << 29));
    }

    #[test]
    fn layout_refuses_overflowing_rows_and_totals() {
        // A row past libavif's uint32_t stride.
        assert!(matches!(
            Layout::new(i32::MAX, 1, 4, 16),
            Err(Error::Failed(_))
        ));
        // Rows that fit but a total that does not, on 32-bit `usize`.
        let total = Layout::new(1 << 28, 1 << 20, 4, 8);
        if usize::BITS == 32 {
            assert!(matches!(total, Err(Error::Failed(_))));
        } else {
            assert_eq!(total.unwrap().total_bytes, 1 << 50);
        }
    }

    #[test]
    fn layout_refuses_anything_but_rgb_and_rgba() {
        for channels in [0, 1, 2, 5] {
            let err = Layout::new(8, 8, channels, 8).unwrap_err();
            assert!(err.to_string().contains("channels"), "{channels}: {err}");
        }
        for (w, h) in [(0, 8), (8, 0), (-1, 8)] {
            assert!(Layout::new(w, h, 3, 8).is_err(), "{w}×{h}");
        }
        assert!(Layout::new(8, 8, 3, 10).is_err());
    }

    #[test]
    fn rendered_pixels_must_match_the_layout() {
        crate::init();
        let image = VipsImage::black_with_opts(5, 4, VOption::new().set("bands", 3)).unwrap();
        let layout = Layout::new(5, 4, 3, 8).unwrap();
        assert_eq!(Pixels::render(&image, layout.total_bytes).unwrap().len, 60);
        assert!(matches!(Pixels::render(&image, 61), Err(Error::Failed(_))));
    }

    #[test]
    fn the_shim_refuses_a_buffer_shorter_than_its_rows() {
        let pixels = [0u8; 8 * 3 * 7];
        let input = Input {
            pixels: pixels.as_ptr(),
            pixels_len: pixels.len(),
            width: 8,
            height: 8,
            row_bytes: 8 * 3,
            channels: 3,
            pixel_depth: 8,
            depth: 8,
            yuv444: 0,
            lossless: 0,
            quality: 60,
            speed: 10,
            threads: 1,
            icc: std::ptr::null(),
            icc_len: 0,
            exif: std::ptr::null_mut(),
            exif_len: 0,
            xmp: std::ptr::null(),
            xmp_len: 0,
        };
        let mut out = std::ptr::null_mut();
        let mut out_len = 0;
        let mut err = [0 as c_char; 512];
        let status =
            unsafe { ly_avif_encode(&input, &mut out, &mut out_len, err.as_mut_ptr(), err.len()) };
        assert_ne!(status, 0);
        assert!(out.is_null());
        let message = unsafe { std::ffi::CStr::from_ptr(err.as_ptr()) };
        assert!(
            message.to_string_lossy().contains("does not hold"),
            "{message:?}"
        );
    }

    #[test]
    fn no_encoder_output_is_an_error_not_a_slice() {
        assert!(unsafe { Encoded::new(std::ptr::null_mut(), 10) }.is_none());
    }
}
