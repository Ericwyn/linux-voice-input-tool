package ui

import (
	"github.com/gogpu/systray"

	"linux-voice-input/assets"
	"linux-voice-input/version"
)

// setupTray keeps the resident tray independent of the settings window.
func (a *App) setupTray() {
	tray := systray.New()
	menu := systray.NewMenu()

	// Status item: disabled (informational) when idle; while recording it is
	// enabled and clicking it cancels the recording, which is the GNOME-friendly
	// fallback for when the notification action button is unavailable.
	a.statusItem = menu.Add("状态: 空闲", func() {
		a.controller.Cancel()
	})
	a.statusItem.SetDisabled(true)

	menu.AddSeparator()

	a.hotkeyItem = menu.AddCheckbox("启用热键监听", a.HotkeyEnabled(), func() {
		a.toggleHotkey()
	})

	menu.AddSeparator()

	a.modeItem = menu.Add("", nil)
	a.modeItem.SetDisabled(true)
	a.refreshInfoLines()

	menu.AddSeparator()

	menu.Add("设置", a.openSettings)
	menu.Add("打开配置目录", func() { a.openConfigDir() })
	menu.Add("重载配置", func() { a.reloadConfig() })

	menu.AddSeparator()

	// Version line: a disabled, non-clickable informational item so users can
	// see the running version without opening a terminal.
	versionItem := menu.Add("v"+version.Version, nil)
	versionItem.SetDisabled(true)

	menu.Add("退出", func() { a.Quit() })

	// GNOME AppIndicator handles the click count itself: a single click opens
	// its menu, a double click sends Activate (OnClick in gogpu/systray).
	// Some hosts use SecondaryActivate (OnDoubleClick) instead.
	tray.SetIcon(assets.TrayIconPNG).
		SetTooltip("Linux Voice Input - 空闲").
		OnClick(a.openSettings).
		OnDoubleClick(a.openSettings).
		SetMenu(menu).
		Show()

	a.tray = tray
}
