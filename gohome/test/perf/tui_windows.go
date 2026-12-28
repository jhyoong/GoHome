package main

import (
	"context"
	"fmt"
)

func (b *bench) tui(context.Context) error {
	fmt.Println("tui      skipped: not supported on Windows")
	return nil
}
