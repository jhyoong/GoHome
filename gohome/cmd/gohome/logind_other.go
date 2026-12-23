//go:build !linux

package main

// logindNotice returns "": only Linux has logind.
func logindNotice() string { return "" }
