package core

import "testing"

func TestGeoResolverHeuristicsAndOrigin(t *testing.T) {
	g := NewGeoResolver("", nil)
	g.disableNet = true
	defer g.Close()

	// Default fallback origin
	if orig := g.GetOrigin(); orig.Region != "CN" {
		t.Fatalf("expected default fallback CN, got %+v", orig)
	}

	// Manual override
	g.SetManualOrigin("jp")
	if orig := g.GetOrigin(); orig.Region != "JP" || orig.AutoDetected {
		t.Fatalf("expected manual origin JP, got %+v", orig)
	}

	// Clear manual override
	g.SetManualOrigin("")
	if orig := g.GetOrigin(); orig.Region != "CN" {
		t.Fatalf("expected fallback CN after clearing manual, got %+v", orig)
	}

	// Domain heuristics
	cases := map[string]string{
		"api.openai.com:443":     "US",
		"github.com":             "US",
		"www.yahoo.co.jp":        "JP",
		"news.bbc.co.uk:443":     "GB",
		"www.bilibili.com":       "CN",
		"example.de":             "DE",
		"127.0.0.1":              "OTHER",
		"unknown-domain.example": "OTHER",
	}
	for host, want := range cases {
		if got := g.LookupTarget(host); got != want {
			t.Errorf("LookupTarget(%q) = %q, want %q", host, got, want)
		}
	}
}
