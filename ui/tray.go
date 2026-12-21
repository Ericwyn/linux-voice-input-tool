package ui

import (
	"log"
	"os"

	"github.com/egoist/mygo"

	"linux-voice-input/assets"
	"linux-voice-input/version"
)

// Run owns the daemon's main thread. No window is created in this process.
func (a *App) Run() error {
	// The desktop panel renders our icon. Avoid loading graphics drivers just
	// to serve D-Bus, but respect explicit MyGo/GTK renderer preferences.
	if _, set := os.LookupEnv("MYGO_GPU"); !set {
		_ = os.Setenv("MYGO_GPU", "0")
	}
	mygo.App.SetName(version.Name)
	mygo.App.WhenReady(a.setupTray)
	return mygo.App.Run()
}

func (a *App) setupTray() {
	status := &mygo.MenuItem{
		Label: "状态: 空闲", Disabled: true,
		Click: func(*mygo.MenuItem, *mygo.Window) { go a.controller.Cancel() },
	}
	tray, err := mygo.NewTray(mygo.TrayOptions{
		ID:      "main",
		Icon:    assets.TrayIconPNG,
		ToolTip: version.Name + " - 空闲",
		Menu:    a.trayMenu(status),
	})
	if err != nil {
		log.Printf("MyGo tray unavailable; keeping hotkeys and control socket active: %v", err)
		return
	}

	// Linux panels decide how to activate a StatusNotifierItem. GNOME's
	// AppIndicator opens the menu on a single click and activates on double click.
	tray.OnClick(a.openSettings)
	update := func() {
		recording := a.controller.IsRecording()
		if recording {
			status.SetLabel("状态: 录音中…（点击取消）")
			tray.SetToolTip(version.Name + " - 录音中")
		} else {
			status.SetLabel("状态: 空闲")
			tray.SetToolTip(version.Name + " - 空闲")
		}
		status.SetEnabled(recording)
	}
	// Notifications arrive from worker goroutines. Read the current state on
	// the UI thread so a late start notification cannot undo a cancellation.
	a.controller.SetOnStateChange(func(bool) { mygo.RunOnMain(update) })
	// The hotkey and control socket can start a recording before GTK is ready.
	update()
	mygo.App.OnWillQuit(func(*mygo.QuitEvent) {
		a.controller.SetOnStateChange(nil)
		tray.Destroy()
	})
}

func (a *App) trayMenu(status *mygo.MenuItem) *mygo.Menu {
	// Publish the live handles together with their initial state: a settings
	// reload can arrive on the control socket while the tray is starting.
	a.mu.Lock()
	defer a.mu.Unlock()
	a.hotkeyItem = &mygo.MenuItem{
		Label: "启用热键监听", Type: mygo.MenuItemCheckbox, Checked: a.cfg.HotkeyEnabled,
		Click: func(item *mygo.MenuItem, _ *mygo.Window) { go a.setHotkeyEnabled(item.IsChecked()) },
	}
	a.modeItem = &mygo.MenuItem{Label: "识别模式: " + a.cfg.ModeLabel(), Disabled: true}
	return mygo.NewMenu([]*mygo.MenuItem{
		status,
		mygo.Separator(),
		a.hotkeyItem,
		mygo.Separator(),
		a.modeItem,
		mygo.Separator(),
		{Label: "设置", Click: func(*mygo.MenuItem, *mygo.Window) { a.openSettings() }},
		{Label: "打开配置目录", Click: func(*mygo.MenuItem, *mygo.Window) { go a.openConfigDir() }},
		{Label: "重载配置", Click: func(*mygo.MenuItem, *mygo.Window) { a.reloadConfig() }},
		mygo.Separator(),
		{Label: "v" + version.Version, Disabled: true},
		{Label: "退出", Role: mygo.RoleQuit},
	})
}
