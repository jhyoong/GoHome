// Package tools holds the model's tools.
package tools

import (
	"maps"
	"slices"

	"github.com/jhyoong/GoHome/gohome/internal/llm/common"
)

type Registry struct {
	m map[string]Tool
}

func NewRegistry() *Registry {
	return &Registry{m: make(map[string]Tool)}
}

func (r *Registry) Register(t Tool) {
	r.m[t.Name()] = t
}

func (r *Registry) Get(name string) (Tool, bool) {
	t, ok := r.m[name]
	return t, ok
}

func (r *Registry) Schemas() []common.ToolDef {
	names := slices.Sorted(maps.Keys(r.m))
	defs := make([]common.ToolDef, 0, len(names))
	for _, n := range names {
		t := r.m[n]
		defs = append(defs, common.ToolDef{
			Name:        t.Name(),
			Description: t.Description(),
			InputSchema: t.InputSchema(),
		})
	}
	return defs
}

func (r *Registry) Without(name string) *Registry {
	r2 := NewRegistry()
	maps.Copy(r2.m, r.m)
	delete(r2.m, name)
	return r2
}
