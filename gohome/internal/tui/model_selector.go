package tui

import (
	"maps"
	"slices"

	"github.com/jhyoong/GoHome/gohome/internal/config"
)

func NewModelSelector(configs map[string]config.ModelConfig, current string, onSelect func(configName string)) *SelectListComponent {
	var items []SelectItem
	for _, name := range slices.Sorted(maps.Keys(configs)) {
		item := SelectItem{Value: name, Label: showLine(name), Description: showLine(configs[name].ModelName)}
		if name == current {
			item.Description += " (current)"
			items = slices.Insert(items, 0, item)
		} else {
			items = append(items, item)
		}
	}
	return NewSelectList(items, func(it SelectItem) { onSelect(it.Value) })
}
