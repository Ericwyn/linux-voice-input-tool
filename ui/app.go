// Package ui owns the persistent tray and hotkey handler.
package ui

import (
	"fmt"
	"log"
	"os/exec"
	"sync"
	"time"

	"github.com/gogpu/systray"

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
	// saveConfig is injectable for focused tray behavior tests.
	saveConfig func(*config.Config) error

	mu            sync.Mutex
	cfg           *config.Config
	hotkeyHandler hotkey.Handler
	hotkeyBound   bool

	// tray and the menu-item handles are created in setupTray and updated live
	// from menu callbacks and the recording state-change callback.
	tray           *systray.SystemTray
	statusItem     *systray.MenuItem
	hotkeyItem     *systray.MenuItem
	engineItem     *systray.MenuItem
	correctionItem *systray.MenuItem
	reloadMu       sync.Mutex
}

// NewApp constructs the daemon UI: it initializes the global hotkey handler,
// builds the tray menu, wires the recording state-change callback, and registers
// the notification "取消" action so clicking it cancels the active recording.
func NewApp(cfg *config.Config, controller *session.Controller) *App {
	copyCfg := *cfg
	app := &App{
		controller: controller,
		cfg:        &copyCfg,
		saveConfig: config.Save,
	}

	app.initHotkey()
	app.setupTray()

	controller.SetOnStateChange(app.updateStatus)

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
	go handler.Listen()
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

// HotkeyEnabled reports whether the hotkey is currently enabled in config.
func (a *App) HotkeyEnabled() bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.cfg.HotkeyEnabled
}

// toggleHotkey flips the global hotkey on/off at runtime, binds/unbinds
// accordingly, persists the change, and updates the tray checkbox. It is wired
// to the "启用热键监听" menu item.
func (a *App) toggleHotkey() {
	a.mu.Lock()
	defer a.mu.Unlock()
	next := *a.cfg
	next.HotkeyEnabled = !next.HotkeyEnabled
	if err := a.saveConfig(&next); err != nil {
		if a.hotkeyItem != nil {
			a.hotkeyItem.SetChecked(a.cfg.HotkeyEnabled)
		}
		notify.NotifyAux("语音输入", "保存热键失败："+err.Error(), true)
		return
	}
	a.cfg = &next
	if next.HotkeyEnabled {
		a.bindHotkeyLocked(next.Hotkey)
	} else {
		a.unbindHotkeyLocked()
	}
	if a.hotkeyItem != nil {
		a.hotkeyItem.SetChecked(next.HotkeyEnabled)
	}
}

func (a *App) refreshInfoLines() {
	a.mu.Lock()
	engine := a.cfg.Engine
	mode := config.NormalizeCorrectionMode(a.cfg.CorrectionMode)
	a.mu.Unlock()
	if a.engineItem != nil {
		a.engineItem.SetLabel("引擎: " + engine)
	}
	if a.correctionItem != nil {
		a.correctionItem.SetLabel("纠错: " + correctionModeLabel(mode))
	}
}

// correctionModeLabel maps a mode id to its Chinese display name.
func correctionModeLabel(mode string) string {
	switch mode {
	case config.CorrectionModeLocal:
		return "本地"
	case config.CorrectionModeLLM:
		return "LLM"
	case config.CorrectionModeCombined:
		return "本地+LLM"
	default:
		return "关闭"
	}
}

func (a *App) openConfigDir() {
	dir := config.AppDir()
	if err := exec.Command("xdg-open", dir).Start(); err != nil {
		log.Printf("open config dir failed: %v", err)
		notify.NotifyAux("语音输入", "打开配置目录失败: "+err.Error(), true)
	}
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
	a.mu.Unlock()
	if a.hotkeyItem != nil {
		a.hotkeyItem.SetChecked(cfg.HotkeyEnabled)
	}
	a.refreshInfoLines()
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

func (a *App) updateStatus(recording bool) {
	if a.statusItem != nil {
		if recording {
			a.statusItem.SetLabel("状态: 录音中…（点击取消）")
			a.statusItem.SetDisabled(false)
		} else {
			a.statusItem.SetLabel("状态: 空闲")
			a.statusItem.SetDisabled(true)
		}
	}
	if a.tray != nil {
		if recording {
			a.tray.SetTooltip("Linux Voice Input - 录音中")
		} else {
			a.tray.SetTooltip("Linux Voice Input - 空闲")
		}
	}
}

// Run blocks on the systray message loop until Quit is called.
func (a *App) Run() {
	if a.tray == nil {
		log.Println("System tray unavailable; nothing to run")
		return
	}
	if err := a.tray.Run(); err != nil {
		log.Printf("systray run error: %v", err)
	}
}

// Quit stops the hotkey listener and removes the tray, which unblocks Run.
func (a *App) Quit() {
	a.mu.Lock()
	handler := a.hotkeyHandler
	tray := a.tray
	a.mu.Unlock()

	if handler != nil {
		handler.Stop()
		handler.Close()
	}
	if tray != nil {
		tray.Remove()
	}
}
