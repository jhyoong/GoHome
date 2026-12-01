package style

import "testing"

func TestDefaultTimeline_DistinctBands(t *testing.T) {
	tl := DefaultTimeline()
	bgs := map[string]any{
		"UserBand":      tl.UserBand.GetBackground(),
		"SelectionBand": tl.SelectionBand.GetBackground(),
		"DiffAdd":       tl.DiffAdd.GetBackground(),
		"DiffDel":       tl.DiffDel.GetBackground(),
	}
	seen := map[any]string{}
	for name, bg := range bgs {
		if bg == nil {
			t.Errorf("%s has no background", name)
			continue
		}
		if other, ok := seen[bg]; ok {
			t.Errorf("%s and %s share background %v", name, other, bg)
		}
		seen[bg] = name
	}
}
