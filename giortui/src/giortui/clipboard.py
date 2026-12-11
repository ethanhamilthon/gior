"""Read the local clipboard only in response to a paste shortcut."""
from __future__ import annotations

import os
import shutil
import sys
from pathlib import Path
from tempfile import NamedTemporaryFile

from giorlib import GIOR_HOME, VIEW_MAX_BYTES
from giorlib.utils.processes import run_command

# AppKit can read image data directly (pbpaste is text-only). Screenshots and
# other apps often supply TIFF; convert it to PNG for the existing view() tool.
_MAC_IMAGE = """
ObjC.import('AppKit');
const board = $.NSPasteboard.generalPasteboard;
let data = board.dataForType($.NSPasteboardTypePNG);
if (data.isNil()) {
    let image = board.dataForType($.NSPasteboardTypeTIFF);
    if (image.isNil()) image = board.dataForType('public.jpeg');
    if (!image.isNil()) {
        const bitmap = $.NSBitmapImageRep.imageRepWithData(image);
        if (!bitmap.isNil()) {
            data = bitmap.representationUsingTypeProperties($.NSBitmapImageFileTypePNG, $({}));
        }
    }
}
if (!data.isNil()) $.NSFileHandle.fileHandleWithStandardOutput.writeData(data);
"""


def is_clipboard_paste(key) -> bool:
    if key.name == "BRACKETED_PASTE":
        # Some terminals signal an image-only paste with an empty paste event.
        return not key.text
    if key.released:
        return False
    return str(key) == "\x16" or (
        (key.modifiers_bits & 0x3f) in (4, 8)  # Ctrl or Super/Cmd, ignoring lock keys
        and key.value.casefold() in ("v", "м")
    )


async def _read(*cmd: str) -> bytes:
    result = await run_command(*cmd, timeout=2, stdout_limit=VIEW_MAX_BYTES + 1)
    return result.stdout if result.returncode == 0 else b""


def _save_image(data: bytes, suffix: str) -> Path:
    if len(data) > VIEW_MAX_BYTES:
        raise ValueError(f"Clipboard image exceeds {VIEW_MAX_BYTES // (1024 * 1024)} MiB")
    folder = GIOR_HOME / "clipboard"
    folder.mkdir(mode=0o700, parents=True, exist_ok=True)
    with NamedTemporaryFile(dir=folder, prefix="paste-", suffix=suffix, delete=False) as f:
        path = Path(f.name)
        try:
            f.write(data)
            f.flush()
        except OSError:
            path.unlink(missing_ok=True)
            raise
    return path.resolve()


async def read_clipboard() -> Path | str:
    """Save a clipboard image and return its path, or return plain text."""
    if sys.platform == "darwin":
        data = await _read("/usr/bin/osascript", "-l", "JavaScript", "-e", _MAC_IMAGE)
        if data.startswith(b"\x89PNG\r\n\x1a\n"):
            return _save_image(data, ".png")
        return (await _read("/usr/bin/pbpaste")).decode("utf-8", errors="replace")

    if os.environ.get("WAYLAND_DISPLAY") and shutil.which("wl-paste"):
        types_cmd = ("wl-paste", "--list-types")
        paste_cmd = ("wl-paste", "--no-newline", "--type")
        text_type = "text"
    elif os.environ.get("DISPLAY") and shutil.which("xclip"):
        paste_cmd = ("xclip", "-selection", "clipboard", "-out", "-target")
        types_cmd = (*paste_cmd, "TARGETS")
        text_type = "UTF8_STRING"
    else:
        return ""

    types = (await _read(*types_cmd)).splitlines()
    for mime, suffix, signature in (("image/png", ".png", b"\x89PNG\r\n\x1a\n"),
                                    ("image/jpeg", ".jpg", b"\xff\xd8\xff")):
        if mime.encode() in types:
            data = await _read(*paste_cmd, mime)
            if data.startswith(signature):
                return _save_image(data, suffix)
    return (await _read(*paste_cmd, text_type)).decode("utf-8", errors="replace")
