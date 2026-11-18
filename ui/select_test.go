package ui

import "testing"

// Enter CONFIRMA: sai sem abortar, mantendo as marcações.
func TestKeyEnterConfirms(t *testing.T) {
	s := &selectState{items: []SelectItem{{Label: "a"}, {Label: "b"}}, checked: make([]bool, 2)}
	s.checked[0] = true
	if !handleSelectKey(s, []byte{13}) {
		t.Fatal("enter deveria encerrar")
	}
	if s.aborted {
		t.Fatal("enter NÃO é aborto")
	}
}

// q, Esc, Ctrl-C e Ctrl-D ABORTAM: nada marcado pode executar.
func TestKeysAbort(t *testing.T) {
	for name, key := range map[string][]byte{
		"q":      {'q'},
		"esc":    {27},
		"ctrl-c": {3},
		"ctrl-d": {4},
	} {
		s := &selectState{items: []SelectItem{{Label: "a"}}, checked: []bool{true}}
		if !handleSelectKey(s, key) {
			t.Fatalf("%s deveria encerrar", name)
		}
		if !s.aborted {
			t.Fatalf("%s deveria marcar aborted", name)
		}
	}
}

// Espaço alterna marcação; item Disabled não marca.
func TestKeySpaceToggles(t *testing.T) {
	s := &selectState{
		items:   []SelectItem{{Label: "ok"}, {Label: "no", Disabled: true, Hint: "rodando"}},
		checked: make([]bool, 2),
	}
	handleSelectKey(s, []byte{' '})
	if !s.checked[0] {
		t.Fatal("espaço deveria marcar o item 0")
	}
	handleSelectKey(s, []byte{'j'})
	handleSelectKey(s, []byte{' '})
	if s.checked[1] {
		t.Fatal("item disabled não pode ser marcado")
	}
}

// 'a' marca todas as visíveis (respeitando Disabled).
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

// Busca filtra por label e por detail (bundle id).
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
		t.Fatalf("busca por 'battle': vis=%v", vis)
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
		t.Fatal("busca deveria casar o detail (bundle id)")
	}
}

// setas/j/k movem o cursor dentro dos visíveis.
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
	handleSelectKey(s, []byte{'k'}) // clamp no topo
	if s.cursor != 0 {
		t.Fatalf("cursor deveria clampar em 0")
	}
}
