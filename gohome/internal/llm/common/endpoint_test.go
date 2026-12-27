package common

import "testing"

func TestJSONHeader_CustomWins(t *testing.T) {
	h := JSONHeader(map[string]string{"Authorization": "Bearer key"},
		map[string]string{"authorization": "Token mine", "content-type": "application/x"})
	if got := h.Values("Authorization"); len(got) != 1 || got[0] != "Token mine" {
		t.Errorf("Authorization = %q", got)
	}
	if got := h.Values("Content-Type"); len(got) != 1 || got[0] != "application/x" {
		t.Errorf("Content-Type = %q", got)
	}
}
