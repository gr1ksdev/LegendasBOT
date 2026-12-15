package cache

import (
	"encoding/json"
	"testing"
)

func TestPostBuilderButtonRowsLegadoUmPorLinha(t *testing.T) {
	// Sessão antiga: JSON sem row.
	var state PostBuilderState
	raw := `{"buttons":[{"text":"A","url":"https://a"},{"text":"B","url":"https://b"}]}`
	if err := json.Unmarshal([]byte(raw), &state); err != nil {
		t.Fatal(err)
	}
	rows := state.ButtonRows()
	if len(rows) != 2 || rows[0][0].Text != "A" || rows[1][0].Text != "B" {
		t.Fatalf("sessão antiga deveria montar um por linha: %+v", rows)
	}
	// E serializa de volta sem row (byte-compatível no campo).
	out, _ := json.Marshal(state.Buttons[0])
	if string(out) != `{"text":"A","url":"https://a"}` {
		t.Fatalf("botão legado serializou diferente: %s", out)
	}
}

func TestPostBuilderButtonRowsRowZeroExplicito(t *testing.T) {
	zero := 0
	state := PostBuilderState{Buttons: []PostBuilderButton{
		{Text: "A", URL: "https://a", Row: &zero},
		{Text: "B", URL: "https://b", Row: &zero},
		{Text: "C", URL: "https://c"},
	}}
	rows := state.ButtonRows()
	if len(rows) != 2 || len(rows[0]) != 2 || len(rows[1]) != 1 || rows[1][0].Text != "C" {
		t.Fatalf("row=0 explícito é uma linha só; sem row vai depois: %+v", rows)
	}
}
