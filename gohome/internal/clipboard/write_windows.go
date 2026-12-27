package clipboard

import (
	"context"

	"github.com/atotto/clipboard"
)

func Write(_ context.Context, text string) error { return clipboard.WriteAll(text) }
