package guard

const cmdPos = `(^|[;&|(\n` + "`" + `{!] ?)((then|do|else|elif) )?` +
	`(([A-Za-z_][A-Za-z0-9_]*=[^\s;&|]*|(sudo|env|time|nice|nohup|exec|command|xargs|doas)` +
	`( (-[^\s;&|]+( [^\s;&|-][^\s;&|]*)?|[A-Za-z_][A-Za-z0-9_]*=[^\s;&|]*))*) )*` +
	`([^\s;&|]*/)?\\?`

var DefaultDenyPatterns = []string{
	"regex:" + cmdPos + `rm( [^\s;&|]+)*? (-[A-Za-z]*[rR][A-Za-z]*|--recursive)( [^\s;&|]+)*? ["']?(/["']?\*?|~(/\*?)?|\$HOME["']?(/["']?\*?)?|\$\{HOME\}["']?(/["']?\*?)?)["']?([\s;&|)\x60]|$)`,
	"regex:" + cmdPos + `mkfs(\.[A-Za-z0-9]+)?([\s;&|)\x60]|$)`,
	":(){ :|:& };:",
	`regex:>\s*/dev/sd[a-z]`,
}
