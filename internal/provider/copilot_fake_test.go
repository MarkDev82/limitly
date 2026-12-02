package provider

import (
	"bufio"
	"fmt"
	"os"
	"time"
)

// fakeCopilotTUI impersonates the Copilot TUI inside a pseudo-terminal. mode:
//
//	"trust"     folder-trust question, then the prompt, then /usage
//	"notrust"   straight to the prompt
//	"loggedout" never shows a prompt, asks for `copilot login`
func fakeCopilotTUI(mode string) {
	out := os.Stdout
	in := bufio.NewReader(os.Stdin)
	fmt.Fprint(out, "\x1b[2J\x1b[H")
	if mode == "trust" {
		fmt.Fprint(out, "Confirm folder trust\r\n 1. Yes\r\n 2. Yes, and remember\r\n 3. No\r\n")
		in.ReadString('\n') // Enter = option 1
	}
	if mode == "loggedout" {
		fmt.Fprint(out, "\x1b[2J\x1b[HYou are not signed in. Run copilot login first.\r\n")
		time.Sleep(time.Minute)
		return
	}
	fmt.Fprint(out, "\x1b[2J\x1b[H ← open sidebar · Interactive · / commands · ? help\r\n")
	line, _ := in.ReadString('\n')
	_ = line // "/usage"
	fmt.Fprint(out, "\x1b[2J\x1b[H"+
		" Local CLI activity · this device\r\n"+
		" Active account/provider usage\r\n"+
		" Plan       ■■■■■■■■■■■■■■■■■■■■ 12% used • resets in 29 days\r\n"+
		"            24 / 200 AIC\r\n")
	time.Sleep(time.Minute)
}
