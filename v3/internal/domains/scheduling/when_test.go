package scheduling

import (
	"testing"
	"time"
)

func TestParseWhen(t *testing.T) {
	loc := time.UTC

	got, err := ParseWhen("31/12/2099 18:30", loc)
	if err != nil {
		t.Fatalf("ParseWhen: %v", err)
	}
	want := time.Date(2099, 12, 31, 18, 30, 0, 0, loc)
	if !got.Equal(want) {
		t.Errorf("got = %v, quer %v", got, want)
	}

	if _, err := ParseWhen("2099-12-31T18:30", loc); err != nil {
		t.Errorf("layout ISO deveria ser aceito: %v", err)
	}
	if _, err := ParseWhen("01/01/2000 10:00", loc); err == nil {
		t.Error("data no passado deveria ser rejeitada")
	}
	if _, err := ParseWhen("amanhã", loc); err == nil {
		t.Error("formato inválido deveria ser rejeitado")
	}
}
