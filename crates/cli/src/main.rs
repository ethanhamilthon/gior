//! Start one core and connect the TUI or JSON-RPC over stdio (`tuse rpc`).

mod args;
mod rpc;
mod update;

use anyhow::Result;
use args::Cmd;
use tokio::sync::mpsc::unbounded_channel;

fn main() -> Result<()> {
    let (args, headless) = match args::parse(std::env::args().skip(1))? {
        Cmd::Version => {
            println!("tuse {}", env!("CARGO_PKG_VERSION"));
            return Ok(());
        }
        Cmd::Help => {
            println!("{}", args::USAGE);
            return Ok(());
        }
        Cmd::Update => return update::run(),
        Cmd::Run { args, headless } => (args, headless),
    };
    let cfg = tuse_core::Core::new(args)?;
    tokio::runtime::Runtime::new()?.block_on(run(cfg, headless))
}

async fn run(cfg: tuse_core::Core, headless: bool) -> Result<()> {
    let (req_tx, req_rx) = unbounded_channel();
    let (ev_tx, ev_rx) = unbounded_channel();
    let core = tokio::spawn(cfg.serve(req_rx, ev_tx));
    if headless {
        return rpc::run(req_tx, ev_rx, core).await;
    }
    let res = tuse_tui::run(req_tx, ev_rx).await;
    core.await??;
    res
}
