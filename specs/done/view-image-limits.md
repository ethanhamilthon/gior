# Limit and resize image attachments in `view()`

Status: implemented.

## Problem

Gior sends `view()` attachments as inline base64 on every model step that replays their history. The existing 10 MiB per-file limit allows large attachments even when the model's reported input-token count and cache hit rate look reasonable.

## Expected behavior

- Add `view(path, compress="auto")`. Existing `view(path)` calls use `auto`. Accept only `"auto"`, `"x2"`, and `"x4"`; invalid values return a tool error listing the supported modes.
- Every prepared attachment must be at most **3 MiB** (3,145,728 encoded image bytes, before base64) and at most **2,800 px on its longest side**. These limits apply to the attachment sent to the model, not the source file. A source larger than 3 MiB may still be attached after resizing.
- `auto`: pass the original bytes through if both limits are already met. Otherwise fit the image within the pixel cap, then reduce dimensions further if necessary to meet the byte cap.
- `x2` / `x4`: start by scaling both source dimensions to one half / one quarter, respectively. Apply the same hard caps afterward; these modes may therefore shrink an image further. For example, a 6,000 × 4,000 image targets 3,000 × 2,000 with `x2`, then becomes 2,800 × 1,867 or smaller.
- Preserve aspect ratio up to pixel rounding, never upscale, and never modify the source file. Preserve transparency when resizing. Do not silently flatten animated images: pass them through if unchanged and within both limits, or return a clear tool error if an animated transform is not supported.
- If an image cannot be prepared within the limits, return a clear error and attach nothing. Keep separate bounded source-read and decode safeguards; the attachment byte cap is not a bound on source bytes or decoded pixels.
- Apply the same preparation rules when restoring attachments on resume. Retain the requested compression mode alongside each stored attachment path so explicit scaling is replayed; existing path-only records default to `auto`. Missing or invalid attachments must not prevent resume.

## Placement and scope

`view()` is a built-in REPL helper; resume reconstructs its attachments independently of the UI. Keep the shared preparation logic in `giorlib` so both paths enforce the same limits and both provider adapters receive the same prepared images. No plugin or TUI-specific policy is needed. Attachment count, a cumulative request budget, and changes to history replay are out of scope.

## Acceptance criteria

- `view(path)` and `view(path, compress="auto")` produce identical results; an in-bounds image is byte-for-byte unchanged.
- Test an image over the pixel cap alone and an image over the byte cap alone. Every successful output satisfies both limits after decoding its base64. Cover the inclusive limits and portrait and landscape images.
- Test `x2` and `x4` on an otherwise in-bounds image, and forced scaling that still needs the hard caps. Test invalid modes, transparency, animated input, and preparation failures. Verify source files remain unchanged.
- Verify that explicit modes and attachment limits survive resume, and that legacy path-only records use `auto` without blocking resume when a source file is missing.
