# BrauniiTerm

A colorful, flashy, customizable terminal emulator for Linux, written in Rust with egui and alacritty_terminal.

## Features
- Real PTY: interactive programs, `[y/N]` prompts, password input, full-screen apps
- Tabs, scrollback, zoom, truecolor
- 6 themes plus your own, animated background, neon cursor, particles, CRT scanlines
- Settings panel and a live-reloading config at `~/.config/brauniiterm/config.toml`

## Install
Requires Rust and fontconfig.

```sh
./install.sh                # app, `bt` command, Dolphin menu, Nautilus script
./install.sh --set-default  # also make it the KDE default terminal (Ctrl+Alt+T)
```

Open a folder with `bt [folder]`.

## Shortcuts
| Keys | Action |
|---|---|
| `Ctrl+Shift+P` | Settings |
| `Ctrl+Shift+T` / `Ctrl+Shift+W` | New tab / close tab |
| `Ctrl+Tab` | Next tab |
| `Ctrl+Shift+C` / `Ctrl+Shift+V` | Copy / paste |
| `Ctrl` `+` / `-` / `0` | Zoom |
| `Shift+PageUp` | Scroll back |
| `F11` | Fullscreen |
