package main

import "runtime"

func goosName() string   { return runtime.GOOS }
func goarchName() string { return runtime.GOARCH }
