package tui

import (
	"encoding/json"
	"fmt"
	"maps"
	"slices"

	"github.com/jhyoong/GoHome/gohome/internal/config"
)

type object = map[string]json.RawMessage

func modelIn(obj object, name string) json.RawMessage {
	v, _ := config.Lookup(obj, []string{"modelConfig", name})
	return v
}

type replay struct {
	was, now, disk object
	renamed        map[string]string
	onlyGlobal     func(name string) bool

	kept    map[string]bool
	dropped map[string]bool
	origins map[string]string
	notes   []string
}

func (r *replay) diskChange(name string) string {
	was, disk := modelIn(r.was, name), modelIn(r.disk, name)
	switch {
	case jsonEqual(was, disk):
		return ""
	case was == nil:
		return "added"
	case disk == nil:
		return "deleted"
	}
	return "changed"
}

func (r *replay) keepDisk(note string, names ...string) {
	for _, n := range names {
		r.kept[n] = true
	}
	r.notes = append(r.notes, note)
}

func (r *replay) dropRenames() {
	names := slices.Sorted(maps.Keys(r.renamed))
	for i := 0; i < len(names); i++ {
		to := names[i]
		from := r.renamed[to]
		if r.dropped[to] {
			continue
		}
		what, verb := "rename", "was"
		if !jsonEqual(modelIn(r.was, from), modelIn(r.now, to)) {
			what, verb = "rename and edits", "were"
		}
		source, target := r.diskChange(from), r.diskChange(to)
		switch {
		case source != "":
			r.keepDisk(fmt.Sprintf("Model %s was %s by another program. Your %s %s dropped.", from, source, what, verb), from, to)
		case target != "":
			r.keepDisk(fmt.Sprintf("Model %s was %s by another program. Your %s of %s %s dropped.", to, target, what, from, verb), from, to)
		case r.kept[from] || r.kept[to]:
			r.keepDisk(fmt.Sprintf("Your %s of %s %s dropped too.", what, from, verb), from, to)
		default:
			continue
		}
		r.dropped[to], r.origins[to] = true, from
		i = -1
	}
}

func (r *replay) dropEdits() {
	renamedAway := slices.Collect(maps.Values(r.renamed))
	names := modelNamesIn(r.was, r.now)
	slices.Sort(names)
	for _, n := range names {
		was, now, disk := modelIn(r.was, n), modelIn(r.now, n), modelIn(r.disk, n)
		_, isRename := r.renamed[n]
		change := r.diskChange(n)
		switch {
		case r.kept[n], isRename, slices.Contains(renamedAway, n), jsonEqual(was, now), jsonEqual(now, disk):
		case now == nil && change != "":
			r.keepDisk(fmt.Sprintf("Model %s was changed by another program. Your delete was dropped.", n), n)
		case change == "added":
			r.keepDisk(fmt.Sprintf("Model %s was added by another program. Yours was dropped.", n), n)
		case change == "deleted":
			r.keepDisk(fmt.Sprintf("Model %s was deleted by another program. Your edits to it were dropped.", n), n)
		case was == nil && r.onlyGlobal(n):
			r.keepDisk(fmt.Sprintf("Model %s is no longer in the global file. Your edits to it were dropped.", n), n)
		}
	}
}

func (r *replay) run() object {
	r.dropRenames()
	r.dropEdits()
	was, now := config.CloneObject(r.was), config.CloneObject(r.now)
	for n := range r.kept {
		config.DeleteValue(was, []string{"modelConfig", n})
		config.DeleteValue(now, []string{"modelConfig", n})
	}
	for _, p := range modelRefs {
		v, _ := config.Lookup(now, p)
		var name string
		if json.Unmarshal(v, &name) == nil && r.origins[name] != "" {
			config.SetValue(now, p, rawJSON(r.origins[name]))
		}
	}
	out := config.CloneObject(r.disk)
	replayFields(out, nil, was, now)
	return out
}

func replayFields(onto object, path []string, was, now object) {
	for _, k := range slices.Sorted(maps.Keys(mergedKeys(was, now))) {
		at := append(slices.Clone(path), k)
		v, set := now[k]
		if jsonEqual(was[k], v) {
			continue
		}
		var before, after object
		_ = json.Unmarshal(was[k], &before)
		_ = json.Unmarshal(v, &after)
		wholeModel := len(at) == 2 && at[0] == "modelConfig"
		on, _ := config.Lookup(onto, at)
		merge := before != nil || json.Unmarshal(on, new(object)) == nil
		switch {
		case set && after != nil && merge, !set && before != nil && !wholeModel:
			replayFields(onto, at, before, after)
		case !set:
			config.DeleteValue(onto, at)
		default:
			config.SetValue(onto, at, v)
		}
	}
}

func mergedKeys(a, b object) object {
	out := config.CloneObject(a)
	maps.Copy(out, b)
	return out
}
