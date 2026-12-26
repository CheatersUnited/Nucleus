package server

import "testing"

func TestVisitorAddress(t *testing.T) {
	tests := map[string]struct{ sender, forwarded, expected string }{
		"through Cloudflare":            {"172.68.10.4", "203.0.113.7", "203.0.113.7"},
		"through Cloudflare with IPv6":  {"2606:4700::12", "2001:db8::7", "2001:db8::7"},
		"mapped Cloudflare address":     {"::ffff:172.68.10.4", "203.0.113.7", "203.0.113.7"},
		"through a Cloudflare tunnel":   {"172.18.0.5", "203.0.113.7", "203.0.113.7"},
		"forged by a direct visitor":    {"198.51.100.9", "203.0.113.7", "198.51.100.9"},
		"without a forwarded address":   {"172.68.10.4", "", "172.68.10.4"},
		"with an invalid address":       {"172.68.10.4", "nobody", "172.68.10.4"},
		"with an unknown sender format": {"unknown", "203.0.113.7", "unknown"},
	}

	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			if actual := visitorAddress(test.sender, test.forwarded); actual != test.expected {
				t.Errorf("got %q, expected %q", actual, test.expected)
			}
		})
	}
}
