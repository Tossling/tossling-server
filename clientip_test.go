package main

import (
	"net/http/httptest"
	"testing"
)

func TestClientIPTrustsOnlyListedProxies(t *testing.T) {
	proxies, err := parsePrefixes("192.168.1.3, 10.0.0.0/8")
	if err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		name    string
		opts    options
		remote  string
		forward string
		want    string
	}{
		{"no proxy mode ignores the header", options{}, "192.168.1.50:4000", "6.6.6.6", "192.168.1.50"},
		{"trusted proxy gives the address it added", options{behindProxy: true, trustedProxies: proxies}, "192.168.1.3:4000", "6.6.6.6, 203.0.113.7", "203.0.113.7"},
		{"network in the list is trusted", options{behindProxy: true, trustedProxies: proxies}, "10.1.2.3:4000", "203.0.113.7", "203.0.113.7"},
		{"direct client cannot pick its address", options{behindProxy: true, trustedProxies: proxies}, "192.168.1.50:4000", "6.6.6.6", "192.168.1.50"},
		{"mapped IPv4 of the proxy is trusted", options{behindProxy: true, trustedProxies: proxies}, "[::ffff:192.168.1.3]:4000", "203.0.113.7", "203.0.113.7"},
		{"without a list every proxy is trusted", options{behindProxy: true}, "192.168.1.50:4000", "6.6.6.6", "6.6.6.6"},
		{"bad header falls back to the connection", options{behindProxy: true, trustedProxies: proxies}, "192.168.1.3:4000", "junk", "192.168.1.3"},
	}
	for _, c := range cases {
		r := httptest.NewRequest("GET", "/", nil)
		r.RemoteAddr = c.remote
		r.Header.Set("X-Forwarded-For", c.forward)
		if got := clientIP(r, c.opts); got != c.want {
			t.Errorf("%s: clientIP = %s, want %s", c.name, got, c.want)
		}
	}
}

func TestParsePrefixesRejectsJunk(t *testing.T) {
	if _, err := parsePrefixes("192.168.1.3, nope"); err == nil {
		t.Fatal("want an error for a bad address")
	}
	if p, err := parsePrefixes(""); err != nil || len(p) != 0 {
		t.Fatalf("empty list: %v %v", p, err)
	}
}
