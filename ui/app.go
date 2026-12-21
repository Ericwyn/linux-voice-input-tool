// Package ui owns the persistent tray and hotkey handler. Native settings run
// in a short-lived process with a separate main-thread event loop.
package ui

import (
	"fmt"
	"log"
	"os"
	"os/exec"
	"sync"
	"time"

	"github.com/egoist/mygo"

	"linux-voice-input/config"
	"linux-voice-input/hotkey"
	"linux-voice-input/input"
	"linux-voice-input/notify"
	"linux-voice-input/session"
)

// App wires together the system tray, global hotkey handler, and the shared
// session controller.
type App struct {
	controller *session.Controller
	// MyGo selects a renderer at startup. Child GUI programs should inherit
	// the desktop environment, not the windowless daemon's renderer.
	childEnv []string
	// saveConfig is injectable for focused tray behavior tests.
	saveConfig func(*config.Config) error

	mu            sync.Mutex
	cfg           *config.Config
	hotkeyHandler hotkey.Handler
	hotkeyLoop    sync.WaitGroup
	hotkeyBound   bool

	// Guarded by mu, nil until MyGo builds the menu.
	hotkeyItem *mygo.MenuItem
	modeItem   *mygo.MenuItem
	reloadMu   sync.Mutex
}

// NewApp starts the hotkey and notification handlers independently of the tray.
func NewApp(cfg *config.Config, controller *session.Controller) *App {
	copyCfg := *cfg
	app := &App{
		controller: controller,
		childEnv:   os.Environ(),
		cfg:        &copyCfg,
		saveConfig: config.Save,
	}

	app.initHotkey()

	// The notification "取消" button (when the server supports actions) and the
	// tray status item both route to Cancel; Cancel is a no-op when idle.
	notify.SetActionHandler(func(action string) {
		if action == notify.CancelAction {
			controller.Cancel()
		}
	})

	return app
}

// initHotkey creates the session-appropriate hotkey handler, wires OnPress to the controller's
// Toggle, starts the event loop goroutine, and binds the hotkey if enabled.
func (a *App) initHotkey() {
	handler, err := hotkey.New()
	if err != nil {
		log.Printf("Global hotkey unavailable: %v", err)
		return
	}
	log.Printf("Global hotkey backend: %s", handler.Backend())

	handler.SetOnPress(a.controller.Toggle)
	if waiter, ok := handler.(hotkey.ReleaseWaiter); ok {
		input.SetBeforePortalPaste(func() { waiter.WaitReleased(time.Second) })
	}
	a.hotkeyHandler = handler

	if a.cfg.HotkeyEnabled {
		a.bindHotkeyLocked(a.cfg.Hotkey)
	}

	// Each backend runs on its own connection (X11 or a private D-Bus
	// connection), independent of the tray's loop, so a goroutine is safe.
	a.hotkeyLoop.Go(handler.Listen)
}

// bindHotkeyLocked binds the given hotkey and records the bound state. It does
// not take the mutex; callers that mutate shared state should hold a.mu.
func (a *App) bindHotkeyLocked(combo string) {
	if a.hotkeyHandler == nil {
		return
	}
	if a.hotkeyBound {
		a.hotkeyHandler.Unbind()
		a.hotkeyBound = false
	}
	if err := a.hotkeyHandler.Bind(combo); err != nil {
		log.Printf("Bind hotkey %q failed: %v", combo, err)
		return
	}
	a.hotkeyBound = true
}

func (a *App) unbindHotkeyLocked() {
	if a.hotkeyHandler == nil || !a.hotkeyBound {
		return
	}
	a.hotkeyHandler.Unbind()
	a.hotkeyBound = false
}

// setHotkeyEnabled persists the checkbox and updates the live binding.
func (a *App) setHotkeyEnabled(enabled bool) {
	a.mu.Lock()
	next := *a.cfg
	next.HotkeyEnabled = enabled
	err := a.saveConfig(&next)
	if err == nil {
		a.cfg = &next
		if next.HotkeyEnabled {
			a.bindHotkeyLocked(next.Hotkey)
		} else {
			a.unbindHotkeyLocked()
		}
	}
	// MyGo has already toggled the checkbox. Restore the saved state on error.
	if a.hotkeyItem != nil {
		a.hotkeyItem.SetChecked(a.cfg.HotkeyEnabled)
	}
	a.mu.Unlock()
	if err != nil {
		notify.NotifyAux("语音输入", "保存热键失败："+err.Error(), true)
	}
}

func (a *App) openConfigDir() {
	cmd := exec.Command("xdg-open", config.AppDir())
	cmd.Env = a.childEnv
	if err := cmd.Run(); err != nil {
		log.Printf("open config dir failed: %v", err)
		notify.NotifyAux("语音输入", "打开配置目录失败: "+err.Error(), true)
	}
}

func (a *App) openSettings() {
	go func() {
		bin, err := os.Executable()
		if err == nil {
			cmd := exec.Command(bin, "--settings")
			cmd.Env = a.childEnv
			cmd.Stderr = os.Stderr
			err = cmd.Run()
		}
		if err != nil {
			log.Printf("open settings: %v", err)
			notify.NotifyAux("语音输入", "无法打开设置："+err.Error(), true)
		}
	}()
}

// Reload is shared by the tray and the existing control socket. Rebinding an
// unchanged Wayland shortcut may trigger a second authorization prompt.
func (a *App) Reload() error {
	a.reloadMu.Lock()
	defer a.reloadMu.Unlock()
	a.mu.Lock()
	cfg, err := config.Load()
	if err != nil {
		a.mu.Unlock()
		return err
	}
	old := a.cfg
	cp := *cfg
	a.cfg = &cp
	if !cfg.HotkeyEnabled {
		a.unbindHotkeyLocked()
	} else if !a.hotkeyBound || old.Hotkey != cfg.Hotkey {
		a.bindHotkeyLocked(cfg.Hotkey)
	}
	failed := cfg.HotkeyEnabled && !a.hotkeyBound
	if a.hotkeyItem != nil {
		a.hotkeyItem.SetChecked(cfg.HotkeyEnabled)
		a.modeItem.SetLabel("识别模式: " + cfg.ModeLabel())
	}
	a.mu.Unlock()
	if err = a.controller.Reload(cfg); err != nil {
		return err
	}
	if failed {
		return fmt.Errorf("快捷键绑定失败，请检查系统权限或快捷键冲突")
	}
	return nil
}

func (a *App) reloadConfig() {
	go func() {
		if err := a.Reload(); err != nil {
			log.Printf("Reload: %v", err)
			notify.NotifyAux("语音输入", "重载提示："+err.Error(), true)
			return
		}
		notify.NotifyAux("语音输入", "配置已重载，下一次录音生效", true)
	}()
}

// Close releases the hotkey backend on both normal and tray-less shutdown.
func (a *App) Close() {
	a.mu.Lock()
	handler := a.hotkeyHandler
	a.hotkeyHandler = nil
	a.hotkeyBound = false
	a.mu.Unlock()

	if handler != nil {
		handler.Stop()
		a.hotkeyLoop.Wait()
		handler.Close()
	}
}
