use eframe::egui::Color32;
use serde::{Deserialize, Serialize};
use std::collections::BTreeMap;

/// A theme as written in config.toml: all colors are "#rrggbb".
#[derive(Debug, Clone, Serialize, Deserialize)]
pub struct ThemeDef {
    /// Colors the animated background blends between (1 or more).
    pub background: Vec<String>,
    pub foreground: String,
    pub cursor: String,
    pub selection: String,
    pub accent: String,
    /// The 16 ANSI colors: 8 normal, then 8 bright.
    pub ansi: Vec<String>,
}

#[derive(Debug, Clone)]
pub struct Theme {
    pub background: Vec<Color32>,
    pub foreground: Color32,
    pub cursor: Color32,
    pub selection: Color32,
    pub accent: Color32,
    pub ansi: [Color32; 16],
}

pub fn hex(s: &str) -> Option<Color32> {
    let s = s.trim().trim_start_matches('#');
    if s.len() != 6 || !s.is_ascii() {
        return None;
    }
    let v = u32::from_str_radix(s, 16).ok()?;
    Some(Color32::from_rgb((v >> 16) as u8, (v >> 8) as u8, v as u8))
}

fn def(bg: &[&str], fg: &str, cursor: &str, selection: &str, accent: &str, ansi: [&str; 16]) -> ThemeDef {
    ThemeDef {
        background: bg.iter().map(|s| s.to_string()).collect(),
        foreground: fg.into(),
        cursor: cursor.into(),
        selection: selection.into(),
        accent: accent.into(),
        ansi: ansi.iter().map(|s| s.to_string()).collect(),
    }
}

pub fn builtin() -> BTreeMap<String, ThemeDef> {
    let mut m = BTreeMap::new();
    m.insert("cyberpunk".into(), def(
        &["#0b0221", "#2a0845", "#031d3a", "#1b0130"], "#e6f1ff", "#ff2bd6", "#5b2a86", "#00f0ff",
        ["#1a1a2e", "#ff3864", "#39ff14", "#f9f002", "#2d7dff", "#ff2bd6", "#00f0ff", "#d0d0e0",
         "#5c5c8a", "#ff6b8b", "#7dff66", "#fffb6b", "#69a5ff", "#ff72e4", "#6bf7ff", "#ffffff"],
    ));
    m.insert("synthwave".into(), def(
        &["#1a0533", "#3b0a45", "#4a1030", "#210840"], "#f8e9ff", "#ff7edb", "#6d3a8f", "#fede5d",
        ["#241b2f", "#fe4450", "#72f1b8", "#fede5d", "#03edf9", "#ff7edb", "#36f9f6", "#e0d6ea",
         "#614d85", "#ff6e77", "#9dffd5", "#fff08f", "#62f6ff", "#ffa6e8", "#7efdfb", "#ffffff"],
    ));
    m.insert("matrix".into(), def(
        &["#000500", "#002a08", "#000d02", "#001a05"], "#7dff9b", "#00ff41", "#0c5a1e", "#00ff41",
        ["#001100", "#c4503e", "#00d936", "#b5e853", "#2aa876", "#62c073", "#3ddc97", "#a8e6b0",
         "#2f6b3a", "#ff6f59", "#39ff6e", "#dcff7a", "#4fe0a5", "#8df29d", "#76ffc4", "#e0ffe5"],
    ));
    m.insert("dracula".into(), def(
        &["#282a36", "#343046", "#252b3d", "#2f2838"], "#f8f8f2", "#ff79c6", "#44475a", "#bd93f9",
        ["#21222c", "#ff5555", "#50fa7b", "#f1fa8c", "#bd93f9", "#ff79c6", "#8be9fd", "#f8f8f2",
         "#6272a4", "#ff6e6e", "#69ff94", "#ffffa5", "#d6acff", "#ff92df", "#a4ffff", "#ffffff"],
    ));
    m.insert("tokyo-night".into(), def(
        &["#1a1b26", "#232046", "#152238", "#21182f"], "#c0caf5", "#7aa2f7", "#33467c", "#bb9af7",
        ["#15161e", "#f7768e", "#9ece6a", "#e0af68", "#7aa2f7", "#bb9af7", "#7dcfff", "#a9b1d6",
         "#565f89", "#ff899d", "#b3e87f", "#f5c57e", "#93b5ff", "#cfb0ff", "#9ddcff", "#c0caf5"],
    ));
    m.insert("aurora".into(), def(
        &["#04121f", "#053b3a", "#1b1045", "#062b45"], "#e3fdf5", "#5effc3", "#1d5c63", "#5effc3",
        ["#0c1b2a", "#ff5d8f", "#4dffa6", "#ffe66d", "#4aa8ff", "#b388ff", "#3df5e7", "#cfeee8",
         "#4f7285", "#ff8fb0", "#8affc5", "#fff2a1", "#85c4ff", "#cfb3ff", "#8afbf1", "#ffffff"],
    ));
    m
}

pub fn compile(d: &ThemeDef) -> Theme {
    let fallback = builtin().remove("cyberpunk").unwrap();
    let c = |s: &str, f: &str| hex(s).or_else(|| hex(f)).unwrap();
    let mut ansi = [Color32::WHITE; 16];
    for (i, slot) in ansi.iter_mut().enumerate() {
        *slot = c(d.ansi.get(i).map_or("", |s| s.as_str()), &fallback.ansi[i]);
    }
    let mut background: Vec<_> = d.background.iter().filter_map(|s| hex(s)).collect();
    if background.is_empty() {
        background = fallback.background.iter().filter_map(|s| hex(s)).collect();
    }
    Theme {
        background,
        foreground: c(&d.foreground, &fallback.foreground),
        cursor: c(&d.cursor, &fallback.cursor),
        selection: c(&d.selection, &fallback.selection),
        accent: c(&d.accent, &fallback.accent),
        ansi,
    }
}
