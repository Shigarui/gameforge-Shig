package main

import (
	"os"
	"path/filepath"
	"slices"
	"strings"

	. "modernc.org/tk9.0"

	"romsmith/internal/diskspace"
)

// inputSize is the size of an item's input: the file, or with a CUE sheet
// the tracks it refers to.
func (it *convItem) inputSize() int64 {
	if it.size > 0 {
		return it.size
	}
	if st, err := os.Stat(it.path); err == nil {
		return st.Size()
	}
	return 0
}

// outputNeed is at most how much converting an item writes. A compressed
// file is seldom larger than its input; an extracted one is its full size;
// a disc in a ZIP, 7z or RAR is first unpacked next to the output.
func outputNeed(it *convItem, extract bool) int64 {
	if extract && it.unpacked > 0 {
		return it.unpacked
	}
	if it.kind == "archive" {
		return 2 * it.inputSize()
	}
	return it.inputSize()
}

// enoughSpace warns before a batch that may not fit on its drives: need
// maps the output folders to at most how much is written to each. It
// tells whether to go on: yes when there is room or the free space cannot
// be read, else as the user chooses.
func enoughSpace(need map[string]int64) bool {
	type volume struct {
		dir  string
		need int64
	}
	vols := map[string]*volume{}
	var order []string
	dirs := make([]string, 0, len(need))
	for dir := range need {
		dirs = append(dirs, dir)
	}
	slices.Sort(dirs)
	for _, dir := range dirs {
		id := diskspace.Volume(dir)
		if vols[id] == nil {
			vols[id] = &volume{dir: dir}
			order = append(order, id)
		}
		vols[id].need += need[dir]
	}
	var lines []string
	for _, id := range order {
		v := vols[id]
		if free, err := diskspace.Free(v.dir); err == nil && free < v.need {
			lines = append(lines, T("space.line", filepath.Clean(v.dir), humanSize(v.need), humanSize(free)))
		}
	}
	if len(lines) == 0 {
		return true
	}
	return MessageBox(Parent(App), Icon("warning"), Type("yesno"), Title(T("app.title")),
		Msg(T("space.low")), Detail(strings.Join(lines, "\n")+"\n\n"+T("space.low.detail"))) == "yes"
}
