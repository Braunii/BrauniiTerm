mod app;
mod config;
mod effects;
mod input;
mod render;
#[cfg(feature = "selftest")]
mod selftest;
mod term;
mod themes;

use clap::Parser;
use std::path::PathBuf;

/// A colorful, flashy terminal emulator.
#[derive(Parser)]
#[command(version)]
struct Cli {
    /// Folder to open the terminal in
    #[arg(short, long, visible_aliases = ["workdir", "working-directory"])]
    dir: Option<PathBuf>,
    /// Theme to use for this window
    #[arg(short, long)]
    theme: Option<String>,
    /// Keep the window open after the command finishes
    #[arg(long, visible_alias = "noclose")]
    hold: bool,
    /// Run a command instead of the shell (must be the last option)
    #[arg(short = 'e', long = "execute", num_args = 1.., allow_hyphen_values = true, value_name = "COMMAND")]
    execute: Option<Vec<String>>,
    /// Folder to open (same as --dir)
    path: Option<PathBuf>,
}

fn main() -> eframe::Result {
    let cli = Cli::parse();

    // SAFETY: no other threads exist yet.
    unsafe {
        // This is a color terminal; don't pass a launcher's NO_COLOR on to shells.
        std::env::remove_var("NO_COLOR");
    }

    let dir = cli.dir.or(cli.path).map(|p| {
        let p = term::absolute(&p);
        if p.is_file() { p.parent().map(PathBuf::from).unwrap_or(p) } else { p }
    });

    let (cfg, warn) = match config::Config::load() {
        Ok(c) => (c, None),
        Err(e) => (config::Config::default(), Some(format!("Config error, using defaults: {e}"))),
    };

    let options = eframe::NativeOptions {
        viewport: eframe::egui::ViewportBuilder::default()
            .with_title("BrauniiTerm")
            .with_app_id("brauniiterm")
            .with_inner_size([cfg.window.width, cfg.window.height])
            .with_min_inner_size([320.0, 200.0])
            .with_decorations(cfg.window.decorations)
            .with_transparent(true),
        // Ctrl+C / Ctrl+V / Ctrl+X belong to the programs in the terminal.
        clipboard_shortcuts: false,
        ..Default::default()
    };
    let startup = app::Startup { dir, command: cli.execute, hold: cli.hold, theme: cli.theme };
    eframe::run_native(
        "BrauniiTerm",
        options,
        Box::new(move |cc| Ok(Box::new(app::App::new(cc, cfg, startup, warn)))),
    )
}
