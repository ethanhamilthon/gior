//! A bash command in its own process group, its merged output collected by a reader
//! thread. Ending it always kills the whole group, so nothing it started outlives it.

use std::io::Read;
use std::process::{Child, Command, Stdio};
use std::sync::{Arc, Mutex};
use std::thread::JoinHandle;
use std::time::{Duration, Instant};

pub type Output = Arc<Mutex<Vec<u8>>>;

pub struct Proc {
    child: Child,
    pub out: Output,
    reader: Option<JoinHandle<()>>,
    reaped: bool,
}

fn kill_group(pid: u32) {
    unsafe {
        libc::kill(-(pid as i32), libc::SIGKILL);
    }
}

pub fn text(out: &Output) -> String {
    String::from_utf8_lossy(&out.lock().unwrap()).into_owned()
}

impl Proc {
    pub fn start(
        cmd: &str,
        cwd: Option<String>,
        env: Vec<(String, String)>,
    ) -> std::io::Result<Proc> {
        use std::os::unix::process::CommandExt;
        let mut c = Command::new("bash");
        c.arg("-c").arg(format!("exec 2>&1\n{cmd}"));
        c.stdin(Stdio::null())
            .stdout(Stdio::piped())
            .stderr(Stdio::null());
        c.process_group(0).envs(env);
        if let Some(cwd) = cwd {
            c.current_dir(cwd);
        }
        let mut child = c.spawn()?;
        let mut stdout = child.stdout.take().unwrap();
        let out = Output::default();
        let buf = out.clone();
        let reader = std::thread::spawn(move || {
            let mut chunk = [0u8; 8192];
            while let Ok(n @ 1..) = stdout.read(&mut chunk) {
                buf.lock().unwrap().extend_from_slice(&chunk[..n]);
            }
        });
        let reader = Some(reader);
        Ok(Proc {
            child,
            out,
            reader,
            reaped: false,
        })
    }

    pub fn pid(&self) -> u32 {
        self.child.id()
    }

    /// Whether bash has exited. It is not reaped yet, so its pid (the group id)
    /// cannot be reused until `reap`.
    pub fn exited(&self) -> bool {
        let mut info: libc::siginfo_t = unsafe { std::mem::zeroed() };
        let flags = libc::WEXITED | libc::WNOHANG | libc::WNOWAIT;
        let res = unsafe { libc::waitid(libc::P_PID, self.pid() as _, &mut info, flags) };
        res != 0 || unsafe { info.si_pid() } != 0
    }

    /// Kill what is left of the process group (or all of it) and reap bash: its exit code.
    pub fn reap(&mut self) -> Option<i32> {
        if self.reaped {
            return None;
        }
        self.reaped = true;
        kill_group(self.pid());
        self.child.wait().ok().and_then(|s| s.code())
    }

    /// The whole output, once the pipe is closed. A process that left the group
    /// (`setsid`) may keep it open: then give up waiting after a moment.
    pub fn collect(&mut self) -> String {
        let deadline = Instant::now() + Duration::from_millis(300);
        while let Some(r) = self.reader.take_if(|r| !r.is_finished()) {
            if Instant::now() > deadline {
                break;
            }
            self.reader = Some(r);
            std::thread::sleep(Duration::from_millis(5));
        }
        text(&self.out)
    }
}

impl Drop for Proc {
    fn drop(&mut self) {
        self.reap();
    }
}
