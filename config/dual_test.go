package config

import (
	"errors"
	"os"
	"reflect"
	"strings"
	"testing"
)

func TestMigrationAndConflict(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	if err := os.MkdirAll(AppDir(), 0700); err != nil {
		t.Fatal(err)
	}
	raw := "engine: whisper\nwhisper: {key: secret}\nsherpa: {model_dir: /tmp/example}\nstatistics: {enabled: true}\nhotkey: ctrl+shift+g\ncorrection_mode: local\ncorrections: {dict_path: /tmp/my-list}\n"
	if err := os.WriteFile(ConfigPath(), []byte(raw), 0644); err != nil {
		t.Fatal(err)
	}
	a, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	b := *a
	if a.Mode != Fast || len(a.Models()) != 1 || a.ModelBaseDir() != "/tmp/example" || a.Dictionary != "/tmp/my-list" || !a.Statistics.Enabled || a.Hotkey != "ctrl+shift+g" {
		t.Fatal(a)
	}
	a.Mode = Accurate
	a.Qwen.Hotwords = []string{"Redis, Docker", "REDIS", "线程池"}
	if err := Save(a); err != nil {
		t.Fatal(err)
	}
	if !errors.Is(Save(&b), ErrChanged) {
		t.Fatal("stale draft accepted")
	}
	current, err := Load()
	if err != nil || len(current.Models()) != 2 || !reflect.DeepEqual(current.Qwen.Hotwords, []string{"Redis", "Docker", "线程池"}) {
		t.Fatal(current, err)
	}
	data, _ := os.ReadFile(ConfigPath())
	if strings.Contains(string(data), "secret") {
		t.Fatal("preserved API key")
	}
	backup, err := os.ReadFile(ConfigPath() + ".pre-dual-mode")
	if err != nil || string(backup) != raw {
		t.Fatal("missing backup")
	}
	for _, path := range []string{ConfigPath(), ConfigPath() + ".pre-dual-mode"} {
		info, err := os.Stat(path)
		if err != nil || info.Mode().Perm() != 0600 {
			t.Fatal("invalid permission", err)
		}
	}
}
func TestModesAndHotwords(t *testing.T) {
	for _, raw := range []string{"engine: sherpa", "api: {engine: whisper}", "engine: sensevoice", ""} {
		c, err := decode([]byte(raw))
		if err != nil || c.Mode != Fast || len(c.Models()) != 1 {
			t.Fatal(raw, err)
		}
	}
	if _, err := decode([]byte("mode: other")); err == nil {
		t.Fatal("accepted invalid mode")
	}
	if w, err := ParseHotwords(" \n,，"); err != nil || len(w) != 0 {
		t.Fatal(w)
	}
	for _, bad := range []string{strings.Repeat("a", 65), "<|audio_start|>", "a\x00b", strings.Repeat("词", 20) + ",a" + strings.Repeat("词", 20) + ",b" + strings.Repeat("词", 20) + ",c" + strings.Repeat("词", 20)} {
		if _, err := ParseHotwords(bad); err == nil {
			t.Fatalf("accepted %q", bad)
		}
	}
}
