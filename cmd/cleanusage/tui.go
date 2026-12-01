package main

import (
	"fmt"
	"os"
	"strconv"
	"strings"

	"github.com/MarkDev82/clean_usage/internal/config"
	"github.com/MarkDev82/clean_usage/internal/tui"
)

func loadConfig() *config.Config {
	cfg, err := config.Load()
	if err != nil {
		fmt.Fprintf(os.Stderr, "cleanusage: ignoring unreadable settings (%v); using defaults\n", err)
	}
	return cfg
}

func runTUI() int {
	if err := tui.Run(version, loadConfig()); err != nil {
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
	fmt.Println(tui.Render(version, loadConfig(), w, h, settings, color))
	return 0
}
