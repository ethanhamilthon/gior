//! Block and inline tags of the markdown renderer: lists, quotes, headings,
//! code blocks, tables, links and emphasis.

use super::block::W;
use super::code::{fence_spans, spans_lines};
use super::table;
use crate::block::{self, Element};
use crate::theme::{open, paint};
use pulldown_cmark::{Tag, TagEnd};

impl W {
    pub(super) fn start(&mut self, tag: Tag) {
        match tag {
            Tag::Emphasis => self.style(Some("\x1b[3m".into())),
            Tag::Strong => self.style(Some("\x1b[1m".into())),
            Tag::Strikethrough => self.style(Some("\x1b[9m".into())),
            Tag::Link { dest_url, .. } | Tag::Image { dest_url, .. } => {
                self.link = Some((dest_url.to_string(), String::new()));
                self.style(Some(open(&self.theme.link)));
            }
            Tag::TableCell | Tag::TableRow | Tag::TableHead | Tag::Paragraph => {}
            Tag::HtmlBlock | Tag::MetadataBlock(_) | Tag::FootnoteDefinition(_) => self.flush(),
            _ => {
                self.flush();
                self.start_block(tag);
            }
        }
    }

    pub(super) fn start_block(&mut self, tag: Tag) {
        match tag {
            Tag::Heading { level, .. } => {
                self.text += &paint(
                    &self.theme.muted,
                    &format!("{} ", "#".repeat(level as usize)),
                );
                self.style(Some(open(&self.theme.heading)));
                if level == pulldown_cmark::HeadingLevel::H1 {
                    self.style(Some("\x1b[4m".into()));
                }
            }
            Tag::BlockQuote(_) => self.quote += 1,
            Tag::List(start) => self.lists.push((start, 2)),
            Tag::Item => {
                let Some(list) = self.lists.last_mut() else {
                    return;
                };
                let marker = match &mut list.0 {
                    Some(n) => (format!("{n}. "), *n += 1).0,
                    None => "- ".to_string(),
                };
                list.1 = marker.chars().count();
                self.marker = Some(paint(&self.theme.muted, &marker));
            }
            Tag::CodeBlock(_) => self.code = Some(String::new()),
            Tag::Table(aligns) => self.table = Some((aligns, vec![])),
            _ => {}
        }
    }

    pub(super) fn end(&mut self, tag: TagEnd) {
        match tag {
            TagEnd::Emphasis | TagEnd::Strong | TagEnd::Strikethrough => self.style(None),
            TagEnd::Link | TagEnd::Image => {
                self.style(None);
                let (url, text) = self.link.take().unwrap_or_default();
                if !url.is_empty() && url != text && !url.starts_with('#') {
                    self.text += &format!(" {}", paint(&self.theme.muted, &format!("({url})")));
                    self.text.extend(self.styles.iter().map(String::as_str));
                }
            }
            TagEnd::Heading(_) => {
                self.flush();
                self.styles.clear();
            }
            TagEnd::BlockQuote(_) => (self.flush(), self.quote -= 1).1,
            TagEnd::List(_) => (self.flush(), self.lists.pop()).0,
            TagEnd::CodeBlock => self.code_block(),
            TagEnd::TableCell => {
                let cell = std::mem::take(&mut self.text);
                self.row.push(cell.trim().to_string());
            }
            TagEnd::TableHead | TagEnd::TableRow => {
                let row = std::mem::take(&mut self.row);
                if let Some(t) = &mut self.table {
                    t.1.push(row);
                }
            }
            TagEnd::Table => {
                let (aligns, rows) = self.table.take().unwrap_or_default();
                let (first, rest) = self.prefixes();
                (self.out).extend(table::draw(&rows, &aligns, self.width, &first, &rest));
            }
            _ => self.flush(),
        }
    }

    fn code_block(&mut self) {
        let src = self.code.take().unwrap_or_default();
        let muted = crate::config::ui().code.muted;
        let (first, rest) = self.prefixes();
        let lines = src
            .strip_suffix('\n')
            .unwrap_or(&src)
            .split('\n')
            .enumerate()
            .flat_map(|(i, line)| {
                let lead = if i == 0 { &first } else { &rest };
                spans_lines(
                    &fence_spans(line, self.theme.code, muted),
                    self.width,
                    lead,
                    &rest,
                )
            })
            .collect();
        self.out
            .extend(block::decorate(Element::Code, lines, self.width));
    }
}
