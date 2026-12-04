//! Tuse TUI: an inline terminal client. It sends `Request`s to the core and
//! renders the `Event`s it receives; it holds no agent logic.

use crossterm::cursor::SetCursorStyle;
use crossterm::event::{
    DisableBracketedPaste, EnableBracketedPaste, KeyboardEnhancementFlags,
    PopKeyboardEnhancementFlags, PushKeyboardEnhancementFlags,
};
use crossterm::execute;
use crossterm::terminal;
use live::Live;
use std::io::stdout;
use tokio::sync::mpsc::{UnboundedReceiver, UnboundedSender};
use tuse_core::types::{Command, Complete, Event, Provider, Request, ToolCall};
use widget::Editor;

mod app;
mod block;
mod choose;
mod clip;
mod commands;
mod comp;
mod config;
mod context;
mod draft;
mod draw;
mod files;
mod form;
mod handle;
mod input;
mod live;
mod lua;
mod md;
mod modal;
mod modal_key;
mod notes;
mod pickers;
mod prefix;
#[cfg(test)]
mod prompt_tests;
mod questions;
mod render;
mod spawn;
mod theme;
mod widget;

struct Tui {
    tx: UnboundedSender<Request>,
    input: Editor,
    reported: String,
    width: usize,
    height: usize,
    busy: bool,
    quit: bool, // `t.command.quit()` was called
    /// Pinned `t.render` blocks, drawn above the prompt.
    pins: Vec<notes::Pin>,
    usage: tuse_core::types::Usage,
    last_context: Option<i64>,
    model: [String; 3],
    next_id: u64,
    requests: std::collections::HashMap<u64, (String, String)>,
    started: bool,
    live: Option<Live>,
    pending: Vec<ToolCall>,
    commands: Vec<Command>,
    /// Completes as of the last `#`, to send `#name` tokens in raw form.
    completes: Vec<Complete>,
    /// Providers as of the last `/providers`, for its menu.
    providers: Vec<Provider>,
    /// A picker or an ask, shown instead of the prompt editor while open.
    modal: Option<modal::Modal>,
    printed: Vec<String>,
    cursor_row: u16,
    /// Rows the live area took in the last frame.
    rows: usize,
    frame: usize,
}

pub async fn run(
    tx: UnboundedSender<Request>,
    mut rx: UnboundedReceiver<Event>,
) -> anyhow::Result<()> {
    let (w, h) = terminal::size()?;
    let mut tui = Tui::new(tx, w as usize, h as usize);
    terminal::enable_raw_mode()?;
    // Kitty keyboard protocol (where supported) lets us tell Shift+Enter from Enter.
    let kitty = terminal::supports_keyboard_enhancement().unwrap_or(false);
    if kitty {
        let flags = KeyboardEnhancementFlags::DISAMBIGUATE_ESCAPE_CODES;
        execute!(stdout(), PushKeyboardEnhancementFlags(flags))?;
    }
    execute!(stdout(), SetCursorStyle::BlinkingBar, EnableBracketedPaste)?;
    let res = tui.run(&mut rx).await;
    execute!(
        stdout(),
        SetCursorStyle::DefaultUserShape,
        DisableBracketedPaste
    )?;
    if kitty {
        execute!(stdout(), PopKeyboardEnhancementFlags)?;
    }
    terminal::disable_raw_mode()?;
    res
}

impl Tui {
    fn new(tx: UnboundedSender<Request>, width: usize, height: usize) -> Self {
        Self {
            tx,
            input: Editor::default(),
            reported: String::new(),
            width,
            height,
            busy: false,
            quit: false,
            pins: vec![],
            usage: Default::default(),
            last_context: None,
            model: Default::default(),
            next_id: 0,
            requests: Default::default(),
            started: false,
            live: None,
            pending: vec![],
            commands: vec![],
            completes: vec![],
            providers: vec![],
            modal: None,
            printed: vec![],
            cursor_row: 0,
            rows: 0,
            frame: 0,
        }
    }
}
