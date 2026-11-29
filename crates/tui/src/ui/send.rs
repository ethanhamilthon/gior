use crate::kit::clipboard::Pasted;
use crate::kit::editor::Editor;
use crate::ui::app::App;
use tuse_core::Refs;

impl App {
    pub(super) fn refresh_input(&mut self) {
        let input = self.session.input();
        if input == self.input {
            return;
        }
        self.input = input;
        let editor = Editor::from_input(&self.input);
        if let Some(saved) = &mut self.saved_editor {
            *saved = editor;
        } else {
            self.editor = editor;
            if self.picker.as_ref().is_some_and(|p| p.kind.is_token()) {
                self.picker = None;
            }
            self.dismissed = None;
        }
        if let Some(id) = self.steering.take() {
            self.session.withdraw_input(id);
        }
    }

    pub(super) fn commit_input(&mut self) {
        let input = self.saved_editor.as_ref().unwrap_or(&self.editor).input();
        if input == self.input {
            return;
        }
        match self.session.edit_input(&self.input, &input) {
            Ok(true) => self.input = input,
            Ok(false) => self.refresh_input(),
            Err(e) => self.error(format!("Save draft: {e}")),
        }
    }

    pub(super) fn clear_input(&mut self) {
        self.saved_editor
            .as_mut()
            .unwrap_or(&mut self.editor)
            .clear();
        self.commit_input();
    }
    pub(super) fn finish_edit(&mut self, before: Option<Vec<char>>) {
        if self.searching() {
            let q = self.editor.text();
            if let Some(p) = &mut self.picker {
                p.filter(&q);
            }
            return;
        }
        if self.answering() {
            return;
        }
        let changed = before.is_none_or(|buf| self.editor.differs_from(&buf));
        if changed && let Some(id) = self.steering.take() {
            self.session.withdraw_input(id);
        }
        self.update_token_picker();
        if changed
            && self.picker.is_none()
            && !self.is_command_input()
            && self.dismissed.as_deref() != Some(self.editor.token().1.as_str())
        {
            self.commit_input();
        }
    }

    fn is_command_input(&self) -> bool {
        self.editor.text().strip_prefix('/').is_some_and(|s| {
            !s.split_whitespace()
                .next()
                .unwrap_or_default()
                .contains('/')
        })
    }

    pub fn paste(&mut self, s: &str) {
        self.refresh_input();
        self.selection = Default::default();
        if self.input_disabled() {
            return;
        }
        if s.is_empty() {
            return self.paste_clipboard();
        }
        let before = Some(self.editor.snapshot());
        if self.searching() {
            self.editor.insert(&s.replace('\n', " "));
        } else if self.secret_input() {
            self.editor.insert(&s.replace(['\r', '\n'], ""));
        } else {
            self.editor.insert(s);
        }
        self.finish_edit(before);
    }

    pub fn paste_clipboard(&mut self) {
        self.refresh_input();
        if self.input_disabled() {
            return;
        }
        let dir = tuse_core::tuse_home().join(&self.session.id).join("images");
        match crate::kit::clipboard::read(&dir) {
            Ok(Pasted::Image(_)) if self.searching() || self.answering() => {}
            Ok(Pasted::Image(path)) => {
                let before = Some(self.editor.snapshot());
                self.editor.insert_image(path);
                self.editor.insert(" ");
                self.finish_edit(before);
            }
            Ok(Pasted::Text(t)) => self.paste(&t),
            Ok(Pasted::Nothing) => {}
            Err(e) => self.error(format!("Clipboard: {e}")),
        }
    }

    pub(super) fn submit(&mut self) {
        if self.steering.is_some() {
            return;
        }
        let text = self.editor.text();
        let trimmed = text.trim();
        if trimmed.is_empty() {
            return;
        }
        if let Some(rest) = text.strip_prefix('/') {
            let (name, after) = rest.split_once(char::is_whitespace).unwrap_or((rest, ""));
            let has_ws = rest.len() > name.len();
            if !name.is_empty() && !name.contains('/') {
                if matches!(name, "providers" | "plugins") {
                    match tuse_config::command_words(after) {
                        Ok(words) => {
                            let saved = std::mem::take(&mut self.editor);
                            let ok = if name == "providers" {
                                self.run_providers(&words)
                            } else {
                                self.run_plugins(&words)
                            };
                            if !ok {
                                self.editor = saved;
                            }
                        }
                        Err(e) => self.error(format!("/{name}: {e}")),
                    }
                    return;
                }
                if crate::ui::picker::COMMANDS.iter().any(|(n, _)| *n == name) {
                    if has_ws {
                        self.error(format!("/{name} takes no words"));
                        return;
                    }
                    self.editor.clear();
                    self.run_command(name);
                    return;
                }
                if self.session.config().commands.contains(name) {
                    if has_ws {
                        self.error(format!("/{name} takes no words"));
                    } else if self.session.run_command(name, &[]).is_ok() {
                        self.editor.clear();
                    }
                    return;
                }
                self.error(format!("Unknown command /{name}"));
                return;
            }
        }
        self.picker = None;
        self.scroll = 0;
        let refs = self.refs();
        match tuse_core::build_input(trimmed, refs) {
            Ok(input) => {
                let (id, queued) = self.session.submit(input);
                if queued {
                    self.steering = Some(id);
                } else {
                    self.clear_input();
                }
            }
            Err(e) => self.error(e),
        }
    }

    pub(crate) fn refs(&self) -> Refs {
        let refs = self.editor.refs();
        Refs {
            images: refs.images,
            files: refs.files,
            strict: false,
            cwd: self.cwd.clone(),
        }
    }
}
