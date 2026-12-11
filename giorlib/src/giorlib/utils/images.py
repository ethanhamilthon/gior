"""Prepare the same bounded image attachments for view() and session resume."""
from __future__ import annotations

import base64
import io
from pathlib import Path

from PIL import Image

from giorlib.utils.files import regular_file_opener

VIEW_MAX_BYTES = 3 * 1024 * 1024
VIEW_MAX_SIDE = 2800
SOURCE_MAX_BYTES = 32 * 1024 * 1024
SOURCE_MAX_PIXELS = 40_000_000
_FORMATS = {"PNG": "image/png", "JPEG": "image/jpeg", "GIF": "image/gif", "WEBP": "image/webp"}
_MODES = {"auto": 1, "x2": 2, "x4": 4}


def _dimensions(size: tuple[int, int], side: int) -> tuple[int, int]:
    longest = max(size)
    return tuple(max(1, round(d * side / longest)) for d in size)


def load_image(path: Path, compress: str = "auto") -> tuple[dict, int]:
    if not isinstance(compress, str) or compress not in _MODES:
        raise ValueError('view() compress must be "auto", "x2", or "x4"')
    with open(path, "rb", opener=regular_file_opener) as file:
        data = file.read(SOURCE_MAX_BYTES + 1)
    if len(data) > SOURCE_MAX_BYTES:
        raise ValueError(f"{path}: image source exceeds 32 MiB")
    try:
        with Image.open(io.BytesIO(data), formats=list(_FORMATS)) as source:
            if source.width * source.height > SOURCE_MAX_PIXELS:
                raise ValueError(f"{path}: image source exceeds 40 million pixels")
            mime = _FORMATS[source.format]
            if compress == "auto" and max(source.size) <= VIEW_MAX_SIDE and len(data) <= VIEW_MAX_BYTES:
                source.load()
            else:
                if getattr(source, "is_animated", False):
                    raise ValueError(f"{path}: resizing animated images is not supported")
                data, mime = _resize(source, _MODES[compress])
    except (Image.DecompressionBombError, OSError, SyntaxError, OverflowError) as exc:
        raise ValueError(f"{path}: could not prepare a PNG, JPEG, GIF, or WebP image") from exc
    attachment = {"name": str(path), "mime": mime, "data": base64.b64encode(data).decode("ascii")}
    if compress != "auto":
        attachment["compress"] = compress
    return attachment, len(data)


def _resize(source: Image.Image, factor: int) -> tuple[bytes, str]:
    # Convert palette/key transparency to alpha before downsampling.
    transparent = "A" in source.getbands() or "transparency" in source.info
    pixels = source.convert("RGBA" if transparent else "RGB")
    pixels.info.clear()
    size = tuple(max(1, round(d / factor)) for d in source.size)
    if max(size) > VIEW_MAX_SIDE:
        size = _dimensions(size, VIEW_MAX_SIDE)
    while True:
        with io.BytesIO() as output:
            # Use lossless PNG for alpha, JPEG for opaque photographs.
            fmt = "PNG" if transparent or source.format != "JPEG" else "JPEG"
            pixels.resize(size, Image.Resampling.LANCZOS).save(output, format=fmt)
            if output.tell() <= VIEW_MAX_BYTES:
                return output.getvalue(), _FORMATS[fmt]
        side = max(size)
        if side == 1:
            raise ValueError("could not resize image within the attachment byte limit")
        size = _dimensions(source.size, max(1, side * 4 // 5))
