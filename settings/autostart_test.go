package settings

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLoginStartup(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", dir)
	t.Setenv("PATH", dir)
	if err := os.WriteFile(filepath.Join(dir, "linux-voice-input"), []byte("#!/bin/sh\n"), 0755); err != nil {
		t.Fatal(err)
	}
	s, err := readStartup()
	if err != nil || s.enabled() {
		t.Fatal(err, s)
	}
	if err = s.save(false); err != nil {
		t.Fatal(err)
	}
	if _, err = os.Stat(s.dir); !os.IsNotExist(err) {
		t.Fatal("unexpected auto-start directory")
	}
	for _, on := range []bool{true, false, true} {
		if err = s.save(on); err != nil {
			t.Fatal(err)
		}
		loaded, err := readStartup()
		if err != nil || loaded != s || loaded.enabled() != on || startupKey(loaded.files[0], "Exec") != "linux-voice-input --daemon" {
			t.Fatal(err, loaded)
		}
	}
	if err = os.WriteFile(filepath.Join(s.dir, startupNames[0]), []byte(s.files[0]+"# external change\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if err = s.save(false); err == nil {
		t.Fatal("overwrote external change")
	}
}

func TestExistingStartup(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	s, err := readStartup()
	if err != nil {
		t.Fatal(err)
	}
	legacy := "[Desktop Entry]\nType=Application\nName=Linux Voice Input\nExec=/old/linux-voice-input --daemon\nX-GNOME-Autostart-enabled=false\nOnlyShowIn=GNOME;\n[Desktop Action Test]\nExec=other\n"
	if err = writeStartup(filepath.Join(s.dir, startupNames[1]), legacy); err != nil {
		t.Fatal(err)
	}
	s, err = readStartup()
	if err != nil || s.enabled() {
		t.Fatal(err, s)
	}
	if err = s.save(true); err != nil {
		t.Fatal(err)
	}
	if s.files[0] != "" || !s.enabled() || strings.Contains(s.files[1], "/old/") || !strings.Contains(s.files[1], "OnlyShowIn=GNOME;\n[Desktop Action Test]\nExec=other") {
		t.Fatal(s)
	}
	if err = writeStartup(filepath.Join(s.dir, startupNames[0]), s.files[1]); err != nil {
		t.Fatal(err)
	}
	s, err = readStartup()
	if err != nil {
		t.Fatal(err)
	}
	if err = s.save(true); err != nil || !startupEnabled(s.files[0]) || startupEnabled(s.files[1]) {
		t.Fatal(err, s)
	}
}
