package types

import (
	"encoding/json"
	"testing"
)

func TestExtraButtonRequestAliasesERow(t *testing.T) {
	var req PublishPostRequest
	raw := `{"text":"Oi","extraButtons":[
		{"text":"A","url":"@grupo","style":"primary","row":0},
		{"nameButton":"B","buttonUrl":"https://example.com"}
	]}`
	if err := json.Unmarshal([]byte(raw), &req); err != nil {
		t.Fatal(err)
	}
	if req.ExtraButtons[0].NameButton != "A" || req.ExtraButtons[0].ButtonURL != "@grupo" ||
		req.ExtraButtons[0].Row == nil || *req.ExtraButtons[0].Row != 0 {
		t.Fatalf("alias text/url/row não lido: %+v", req.ExtraButtons[0])
	}
	if req.ExtraButtons[1].Row != nil {
		t.Fatalf("row ausente deveria ser nil: %+v", req.ExtraButtons[1])
	}
	out, err := json.Marshal(req.ExtraButtons[0])
	if err != nil {
		t.Fatal(err)
	}
	var roundTrip map[string]any
	if err := json.Unmarshal(out, &roundTrip); err != nil {
		t.Fatal(err)
	}
	if roundTrip["nameButton"] != "A" || roundTrip["text"] != "A" ||
		roundTrip["buttonUrl"] != "@grupo" || roundTrip["url"] != "@grupo" ||
		roundTrip["row"] != float64(0) {
		t.Fatalf("snapshot deveria ser legível dos dois jeitos: %s", out)
	}
}

func TestParseDashboardPostSnapshot(t *testing.T) {
	snap, ok := ParseDashboardPostSnapshot(
		`{"kind":"dashboard_post","version":1,"text":"Oi","mediaFileId":"fid","mediaType":"photo"}`)
	if !ok || snap.Text != "Oi" || snap.MediaFileID != "fid" || snap.MediaType != "photo" {
		t.Fatalf("snapshot não lido: %+v ok=%v", snap, ok)
	}
	if _, ok := ParseDashboardPostSnapshot(`{"title":"t","body":"b"}`); ok {
		t.Fatal("PostBuilder antigo não é snapshot da dashboard")
	}
	if _, ok := ParseDashboardPostSnapshot(`não-json`); ok {
		t.Fatal("JSON inválido não é snapshot")
	}
}
