//! Detects HDR transfer functions that libvips does not carry through.
//!
//! libvips reads HEIF/AVIF and PNG pixels without their CICP description, so a
//! PQ or HLG source would be written back tagged as sRGB. Only the structure
//! that carries the transfer is read: the PNG `cICP` chunk, and the HEIF
//! `colr` (`nclx`) property of the primary item. Metadata or pixel data that
//! happens to contain the same bytes is never looked at.
//!
//! Mirrored by `hasHdrTransfer` in web/app/lib/vips-ops.ts; keep the two in step.

/// CICP transfer characteristics: SMPTE ST 2084 (PQ) and ARIB STD-B67 (HLG).
const HDR_TRANSFERS: [u16; 2] = [16, 18];

const PNG_SIGNATURE: &[u8] = b"\x89PNG\r\n\x1a\n";

pub fn has_hdr_transfer(input: &[u8], loader: &str) -> bool {
    let transfers = if loader.starts_with("heifload") {
        heif_transfers(input)
    } else if loader.starts_with("pngload") {
        png_transfer(input).into_iter().collect()
    } else {
        Vec::new()
    };
    transfers.iter().any(|t| HDR_TRANSFERS.contains(t))
}

/// The transfer of the `cICP` chunk: primaries u8, transfer u8, matrix u8,
/// range u8. The chunk must precede `IDAT`, so the walk stops there.
fn png_transfer(input: &[u8]) -> Option<u16> {
    let mut rest = input.strip_prefix(PNG_SIGNATURE)?;
    loop {
        // Length u32, type, data, CRC u32.
        let length = usize::try_from(read_u32(rest, 0)?).ok()?;
        let kind = rest.get(4..8)?;
        let end = length.checked_add(12)?;
        let data = rest.get(..end)?.get(8..end - 4)?;
        match kind {
            b"cICP" => return data.get(1).map(|&t| t.into()),
            b"IDAT" | b"IEND" => return None,
            _ => rest = &rest[end..],
        }
    }
}

/// The transfers of the `colr` boxes of type `nclx` in `meta/iprp/ipco` that
/// belong to the primary item (`pitm`, through `ipma`); of all of them when
/// the file does not say which properties the primary item has.
fn heif_transfers(input: &[u8]) -> Vec<u16> {
    let Some((meta, iprp, ipco)) = heif_properties(input) else {
        return Vec::new();
    };
    let primary = primary_properties(meta, iprp);
    boxes(ipco)
        .enumerate()
        // `ipma` numbers the properties from 1.
        .filter(|(i, _)| primary.as_ref().is_none_or(|p| p.contains(&(i + 1))))
        .filter_map(|(_, (kind, body))| (kind == b"colr").then_some(body))
        .filter(|colr| colr.get(..4) == Some(b"nclx"))
        // nclx: primaries u16, transfer u16, matrix u16, full range bit.
        .filter_map(|colr| read_u16(colr, 6))
        .collect()
}

/// The bodies of `meta` (after its version and flags), `iprp` and `ipco`.
fn heif_properties(input: &[u8]) -> Option<(&[u8], &[u8], &[u8])> {
    let meta = child(input, b"meta")?.get(4..)?;
    let iprp = child(meta, b"iprp")?;
    let ipco = child(iprp, b"ipco")?;
    Some((meta, iprp, ipco))
}

/// The `ipco` indices (from 1) associated with the primary item, or `None`
/// when `pitm` or the item's `ipma` entry is missing.
fn primary_properties(meta: &[u8], iprp: &[u8]) -> Option<Vec<usize>> {
    let pitm = child(meta, b"pitm")?;
    let primary = match pitm.first()? {
        0 => read_u16(pitm, 4)?.into(),
        _ => read_u32(pitm, 4)?,
    };
    let ipma = child(iprp, b"ipma")?;
    let version = *ipma.first()?;
    let wide_indices = ipma.get(3)? & 1 == 1;
    let entries = read_u32(ipma, 4)?;
    let mut at = 8;
    for _ in 0..entries {
        let item = if version < 1 {
            at += 2;
            read_u16(ipma, at - 2)?.into()
        } else {
            at += 4;
            read_u32(ipma, at - 4)?
        };
        let count = *ipma.get(at)?;
        at += 1;
        let mut indices = Vec::with_capacity(count.into());
        for _ in 0..count {
            // The top bit marks the property essential.
            let index = if wide_indices {
                at += 2;
                usize::from(read_u16(ipma, at - 2)? & 0x7fff)
            } else {
                at += 1;
                usize::from(ipma.get(at - 1)? & 0x7f)
            };
            indices.push(index);
        }
        if item == primary {
            return Some(indices);
        }
    }
    None
}

/// The body of the first box of type `kind` among the boxes in `bytes`.
fn child<'a>(bytes: &'a [u8], kind: &[u8; 4]) -> Option<&'a [u8]> {
    boxes(bytes).find(|(k, _)| k == kind).map(|(_, body)| body)
}

/// The ISOBMFF boxes laid end to end in `bytes`, as (type, body), up to the
/// first one that does not fit.
fn boxes(mut bytes: &[u8]) -> impl Iterator<Item = (&[u8], &[u8])> {
    std::iter::from_fn(move || {
        let (header, size) = match read_u32(bytes, 0)? {
            // Extends to the end of the enclosing data.
            0 => (8, bytes.len()),
            1 => (16, usize::try_from(read_u64(bytes, 8)?).ok()?),
            size => (8, usize::try_from(size).ok()?),
        };
        let kind = bytes.get(4..8)?;
        let body = bytes.get(header..size)?;
        bytes = &bytes[size..];
        Some((kind, body))
    })
}

fn read_u16(bytes: &[u8], offset: usize) -> Option<u16> {
    Some(u16::from_be_bytes(bytes.get(offset..offset + 2)?.try_into().ok()?))
}

fn read_u32(bytes: &[u8], offset: usize) -> Option<u32> {
    Some(u32::from_be_bytes(bytes.get(offset..offset + 4)?.try_into().ok()?))
}

fn read_u64(bytes: &[u8], offset: usize) -> Option<u64> {
    Some(u64::from_be_bytes(bytes.get(offset..offset + 8)?.try_into().ok()?))
}

#[cfg(test)]
mod tests {
    use super::*;

    fn chunk(kind: &[u8; 4], data: &[u8]) -> Vec<u8> {
        // The CRC is not checked here.
        [&(data.len() as u32).to_be_bytes(), kind.as_slice(), data, &[0; 4]].concat()
    }

    fn png(chunks: &[Vec<u8>]) -> Vec<u8> {
        [PNG_SIGNATURE.to_vec(), chunks.concat()].concat()
    }

    fn ihdr() -> Vec<u8> {
        chunk(b"IHDR", &[0, 0, 0, 1, 0, 0, 0, 1, 8, 2, 0, 0, 0])
    }

    #[test]
    fn reads_the_png_cicp_chunk_before_idat() {
        let cicp = |t: u8| chunk(b"cICP", &[9, t, 0, 1]);
        let idat = chunk(b"IDAT", &[0; 12]);
        let iend = chunk(b"IEND", &[]);
        for (t, hdr) in [(16, true), (18, true), (13, false)] {
            let file = png(&[ihdr(), cicp(t), idat.clone(), iend.clone()]);
            assert_eq!(has_hdr_transfer(&file, "pngload_buffer"), hdr, "transfer {t}");
        }
        // The same bytes mean nothing to other loaders.
        let pq = png(&[ihdr(), cicp(16), idat.clone(), iend.clone()]);
        assert!(!has_hdr_transfer(&pq, "jpegload_buffer"));
        // A cICP after IDAT is out of place and not read.
        let late = png(&[ihdr(), idat.clone(), cicp(16), iend.clone()]);
        assert!(!has_hdr_transfer(&late, "pngload_buffer"));
    }

    #[test]
    fn png_bytes_outside_a_cicp_chunk_are_ignored() {
        let lookalike = b"cICP\x09\x10\x00\x01";
        let idat = chunk(b"IDAT", &[lookalike.as_slice(), &[0; 8]].concat());
        for file in [
            png(&[ihdr(), chunk(b"eXIf", lookalike), idat.clone()]),
            png(&[ihdr(), chunk(b"iTXt", lookalike), idat.clone()]),
            png(&[ihdr(), idat.clone()]),
        ] {
            assert!(!has_hdr_transfer(&file, "pngload_buffer"));
        }
        // Not a PNG, truncated, or a length past the end: nothing is read.
        assert!(!has_hdr_transfer(b"cICP\x09\x10\x00\x01", "pngload_buffer"));
        let cicp = png(&[ihdr(), chunk(b"cICP", &[9, 16, 0, 1])]);
        assert!(!has_hdr_transfer(&cicp[..cicp.len() - 6], "pngload_buffer"));
        let mut huge = png(&[ihdr()]);
        huge.extend_from_slice(&[0xff, 0xff, 0xff, 0xff]);
        huge.extend_from_slice(b"cICP");
        huge.extend_from_slice(&[9, 16, 0, 1]);
        assert!(!has_hdr_transfer(&huge, "pngload_buffer"));
    }

    fn isobox(kind: &[u8; 4], body: &[u8]) -> Vec<u8> {
        [&((body.len() + 8) as u32).to_be_bytes(), kind.as_slice(), body].concat()
    }

    fn full(kind: &[u8; 4], version: u8, flags: u8, body: &[u8]) -> Vec<u8> {
        isobox(kind, &[&[version, 0, 0, flags], body].concat())
    }

    fn nclx(transfer: u16) -> Vec<u8> {
        isobox(
            b"colr",
            &[b"nclx".as_slice(), &[0, 9], &transfer.to_be_bytes(), &[0, 9, 0x80]].concat(),
        )
    }

    /// `ipco` holds an sRGB `nclx` (property 1) for item 1 and a PQ one
    /// (property 2) for item 2; `pitm` names `primary`.
    fn heif(primary: Option<u16>, with_ipma: bool, trailer: &[u8]) -> Vec<u8> {
        let ipco = isobox(b"ipco", &[nclx(13), nclx(16)].concat());
        // Version 0, narrow indices: two entries, one property each.
        let ipma = full(b"ipma", 0, 0, &[0, 0, 0, 2, 0, 1, 1, 0x81, 0, 2, 1, 2]);
        let iprp = isobox(b"iprp", &[ipco, if with_ipma { ipma } else { Vec::new() }].concat());
        let pitm = primary.map(|p| full(b"pitm", 0, 0, &p.to_be_bytes()));
        let meta = full(
            b"meta",
            0,
            0,
            &[full(b"hdlr", 0, 0, b"\0\0\0\0pict"), pitm.unwrap_or_default(), iprp].concat(),
        );
        [isobox(b"ftyp", b"avif\0\0\0\0"), meta, isobox(b"mdat", trailer)].concat()
    }

    #[test]
    fn reads_the_nclx_of_the_primary_item() {
        assert!(!has_hdr_transfer(&heif(Some(1), true, &[]), "heifload_buffer"));
        assert!(has_hdr_transfer(&heif(Some(2), true, &[]), "heifload_buffer"));
        // Without pitm or ipma, any nclx in ipco counts.
        assert!(has_hdr_transfer(&heif(None, true, &[]), "heifload_buffer"));
        assert!(has_hdr_transfer(&heif(Some(1), false, &[]), "heifload_buffer"));
        assert!(!has_hdr_transfer(&heif(Some(2), true, &[]), "pngload_buffer"));
    }

    #[test]
    fn heif_bytes_outside_ipco_are_ignored() {
        let lookalike = b"colrnclx\x00\x09\x00\x10\x00\x09\x80";
        // In the coded data or the Exif item, both in mdat.
        assert!(!has_hdr_transfer(&heif(Some(1), true, lookalike), "heifload_buffer"));
        // No meta box at all.
        let bare = [isobox(b"ftyp", b"avif\0\0\0\0"), isobox(b"mdat", lookalike)].concat();
        assert!(!has_hdr_transfer(&bare, "heifload_buffer"));
        assert!(!has_hdr_transfer(lookalike, "heifload_buffer"));
    }

    #[test]
    fn heif_boxes_of_every_size_form_are_walked() {
        let meta_after = |mdat: Vec<u8>| {
            let file = heif(Some(2), true, &[]);
            // Move mdat in front of meta: ftyp, mdat, meta.
            let ftyp = isobox(b"ftyp", b"avif\0\0\0\0");
            let meta = file[ftyp.len()..file.len() - 8].to_vec();
            [ftyp, mdat, meta].concat()
        };
        // A 64-bit size.
        let large = [&1u32.to_be_bytes(), b"mdat".as_slice(), &20u64.to_be_bytes(), &[0; 4]].concat();
        assert!(has_hdr_transfer(&meta_after(large), "heifload_buffer"));
        // A box that runs to the end hides whatever follows it.
        let to_end = [&0u32.to_be_bytes(), b"mdat".as_slice()].concat();
        assert!(!has_hdr_transfer(&meta_after(to_end), "heifload_buffer"));
        // A size past the end stops the walk.
        let past = [&u32::MAX.to_be_bytes(), b"mdat".as_slice()].concat();
        assert!(!has_hdr_transfer(&meta_after(past), "heifload_buffer"));
    }
}
