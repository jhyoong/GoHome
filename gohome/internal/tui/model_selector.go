package tui

import (
	"sort"

	"github.com/jhyoong/GoHome/gohome/internal/config"
)

type ModelSelectorComponent struct {
	*SelectListComponent
}

func NewModelSelector(configs map[string]config.ModelConfig, current string) *ModelSelectorComponent {
	names := make([]string, 0, len(configs))
	for name := range configs {
		if name != current {
			names = append(names, name)
		}
	}
	sort.Strings(names)
	if _, ok := configs[current]; ok {
		names = append([]string{current}, names...)
	}

	items := make([]SelectItem, len(names))
	for i, name := range names {
		ep := configs[name]
		desc := ep.ModelName
		if name == current {
			desc += " (current)"
		}
		items[i] = SelectItem{
			Value:       name,
			Label:       name,
			Description: desc,
		}
	}

	return &ModelSelectorComponent{NewSelectList(items, nil)}
}

func (ms *ModelSelectorComponent) SetOnSelect(fn func(configName string)) {
	ms.onSelect = func(item SelectItem) { fn(item.Value) }
}

func (ms *ModelSelectorComponent) SetOnCancel(fn func()) {
	ms.onCancel = fn
}
