package main

import (
	"testing"
	"time"
)

func TestMapUUID(t *testing.T) {
	const valid = "7f3a1c2e-9b4d-4c8a-b1e2-0d5e6f7a8b9c"
	if got := mapUUID(valid); got != valid {
		t.Errorf("UUID válido deveria ser preservado, obteve %s", got)
	}

	a := mapUUID("id-qualquer")
	b := mapUUID("id-qualquer")
	c := mapUUID("outro-id")
	if a != b {
		t.Errorf("mapeamento deveria ser determinístico: %s != %s", a, b)
	}
	if a == c {
		t.Errorf("IDs diferentes não deveriam gerar o mesmo UUID")
	}
}

func TestMapUUIDOrNull(t *testing.T) {
	if got := mapUUIDOrNull("  "); got != nil {
		t.Errorf("string vazia deveria virar nil, obteve %v", got)
	}
	if got := mapUUIDOrNull("abc"); got == nil {
		t.Error("string não vazia deveria virar UUID")
	}
}

func TestBoolVal(t *testing.T) {
	cases := []struct {
		in   any
		want bool
	}{
		{true, true},
		{false, false},
		{int64(1), true},
		{int64(0), false},
		{"true", true},
		{"0", false},
		{[]byte("true"), true},
		{nil, false},
	}
	for _, c := range cases {
		if got := boolVal(c.in); got != c.want {
			t.Errorf("boolVal(%v) = %v, quer %v", c.in, got, c.want)
		}
	}
}

func TestTimeVal(t *testing.T) {
	want := time.Date(2026, 1, 15, 10, 22, 0, 0, time.UTC)

	cases := []any{
		"2026-01-15T10:22:00Z",
		"2026-01-15 10:22:00+00:00",
		[]byte("2026-01-15 10:22:00"),
		want,
	}
	for _, c := range cases {
		got := timeVal(c)
		if !got.Equal(want) {
			t.Errorf("timeVal(%v) = %v, quer %v", c, got, want)
		}
	}

	if got := timeVal("invalido"); !got.IsZero() {
		t.Errorf("entrada inválida deveria ser zero, obteve %v", got)
	}
}

func TestJSONHelpers(t *testing.T) {
	if _, ok := validJSON(`{"a":1}`); !ok {
		t.Error("JSON válido não reconhecido")
	}
	if _, ok := validJSON(`{"a":`); ok {
		t.Error("JSON inválido aceito")
	}

	if got := jsonOrEmptyArray(""); got != "[]" {
		t.Errorf("jsonOrEmptyArray(vazio) = %q, quer []", got)
	}
	if got := jsonOrEmptyArray(`[1,2]`); got != "[1,2]" {
		t.Errorf("jsonOrEmptyArray = %q", got)
	}
	if got := jsonOrNull("inválido"); got != nil {
		t.Errorf("jsonOrNull inválido deveria ser nil, obteve %v", got)
	}

	if got := jsonStringOrValue("texto"); got != `"texto"` {
		t.Errorf("jsonStringOrValue(texto) = %q", got)
	}
	if got := jsonStringOrValue(`{"a":1}`); got != `{"a":1}` {
		t.Errorf("jsonStringOrValue(json) = %q", got)
	}
}
