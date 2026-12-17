package core

import (
	"net/http"
	"testing"

	"clash2proxy/internal/model"
)

func TestParseRegionFromName(t *testing.T) {
	cases := map[string]string{
		"🇭🇰 香港 IEPL 01":     "HK",
		"US-LosAngeles-03":  "US",
		"日本 东京 BGP 02":      "JP",
		"新加坡 狮城 01":         "SG",
		"London UK-01":      "GB",
		"Unknown Node 999":  "OTHER",
	}
	for name, want := range cases {
		if got := ParseRegionFromName(name); got != want {
			t.Errorf("ParseRegionFromName(%q) = %q, want %q", name, got, want)
		}
	}
}

func TestParseSubscriptionUserinfo(t *testing.T) {
	meta := ParseSubscriptionUserinfo("upload=100; download=200; total=1000; expire=1800000000")
	if meta.UploadBytes != 100 || meta.DownloadBytes != 200 || meta.TotalBytes != 1000 || meta.ExpireAt == nil {
		t.Fatalf("unexpected meta: %+v", meta)
	}
}

func TestParseCFTrace(t *testing.T) {
	sample := "fl=114f12\nh=cp.cloudflare.com\nip=203.0.113.42\nts=1700000000.123\nloc=US\ncolo=LAX\n"
	ip, loc := ParseCFTrace(sample)
	if ip != "203.0.113.42" || loc != "US" {
		t.Fatalf("got ip=%q loc=%q", ip, loc)
	}
}

func TestParseNodesYAMLAndFilter(t *testing.T) {
	sampleYAML := []byte(`
proxies:
  - name: "剩余流量：888GB"
    type: socks5
    server: 1.2.3.4
    port: 1080
  - name: "🇭🇰 香港 IEPL 01"
    type: socks5
    server: 198.51.100.10
    port: 1080
  - name: "🇺🇸 美国 洛杉矶 02 [x5倍率]"
    type: http
    server: 198.51.100.11
    port: 8080
`)
	def := model.DefaultSystemSettings()
	nodes, err := ParseNodes(sampleYAML, "", def.DefaultExcludeRegex)
	if err != nil {
		t.Fatalf("ParseNodes: %v", err)
	}
	if len(nodes) != 2 {
		t.Fatalf("expected 2 nodes after filtering junk node, got %d: %+v", len(nodes), nodes)
	}
	if nodes[0].ParsedRegion != "HK" || nodes[1].ParsedRegion != "US" {
		t.Fatalf("unexpected regions: %+v", nodes)
	}

	// Exclude high-multiplier nodes
	nodes2, err := ParseNodes(sampleYAML, "", def.DefaultExcludeRegex+`|x5倍率`)
	if err != nil {
		t.Fatalf("ParseNodes 2: %v", err)
	}
	if len(nodes2) != 1 || nodes2[0].ParsedRegion != "HK" {
		t.Fatalf("expected only HK node, got %+v", nodes2)
	}
}

func TestDetectCloudflareShield(t *testing.T) {
	h := http.Header{}
	h.Set("Cf-Mitigated", "challenge")
	if blocked, _ := DetectCloudflareShield(403, h, ""); !blocked {
		t.Fatalf("expected cf-mitigated header to be detected")
	}

	h2 := http.Header{}
	h2.Set("Server", "cloudflare")
	if blocked, _ := DetectCloudflareShield(403, h2, "<html><title>Just a moment...</title></html>"); !blocked {
		t.Fatalf("expected Just a moment challenge to be detected")
	}

	if blocked, _ := DetectCloudflareShield(200, http.Header{}, "<html><title>Example</title></html>"); blocked {
		t.Fatalf("expected normal page not to be flagged")
	}
}
