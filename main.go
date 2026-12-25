// PC Pulse shows a Windows computer's performance graphs on a phone.
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"time"
)

func main() {
	demoMode := flag.Bool("demo", false, "invented readings instead of real ones")
	headless := flag.Bool("headless", false, "no tray icon")
	autostart := flag.Bool("autostart", false, "started with Windows: do not open the QR page")
	dump := flag.Bool("dump", false, "print two readings as JSON and exit")
	cfgPath := flag.String("config", "", "settings file")
	flag.Parse()

	collector := func() Collector {
		if *demoMode {
			return &demo{}
		}
		return newCollector()
	}
	if *dump {
		c := collector()
		first := c.Collect()
		time.Sleep(time.Second)
		e := json.NewEncoder(os.Stdout)
		e.SetIndent("", " ")
		e.Encode([]Snapshot{first, c.Collect()})
		return
	}

	path := *cfgPath
	if path == "" {
		var err error
		if path, err = configPath(); err != nil {
			fatal(err.Error())
		}
	}
	if !*headless && alreadyRunning() {
		if c, err := loadConfig(path); err == nil {
			openBrowser(pairURL(c.Port))
		}
		return
	}
	cfg, err := loadConfig(path)
	firstRun := err != nil || cfg.Key == "" || cfg.Port == 0
	if firstRun {
		cfg = Config{Port: defaultPort, Key: newKey()}
	}
	l, err := listen(&cfg, firstRun)
	if err != nil {
		fatal(fmt.Sprintf("Не удалось открыть порт %d: он занят другой программой.\n\n%v", cfg.Port, err))
	}
	if firstRun {
		if err := cfg.save(path); err != nil {
			fatal("Не удалось сохранить настройки: " + err.Error())
		}
	}
	h := newHub(cfg.Key, cfg.Port)
	go func() { h.run(collector()) }()
	go func() { fatal(serve(l, h).Error()) }()
	fmt.Println(pairURL(cfg.Port))
	if *headless {
		select {}
	}
	runTray(h, cfg, path, !*autostart)
}

func pairURL(port int) string { return fmt.Sprintf("http://127.0.0.1:%d/pair", port) }
