#!/usr/bin/env bash
# Builds BrauniiTerm and installs it for the current user. Safe to re-run.
#   ./install.sh                 app, `bt` command, Dolphin menu, Nautilus script
#   ./install.sh --set-default   ...and make it the KDE default terminal (Ctrl+Alt+T)
set -euo pipefail
cd "$(dirname "$(readlink -f "$0")")"

bin="$HOME/.local/bin"
data="${XDG_DATA_HOME:-$HOME/.local/share}"
conf="${XDG_CONFIG_HOME:-$HOME/.config}"
exe="$bin/brauniiterm"

cargo build --release

install -Dm755 target/release/brauniiterm "$exe"
install -Dm644 assets/brauniiterm.svg "$data/icons/hicolor/scalable/apps/brauniiterm.svg"

mkdir -p "$data/applications" "$data/kio/servicemenus" "$data/nautilus/scripts"
cat > "$data/applications/brauniiterm.desktop" <<DESKTOP
[Desktop Entry]
Type=Application
Name=BrauniiTerm
GenericName=Terminal
Comment=A colorful, flashy terminal emulator
Exec=$exe
TryExec=$exe
Icon=$data/icons/hicolor/scalable/apps/brauniiterm.svg
Terminal=false
Categories=System;TerminalEmulator;
Keywords=terminal;shell;bash;console;command;
StartupNotify=true
StartupWMClass=brauniiterm
X-TerminalArgExec=-e
X-TerminalArgDir=--dir
X-TerminalArgHold=--hold
Actions=new-window;

[Desktop Action new-window]
Name=New Window
Exec=$exe
DESKTOP

# KDE only runs user service menus that are marked executable.
menu="$data/kio/servicemenus/brauniiterm.desktop"
cat > "$menu" <<DESKTOP
[Desktop Entry]
Type=Service
MimeType=inode/directory;
Actions=openInBrauniiTerm;
X-KDE-Priority=TopLevel

[Desktop Action openInBrauniiTerm]
Name=Open in BrauniiTerm
Icon=$data/icons/hicolor/scalable/apps/brauniiterm.svg
Exec=$exe --dir %f
DESKTOP
chmod +x "$menu"

cat > "$bin/bt" <<'SCRIPT'
#!/usr/bin/env bash
# Open a folder in a new BrauniiTerm window: bt [folder]
dir="${1:-$PWD}"
if [[ ! -e "$dir" ]]; then
    echo "bt: no such file or directory: $dir" >&2
    exit 1
fi
exec setsid -f "$HOME/.local/bin/brauniiterm" --dir "$(realpath -- "$dir")"
SCRIPT
chmod +x "$bin/bt"

naut="$data/nautilus/scripts/Open in BrauniiTerm"
cat > "$naut" <<'SCRIPT'
#!/usr/bin/env bash
target="$PWD"
first="${NAUTILUS_SCRIPT_SELECTED_FILE_PATHS%%$'\n'*}"
[[ -n "$first" && -e "$first" ]] && target="$first"
exec "$HOME/.local/bin/brauniiterm" --dir "$target"
SCRIPT
chmod +x "$naut"

if [[ "${1:-}" == "--set-default" ]]; then
    kwriteconfig6 --file kdeglobals --group General --key TerminalApplication "$exe"
    kwriteconfig6 --file kdeglobals --group General --key TerminalService brauniiterm.desktop
    kwriteconfig6 --file kglobalshortcutsrc --group services --group org.kde.konsole.desktop --key _launch none
    kwriteconfig6 --file kglobalshortcutsrc --group services --group brauniiterm.desktop --key _launch "Ctrl+Alt+T"
    list="$conf/xdg-terminals.list"
    rest="$(grep -vx 'brauniiterm.desktop' "$list" 2>/dev/null || true)"
    printf 'brauniiterm.desktop\n%s\n' "$rest" > "$list"
fi

update-desktop-database "$data/applications" 2>/dev/null || true
kbuildsycoca6 2>/dev/null || true
dbus-send --session --type=signal /KIconLoader org.kde.KIconLoader.iconChanged int32:0 2>/dev/null || true
echo "BrauniiTerm installed. Try:  bt ~"
