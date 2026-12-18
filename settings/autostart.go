package settings

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"linux-voice-input/portal"
)

// The XDG entries are the source of truth, including changes made in the
// desktop's Startup Applications utility. The second name is from the old README.
var startupNames = [...]string{portal.AppID + ".desktop", "linux-voice-input.desktop"}

type startupState struct {
	dir   string
	files [len(startupNames)]string
}

func readStartup() (startupState, error) {
	root, err := os.UserConfigDir()
	if err != nil {
		return startupState{}, err
	}
	s := startupState{dir: filepath.Join(root, "autostart")}
	for i, name := range startupNames {
		data, err := os.ReadFile(filepath.Join(s.dir, name))
		if os.IsNotExist(err) {
			continue
		}
		if err != nil {
			return s, err
		}
		s.files[i] = string(data)
		if startupKey(s.files[i], "Type") != "Application" {
			return s, errors.New("无法识别自启项：" + name)
		}
	}
	return s, nil
}

func startupKey(text, key string) string {
	inEntry := false
	for line := range strings.SplitSeq(text, "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "[") {
			inEntry = line == "[Desktop Entry]"
		}
		if k, v, ok := strings.Cut(line, "="); inEntry && ok && strings.TrimSpace(k) == key {
			return strings.TrimSpace(v)
		}
	}
	return ""
}

func startupEnabled(text string) bool {
	return text != "" && !strings.EqualFold(startupKey(text, "Hidden"), "true") &&
		!strings.EqualFold(startupKey(text, "X-GNOME-Autostart-enabled"), "false")
}

func (s startupState) enabled() bool {
	for _, text := range s.files {
		if startupEnabled(text) {
			return true
		}
	}
	return false
}

// Both installation methods expose this command. For a standalone bundle
// outside PATH use the actual executable, quoted for the Desktop Entry Exec key.
func startupCommand() (string, error) {
	if _, err := exec.LookPath("linux-voice-input"); err == nil {
		return "linux-voice-input --daemon", nil
	}
	bin, err := os.Executable()
	if err != nil {
		return "", err
	}
	if strings.ContainsAny(bin, "\r\n") {
		return "", errors.New("启动路径包含换行符")
	}
	escape := strings.NewReplacer(`\`, `\\\\`, `"`, `\\"`, "`", "\\\\`", `$`, `\\$`, `%`, `%%`)
	return `"` + escape.Replace(bin) + `" --daemon`, nil
}

// Only edit keys inside [Desktop Entry]. Preserve translated names, desktop
// restrictions, custom launchers, comments and any [Desktop Action ...] groups.
func startupText(text string, enable bool, command string) string {
	if text == "" {
		text = "[Desktop Entry]\nType=Application\nName=Linux Voice Input\nName[zh_CN]=语音输入\nIcon=linux-voice-input\nTerminal=false\n"
	}
	old := startupKey(text, "Exec")
	path, daemon := strings.CutSuffix(old, " --daemon")
	path = strings.Trim(path, `"`)
	standard := path == "linux-voice-input" || (filepath.IsAbs(path) && filepath.Base(path) == "linux-voice-input")
	replaceExec := enable && (old == "" || (daemon && standard))
	var out strings.Builder
	inEntry := false
	for line := range strings.SplitSeq(strings.TrimSuffix(text, "\n"), "\n") {
		trim := strings.TrimSpace(line)
		if strings.HasPrefix(trim, "[") {
			inEntry = trim == "[Desktop Entry]"
		}
		if inEntry {
			key, _, _ := strings.Cut(trim, "=")
			switch strings.TrimSpace(key) {
			case "Hidden", "X-GNOME-Autostart-enabled":
				continue
			case "Exec", "TryExec":
				if replaceExec {
					continue
				}
			}
		}
		out.WriteString(line + "\n")
		if trim == "[Desktop Entry]" {
			if replaceExec {
				out.WriteString("Exec=" + command + "\n")
				if command == "linux-voice-input --daemon" {
					out.WriteString("TryExec=linux-voice-input\n")
				}
			}
			if enable {
				out.WriteString("X-GNOME-Autostart-enabled=true\n")
			} else {
				out.WriteString("Hidden=true\nX-GNOME-Autostart-enabled=false\n")
			}
		}
	}
	return out.String()
}

func (s *startupState) save(enabled bool) error {
	current, err := readStartup()
	if err != nil {
		return err
	}
	if current != *s {
		return errors.New("自启项已在别处修改，请重新载入")
	}
	if !enabled && !s.enabled() {
		return nil
	}
	var command string
	if enabled {
		command, err = startupCommand()
		if err != nil {
			return err
		}
	}
	// Reuse an existing legacy file. If both exist, enable only one of them.
	target := 0
	if s.files[1] != "" && (s.files[0] == "" || (!startupEnabled(s.files[0]) && startupEnabled(s.files[1]))) {
		target = 1
	}
	for i, text := range s.files {
		on := enabled && i == target
		if !on && !startupEnabled(text) {
			continue
		}
		next := startupText(text, on, command)
		if text == next {
			continue
		}
		if err := writeStartup(filepath.Join(s.dir, startupNames[i]), next); err != nil {
			return err
		}
		s.files[i] = next
	}
	return nil
}

func writeStartup(path, text string) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	file, err := os.CreateTemp(dir, ".voice-startup-*")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())
	_, err = file.WriteString(text)
	if e := file.Close(); err == nil {
		err = e
	}
	if err != nil {
		return err
	}
	return os.Rename(file.Name(), path)
}
