//! Pure widgets: they keep their own state and draw themselves, but know nothing of the
//! app. Whoever creates one decides what its results mean (see `modal`).

mod editor;
mod layout;
mod picker;
mod view;

pub(crate) use editor::{Editor, Key as EditorKey, clean};
pub(crate) use picker::{Item, Key as PickerKey, Picker};
pub(crate) use view::View;
