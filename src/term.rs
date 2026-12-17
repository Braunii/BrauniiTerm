use crate::config::Config;
use alacritty_terminal::{
    Term,
    event::{Event, EventListener, WindowSize},
    event_loop::{EventLoop, EventLoopSender, Msg},
    sync::FairMutex,
    term::{self, test::TermSize},
    tty,
    vte::ansi,
};
use eframe::egui;
use std::{
    borrow::Cow,
    collections::HashMap,
    path::{Path, PathBuf},
    sync::{Arc, Mutex, OnceLock},
};

type ColorReply = Arc<dyn Fn(ansi::Rgb) -> String + Sync + Send>;

#[derive(Default)]
pub struct Shared {
    pub title: Option<String>,
    pub exited: bool,
    pub bell: bool,
    pub clipboard: Option<String>,
    pub color_requests: Vec<(usize, ColorReply)>,
}

#[derive(Clone)]
pub struct Listener {
    shared: Arc<Mutex<Shared>>,
    sender: Arc<OnceLock<EventLoopSender>>,
    size: Arc<Mutex<WindowSize>>,
    ctx: egui::Context,
}

impl EventListener for Listener {
    fn send_event(&self, event: Event) {
        let write = |s: String| {
            if let Some(tx) = self.sender.get() {
                let _ = tx.send(Msg::Input(Cow::Owned(s.into_bytes())));
            }
        };
        match event {
            Event::PtyWrite(s) => write(s),
            Event::TextAreaSizeRequest(f) => write(f(*self.size.lock().unwrap())),
            Event::Title(t) => self.shared.lock().unwrap().title = Some(t),
            Event::ResetTitle => self.shared.lock().unwrap().title = None,
            Event::Bell => self.shared.lock().unwrap().bell = true,
            Event::ClipboardStore(_, s) => self.shared.lock().unwrap().clipboard = Some(s),
            Event::ColorRequest(i, f) => self.shared.lock().unwrap().color_requests.push((i, f)),
            Event::Exit | Event::ChildExit(_) => self.shared.lock().unwrap().exited = true,
            _ => {}
        }
        self.ctx.request_repaint();
    }
}

pub struct Session {
    pub term: Arc<FairMutex<Term<Listener>>>,
    pub shared: Arc<Mutex<Shared>>,
    sender: EventLoopSender,
    size: Arc<Mutex<WindowSize>>,
    pid: u32,
    pub hold: bool,
}

pub fn term_config(cfg: &Config) -> term::Config {
    let shape = match cfg.cursor.style.as_str() {
        "beam" => ansi::CursorShape::Beam,
        "underline" => ansi::CursorShape::Underline,
        _ => ansi::CursorShape::Block,
    };
    term::Config {
        scrolling_history: cfg.terminal.scrollback,
        default_cursor_style: ansi::CursorStyle { shape, blinking: cfg.cursor.blink },
        ..Default::default()
    }
}

impl Session {
    pub fn spawn(
        ctx: &egui::Context,
        cfg: &Config,
        size: WindowSize,
        dir: Option<PathBuf>,
        command: Option<Vec<String>>,
        hold: bool,
        banner: Option<String>,
    ) -> std::io::Result<Self> {
        let argv = match command {
            Some(c) if !c.is_empty() => Some(c),
            _ if !cfg.shell.program.is_empty() => {
                let mut v = vec![cfg.shell.program.clone()];
                v.extend(cfg.shell.args.clone());
                Some(v)
            }
            _ => None,
        };
        let shell = argv.map(|mut v| {
            let program = v.remove(0);
            tty::Shell::new(program, v)
        });

        let mut env = HashMap::new();
        env.insert("TERM".into(), "xterm-256color".into());
        env.insert("COLORTERM".into(), "truecolor".into());
        env.insert("TERM_PROGRAM".into(), "BrauniiTerm".into());
        env.insert("TERM_PROGRAM_VERSION".into(), env!("CARGO_PKG_VERSION").into());

        let options = tty::Options {
            shell,
            working_directory: dir.filter(|d| d.is_dir()),
            drain_on_exit: true,
            env,
        };
        let pty = tty::new(&options, size, 0)?;
        let pid = pty.child().id();

        let shared = Arc::new(Mutex::new(Shared::default()));
        let shared_size = Arc::new(Mutex::new(size));
        let listener = Listener {
            shared: shared.clone(),
            sender: Arc::new(OnceLock::new()),
            size: shared_size.clone(),
            ctx: ctx.clone(),
        };

        let mut term = Term::new(
            term_config(cfg),
            &TermSize::new(size.num_cols as usize, size.num_lines as usize),
            listener.clone(),
        );
        if let Some(b) = banner {
            let mut parser: ansi::Processor = ansi::Processor::new();
            parser.advance(&mut term, b.as_bytes());
        }
        let term = Arc::new(FairMutex::new(term));

        let event_loop = EventLoop::new(term.clone(), listener.clone(), pty, true, false)?;
        let sender = event_loop.channel();
        let _ = listener.sender.set(sender.clone());
        event_loop.spawn();

        Ok(Self { term, shared, sender, size: shared_size, pid, hold })
    }

    pub fn write(&self, bytes: impl Into<Cow<'static, [u8]>>) {
        let bytes = bytes.into();
        if !bytes.is_empty() {
            let _ = self.sender.send(Msg::Input(bytes));
        }
    }

    pub fn resize(&self, size: WindowSize) {
        let mut cur = self.size.lock().unwrap();
        if cur.num_cols == size.num_cols
            && cur.num_lines == size.num_lines
            && cur.cell_width == size.cell_width
            && cur.cell_height == size.cell_height
        {
            return;
        }
        *cur = size;
        drop(cur);
        self.term
            .lock()
            .resize(TermSize::new(size.num_cols as usize, size.num_lines as usize));
        let _ = self.sender.send(Msg::Resize(size));
    }

    pub fn cwd(&self) -> Option<PathBuf> {
        std::fs::read_link(format!("/proc/{}/cwd", self.pid)).ok()
    }

    /// Name of the program in the foreground, if it isn't the shell itself.
    pub fn running_job(&self) -> Option<String> {
        if self.shared.lock().unwrap().exited {
            return None;
        }
        let stat = std::fs::read_to_string(format!("/proc/{}/stat", self.pid)).ok()?;
        // Fields after "(comm)": state ppid pgrp session tty_nr tpgid
        let tpgid: i64 = stat.rsplit_once(')')?.1.split_whitespace().nth(5)?.parse().ok()?;
        if tpgid <= 0 || tpgid == self.pid as i64 {
            return None;
        }
        let comm = std::fs::read_to_string(format!("/proc/{tpgid}/comm")).ok()?;
        Some(comm.trim().to_string())
    }

    pub fn title(&self) -> String {
        if let Some(t) = self.shared.lock().unwrap().title.clone() {
            return t;
        }
        match self.cwd() {
            Some(p) => p
                .file_name()
                .map_or_else(|| "/".into(), |n| n.to_string_lossy().into_owned()),
            None => "shell".into(),
        }
    }
}

impl Drop for Session {
    fn drop(&mut self) {
        let _ = self.sender.send(Msg::Shutdown);
    }
}

pub fn absolute(p: &Path) -> PathBuf {
    std::fs::canonicalize(p).unwrap_or_else(|_| p.to_path_buf())
}
