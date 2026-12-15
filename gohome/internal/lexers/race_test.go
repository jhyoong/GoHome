//go:build race

package lexers_test

// The race detector makes regexp2 about 30 times slower (over a minute for
// this package), and these tests run on one goroutine, so the tokenising
// tests skip under -race. CI runs them on Windows, without -race.
func init() { raceEnabled = true }
