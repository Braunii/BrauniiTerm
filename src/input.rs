use alacritty_terminal::term::TermMode;
use eframe::egui::{Key, Modifiers};

/// Parses "ctrl+shift+t" and checks it against a key press.
pub fn matches(binding: &str, key: Key, m: Modifiers) -> bool {
    let (mut ctrl, mut shift, mut alt) = (false, false, false);
    let mut want = None;
    for part in binding.split('+').map(|p| p.trim().to_lowercase()) {
        match part.as_str() {
            "ctrl" | "control" => ctrl = true,
            "shift" => shift = true,
            "alt" => alt = true,
            name => {
                want = Key::ALL
                    .iter()
                    .find(|k| {
                        k.name().eq_ignore_ascii_case(name)
                            || format!("{k:?}").eq_ignore_ascii_case(name)
                            || format!("{k:?}").eq_ignore_ascii_case(&format!("num{name}"))
                    })
                    .copied()
            }
        }
    }
    let same = |a: Key, b: Key| {
        a == b || matches!((a, b), (Key::Equals, Key::Plus) | (Key::Plus, Key::Equals))
    };
    want.is_some_and(|w| same(w, key)) && m.ctrl == ctrl && m.alt == alt
        // "+" needs shift on most layouts, so don't be strict about it.
        && (m.shift == shift || (want == Some(Key::Equals)))
}

fn letter(key: Key) -> Option<u8> {
    let name = key.name().as_bytes();
    (name.len() == 1 && name[0].is_ascii_uppercase()).then(|| name[0].to_ascii_lowercase())
}

fn ctrl_code(key: Key) -> Option<u8> {
    if let Some(l) = letter(key) {
        return Some(l - b'a' + 1);
    }
    Some(match key {
        Key::Space | Key::Num2 => 0,
        Key::OpenBracket | Key::Num3 => 27,
        Key::Backslash | Key::Num4 => 28,
        Key::CloseBracket | Key::Num5 => 29,
        Key::Num6 => 30,
        Key::Slash | Key::Minus | Key::Num7 => 31,
        Key::Num8 => 127,
        _ => return None,
    })
}

/// Bytes to send to the PTY for a key press. Plain printable characters return
/// None: they arrive separately as text events.
pub fn encode_key(key: Key, m: Modifiers, mode: TermMode) -> Option<Vec<u8>> {
    let modifier = 1 + m.shift as u8 + 2 * m.alt as u8 + 4 * m.ctrl as u8;
    let app = mode.contains(TermMode::APP_CURSOR);

    let cursor = |c: char| {
        if modifier > 1 {
            format!("\x1b[1;{modifier}{c}")
        } else if app {
            format!("\x1bO{c}")
        } else {
            format!("\x1b[{c}")
        }
    };
    let ss3 = |c: char| {
        if modifier > 1 { format!("\x1b[1;{modifier}{c}") } else { format!("\x1bO{c}") }
    };
    let tilde = |n: u8| {
        if modifier > 1 { format!("\x1b[{n};{modifier}~") } else { format!("\x1b[{n}~") }
    };
    let esc_if_alt = |mut b: Vec<u8>| {
        if m.alt {
            b.insert(0, 0x1b);
        }
        b
    };

    let s = match key {
        Key::ArrowUp => cursor('A'),
        Key::ArrowDown => cursor('B'),
        Key::ArrowRight => cursor('C'),
        Key::ArrowLeft => cursor('D'),
        Key::Home => cursor('H'),
        Key::End => cursor('F'),
        Key::Insert => tilde(2),
        Key::Delete => tilde(3),
        Key::PageUp => tilde(5),
        Key::PageDown => tilde(6),
        Key::F1 => ss3('P'),
        Key::F2 => ss3('Q'),
        Key::F3 => ss3('R'),
        Key::F4 => ss3('S'),
        Key::F5 => tilde(15),
        Key::F6 => tilde(17),
        Key::F7 => tilde(18),
        Key::F8 => tilde(19),
        Key::F9 => tilde(20),
        Key::F10 => tilde(21),
        Key::F11 => tilde(23),
        Key::F12 => tilde(24),
        Key::Enter => return Some(esc_if_alt(vec![b'\r'])),
        Key::Escape => return Some(esc_if_alt(vec![0x1b])),
        Key::Backspace => return Some(esc_if_alt(vec![if m.ctrl { 0x08 } else { 0x7f }])),
        Key::Tab if m.shift => "\x1b[Z".into(),
        Key::Tab => return Some(esc_if_alt(vec![b'\t'])),
        _ if m.ctrl => return ctrl_code(key).map(|c| esc_if_alt(vec![c])),
        _ => return None,
    };
    Some(s.into_bytes())
}

pub fn encode_paste(text: &str, mode: TermMode) -> Vec<u8> {
    if mode.contains(TermMode::BRACKETED_PASTE) {
        // Strip ESC and ^C so pasted text can't terminate the bracket early.
        let clean = text.replace(['\x1b', '\x03'], "");
        format!("\x1b[200~{clean}\x1b[201~").into_bytes()
    } else {
        text.replace("\r\n", "\r").replace('\n', "\r").into_bytes()
    }
}

/// Encodes a mouse report. `col` and `row` are zero-based viewport cells.
pub fn encode_mouse(
    mode: TermMode,
    button: u8,
    pressed: bool,
    col: usize,
    row: usize,
    m: Modifiers,
) -> Vec<u8> {
    let code = button + 4 * m.shift as u8 + 8 * m.alt as u8 + 16 * m.ctrl as u8;
    if mode.contains(TermMode::SGR_MOUSE) {
        let end = if pressed { 'M' } else { 'm' };
        format!("\x1b[<{code};{};{}{end}", col + 1, row + 1).into_bytes()
    } else {
        let code = if pressed { code } else { 3 };
        let coord = |v: usize| (33 + v).min(255) as u8;
        vec![0x1b, b'[', b'M', 32 + code, coord(col), coord(row)]
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    const CTRL: Modifiers = Modifiers::CTRL;

    #[test]
    fn control_keys() {
        let n = TermMode::NONE;
        assert_eq!(encode_key(Key::C, CTRL, n), Some(vec![3]));
        assert_eq!(encode_key(Key::D, CTRL, n), Some(vec![4]));
        assert_eq!(encode_key(Key::V, CTRL, n), Some(vec![22]));
        assert_eq!(encode_key(Key::Z, CTRL, n), Some(vec![26]));
        assert_eq!(encode_key(Key::Y, Modifiers::NONE, n), None);
    }

    #[test]
    fn arrows_follow_cursor_mode() {
        let none = Modifiers::NONE;
        assert_eq!(encode_key(Key::ArrowUp, none, TermMode::NONE).unwrap(), b"\x1b[A");
        assert_eq!(encode_key(Key::ArrowUp, none, TermMode::APP_CURSOR).unwrap(), b"\x1bOA");
        assert_eq!(encode_key(Key::ArrowLeft, CTRL, TermMode::NONE).unwrap(), b"\x1b[1;5D");
    }

    #[test]
    fn bindings() {
        let cs = Modifiers::CTRL | Modifiers::SHIFT;
        assert!(matches("ctrl+shift+t", Key::T, cs));
        assert!(!matches("ctrl+shift+t", Key::T, CTRL));
        assert!(matches("ctrl+shift+comma", Key::Comma, cs));
        assert!(matches("ctrl+equals", Key::Plus, cs));
        assert!(matches("ctrl+minus", Key::Minus, CTRL));
        assert!(matches("ctrl+0", Key::Num0, CTRL));
        assert!(matches("ctrl+tab", Key::Tab, CTRL));
        assert!(matches("f11", Key::F11, Modifiers::NONE));
    }

    #[test]
    fn paste() {
        assert_eq!(encode_paste("a\nb", TermMode::NONE), b"a\rb");
        assert_eq!(
            encode_paste("x\x1b[201~y", TermMode::BRACKETED_PASTE),
            b"\x1b[200~x[201~y\x1b[201~"
        );
    }
}
