//! `/reload`: run the user config again from a clean state and restart the agent's Lua VM.

use crate::types::{Event, Message};
use crate::{config, run::Run, state::Core};
use anyhow::Result;

impl Core {
    /// `/reload`: run the user config again from a clean state, give the idle run a fresh
    /// agent VM with the new system prompt, and send the client what changed.
    pub(crate) fn reload(&self, run: Option<&mut Run>) -> Result<()> {
        let res = config::reload().and_then(|()| run.map_or(Ok(()), Run::restart));
        self.send(Event::Client {
            config: config::client::get(),
        });
        res
    }
}

impl Run {
    /// A fresh agent VM, and the current system prompt for the session.
    pub fn restart(&mut self) -> Result<()> {
        self.vm = std::sync::Arc::new(crate::lua::Vm::new(self.session_id)?);
        if let Some(Message::System(s)) = self.session.messages.first_mut() {
            *s = config::system_prompt();
        }
        Ok(())
    }
}
