package utils

import "testing"

func TestNormalizeButtonURL(t *testing.T) {
	cases := []struct {
		raw  string
		want string
		ok   bool
	}{
		// @username válido vira t.me; curto ou começando com número/_ não.
		{"@grupo", "https://t.me/grupo", true},
		{"@canal_oficial1", "https://t.me/canal_oficial1", true},
		{"  @grupo  ", "https://t.me/grupo", true},
		{"@abc", "", false},
		{"@abcd", "", false},
		{"@1abcde", "", false},
		{"@_abcde", "", false},
		{"@grupo oficial", "", false},
		{"@", "", false},
		// Links t.me / telegram.me.
		{"t.me/grupo", "https://t.me/grupo", true},
		{"https://t.me/grupo", "https://t.me/grupo", true},
		{"telegram.me/grupo", "https://t.me/grupo", true},
		{"https://telegram.me/grupo", "https://t.me/grupo", true},
		{"https://t.me/+AbCdEfGh", "https://t.me/+AbCdEfGh", true},
		{"https://t.me/joinchat/AAAA", "https://t.me/joinchat/AAAA", true},
		{"https://t.me/grupo/123", "https://t.me/grupo/123", true},
		{"https://t.me/abc", "", false},
		{"t.me/ab", "", false},
		{"https://t.me/", "", false},
		{"https://t.me", "", false},
		// URL comum http/https (e domínio pelado, como já era aceito).
		{"https://example.com/pagina?x=1", "https://example.com/pagina?x=1", true},
		{"http://example.com", "http://example.com", true},
		{"example.com/pagina", "https://example.com/pagina", true},
		{"tg://resolve?domain=grupo", "tg://resolve?domain=grupo", true},
		// Inválidos.
		{"", "", false},
		{"   ", "", false},
		{"não é url", "", false},
		{"javascript:alert(1)", "", false},
		{"ftp://example.com", "", false},
		{"https://", "", false},
	}
	for _, tc := range cases {
		got, ok := NormalizeButtonURL(tc.raw)
		if ok != tc.ok || got != tc.want {
			t.Errorf("NormalizeButtonURL(%q) = (%q, %v), quer (%q, %v)", tc.raw, got, ok, tc.want, tc.ok)
		}
		if IsValidButtonURL(tc.raw) != tc.ok {
			t.Errorf("IsValidButtonURL(%q) deveria ser %v", tc.raw, tc.ok)
		}
	}
}
