package ui

import "testing"

// Enter CONFIRMS: exits without aborting, keeping the checked items.
func TestKeyEnterConfirms(t *testing.T) {
	s := &selectState{items: []SelectItem{{Label: "a"}, {Label: "b"}}, checked: make([]bool, 2)}
	s.checked[0] = true
	if !handleSelectKey(s, []byte{13}) {
		t.Fatal("enter should exit")
	}
	if s.aborted {
		t.Fatal("enter is NOT an abort")
	}
}

// q, Esc, Ctrl-C and Ctrl-D ABORT: nothing checked may run.
func TestKeysAbort(t *testing.T) {
	for name, key := range map[string][]byte{
		"q":      {'q'},
		"esc":    {27},
		"ctrl-c": {3},
		"ctrl-d": {4},
	} {
		s := &selectState{items: []SelectItem{{Label: "a"}}, checked: []bool{true}}
		if !handleSelectKey(s, key) {
			t.Fatalf("%s should exit", name)
		}
		if !s.aborted {
			t.Fatalf("%s should set aborted", name)
		}
	}
}

// Space toggles the check; a Disabled item does not toggle.
func TestKeySpaceToggles(t *testing.T) {
	s := &selectState{
		items:   []SelectItem{{Label: "ok"}, {Label: "no", Disabled: true, Hint: "running"}},
		checked: make([]bool, 2),
	}
	handleSelectKey(s, []byte{' '})
	if !s.checked[0] {
		t.Fatal("space should check item 0")
	}
	handleSelectKey(s, []byte{'j'})
	handleSelectKey(s, []byte{' '})
	if s.checked[1] {
		t.Fatal("a disabled item cannot be checked")
	}
}

// 'a' checks all visible items (respecting Disabled).
func TestKeyAMarksVisible(t *testing.T) {
	s := &selectState{
		items:   []SelectItem{{Label: "a"}, {Label: "b"}, {Label: "c", Disabled: true}},
		checked: make([]bool, 3),
	}
	handleSelectKey(s, []byte{'a'})
	if !s.checked[0] || !s.checked[1] || s.checked[2] {
		t.Fatalf("a: %v", s.checked)
	}
}

// Search filters by label and by detail (bundle id).
func TestSearchFilter(t *testing.T) {
	s := &selectState{
		items: []SelectItem{
			{Label: "Battle.net", Detail: "net.battle.app"},
			{Label: "Arc", Detail: "company.thebrowser.Browser"},
		},
		checked: make([]bool, 2),
		search:  true,
	}
	s.query = ""
	for _, ch := range "battle" {
		handleSelectKey(s, []byte{byte(ch)})
	}
	vis := s.visible()
	if len(vis) != 1 || s.items[vis[0]].Label != "Battle.net" {
		t.Fatalf("search for 'battle': vis=%v", vis)
	}
	s2 := &selectState{
		items:   []SelectItem{{Label: "Arc", Detail: "company.thebrowser.Browser"}},
		checked: make([]bool, 1),
		search:  true,
	}
	for _, ch := range "thebrowser" {
		handleSelectKey(s2, []byte{byte(ch)})
	}
	if len(s2.visible()) != 1 {
		t.Fatal("search should match the detail (bundle id)")
	}
}

// arrows/j/k move the cursor within the visible items.
func TestCursorMovement(t *testing.T) {
	s := &selectState{
		items:   []SelectItem{{Label: "a"}, {Label: "b"}, {Label: "c"}},
		checked: make([]bool, 3),
	}
	handleSelectKey(s, []byte{'j'})
	handleSelectKey(s, []byte{27, 91, 66}) // down
	if s.cursor != 2 {
		t.Fatalf("cursor = %d, want 2", s.cursor)
	}
	handleSelectKey(s, []byte{27, 91, 65}) // up
	handleSelectKey(s, []byte{'k'})
	if s.cursor != 0 {
		t.Fatalf("cursor = %d, want 0", s.cursor)
	}
	handleSelectKey(s, []byte{'k'}) // clamp at the top
	if s.cursor != 0 {
		t.Fatalf("cursor should clamp at 0")
	}
}
