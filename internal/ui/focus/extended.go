package focus

import (
	"reflect"
	"strconv"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
)

// ExtendedKeyMsg is a modified key Bubble Tea reads only as an unknown CSI
// sequence, such as Shift+Enter, spelled as a tmux key name.
type ExtendedKeyMsg struct {
	Name string
}

var extendedKeyNames = map[int]string{
	9:   "Tab",
	13:  "Enter",
	27:  "Escape",
	32:  "Space",
	127: "BSpace",
}

// ctrlKeyChars are the keys a terminal reports with Ctrl held in CSI u or
// modifyOtherKeys form: the letters and the six symbols that share the range
// with the control codes. tmux names each one C-<char>. ctrl+i, ctrl+m and
// ctrl+[ are among them: their control bytes are tab, enter and escape, and
// C-i, C-m and C-[ reach the pane as those same bytes.
func ctrlKeyChars(code int) (string, bool) {
	switch {
	case code >= 'a' && code <= 'z':
		return string(rune(code)), true
	case code == '@', code == '[', code == '\\', code == ']', code == '^', code == '_':
		return string(rune(code)), true
	}
	return "", false
}

// bindableCtrlKey is the key Bubble Tea reads for a decoded C-<char> name,
// so a table that names ctrl+<char> sees the key whichever form the terminal
// sent.
func bindableCtrlKey(name string) (tea.KeyMsg, bool) {
	if len(name) != 3 || name[0] != 'C' || name[1] != '-' {
		return tea.KeyMsg{}, false
	}
	c := name[2]
	switch {
	case c >= 'a' && c <= 'z':
		return tea.KeyMsg{Type: tea.KeyCtrlA + tea.KeyType(c-'a')}, true
	case c == '@':
		return tea.KeyMsg{Type: tea.KeyCtrlAt}, true
	case c == '[':
		return tea.KeyMsg{Type: tea.KeyCtrlOpenBracket}, true
	case c == '\\':
		return tea.KeyMsg{Type: tea.KeyCtrlBackslash}, true
	case c == ']':
		return tea.KeyMsg{Type: tea.KeyCtrlCloseBracket}, true
	case c == '^':
		return tea.KeyMsg{Type: tea.KeyCtrlCaret}, true
	case c == '_':
		return tea.KeyMsg{Type: tea.KeyCtrlUnderscore}, true
	}
	return tea.KeyMsg{}, false
}

const (
	shiftBit = 1 << iota
	altBit
	ctrlBit
)

// bindableExtendedKeys are the decoded keys a manager binding can name, as
// Bubble Tea reads their legacy form.
var bindableExtendedKeys = map[string]tea.KeyType{
	"S-Tab":   tea.KeyShiftTab,
	"C-Space": tea.KeyCtrlAt,
}

// BindableKey is the key a decoded extended name stands for, when a table can
// name it: Ctrl+Space arrives this way and is spelled ctrl+@, and a Ctrl+
// letter or symbol arrives as C-<char>.
func BindableKey(name string) (tea.KeyMsg, bool) {
	if keyType, ok := bindableExtendedKeys[name]; ok {
		return tea.KeyMsg{Type: keyType}, true
	}
	return bindableCtrlKey(name)
}

// reachesLegacyPane reports whether tmux delivers name intact to a pane that
// never asked for extended keys. Alt alone arrives there as an ESC prefix on
// the bare key; a control key is one control byte on every terminal. tmux 3.1
// to 3.5 turn any other modified key into the bare key, such as Enter for
// S-Enter, its name typed out, or nothing.
func reachesLegacyPane(name string) bool {
	if key, alt := strings.CutPrefix(name, "M-"); alt {
		return !strings.Contains(key, "-")
	}
	key, ctrl := strings.CutPrefix(name, "C-")
	return ctrl && len(key) == 1
}

const teaPackage = "github.com/charmbracelet/bubbletea"

// ExtendedKey turns the unknown CSI sequence Bubble Tea hands the program into
// an ExtendedKeyMsg when it spells a key tmux can name, and returns any other
// message unchanged.
func ExtendedKey(msg tea.Msg) tea.Msg {
	sequence, ok := unknownCSISequence(msg)
	if !ok {
		return msg
	}
	name, ok := ExtendedKeyName(sequence)
	if !ok {
		return msg
	}
	return ExtendedKeyMsg{Name: name}
}

// Bubble Tea keeps the message type unexported, so it is matched by name.
func unknownCSISequence(msg tea.Msg) ([]byte, bool) {
	msgType := reflect.TypeOf(msg)
	if msgType == nil || msgType.Name() != "unknownCSISequenceMsg" || msgType.PkgPath() != teaPackage {
		return nil, false
	}
	if msgType.Kind() != reflect.Slice || msgType.Elem().Kind() != reflect.Uint8 {
		return nil, false
	}
	return reflect.ValueOf(msg).Bytes(), true
}

// ExtendedKeyName decodes CSI <code>;<mods> u and the xterm form
// CSI 27;<mods>;<code> ~ for Enter, Tab, Backspace, Escape and Space held
// with Shift, Alt or Ctrl, and for a letter or one of @ [ \ ] ^ _ held with
// Ctrl alone. Any other key, modifier or field is refused.
func ExtendedKeyName(sequence []byte) (string, bool) {
	body, ok := strings.CutPrefix(string(sequence), "\x1b[")
	if !ok {
		return "", false
	}
	var codeField, modsField string
	if fields, ok := strings.CutSuffix(body, "u"); ok {
		codeField, modsField, ok = strings.Cut(fields, ";")
		if !ok {
			return "", false
		}
	} else if fields, ok := strings.CutSuffix(body, "~"); ok {
		parts := strings.Split(fields, ";")
		if len(parts) != 3 || parts[0] != "27" {
			return "", false
		}
		modsField, codeField = parts[1], parts[2]
	} else {
		return "", false
	}
	code, ok := decimal(codeField)
	if !ok {
		return "", false
	}
	mods, ok := decimal(modsField)
	if !ok {
		return "", false
	}
	bits := mods - 1
	if bits <= 0 || bits&^(shiftBit|altBit|ctrlBit) != 0 {
		return "", false
	}
	if key, named := extendedKeyNames[code]; named {
		prefix := ""
		if bits&ctrlBit != 0 {
			prefix += "C-"
		}
		if bits&altBit != 0 {
			prefix += "M-"
		}
		if bits&shiftBit != 0 {
			prefix += "S-"
		}
		return prefix + key, true
	}
	// A Ctrl+<printable> key arrives as its own code point with the ctrl bit
	// set, such as 113 for ctrl+q, and tmux names those C-<char>.
	char, printable := ctrlKeyChars(code)
	if !printable || bits != ctrlBit {
		return "", false
	}
	return "C-" + char, true
}

func decimal(field string) (int, bool) {
	if field == "" || strings.Trim(field, "0123456789") != "" {
		return 0, false
	}
	value, err := strconv.Atoi(field)
	return value, err == nil
}
