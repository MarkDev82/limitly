package main

import (
	"fmt"
	"os"
	"strconv"
	"strings"

	"github.com/MarkDev82/clean_usage/internal/config"
	"github.com/MarkDev82/clean_usage/internal/tui"
)

// loadConfig reads the settings. The second result is a message for the user
// when something was wrong (the settings file was unreadable): defaults are used
// and the bad file is kept as config.json.bad.
func loadConfig() (*config.Config, string) {
	cfg, err := config.Load()
	if err != nil {
		return cfg, err.Error()
	}
	return cfg, ""
}

func runTUI() int {
	cfg, note := loadConfig()
	if err := tui.Run(version, cfg, note); err != nil {
		fmt.Fprintln(os.Stderr, "cleanusage:", err)
		return 1
	}
	return 0
}

// runRender prints one frame from cached data: cleanusage render 100x30 [settings] [--color]
func runRender(args []string) int {
	w, h := 100, 30
	settings, color, demo := false, false, false
	for _, a := range args {
		switch {
		case a == "settings":
			settings = true
		case a == "--color":
			color = true
		case a == "--demo":
			demo = true
		case strings.Contains(a, "x"):
			parts := strings.SplitN(a, "x", 2)
			if pw, err := strconv.Atoi(parts[0]); err == nil {
				w = pw
			}
			if ph, err := strconv.Atoi(parts[1]); err == nil {
				h = ph
			}
		}
	}
	if demo {
		fmt.Println(tui.RenderDemo(version, w, h, settings, color))
		return 0
	}
	cfg, note := loadConfig()
	if note != "" {
		fmt.Fprintln(os.Stderr, "cleanusage:", note)
	}
	fmt.Println(tui.Render(version, cfg, w, h, settings, color))
	return 0
}
