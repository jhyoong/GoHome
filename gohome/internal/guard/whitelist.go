package guard

type WhitelistFile struct {
	Tools         []string `json:"tools"`
	Shell         []string `json:"shell"`
	WebFetchHosts []string `json:"webFetchHosts,omitempty"`
}
