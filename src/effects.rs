use crate::themes::Theme;
use eframe::egui::{self, Color32, Mesh, Painter, Pos2, Rect, Shape, pos2, vec2};

pub fn mix(a: Color32, b: Color32, t: f32) -> Color32 {
    let f = |x: u8, y: u8| (x as f32 + (y as f32 - x as f32) * t).round() as u8;
    Color32::from_rgb(f(a.r(), b.r()), f(a.g(), b.g()), f(a.b(), b.b()))
}

pub fn alpha(c: Color32, a: f32) -> Color32 {
    Color32::from_rgba_unmultiplied(c.r(), c.g(), c.b(), (a.clamp(0.0, 1.0) * 255.0) as u8)
}

fn cycle(colors: &[Color32], t: f32) -> Color32 {
    let n = colors.len();
    let x = t.rem_euclid(n as f32);
    let i = x as usize % n;
    let f = x.fract();
    mix(colors[i], colors[(i + 1) % n], f * f * (3.0 - 2.0 * f))
}

pub fn background(p: &Painter, rect: Rect, theme: &Theme, opacity: f32, time: f32) {
    const N: usize = 8;
    let mut mesh = Mesh::default();
    let len = theme.background.len() as f32;
    for y in 0..=N {
        for x in 0..=N {
            let (u, v) = (x as f32 / N as f32, y as f32 / N as f32);
            let wave = (u * 2.3 + time * 0.11).sin() * 0.55 + (v * 2.9 - time * 0.083).cos() * 0.55;
            let t = (u + v) * 0.5 * len * 0.6 + wave + time * 0.045;
            let pos = pos2(rect.left() + u * rect.width(), rect.top() + v * rect.height());
            mesh.colored_vertex(pos, alpha(cycle(&theme.background, t), opacity));
        }
    }
    let stride = N as u32 + 1;
    for y in 0..N as u32 {
        for x in 0..N as u32 {
            let i = y * stride + x;
            mesh.add_triangle(i, i + 1, i + stride);
            mesh.add_triangle(i + 1, i + stride + 1, i + stride);
        }
    }
    p.add(Shape::mesh(mesh));
}

/// Soft neon sparks drifting upward.
pub fn particles(p: &Painter, rect: Rect, theme: &Theme, time: f32) {
    let rnd = |i: u32, k: f32| ((i as f32 * 12.9898 + k * 78.233).sin() * 43758.547).fract().abs();
    for i in 0..28u32 {
        let speed = 0.012 + rnd(i, 1.0) * 0.035;
        let y = 1.0 - (rnd(i, 2.0) + time * speed).fract();
        let x = rnd(i, 3.0) + (time * 0.3 + i as f32).sin() * 0.012;
        let pos = pos2(rect.left() + x * rect.width(), rect.top() + y * rect.height());
        let color = theme.ansi[9 + (i as usize % 6)];
        let fade = (y * std::f32::consts::PI).sin();
        let r = 1.0 + rnd(i, 4.0) * 1.6;
        p.circle_filled(pos, r * 4.0, alpha(color, 0.035 * fade));
        p.circle_filled(pos, r * 2.0, alpha(color, 0.07 * fade));
        p.circle_filled(pos, r, alpha(color, 0.32 * fade));
    }
}

pub fn scanlines(p: &Painter, rect: Rect) {
    let mut mesh = Mesh::default();
    let mut y = rect.top();
    while y < rect.bottom() {
        mesh.add_colored_rect(
            Rect::from_min_size(pos2(rect.left(), y), vec2(rect.width(), 1.0)),
            Color32::from_black_alpha(38),
        );
        y += 3.0;
    }
    p.add(Shape::mesh(mesh));
}

pub fn glow(p: &Painter, rect: Rect, color: Color32, time: f32) {
    let pulse = 0.75 + 0.25 * (time * 2.6).sin();
    for i in (1..=7).rev() {
        let grow = i as f32 * 1.6;
        let a = 0.085 * pulse * (1.0 - i as f32 / 8.5);
        p.rect_filled(rect.expand(grow), 3.0 + grow, alpha(color, a));
    }
}

pub fn gradient_line(p: &Painter, from: Pos2, width: f32, height: f32, theme: &Theme, time: f32) {
    let colors: Vec<Color32> = [9, 11, 10, 14, 12, 13].iter().map(|&i| theme.ansi[i]).collect();
    const N: usize = 24;
    let mut mesh = Mesh::default();
    for i in 0..=N {
        let u = i as f32 / N as f32;
        let c = cycle(&colors, u * 3.0 - time * 0.7);
        mesh.colored_vertex(from + vec2(u * width, 0.0), c);
        mesh.colored_vertex(from + vec2(u * width, height), c);
    }
    for i in 0..N as u32 {
        let k = i * 2;
        mesh.add_triangle(k, k + 1, k + 2);
        mesh.add_triangle(k + 1, k + 3, k + 2);
    }
    p.add(Shape::mesh(mesh));
}

pub fn flash(p: &Painter, rect: Rect, theme: &Theme, strength: f32) {
    p.rect_filled(rect, 0.0, alpha(theme.accent, 0.16 * strength));
    p.rect_stroke(
        rect,
        0.0,
        egui::Stroke::new(2.0, alpha(theme.accent, 0.9 * strength)),
        egui::StrokeKind::Inside,
    );
}

/// ASCII-art startup banner with a truecolor gradient, as terminal bytes.
pub fn banner(theme: &Theme, cols: usize) -> String {
    const ART: [&str; 6] = [
        r" ___                      _ _ _____                  ",
        r"| _ ) _ _ __ _ _  _ _ __ (_|_)_   _|__ _ _ _ __      ",
        r"| _ \| '_/ _` | || | '  \| | | | |/ -_) '_| '  \     ",
        r"|___/|_| \__,_|\_,_|_||_|_|_| |_|\___|_| |_|_|_|    ",
        r"",
        r"  ctrl+shift+P settings   ctrl+shift+T new tab",
    ];
    let colors = [theme.ansi[13], theme.ansi[12], theme.ansi[14], theme.ansi[10]];
    let mut out = String::new();
    if cols < 56 {
        return out;
    }
    for (row, line) in ART.iter().enumerate() {
        for (i, ch) in line.chars().enumerate() {
            let t = (i as f32 / 56.0 * 2.6 + row as f32 * 0.12).min(2.999);
            let k = t as usize;
            let c = if row == 5 { theme.ansi[8] } else { mix(colors[k], colors[k + 1], t.fract()) };
            out += &format!("\x1b[38;2;{};{};{}m{ch}", c.r(), c.g(), c.b());
        }
        out += "\x1b[0m\r\n";
    }
    out += "\r\n";
    out
}
