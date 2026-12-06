package guard

// WhitelistFile is the on-disk representation of a whitelist JSON file.
// Tools lists exact tool names that are always allowed.
// Shell lists shell command regex patterns (anchored automatically at load time).
// WebFetchHosts lists hosts web_fetch may fetch from (see NormalizeHost).
type WhitelistFile struct {
	Tools         []string `json:"tools"`
	Shell         []string `json:"shell"`
	WebFetchHosts []string `json:"webFetchHosts,omitempty"`
}
