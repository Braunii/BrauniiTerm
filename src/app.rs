use crate::{
    config::{self, Config},
    effects, input, render,
    term::{Session, term_config},
    themes::Theme,
};
use alacritty_terminal::{
    event::WindowSize,
    grid::Scroll,
    index::{Column, Point, Side},
    selection::{Selection, SelectionType},
    term::{TermMode, viewport_to_point},
    vte::ansi,
};
use arboard::{Clipboard, GetExtLinux, LinuxClipboardKind, SetExtLinux};
use eframe::egui::{
    self, Align2, Color32, FontId, Key, Modifiers, PointerButton, Pos2, Rect, Sense, pos2, vec2,
};
use notify::Watcher;
use std::{
    path::PathBuf,
    sync::{
        Arc,
        atomic::{AtomicBool, Ordering},
    },
    time::{Duration, Instant},
};

const BAR_H: f32 = 34.0;

pub struct Startup {
    pub dir: Option<PathBuf>,
    pub command: Option<Vec<String>>,
    pub hold: bool,
    pub theme: Option<String>,
}

enum Confirm {
    Tab(usize, String),
    Window(String),
}

pub struct App {
    cfg: Config,
    theme: Theme,
    theme_override: Option<String>,
    startup: Option<Startup>,
    tabs: Vec<Session>,
    active: usize,
    keys: Vec<egui::Event>,
    clipboard: Option<Clipboard>,
    config_dirty: Arc<AtomicBool>,
    _watcher: Option<notify::RecommendedWatcher>,
    message: Option<(String, Instant)>,
    settings_open: bool,
    settings_dirty: bool,
    confirm: Option<Confirm>,
    allow_close: bool,
    size: WindowSize,
    started: Instant,
    bell_at: Option<Instant>,
    focused: bool,
    selecting: bool,
    mouse_down: Option<u8>,
    last_mouse_cell: Option<(usize, usize)>,
    last_click: (Instant, Pos2, u8),
    scroll_acc: f32,
    window_title: String,
    fonts_family: String,
    frames: u32,
    #[cfg(feature = "selftest")]
    selftest: crate::selftest::SelfTest,
}

impl App {
    pub fn new(cc: &eframe::CreationContext<'_>, mut cfg: Config, startup: Startup, warn: Option<String>) -> Self {
        let ctx = cc.egui_ctx.clone();
        let theme_override = startup.theme.clone();
        if let Some(t) = &theme_override {
            cfg.theme.name = t.clone();
        }
        render::install_fonts(&ctx, &cfg.font.family);
        ctx.options_mut(|o| o.zoom_with_keyboard = false);

        let dirty = Arc::new(AtomicBool::new(false));
        let flag = dirty.clone();
        let file = config::path();
        let name = file.file_name().map(|n| n.to_owned());
        let watch_ctx = ctx.clone();
        let mut watcher = notify::recommended_watcher(move |res: notify::Result<notify::Event>| {
            if let Ok(ev) = res
                && !ev.kind.is_access()
                && ev.paths.iter().any(|p| p.file_name() == name.as_deref())
            {
                flag.store(true, Ordering::Relaxed);
                watch_ctx.request_repaint();
            }
        })
        .ok();
        if let (Some(w), Some(dir)) = (watcher.as_mut(), file.parent()) {
            let _ = w.watch(dir, notify::RecursiveMode::NonRecursive);
        }

        Self {
            theme: cfg.resolve_theme(),
            fonts_family: cfg.font.family.clone(),
            cfg,
            theme_override,
            startup: Some(startup),
            tabs: Vec::new(),
            active: 0,
            keys: Vec::new(),
            clipboard: Clipboard::new().ok(),
            config_dirty: dirty,
            _watcher: watcher,
            message: warn.map(|w| (w, Instant::now())),
            settings_open: false,
            settings_dirty: false,
            confirm: None,
            allow_close: false,
            size: WindowSize { num_lines: 24, num_cols: 80, cell_width: 9, cell_height: 17 },
            started: Instant::now(),
            bell_at: None,
            focused: true,
            selecting: false,
            mouse_down: None,
            last_mouse_cell: None,
            last_click: (Instant::now(), Pos2::ZERO, 0),
            scroll_acc: 0.0,
            window_title: String::new(),
            frames: 0,
            #[cfg(feature = "selftest")]
            selftest: crate::selftest::SelfTest::from_env(),
        }
    }

    fn open_tab(&mut self, ctx: &egui::Context, dir: Option<PathBuf>, command: Option<Vec<String>>, hold: bool, banner: Option<String>) {
        match Session::spawn(ctx, &self.cfg, self.size, dir, command, hold, banner) {
            Ok(s) => {
                self.tabs.push(s);
                self.active = self.tabs.len() - 1;
            }
            Err(e) => self.message = Some((format!("Could not start shell: {e}"), Instant::now())),
        }
    }

    fn new_tab(&mut self, ctx: &egui::Context) {
        let dir = self.tabs.get(self.active).and_then(|t| t.cwd());
        self.open_tab(ctx, dir, None, false, None);
    }

    fn remove_tab(&mut self, i: usize) {
        if i < self.tabs.len() {
            self.tabs.remove(i);
            if self.active > i || self.active >= self.tabs.len() {
                self.active = self.active.saturating_sub(1);
            }
        }
    }

    fn request_close_tab(&mut self, i: usize) {
        match self.tabs.get(i).and_then(|t| t.running_job()) {
            Some(job) => self.confirm = Some(Confirm::Tab(i, job)),
            None => self.remove_tab(i),
        }
    }

    fn copy(&mut self, text: String, kind: LinuxClipboardKind) {
        if let Some(cb) = self.clipboard.as_mut()
            && let Err(e) = cb.set().clipboard(kind).text(text)
        {
            self.message = Some((format!("Copy failed: {e}"), Instant::now()));
        }
    }

    fn paste(&mut self, kind: LinuxClipboardKind) {
        let Some(text) = self.clipboard.as_mut().and_then(|cb| cb.get().clipboard(kind).text().ok())
        else {
            return;
        };
        if let Some(t) = self.tabs.get(self.active) {
            let mut term = t.term.lock();
            term.scroll_display(Scroll::Bottom);
            term.selection = None;
            let mode = *term.mode();
            drop(term);
            t.write(input::encode_paste(&text, mode));
        }
    }

    fn reload_config(&mut self, ctx: &egui::Context) {
        match Config::load() {
            Ok(mut c) => {
                if let Some(t) = &self.theme_override {
                    c.theme.name = t.clone();
                }
                self.cfg = c;
                self.apply_config(ctx);
            }
            Err(e) => self.message = Some((format!("Config error: {e}"), Instant::now())),
        }
    }

    fn apply_config(&mut self, ctx: &egui::Context) {
        self.theme = self.cfg.resolve_theme();
        if self.fonts_family != self.cfg.font.family {
            self.fonts_family = self.cfg.font.family.clone();
            render::install_fonts(ctx, &self.fonts_family);
        }
        for t in &self.tabs {
            t.term.lock().set_options(term_config(&self.cfg));
        }
        ctx.request_repaint();
    }

    /// Writes settings to disk. A `--theme` given on the command line stays temporary.
    fn save_config(&self) -> Result<(), String> {
        let mut c = self.cfg.clone();
        if self.theme_override.is_some() {
            c.theme.name = Config::load().map_err(|e| e.to_string())?.theme.name;
        }
        c.save()
    }

    fn zoom(&mut self, delta: Option<f32>) {
        self.cfg.font.size = match delta {
            Some(d) => (self.cfg.font.size + d).clamp(6.0, 60.0),
            None => Config::default().font.size,
        };
    }

    /// Returns true if the key press was an app shortcut.
    fn shortcut(&mut self, ctx: &egui::Context, key: Key, m: Modifiers) -> bool {
        let k = self.cfg.keys.clone();
        let hit = |b: &str| input::matches(b, key, m);
        if hit(&k.new_tab) {
            self.new_tab(ctx);
        } else if hit(&k.close_tab) {
            self.request_close_tab(self.active);
        } else if hit(&k.next_tab) || (m.ctrl && !m.shift && key == Key::PageDown) {
            self.active = (self.active + 1) % self.tabs.len().max(1);
        } else if hit(&k.prev_tab) || (m.ctrl && !m.shift && key == Key::PageUp) {
            self.active = (self.active + self.tabs.len().max(1) - 1) % self.tabs.len().max(1);
        } else if hit(&k.copy) {
            if let Some(text) = self.tabs.get(self.active).and_then(|t| t.term.lock().selection_to_string()) {
                self.copy(text, LinuxClipboardKind::Clipboard);
            }
        } else if hit(&k.paste) || (m.shift && !m.ctrl && key == Key::Insert) {
            self.paste(LinuxClipboardKind::Clipboard);
        } else if hit(&k.settings) {
            self.settings_open = !self.settings_open;
        } else if hit(&k.edit_config) {
            let editor = std::env::var("EDITOR").unwrap_or_else(|_| "nano".into());
            let cmd = vec![
                "sh".into(),
                "-c".into(),
                format!("{editor} \"$1\""),
                "sh".into(),
                config::path().to_string_lossy().into_owned(),
            ];
            self.open_tab(ctx, None, Some(cmd), false, None);
        } else if hit(&k.zoom_in) {
            self.zoom(Some(1.0));
        } else if hit(&k.zoom_out) {
            self.zoom(Some(-1.0));
        } else if hit(&k.zoom_reset) {
            self.zoom(None);
        } else if hit(&k.fullscreen) {
            let on = ctx.input(|i| i.viewport().fullscreen.unwrap_or(false));
            ctx.send_viewport_cmd(egui::ViewportCommand::Fullscreen(!on));
        } else {
            return false;
        }
        true
    }

    fn handle_keys(&mut self, ctx: &egui::Context) {
        let events = std::mem::take(&mut self.keys);
        let mut mods = ctx.input(|i| i.modifiers);
        for ev in events {
            if let egui::Event::Key { modifiers, .. } = &ev {
                mods = *modifiers;
            }
            if self.confirm.is_some() {
                let answer = match &ev {
                    egui::Event::Text(t) if t.eq_ignore_ascii_case("y") => Some(true),
                    egui::Event::Text(t) if t.eq_ignore_ascii_case("n") => Some(false),
                    egui::Event::Key { key: Key::Escape | Key::Enter, pressed: true, .. } => Some(false),
                    _ => None,
                };
                if let Some(yes) = answer {
                    match self.confirm.take() {
                        Some(Confirm::Tab(i, _)) if yes => self.remove_tab(i),
                        Some(Confirm::Window(_)) if yes => {
                            self.allow_close = true;
                            ctx.send_viewport_cmd(egui::ViewportCommand::Close);
                        }
                        _ => {}
                    }
                }
                continue;
            }
            match ev {
                egui::Event::Key { key, pressed: true, modifiers, .. } => {
                    if self.shortcut(ctx, key, modifiers) {
                        continue;
                    }
                    let Some(t) = self.tabs.get(self.active) else { continue };
                    if t.hold && t.shared.lock().unwrap().exited {
                        self.remove_tab(self.active);
                        continue;
                    }
                    let mut term = t.term.lock();
                    let mode = *term.mode();
                    if modifiers.shift && !mode.contains(TermMode::ALT_SCREEN) {
                        let scroll = match key {
                            Key::PageUp => Some(Scroll::PageUp),
                            Key::PageDown => Some(Scroll::PageDown),
                            Key::Home => Some(Scroll::Top),
                            Key::End => Some(Scroll::Bottom),
                            _ => None,
                        };
                        if let Some(s) = scroll {
                            term.scroll_display(s);
                            continue;
                        }
                    }
                    if let Some(bytes) = input::encode_key(key, modifiers, mode) {
                        term.scroll_display(Scroll::Bottom);
                        term.selection = None;
                        drop(term);
                        t.write(bytes);
                    }
                }
                egui::Event::Text(text) => {
                    let Some(t) = self.tabs.get(self.active) else { continue };
                    if t.hold && t.shared.lock().unwrap().exited {
                        self.remove_tab(self.active);
                        continue;
                    }
                    let mut term = t.term.lock();
                    term.scroll_display(Scroll::Bottom);
                    term.selection = None;
                    drop(term);
                    let mut bytes = text.into_bytes();
                    if mods.alt && bytes.len() == 1 {
                        bytes.insert(0, 0x1b);
                    }
                    t.write(bytes);
                }
                egui::Event::Ime(egui::ImeEvent::Commit(text)) => {
                    if let Some(t) = self.tabs.get(self.active) {
                        t.write(text.into_bytes());
                    }
                }
                _ => {}
            }
        }
    }

    fn handle_mouse(&mut self, ctx: &egui::Context, resp: &egui::Response, grid: Rect, cell: egui::Vec2) {
        let Some(t) = self.tabs.get(self.active) else { return };
        let (cols, rows) = (self.size.num_cols as usize, self.size.num_lines as usize);
        let locate = |pos: Pos2| {
            let x = ((pos.x - grid.left()) / cell.x).max(0.0);
            let col = (x as usize).min(cols - 1);
            let row = (((pos.y - grid.top()) / cell.y).max(0.0) as usize).min(rows - 1);
            let side = if x.fract() < 0.5 && (x as usize) < cols { Side::Left } else { Side::Right };
            (col, row, side)
        };
        let (events, mods, pointer) =
            ctx.input(|i| (i.events.clone(), i.modifiers, i.pointer.latest_pos()));
        let mut term = t.term.lock();
        let mode = *term.mode();
        let reporting = mode.intersects(TermMode::MOUSE_MODE) && !mods.shift;
        let offset = term.grid().display_offset();
        let mut out: Vec<u8> = Vec::new();
        let mut primary_paste = false;
        let mut selection_done = false;

        for ev in &events {
            match *ev {
                egui::Event::PointerButton { pos, button, pressed, modifiers } => {
                    let code = match button {
                        PointerButton::Primary => 0,
                        PointerButton::Middle => 1,
                        PointerButton::Secondary => 2,
                        _ => continue,
                    };
                    let (col, row, side) = locate(pos);
                    if pressed {
                        if !grid.expand(self.cfg.window.padding).contains(pos) || !resp.hovered() {
                            continue;
                        }
                        if reporting {
                            self.mouse_down = Some(code);
                            out.extend(input::encode_mouse(mode, code, true, col, row, modifiers));
                        } else if code == 0 {
                            let now = Instant::now();
                            let again = now - self.last_click.0 < Duration::from_millis(400)
                                && self.last_click.1.distance(pos) < 5.0;
                            let count = if again { self.last_click.2 % 3 + 1 } else { 1 };
                            self.last_click = (now, pos, count);
                            let ty = match count {
                                2 => SelectionType::Semantic,
                                3 => SelectionType::Lines,
                                _ => SelectionType::Simple,
                            };
                            let point = viewport_to_point(offset, Point::new(row, Column(col)));
                            term.selection = Some(Selection::new(ty, point, side));
                            self.selecting = true;
                        } else if code == 1 {
                            primary_paste = true;
                        }
                    } else if self.mouse_down == Some(code) {
                        self.mouse_down = None;
                        if mode.intersects(TermMode::MOUSE_MODE) {
                            out.extend(input::encode_mouse(mode, code, false, col, row, modifiers));
                        }
                    } else if code == 0 && self.selecting {
                        self.selecting = false;
                        selection_done = true;
                    }
                }
                egui::Event::PointerMoved(pos) => {
                    let (col, row, side) = locate(pos);
                    if self.selecting {
                        if let Some(s) = term.selection.as_mut() {
                            s.update(viewport_to_point(offset, Point::new(row, Column(col))), side);
                        }
                    } else if reporting && self.last_mouse_cell != Some((col, row)) {
                        match self.mouse_down {
                            Some(b) if mode.intersects(TermMode::MOUSE_DRAG | TermMode::MOUSE_MOTION) => {
                                out.extend(input::encode_mouse(mode, 32 + b, true, col, row, mods));
                            }
                            None if mode.contains(TermMode::MOUSE_MOTION) && grid.contains(pos) => {
                                out.extend(input::encode_mouse(mode, 35, true, col, row, mods));
                            }
                            _ => {}
                        }
                    }
                    self.last_mouse_cell = Some((col, row));
                }
                egui::Event::MouseWheel { unit, delta, modifiers, .. } => {
                    if !resp.hovered() || modifiers.ctrl {
                        continue;
                    }
                    let lines = match unit {
                        egui::MouseWheelUnit::Line => delta.y * 3.0,
                        egui::MouseWheelUnit::Point => delta.y / cell.y,
                        egui::MouseWheelUnit::Page => delta.y * rows as f32,
                    };
                    self.scroll_acc += lines;
                    let whole = self.scroll_acc.trunc() as i32;
                    self.scroll_acc -= whole as f32;
                    if whole == 0 {
                        continue;
                    }
                    if reporting {
                        let (col, row, _) = locate(pointer.unwrap_or(grid.min));
                        for _ in 0..(whole.abs() + 2) / 3 {
                            let b = if whole > 0 { 64 } else { 65 };
                            out.extend(input::encode_mouse(mode, b, true, col, row, Modifiers::NONE));
                        }
                    } else if mode.contains(TermMode::ALT_SCREEN | TermMode::ALTERNATE_SCROLL) {
                        let key = if whole > 0 { Key::ArrowUp } else { Key::ArrowDown };
                        let seq = input::encode_key(key, Modifiers::NONE, mode).unwrap_or_default();
                        for _ in 0..whole.abs() {
                            out.extend(&seq);
                        }
                    } else {
                        term.scroll_display(Scroll::Delta(whole));
                    }
                }
                _ => {}
            }
        }
        let mut selected = None;
        if selection_done {
            match term.selection_to_string() {
                Some(s) if !s.is_empty() => selected = Some(s),
                _ => term.selection = None,
            }
        }
        drop(term);
        t.write(out);
        if let Some(text) = selected {
            if self.cfg.terminal.copy_on_select {
                self.copy(text.clone(), LinuxClipboardKind::Clipboard);
            }
            self.copy(text, LinuxClipboardKind::Primary);
        }
        if primary_paste {
            self.paste(LinuxClipboardKind::Primary);
        }
    }

    fn tab_bar(&mut self, ui: &mut egui::Ui, rect: Rect, time: f32) {
        let p = ui.painter().clone();
        let th = self.theme.clone();
        p.rect_filled(rect, 0.0, effects::alpha(Color32::BLACK, 0.28));
        let n = self.tabs.len();
        let w = ((rect.width() - 84.0) / n.max(1) as f32).min(230.0);
        let font = FontId::monospace(12.5);
        let mut close = None;
        for i in 0..n {
            let r = Rect::from_min_size(rect.min + vec2(i as f32 * w, 0.0), vec2(w - 3.0, BAR_H));
            let resp = ui.interact(r, ui.scope_id().with(("tab", i)), Sense::CLICK);
            let on = i == self.active;
            let bg = if on {
                effects::alpha(th.accent, 0.13)
            } else if resp.hovered() {
                effects::alpha(Color32::WHITE, 0.06)
            } else {
                Color32::TRANSPARENT
            };
            p.rect_filled(r.shrink2(vec2(1.0, 3.0)), 7.0, bg);
            let x_rect = Rect::from_center_size(pos2(r.right() - 16.0, r.center().y), vec2(22.0, 22.0));
            let x_resp = ui.interact(x_rect, ui.scope_id().with(("close", i)), Sense::CLICK);
            let max_chars = ((w - 52.0) / 7.6).max(1.0) as usize;
            let full = self.tabs[i].title();
            let title = if full.chars().count() > max_chars {
                format!("{}…", full.chars().take(max_chars.saturating_sub(1)).collect::<String>())
            } else {
                full
            };
            let color = if on { th.foreground } else { effects::alpha(th.foreground, 0.55) };
            p.text(pos2(r.left() + 13.0, r.center().y), Align2::LEFT_CENTER, title, font.clone(), color);
            let xc = if x_resp.hovered() { th.ansi[9] } else { effects::alpha(th.foreground, 0.45) };
            let (c, s) = (x_rect.center(), 4.0);
            let stroke = egui::Stroke::new(1.5, xc);
            p.line_segment([c + vec2(-s, -s), c + vec2(s, s)], stroke);
            p.line_segment([c + vec2(-s, s), c + vec2(s, -s)], stroke);
            if x_resp.clicked() || resp.middle_clicked() {
                close = Some(i);
            } else if resp.clicked() {
                self.active = i;
            }
            if on {
                let from = pos2(r.left() + 10.0, r.bottom() - 3.0);
                if self.cfg.effects.rainbow_tabs {
                    effects::gradient_line(&p, from, r.width() - 20.0, 2.5, &th, time);
                } else {
                    p.rect_filled(Rect::from_min_size(from, vec2(r.width() - 20.0, 2.5)), 1.0, th.accent);
                }
            }
        }
        let plus = Rect::from_center_size(pos2(rect.left() + n as f32 * w + 20.0, rect.center().y), vec2(30.0, 28.0));
        let pr = ui.interact(plus, ui.scope_id().with("plus"), Sense::CLICK);
        let pc = if pr.hovered() { th.accent } else { effects::alpha(th.foreground, 0.7) };
        let (c, stroke) = (plus.center(), egui::Stroke::new(1.8, pc));
        p.line_segment([c - vec2(6.0, 0.0), c + vec2(6.0, 0.0)], stroke);
        p.line_segment([c - vec2(0.0, 6.0), c + vec2(0.0, 6.0)], stroke);
        if pr.clicked() {
            self.new_tab(ui.ctx());
        }
        let menu = Rect::from_center_size(pos2(rect.right() - 22.0, rect.center().y), vec2(32.0, 28.0));
        let mr = ui.interact(menu, ui.scope_id().with("menu"), Sense::CLICK);
        let mc = if mr.hovered() || self.settings_open { th.accent } else { effects::alpha(th.foreground, 0.7) };
        for k in -1..=1 {
            let y = menu.center().y + k as f32 * 5.0;
            p.line_segment([pos2(menu.center().x - 7.0, y), pos2(menu.center().x + 7.0, y)], egui::Stroke::new(1.8, mc));
        }
        if mr.clicked() {
            self.settings_open = !self.settings_open;
        }
        if let Some(i) = close {
            self.request_close_tab(i);
        }
    }

    fn settings(&mut self, ctx: &egui::Context) {
        let mut open = self.settings_open;
        let mut changed = false;
        let cfg = &mut self.cfg;
        let mut picked = false;
        egui::Window::new("BrauniiTerm settings")
            .open(&mut open)
            .collapsible(false)
            .resizable(false)
            .anchor(Align2::RIGHT_TOP, vec2(-12.0, BAR_H + 8.0))
            .show(ctx, |ui| {
                ui.label("Theme");
                ui.horizontal_wrapped(|ui| {
                    ui.set_max_width(290.0);
                    for name in cfg.all_themes().keys() {
                        if ui.selectable_label(cfg.theme.name == *name, name).clicked() {
                            cfg.theme.name = name.clone();
                            picked = true;
                        }
                    }
                });
                ui.separator();
                changed |= ui.add(egui::Slider::new(&mut cfg.font.size, 8.0..=36.0).text("font size")).changed();
                changed |= ui.add(egui::Slider::new(&mut cfg.window.opacity, 0.2..=1.0).text("opacity")).changed();
                changed |= ui.add(egui::Slider::new(&mut cfg.window.padding, 0.0..=40.0).text("padding")).changed();
                ui.separator();
                ui.horizontal(|ui| {
                    ui.label("Cursor");
                    for s in ["block", "beam", "underline"] {
                        if ui.selectable_label(cfg.cursor.style == s, s).clicked() {
                            cfg.cursor.style = s.into();
                            changed = true;
                        }
                    }
                });
                changed |= ui.checkbox(&mut cfg.cursor.blink, "Blinking cursor").changed();
                changed |= ui.checkbox(&mut cfg.terminal.copy_on_select, "Copy on select").changed();
                ui.separator();
                let e = &mut cfg.effects;
                changed |= ui.checkbox(&mut e.animated_background, "Animated background").changed();
                changed |= ui.checkbox(&mut e.particles, "Neon particles").changed();
                changed |= ui.checkbox(&mut e.cursor_glow, "Cursor glow").changed();
                changed |= ui.checkbox(&mut e.rainbow_tabs, "Rainbow tabs").changed();
                changed |= ui.checkbox(&mut e.scanlines, "CRT scanlines").changed();
                changed |= ui.checkbox(&mut e.bell_flash, "Bell flash").changed();
                changed |= ui.checkbox(&mut e.banner, "Startup banner").changed();
                changed |= ui.add(egui::Slider::new(&mut e.speed, 0.1..=4.0).text("animation speed")).changed();
                ui.separator();
                ui.weak("Changes are saved automatically");
            });
        if picked {
            self.theme_override = None;
        }
        if changed || picked {
            self.apply_config(ctx);
        }
        self.settings_dirty |= changed || picked;
        // Save once the mouse is released, so dragging a slider doesn't rewrite the file constantly.
        if self.settings_dirty && !ctx.input(|i| i.pointer.any_down()) {
            self.settings_dirty = false;
            if let Err(e) = self.save_config() {
                self.message = Some((format!("Could not save settings: {e}"), Instant::now()));
            }
        }
        self.settings_open = open;
    }
}

impl eframe::App for App {
    fn clear_color(&self, _: &egui::Visuals) -> [f32; 4] {
        [0.0; 4]
    }

    fn raw_input_hook(&mut self, _ctx: &egui::Context, raw: &mut egui::RawInput) {
        #[cfg(feature = "selftest")]
        if let Some(batch) = self.selftest.pending.pop_front() {
            raw.events.extend(batch);
            _ctx.request_repaint();
        }
        // Keyboard input belongs to the terminal; egui must not use Tab, arrows etc.
        // for its own focus handling. The settings window is the exception.
        if self.settings_open && self.confirm.is_none() {
            return;
        }
        let keys = &mut self.keys;
        raw.events.retain(|e| match e {
            egui::Event::Key { .. } | egui::Event::Text(_) | egui::Event::Ime(_) => {
                keys.push(e.clone());
                false
            }
            _ => true,
        });
    }

    fn logic(&mut self, ctx: &egui::Context, _: &mut eframe::Frame) {
        if self.config_dirty.swap(false, Ordering::Relaxed) {
            self.reload_config(ctx);
        }
        let mut copies = Vec::new();
        for (i, t) in self.tabs.iter().enumerate() {
            let mut s = t.shared.lock().unwrap();
            if std::mem::take(&mut s.bell) && i == self.active {
                self.bell_at = Some(Instant::now());
            }
            if let Some(c) = s.clipboard.take() {
                copies.push(c);
            }
            let requests = std::mem::take(&mut s.color_requests);
            drop(s);
            for (idx, f) in requests {
                let c = render::slot(idx, t.term.lock().colors(), &self.theme);
                t.write(f(ansi::Rgb { r: c.r(), g: c.g(), b: c.b() }).into_bytes());
            }
        }
        for c in copies {
            self.copy(c, LinuxClipboardKind::Clipboard);
        }
        let mut i = 0;
        while i < self.tabs.len() {
            if self.tabs[i].shared.lock().unwrap().exited && !self.tabs[i].hold {
                self.remove_tab(i);
                self.confirm = None;
            } else {
                i += 1;
            }
        }
        if self.tabs.is_empty() && self.startup.is_none() {
            self.allow_close = true;
            ctx.send_viewport_cmd(egui::ViewportCommand::Close);
        }
        if ctx.input(|i| i.viewport().close_requested())
            && !self.allow_close
            && let Some(job) = self.tabs.iter().find_map(|t| t.running_job())
        {
            ctx.send_viewport_cmd(egui::ViewportCommand::CancelClose);
            self.confirm = Some(Confirm::Window(job));
            self.settings_open = false;
        }
    }

    fn ui(&mut self, ui: &mut egui::Ui, _: &mut eframe::Frame) {
        let ctx = ui.ctx().clone();
        #[cfg(feature = "selftest")]
        self.selftest.run(&ctx, &mut self.keys, self.tabs.get(self.active));

        self.handle_keys(&ctx);

        let time = if self.cfg.effects.animated_background {
            self.started.elapsed().as_secs_f32() * self.cfg.effects.speed
        } else {
            0.0
        };
        let clock = self.started.elapsed().as_secs_f32();
        let full = ui.max_rect();
        let p = ui.painter().clone();
        let opacity = self.cfg.window.opacity.clamp(0.0, 1.0);
        effects::background(&p, full, &self.theme, opacity, time);
        if self.cfg.effects.particles && self.cfg.effects.animated_background {
            effects::particles(&p, full, &self.theme, time);
        }

        let bar = Rect::from_min_size(full.min, vec2(full.width(), BAR_H));
        let pad = self.cfg.window.padding;
        let area = Rect::from_min_max(pos2(full.left(), bar.bottom()), full.max);
        let m = render::metrics(&ctx, self.cfg.font.size);
        let inner = area.shrink(pad);
        let cols = ((inner.width() / m.cell.x) as u16).max(2);
        let lines = ((inner.height() / m.cell.y) as u16).max(1);
        let grid = Rect::from_min_size(inner.min, vec2(cols as f32 * m.cell.x, lines as f32 * m.cell.y));
        let ppp = ctx.pixels_per_point();
        self.size = WindowSize {
            num_lines: lines,
            num_cols: cols,
            cell_width: (m.cell.x * ppp) as u16,
            cell_height: (m.cell.y * ppp) as u16,
        };

        // Wait for the compositor to settle on a window size before starting the shell,
        // so the banner and first prompt are laid out for the real width.
        self.frames += 1;
        if self.frames >= 3
            && let Some(s) = self.startup.take()
        {
            let banner = (self.cfg.effects.banner && s.command.is_none())
                .then(|| effects::banner(&self.theme, cols as usize));
            self.open_tab(&ctx, s.dir, s.command, s.hold, banner);
        }
        if self.startup.is_some() {
            ctx.request_repaint();
        }

        self.tab_bar(ui, bar, time);

        let resp = ui.interact(area, ui.scope_id().with("terminal"), Sense::CLICK | Sense::DRAG);
        if self.confirm.is_none() {
            self.handle_mouse(&ctx, &resp, grid, m.cell);
        }
        if resp.hovered() {
            ctx.set_cursor_icon(egui::CursorIcon::Text);
        }

        self.focused = ctx.input(|i| i.focused);
        if let Some(t) = self.tabs.get(self.active) {
            t.resize(self.size);
            let term = t.term.lock();
            let focused = self.focused && self.confirm.is_none() && !self.settings_open;
            render::draw(&p, grid, &term, &self.theme, &self.cfg, &m, focused, clock);
            drop(term);
            if t.hold && t.shared.lock().unwrap().exited {
                p.text(
                    pos2(full.center().x, full.bottom() - 14.0),
                    Align2::CENTER_CENTER,
                    "process finished: press any key to close",
                    FontId::monospace(12.0),
                    self.theme.accent,
                );
            }
            let title = format!("{} — BrauniiTerm", t.title());
            if title != self.window_title {
                ctx.send_viewport_cmd(egui::ViewportCommand::Title(title.clone()));
                self.window_title = title;
            }
        }

        if self.cfg.effects.scanlines {
            effects::scanlines(&p, full);
        }
        let mut flashing = false;
        if let Some(at) = self.bell_at {
            let s = 1.0 - at.elapsed().as_secs_f32() / 0.45;
            if s > 0.0 && self.cfg.effects.bell_flash {
                effects::flash(&p, area, &self.theme, s);
                flashing = true;
            } else {
                self.bell_at = None;
            }
        }

        if let Some((msg, at)) = &self.message {
            if at.elapsed() < Duration::from_secs(5) {
                let g = p.layout(msg.clone(), FontId::monospace(12.0), self.theme.foreground, full.width() - 60.0);
                let r = Rect::from_min_size(pos2(full.right() - g.size().x - 28.0, full.bottom() - g.size().y - 26.0), g.size() + vec2(16.0, 12.0));
                p.rect_filled(r, 6.0, effects::alpha(Color32::BLACK, 0.8));
                p.galley(r.min + vec2(8.0, 6.0), g, self.theme.foreground);
                ctx.request_repaint_after(Duration::from_millis(500));
            } else {
                self.message = None;
            }
        }

        if let Some(c) = &self.confirm {
            let job = match c {
                Confirm::Tab(_, j) | Confirm::Window(j) => j,
            };
            let what = if matches!(c, Confirm::Tab(..)) { "tab" } else { "window" };
            p.rect_filled(full, 0.0, Color32::from_black_alpha(150));
            let r = Rect::from_center_size(full.center(), vec2((full.width() - 30.0).min(460.0), 104.0));
            p.rect_filled(r, 12.0, effects::alpha(self.theme.background[0], 0.97));
            effects::gradient_line(&p, r.left_top() + vec2(16.0, 0.0), r.width() - 32.0, 2.5, &self.theme, clock);
            p.text(r.center() - vec2(0.0, 18.0), Align2::CENTER_CENTER, format!("“{job}” is still running"), FontId::monospace(14.0), self.theme.foreground);
            p.text(r.center() + vec2(0.0, 18.0), Align2::CENTER_CENTER, format!("Close this {what}?  [y/N]"), FontId::monospace(14.0), self.theme.accent);
        }

        if self.settings_open {
            self.settings(&ctx);
        }

        // Only animate while the window is focused; otherwise redraw on terminal output.
        let fx = &self.cfg.effects;
        if (self.focused && (fx.animated_background || fx.rainbow_tabs || fx.cursor_glow || self.cfg.cursor.blink))
            || flashing
            || self.confirm.is_some()
        {
            ctx.request_repaint_after(Duration::from_secs_f32(1.0 / fx.fps.clamp(5, 144) as f32));
        }
    }
}
