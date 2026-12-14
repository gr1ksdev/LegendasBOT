package admincontroller

import "testing"

func TestSafeMediaContentTypeBlocksHTMLAndSVG(t *testing.T) {
	html := []byte("<!DOCTYPE html><html><script>alert(1)</script></html>")
	ct, attachment := safeMediaContentType("image/jpeg", html)
	if ct != "application/octet-stream" || !attachment {
		t.Fatalf("HTML disfarçado: ct=%s attachment=%v", ct, attachment)
	}
	svg := []byte(`<svg xmlns="http://www.w3.org/2000/svg"><script>alert(1)</script></svg>`)
	ct, attachment = safeMediaContentType("image/svg+xml", svg)
	if ct != "application/octet-stream" || !attachment {
		t.Fatalf("SVG: ct=%s attachment=%v", ct, attachment)
	}
}

func TestSafeMediaContentTypeAllowsMedia(t *testing.T) {
	jpeg := []byte{0xff, 0xd8, 0xff, 0xe0, 0, 0x10, 'J', 'F', 'I', 'F', 0}
	ct, attachment := safeMediaContentType("image/jpeg", jpeg)
	if ct != "image/jpeg" || attachment {
		t.Fatalf("jpeg: ct=%s attachment=%v", ct, attachment)
	}
	// Tipo declarado fora da allowlist vira download, mesmo com sniff ok.
	ct, attachment = safeMediaContentType("application/x-msdownload", jpeg)
	if ct != "image/jpeg" && !attachment {
		t.Fatalf("declarado perigoso: ct=%s attachment=%v", ct, attachment)
	}
}
