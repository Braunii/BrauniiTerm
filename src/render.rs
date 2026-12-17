use crate::{config::Config, effects, term::Listener, themes::Theme};
use alacritty_terminal::{
    Term,
    grid::Dimensions,
    term::{TermMode, cell::Flags, color::Colors},
    vte::ansi::{Color, CursorShape, NamedColor},
};
use eframe::egui::{
    self, Color32, FontData, FontDefinitions, FontFamily, FontId, Painter, Rect, Stroke, StrokeKind,
    pos2, vec2,
};
use std::{process::Command, sync::Arc};

const STYLES: [(&str, &str); 4] = [
    ("regular", "Regular"),
    ("bold", "Bold"),
    ("italic", "Italic"),
    ("bold-italic", "Bold Italic"),
];

fn fc_match(pattern: &str) -> Option<String> {
    let out = Command::new("fc-match").args(["-f", "%{file}", pattern]).output().ok()?;
    let path = String::from_utf8(out.stdout).ok()?;
    let lower = path.to_lowercase();
    (lower.ends_with(".ttf") || lower.ends_with(".otf")).then_some(path)
}

pub fn install_fonts(ctx: &egui::Context, family: &str) {
    let mut fonts = FontDefinitions::default();
    let builtin = fonts.families[&FontFamily::Monospace].clone();

    let mut fallback = Vec::new();
    for name in ["DejaVu Sans Mono", "Noto Sans Symbols2", "Noto Sans Symbols", "Symbola"] {
        if let Some(data) = fc_match(name).and_then(|p| std::fs::read(p).ok()) {
            fonts.font_data.insert(name.into(), Arc::new(FontData::from_owned(data)));
            fallback.push(name.to_string());
        }
    }
    for (key, style) in STYLES {
        let mut list = Vec::new();
        if let Some(data) =
            fc_match(&format!("{family}:style={style}")).and_then(|p| std::fs::read(p).ok())
        {
            fonts.font_data.insert(key.into(), Arc::new(FontData::from_owned(data)));
            list.push(key.to_string());
        }
        list.extend(fallback.clone());
        list.extend(builtin.clone());
        fonts.families.insert(FontFamily::Name(key.into()), list);
    }
    let regular = fonts.families[&FontFamily::Name("regular".into())].clone();
    fonts.families.insert(FontFamily::Monospace, regular);
    ctx.set_fonts(fonts);
}

fn indexed(i: u8, theme: &Theme) -> Color32 {
    match i {
        0..=15 => theme.ansi[i as usize],
        16..=231 => {
            let i = i - 16;
            let f = |v: u8| if v == 0 { 0 } else { 55 + v * 40 };
            Color32::from_rgb(f(i / 36), f(i / 6 % 6), f(i % 6))
        }
        _ => Color32::from_gray(8 + (i - 232) * 10),
    }
}

/// Color for a palette slot, honoring colors the running program set via OSC.
pub fn slot(i: usize, colors: &Colors, theme: &Theme) -> Color32 {
    if let Some(c) = colors[i] {
        return Color32::from_rgb(c.r, c.g, c.b);
    }
    let dim = |c: Color32| effects::mix(c, theme.background[0], 0.35);
    match i {
        0..=255 => indexed(i as u8, theme),
        x if x == NamedColor::Background as usize => theme.background[0],
        x if x == NamedColor::Cursor as usize => theme.cursor,
        259..=266 => dim(theme.ansi[i - 259]),
        x if x == NamedColor::DimForeground as usize => dim(theme.foreground),
        _ => theme.foreground,
    }
}

fn resolve(c: Color, colors: &Colors, theme: &Theme) -> Color32 {
    match c {
        Color::Spec(rgb) => Color32::from_rgb(rgb.r, rgb.g, rgb.b),
        Color::Indexed(i) => slot(i as usize, colors, theme),
        Color::Named(n) => slot(n as usize, colors, theme),
    }
}

pub struct Metrics {
    pub cell: egui::Vec2,
    pub size: f32,
}

pub fn metrics(ctx: &egui::Context, size: f32) -> Metrics {
    let font = FontId::monospace(size);
    let ppp = ctx.pixels_per_point();
    let (w, h) = ctx.fonts_mut(|f| (f.glyph_width(&font, 'M'), f.row_height(&font)));
    // Snap to whole physical pixels so columns don't drift.
    let snap = |v: f32| (v * ppp).round().max(1.0) / ppp;
    Metrics { cell: vec2(snap(w), snap(h)), size }
}

#[allow(clippy::too_many_arguments)]
pub fn draw(
    p: &Painter,
    rect: Rect,
    term: &Term<Listener>,
    theme: &Theme,
    cfg: &Config,
    m: &Metrics,
    focused: bool,
    time: f32,
) {
    let content = term.renderable_content();
    let colors = content.colors;
    let (cw, ch) = (m.cell.x, m.cell.y);
    let offset = content.display_offset as i32;
    let cursor = content.cursor;
    let cursor_row = cursor.point.line.0 + offset;
    let cursor_visible = content.mode.contains(TermMode::SHOW_CURSOR)
        && cursor.shape != CursorShape::Hidden
        && cursor_row >= 0
        && (cursor_row as usize) < term.grid().screen_lines();
    let blink_on = !term.cursor_style().blinking || !focused || (time * 1.8).fract() < 0.62;
    let fonts: Vec<FontId> = STYLES
        .iter()
        .map(|(k, _)| FontId::new(m.size, FontFamily::Name((*k).into())))
        .collect();

    let mut cursor_rect = None;
    let mut cursor_glyph = None;

    for item in content.display_iter {
        let cell = item.cell;
        let row = item.point.line.0 + offset;
        let col = item.point.column.0;
        let flags = cell.flags;
        if flags.intersects(Flags::WIDE_CHAR_SPACER | Flags::LEADING_WIDE_CHAR_SPACER) {
            continue;
        }
        let span = if flags.contains(Flags::WIDE_CHAR) { 2.0 } else { 1.0 };
        let min = rect.min + vec2(col as f32 * cw, row as f32 * ch);
        let r = Rect::from_min_size(min, vec2(cw * span, ch));

        let mut fg = resolve(cell.fg, colors, theme);
        let mut bg = match cell.bg {
            Color::Named(NamedColor::Background) if colors[NamedColor::Background].is_none() => None,
            c => Some(resolve(c, colors, theme)),
        };
        if flags.contains(Flags::DIM) {
            fg = effects::mix(fg, theme.background[0], 0.35);
        }
        if flags.contains(Flags::INVERSE) {
            let old = fg;
            fg = bg.unwrap_or(theme.background[0]);
            bg = Some(old);
        }
        if let Some(bg) = bg {
            p.rect_filled(r, 0.0, bg);
        }
        if content.selection.is_some_and(|s| s.contains(item.point)) {
            p.rect_filled(r, 0.0, effects::alpha(theme.selection, 0.75));
        }
        if cursor_visible && item.point == cursor.point {
            cursor_rect = Some(r);
            cursor_glyph = Some(cell.c);
        }
        if flags.contains(Flags::HIDDEN) {
            continue;
        }
        let style = flags.contains(Flags::BOLD) as usize + 2 * flags.contains(Flags::ITALIC) as usize;
        if cell.c != ' ' && cell.c != '\t' {
            let mut text = String::from(cell.c);
            if let Some(extra) = cell.zerowidth() {
                text.extend(extra);
            }
            p.text(min, egui::Align2::LEFT_TOP, text, fonts[style].clone(), fg);
        }
        if flags.intersects(Flags::ALL_UNDERLINES) {
            let y = r.bottom() - 1.5;
            p.line_segment([pos2(r.left(), y), pos2(r.right(), y)], Stroke::new(1.0, fg));
        }
        if flags.contains(Flags::STRIKEOUT) {
            let y = r.center().y;
            p.line_segment([pos2(r.left(), y), pos2(r.right(), y)], Stroke::new(1.0, fg));
        }
    }

    if let Some(r) = cursor_rect {
        let color = slot(NamedColor::Cursor as usize, colors, theme);
        if !focused {
            p.rect_stroke(r, 0.0, Stroke::new(1.0, color), StrokeKind::Inside);
        } else if blink_on {
            let shape = match cursor.shape {
                CursorShape::Beam => Rect::from_min_size(r.min, vec2(2.0, ch)),
                CursorShape::Underline => Rect::from_min_max(pos2(r.left(), r.bottom() - 2.5), r.max),
                _ => r,
            };
            if cfg.effects.cursor_glow {
                effects::glow(p, shape, color, time);
            }
            match cursor.shape {
                CursorShape::HollowBlock => {
                    p.rect_stroke(r, 0.0, Stroke::new(1.0, color), StrokeKind::Inside);
                }
                _ => {
                    p.rect_filled(shape, 1.0, color);
                }
            }
            if cursor.shape == CursorShape::Block
                && let Some(c) = cursor_glyph.filter(|c| *c != ' ' && *c != '\t')
            {
                p.text(r.min, egui::Align2::LEFT_TOP, c, fonts[0].clone(), theme.background[0]);
            }
        }
    }

    // Scrollbar, only while looking at history.
    if offset > 0 {
        let grid = term.grid();
        let lines = grid.screen_lines() as f32;
        let total = lines + grid.history_size() as f32;
        let h = (rect.height() * lines / total).max(18.0);
        let top = rect.top() + (rect.height() - h) * (1.0 - offset as f32 / (total - lines).max(1.0));
        let bar = Rect::from_min_size(pos2(rect.right() + 3.0, top), vec2(4.0, h));
        p.rect_filled(bar, 2.0, effects::alpha(theme.accent, 0.7));
    }
}
