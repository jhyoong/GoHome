package tools

import "strings"

func SudoRejected(output string) bool {
	return strings.Contains(output, SudoPreauthFailedMarker)
}
