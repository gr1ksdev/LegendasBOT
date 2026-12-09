package channelpost

import "testing"

func TestProcessEntitiesOnly(t *testing.T) {
	cases := []struct {
		name     string
		text     string
		entities []Entity
		want     string
	}{
		{
			name:     "negrito",
			text:     "abc def",
			entities: []Entity{{Type: "bold", Offset: 0, Length: 3}},
			want:     "<b>abc</b> def",
		},
		{
			name:     "negrito e itálico aninhados",
			text:     "abc",
			entities: []Entity{{Type: "bold", Offset: 0, Length: 3}, {Type: "italic", Offset: 0, Length: 3}},
			want:     "<i><b>abc</b></i>",
		},
		{
			name:     "link manual",
			text:     "abc",
			entities: []Entity{{Type: "text_link", Offset: 0, Length: 3, URL: "https://x.com"}},
			want:     `<a href="https://x.com">abc</a>`,
		},
		{
			name:     "código",
			text:     "abc",
			entities: []Entity{{Type: "code", Offset: 0, Length: 3}},
			want:     "<code>abc</code>",
		},
		{
			name:     "emoji customizado",
			text:     "abc",
			entities: []Entity{{Type: "custom_emoji", Offset: 0, Length: 3, CustomEmojiID: "123"}},
			want:     `<tg-emoji emoji-id="123">abc</tg-emoji>`,
		},
		{
			name:     "url automática",
			text:     "https://x.com",
			entities: []Entity{{Type: "url", Offset: 0, Length: 13}},
			want:     `<a href="https://x.com">https://x.com</a>`,
		},
		{
			name: "escape sem entities",
			text: "a<b & c",
			want: "a&lt;b &amp; c",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := ProcessEntitiesOnly(tc.text, tc.entities); got != tc.want {
				t.Errorf("got %q, want %q", got, tc.want)
			}
		})
	}
}

func TestDetectParseMode(t *testing.T) {
	cases := map[string]string{
		"*oi*":                 "<b>oi</b>",
		"_oi_":                 "<i>oi</i>",
		"`oi`":                 "<code>oi</code>",
		"[txt](https://x.com)": `<a href="https://x.com">txt</a>`,
		"a < b":                "a &lt; b",
		"sem markdown":         "sem markdown",
	}
	for in, want := range cases {
		if got := DetectParseMode(in); got != want {
			t.Errorf("DetectParseMode(%q) = %q, quer %q", in, got, want)
		}
	}
}
