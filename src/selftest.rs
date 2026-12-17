//! Scripted end-to-end driver, compiled only with `--features selftest`.
//! BRAUNIITERM_SCRIPT points to a file with one command per line:
//!   wait <ms> | text <chars> | key <ctrl+shift+Name> | dump <file> | shot <file.ppm> | quit
use crate::term::Session;
use alacritty_terminal::{
    grid::Dimensions,
    index::{Column, Line, Point},
};
use eframe::egui::{self, Event, Key, Modifiers};
use std::{collections::VecDeque, io::Write, time::Instant};

#[derive(Default)]
pub struct SelfTest {
    lines: VecDeque<String>,
    resume: Option<Instant>,
    /// Pointer events to feed into upcoming frames, one batch per frame.
    pub pending: VecDeque<Vec<Event>>,
}

impl SelfTest {
    pub fn from_env() -> Self {
        let lines = std::env::var("BRAUNIITERM_SCRIPT")
            .ok()
            .and_then(|p| std::fs::read_to_string(p).ok())
            .map(|s| s.lines().map(String::from).collect())
            .unwrap_or_default();
        Self { lines, ..Default::default() }
    }

    pub fn run(&mut self, ctx: &egui::Context, keys: &mut Vec<Event>, tab: Option<&Session>) {
        if self.lines.is_empty() {
            return;
        }
        ctx.request_repaint();
        if self.resume.is_some_and(|t| Instant::now() < t) {
            return;
        }
        let line = self.lines.pop_front().unwrap();
        let (cmd, arg) = line.split_once(' ').unwrap_or((&line, ""));
        // Give each step a moment to be processed.
        let mut delay = 120;
        match cmd {
            "wait" => delay = arg.parse().unwrap(),
            "text" => keys.push(Event::Text(arg.into())),
            "key" => {
                let mut m = Modifiers::NONE;
                let mut key = None;
                for part in arg.split('+') {
                    match part {
                        "ctrl" => m.ctrl = true,
                        "shift" => m.shift = true,
                        "alt" => m.alt = true,
                        k => key = Key::from_name(k),
                    }
                }
                keys.push(Event::Key {
                    key: key.expect("unknown key"),
                    physical_key: None,
                    pressed: true,
                    repeat: false,
                    modifiers: m,
                });
            }
            "dump" => {
                let mut out = String::new();
                if let Some(t) = tab {
                    let term = t.term.lock();
                    let end = Point::new(Line(term.screen_lines() as i32 - 1), Column(term.columns() - 1));
                    out = term.bounds_to_string(Point::new(Line(0), Column(0)), end);
                    out += &format!("\n[{}x{}]\n", term.columns(), term.screen_lines());
                }
                std::fs::write(arg, out).unwrap();
            }
            "shot" => {
                let path = arg.to_string();
                ctx.send_viewport_cmd(egui::ViewportCommand::Screenshot(
                    egui::ScreenshotCallback::new(move |img| {
                        let mut out = format!("P6 {} {} 255\n", img.width(), img.height()).into_bytes();
                        for px in img.pixels() {
                            out.extend([px.r(), px.g(), px.b()]);
                        }
                        std::fs::File::create(&path).unwrap().write_all(&out).unwrap();
                    }),
                ));
                delay = 700;
            }
            "click" => {
                let (x, y) = arg.split_once(' ').unwrap();
                let pos = egui::pos2(x.parse().unwrap(), y.parse().unwrap());
                let ev = |pressed| Event::PointerButton {
                    pos,
                    button: egui::PointerButton::Primary,
                    pressed,
                    modifiers: Modifiers::NONE,
                };
                self.pending.push_back(vec![Event::PointerMoved(pos)]);
                self.pending.push_back(vec![ev(true)]);
                self.pending.push_back(vec![ev(false)]);
            }
            "quit" => std::process::exit(0),
            _ => {}
        }
        self.resume = Some(Instant::now() + std::time::Duration::from_millis(delay));
    }
}
