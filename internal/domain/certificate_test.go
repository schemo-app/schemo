package domain

import "testing"

func TestCertificateForPicksTheClosestHost(t *testing.T) {
	entry := func(host string) ClientCertificate {
		return ClientCertificate{ID: host, Host: host, File: "client.pem", Enabled: true}
	}
	off := entry("off.test")
	off.Enabled = false
	entries := []ClientCertificate{
		entry("*.example.com"), entry("*.eu.example.com"), entry("api.example.com"), entry("API.example.com:8443"),
		entry("*.пример.test"), entry("[::1]:9000"), entry("10.0.0.1"), off,
	}
	for _, tc := range []struct{ host, port, want string }{
		{"api.example.com", "", "api.example.com"},
		{"API.Example.com.", "443", "api.example.com"},
		{"api.example.com", "8443", "API.example.com:8443"},
		{"other.example.com", "", "*.example.com"},
		{"a.eu.example.com", "", "*.eu.example.com"},
		{"example.com", "", ""},
		{"notexample.com", "", ""},
		{"api.example.com.evil.test", "", ""},
		{"xn--80a.xn--e1afmkfd.test", "", "*.пример.test"},
		{"::1", "9000", "[::1]:9000"},
		{"::1", "", ""},
		{"10.0.0.1", "", "10.0.0.1"},
		{"off.test", "", ""},
	} {
		if got, _ := CertificateFor(entries, tc.host, tc.port); got.ID != tc.want {
			t.Errorf("CertificateFor(%s, %s) = %q, want %q", tc.host, tc.port, got.ID, tc.want)
		}
	}
}

func TestACertificateHostIsAHostAndAPort(t *testing.T) {
	for host, valid := range map[string]bool{
		"api.example.com": true, "*.example.com:8443": true, "localhost": true, "[::1]:443": true, "::1": true,
		"": false, "*": false, "*.": false, "a.*.com": false, "https://api.example.com": false,
		"api.example.com/path": false, "api.example.com:0": false, "api.example.com:https": false,
	} {
		entry := ClientCertificate{Host: host, File: "client.pem"}
		if err := entry.Valid(); (err == nil) != valid {
			t.Errorf("Valid(%q) = %v", host, err)
		}
	}
}
