use crate::themes::{self, Theme, ThemeDef};
use serde::{Deserialize, Serialize};
use std::{collections::BTreeMap, fs, path::PathBuf};

#[derive(Debug, Clone, Serialize, Deserialize, Default)]
#[serde(default)]
pub struct Config {
    pub theme: ThemeChoice,
    pub font: FontConfig,
    pub window: WindowConfig,
    pub effects: Effects,
    pub cursor: CursorConfig,
    pub terminal: TerminalConfig,
    pub shell: ShellConfig,
    pub keys: Keys,
    /// User-defined themes: [themes.my-theme]
    #[serde(skip_serializing_if = "BTreeMap::is_empty")]
    pub themes: BTreeMap<String, ThemeDef>,
}

#[derive(Debug, Clone, Serialize, Deserialize)]
#[serde(default)]
pub struct ThemeChoice {
    pub name: String,
}
impl Default for ThemeChoice {
    fn default() -> Self {
        Self { name: "cyberpunk".into() }
    }
}

#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
#[serde(default)]
pub struct FontConfig {
    pub family: String,
    pub size: f32,
}
impl Default for FontConfig {
    fn default() -> Self {
        Self { family: "Hack".into(), size: 14.0 }
    }
}

#[derive(Debug, Clone, Serialize, Deserialize)]
#[serde(default)]
pub struct WindowConfig {
    pub opacity: f32,
    pub padding: f32,
    /// Applied when a window is opened.
    pub decorations: bool,
    pub width: f32,
    pub height: f32,
}
impl Default for WindowConfig {
    fn default() -> Self {
        Self { opacity: 0.90, padding: 10.0, decorations: true, width: 1000.0, height: 640.0 }
    }
}

#[derive(Debug, Clone, Serialize, Deserialize)]
#[serde(default)]
pub struct Effects {
    pub animated_background: bool,
    pub particles: bool,
    pub cursor_glow: bool,
    pub rainbow_tabs: bool,
    pub scanlines: bool,
    pub bell_flash: bool,
    pub banner: bool,
    pub speed: f32,
    pub fps: u32,
}
impl Default for Effects {
    fn default() -> Self {
        Self {
            animated_background: true,
            particles: true,
            cursor_glow: true,
            rainbow_tabs: true,
            scanlines: false,
            bell_flash: true,
            banner: true,
            speed: 1.0,
            fps: 30,
        }
    }
}

#[derive(Debug, Clone, Serialize, Deserialize)]
#[serde(default)]
pub struct CursorConfig {
    /// block, beam or underline
    pub style: String,
    pub blink: bool,
}
impl Default for CursorConfig {
    fn default() -> Self {
        Self { style: "block".into(), blink: true }
    }
}

#[derive(Debug, Clone, Serialize, Deserialize)]
#[serde(default)]
pub struct TerminalConfig {
    pub scrollback: usize,
    pub copy_on_select: bool,
}
impl Default for TerminalConfig {
    fn default() -> Self {
        Self { scrollback: 10_000, copy_on_select: false }
    }
}

#[derive(Debug, Clone, Serialize, Deserialize, Default)]
#[serde(default)]
pub struct ShellConfig {
    /// Empty = your login shell.
    pub program: String,
    pub args: Vec<String>,
}

#[derive(Debug, Clone, Serialize, Deserialize)]
#[serde(default)]
pub struct Keys {
    pub new_tab: String,
    pub close_tab: String,
    pub next_tab: String,
    pub prev_tab: String,
    pub copy: String,
    pub paste: String,
    pub settings: String,
    pub edit_config: String,
    pub zoom_in: String,
    pub zoom_out: String,
    pub zoom_reset: String,
    pub fullscreen: String,
}
impl Default for Keys {
    fn default() -> Self {
        Self {
            new_tab: "ctrl+shift+t".into(),
            close_tab: "ctrl+shift+w".into(),
            next_tab: "ctrl+tab".into(),
            prev_tab: "ctrl+shift+tab".into(),
            copy: "ctrl+shift+c".into(),
            paste: "ctrl+shift+v".into(),
            settings: "ctrl+shift+p".into(),
            edit_config: "ctrl+shift+comma".into(),
            zoom_in: "ctrl+equals".into(),
            zoom_out: "ctrl+minus".into(),
            zoom_reset: "ctrl+0".into(),
            fullscreen: "f11".into(),
        }
    }
}

pub fn path() -> PathBuf {
    if let Some(p) = std::env::var_os("BRAUNIITERM_CONFIG") {
        return p.into();
    }
    dirs::config_dir()
        .unwrap_or_else(|| PathBuf::from("."))
        .join("brauniiterm/config.toml")
}

impl Config {
    /// Reads the config, creating it with defaults if it doesn't exist.
    pub fn load() -> Result<Self, String> {
        match fs::read_to_string(path()) {
            Ok(s) => toml::from_str(&s).map_err(|e| e.to_string()),
            Err(e) if e.kind() == std::io::ErrorKind::NotFound => {
                let c = Self::default();
                c.save()?;
                Ok(c)
            }
            Err(e) => Err(e.to_string()),
        }
    }

    pub fn save(&self) -> Result<(), String> {
        let p = path();
        if let Some(dir) = p.parent() {
            fs::create_dir_all(dir).map_err(|e| e.to_string())?;
        }
        let body = toml::to_string_pretty(self).map_err(|e| e.to_string())?;
        let text = format!(
            "# BrauniiTerm config. Changes are applied as soon as you save this file.\n\
             # Built-in themes: aurora, cyberpunk, dracula, matrix, synthwave, tokyo-night\n\
             # Add your own with a [themes.name] table (background = [..], foreground, cursor,\n\
             # selection, accent, ansi = [16 colors]) and set theme.name to it.\n\n{body}"
        );
        fs::write(p, text).map_err(|e| e.to_string())
    }

    pub fn all_themes(&self) -> BTreeMap<String, ThemeDef> {
        let mut all = themes::builtin();
        all.extend(self.themes.clone());
        all
    }

    pub fn resolve_theme(&self) -> Theme {
        let all = self.all_themes();
        themes::compile(all.get(&self.theme.name).unwrap_or(&all["cyberpunk"]))
    }
}
