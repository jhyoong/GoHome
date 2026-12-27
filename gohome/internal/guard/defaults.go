package guard

var beforeCmd = `((` + keywordPattern() + "|" + assignmentArg + "|" + denylistWrapperPattern() + `) )*`

var cmdPos = `(^|[;&|(\n` + "`" + `{!]) ?` + beforeCmd + `(eval( --)? \$?["'] ?` + beforeCmd + `)?([^\s;&|]*/)?\\?`

var DefaultDenyPatterns = []string{
	"regex:" + cmdPos + `rm( [^\s;&|]+)*? (-[A-Za-z]*[rR][A-Za-z]*|--recursive)( [^\s;&|]+)*? ["']?(/["']?\*?|~(/\*?)?|\$HOME["']?(/["']?\*?)?|\$\{HOME\}["']?(/["']?\*?)?)["']?([\s;&|)\x60]|$)`,
	"regex:" + cmdPos + `mkfs(\.[A-Za-z0-9]+)?([\s;&|)\x60]|$)`,
	":(){ :|:& };:",
	`regex:>\s*/dev/sd[a-z]`,
}
