package main

import (
	"errors"
	"net"
	"testing"

	"linux-voice-input/config"
	"linux-voice-input/session"
)

func TestSettingsControlSocket(t *testing.T) {
	t.Setenv("XDG_RUNTIME_DIR", t.TempDir())
	t.Setenv("HOME", t.TempDir())
	if parseMode([]string{"--settings"}) != modeSettings {
		t.Fatal("settings not routed")
	}
	if ok, err := control("reload"); ok || err != nil {
		t.Fatal(ok, err)
	}
	listener, err := net.Listen("unix", socketPath())
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	controller := session.New(config.DefaultConfig())
	defer controller.Close()
	go acceptToggleLoop(listener, controller, func() error { return errors.New("reload rejected") })
	if ok, err := control("reload"); !ok || err == nil || err.Error() != "reload rejected" {
		t.Fatal(ok, err)
	}
	if ok, err := control("flush"); !ok || err != nil {
		t.Fatal(ok, err)
	}
	if _, err := control("not-supported"); err == nil {
		t.Fatal("missing acknowledgement")
	}
}
