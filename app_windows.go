package main

import (
	_ "embed"
	"os"

	"fyne.io/systray"
	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

//go:embed assets/icon.ico
var trayIcon []byte

const (
	runKey  = `Software\Microsoft\Windows\CurrentVersion\Run`
	runName = "PC Pulse"
)

func alreadyRunning() bool {
	n, _ := windows.UTF16PtrFromString(`Local\PCPulse-single-instance`)
	_, err := windows.CreateMutex(nil, false, n) // held until the process ends
	return err == windows.ERROR_ALREADY_EXISTS
}

func openBrowser(url string) {
	verb, _ := windows.UTF16PtrFromString("open")
	u, _ := windows.UTF16PtrFromString(url)
	windows.ShellExecute(0, verb, u, nil, nil, windows.SW_SHOWNORMAL)
}

func message(text string, flags uint32) int32 {
	t, _ := windows.UTF16PtrFromString(text)
	c, _ := windows.UTF16PtrFromString("PC Pulse")
	r, _ := windows.MessageBox(0, t, c, flags|windows.MB_SETFOREGROUND)
	return r
}

func fatal(msg string) {
	message(msg, windows.MB_ICONERROR)
	os.Exit(1)
}

func autostartOn() bool {
	k, err := registry.OpenKey(registry.CURRENT_USER, runKey, registry.QUERY_VALUE)
	if err != nil {
		return false
	}
	defer k.Close()
	_, _, err = k.GetStringValue(runName)
	return err == nil
}

func setAutostart(on bool) error {
	k, _, err := registry.CreateKey(registry.CURRENT_USER, runKey, registry.SET_VALUE)
	if err != nil {
		return err
	}
	defer k.Close()
	if !on {
		return k.DeleteValue(runName)
	}
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	return k.SetStringValue(runName, `"`+exe+`" -autostart`)
}

func runTray(h *Hub, cfg Config, cfgPath string, show bool) {
	systray.Run(func() {
		systray.SetIcon(trayIcon)
		systray.SetTooltip("PC Pulse")
		open := func() { openBrowser(pairURL(cfg.Port)) }
		systray.SetOnTapped(open)
		mShow := systray.AddMenuItem("Подключить телефон (QR-код)", "")
		mAuto := systray.AddMenuItemCheckbox("Запускать вместе с Windows", "", autostartOn())
		mKey := systray.AddMenuItem("Сменить ссылку…", "")
		systray.AddSeparator()
		mQuit := systray.AddMenuItem("Выход", "")
		if show {
			open()
		}
		go func() {
			for {
				select {
				case <-mShow.ClickedCh:
					open()
				case <-mAuto.ClickedCh:
					if err := setAutostart(!mAuto.Checked()); err != nil {
						message("Не удалось изменить автозапуск: "+err.Error(), windows.MB_ICONERROR)
					} else if mAuto.Checked() {
						mAuto.Uncheck()
					} else {
						mAuto.Check()
					}
				case <-mKey.ClickedCh:
					const idYes = 6
					if message("Старая ссылка перестанет работать на всех телефонах. Сменить?", windows.MB_YESNO|windows.MB_ICONQUESTION) != idYes {
						continue
					}
					next := cfg
					next.Key = newKey()
					if err := next.save(cfgPath); err != nil {
						message("Не удалось сохранить настройки: "+err.Error(), windows.MB_ICONERROR)
						continue
					}
					cfg = next
					h.setKey(cfg.Key)
					open()
				case <-mQuit.ClickedCh:
					systray.Quit()
					return
				}
			}
		}()
	}, nil)
}
