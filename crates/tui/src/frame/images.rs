use base64::{Engine, engine::general_purpose::STANDARD};
use crossterm::{QueueableCommand, cursor::MoveTo};
use std::{
    io::{self, Read, Write},
    path::{Path, PathBuf},
    sync::Arc,
};

const MAX_BYTES: usize = 5 * 1024 * 1024;
const MAX_TILES: usize = 12;

#[derive(Clone, Debug, PartialEq)]
pub(crate) enum Source {
    File(PathBuf),
    Data(Arc<str>),
}

#[derive(Clone, Debug, PartialEq)]
pub(crate) struct Tile {
    pub source: Source,
    pub col: usize,
    pub cols: usize,
    pub rows: usize,
}

pub(crate) fn tiles(
    sources: impl IntoIterator<Item = Source>,
    width: usize,
    rows: usize,
) -> Vec<Tile> {
    let cols = rows * 4;
    sources
        .into_iter()
        .take((width / (cols + 1)).min(MAX_TILES))
        .enumerate()
        .map(|(i, source)| Tile {
            source,
            col: i * (cols + 1),
            cols,
            rows,
        })
        .collect()
}

pub(crate) fn is_image(path: &Path) -> bool {
    path.extension().and_then(|s| s.to_str()).is_some_and(|s| {
        matches!(
            s.to_ascii_lowercase().as_str(),
            "png" | "jpeg" | "jpg" | "gif" | "webp"
        )
    })
}

pub(crate) fn supported() -> bool {
    let term = std::env::var("TERM").unwrap_or_default();
    let program = std::env::var("TERM_PROGRAM").unwrap_or_default();
    supports_kitty_graphics(
        &term,
        &program,
        std::env::var_os("KITTY_WINDOW_ID").is_some(),
        std::env::var_os("TMUX").is_some() || std::env::var_os("STY").is_some(),
    )
}

fn supports_kitty_graphics(
    term: &str,
    program: &str,
    kitty_window: bool,
    multiplexed: bool,
) -> bool {
    // Ghostty implements the Kitty graphics protocol under its own TERM name.
    !multiplexed
        && !term.starts_with("tmux")
        && !term.starts_with("screen")
        && (matches!(term, "xterm-kitty" | "xterm-ghostty") || program == "ghostty" || kitty_window)
}

fn thumbnail(source: &Source) -> Option<image::RgbaImage> {
    let bytes = match source {
        Source::File(path) => {
            let mut bytes = Vec::new();
            if !path.metadata().ok()?.is_file() {
                return None;
            }
            let file = std::fs::File::open(path).ok()?;
            file.take(MAX_BYTES as u64 + 1)
                .read_to_end(&mut bytes)
                .ok()?;
            bytes
        }
        Source::Data(url) => {
            let (mime, b64) = url.split_once(',')?;
            if !mime.starts_with("data:image/")
                || !mime.ends_with(";base64")
                || b64.len() > MAX_BYTES.div_ceil(3) * 4
            {
                return None;
            }
            STANDARD.decode(b64).ok()?
        }
    };
    if bytes.len() > MAX_BYTES {
        return None;
    }
    let mut reader = image::ImageReader::new(io::Cursor::new(bytes))
        .with_guessed_format()
        .ok()?;
    let mut limits = image::Limits::default();
    limits.max_image_width = Some(8192);
    limits.max_image_height = Some(8192);
    limits.max_alloc = Some(64 * 1024 * 1024);
    reader.limits(limits);
    Some(reader.decode().ok()?.thumbnail(192, 144).into_rgba8())
}

pub(crate) fn draw(
    out: &mut impl Write,
    id: u32,
    tile: &Tile,
    row: usize,
    pad: usize,
) -> io::Result<()> {
    let Some(rgba) = thumbnail(&tile.source) else {
        return Ok(());
    };
    let (w, h) = rgba.dimensions();
    let cols = tile
        .cols
        .min((tile.rows * 2 * w as usize).div_ceil(h as usize))
        .max(1);
    let rows = tile
        .rows
        .min((tile.cols * h as usize).div_ceil(w as usize * 2))
        .max(1);
    let b64 = STANDARD.encode(rgba.as_raw());
    let chunks = b64.as_bytes().chunks(4096);
    let last = chunks.len() - 1;
    out.queue(MoveTo((tile.col + pad) as u16, row as u16))?;
    for (i, chunk) in chunks.enumerate() {
        let more = usize::from(i != last);
        if i == 0 {
            write!(
                out,
                "\x1b_Ga=T,f=32,t=d,i={id},s={w},v={h},c={cols},r={rows},C=1,q=2,m={more};"
            )?;
        } else {
            write!(out, "\x1b_Gm={more};")?;
        }
        out.write_all(chunk)?;
        out.write_all(b"\x1b\\")?;
    }
    Ok(())
}

pub(crate) fn delete(out: &mut impl Write, id: u32) -> io::Result<()> {
    write!(out, "\x1b_Ga=d,d=I,i={id},q=2;\x1b\\")
}
#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn detects_kitty_and_ghostty_but_not_multiplexers() {
        assert!(supports_kitty_graphics("xterm-kitty", "", false, false));
        assert!(supports_kitty_graphics("xterm-ghostty", "", false, false));
        assert!(supports_kitty_graphics(
            "xterm-256color",
            "ghostty",
            false,
            false
        ));
        assert!(supports_kitty_graphics("xterm-256color", "", true, false));
        assert!(!supports_kitty_graphics("xterm-256color", "", false, false));
        assert!(!supports_kitty_graphics(
            "xterm-ghostty",
            "ghostty",
            false,
            true
        ));
        assert!(!supports_kitty_graphics(
            "screen-256color",
            "ghostty",
            false,
            false
        ));
        assert!(!supports_kitty_graphics("tmux-256color", "", true, false));
    }
}
