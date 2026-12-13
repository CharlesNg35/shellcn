package config

import "testing"

func TestPublicURLMustNotBeServedByTheProxyOrigin(t *testing.T) {
	cases := []struct {
		public, origin, serverAddr, proxyAddr string
		ok                                    bool
	}{
		{"https://shellcn.example.com", "https://*.proxy.example.com", ":8081", "", true},
		{"https://proxy.example.com", "https://*.proxy.example.com", ":8081", "", true},
		{"https://c1a2b3.proxy.example.com", "https://*.proxy.example.com", ":8081", "", false},
		{"https://C1A2B3.Proxy.Example.com:443", "https://*.proxy.example.com", ":8081", "", false},
		{"https://c1.proxy.example.com:8443", "https://*.proxy.example.com", ":8081", "", true},
		{"https://proxy.example.com", "https://proxy.example.com", ":8081", "", false},
		{"http://proxy.example.com", "https://proxy.example.com", ":8081", "", true},
		{"https://shellcn.example.com", "https://proxy.example.com", ":8081", "", true},
		{"http://10.0.0.5:8082", "", ":8081", "", false},
		{"http://10.0.0.5:9000", "", ":8081", ":9000", false},
		{"http://10.0.0.5:8081", "", ":8081", "", true},
		{"https://shellcn.example.com", "", ":8081", "", true},
		{"", "https://*.proxy.example.com", ":8081", "", true},
	}
	for _, tc := range cases {
		c := Config{
			Server: ServerConfig{Addr: tc.serverAddr, PublicURL: tc.public},
			Proxy:  ProxyConfig{Origin: tc.origin, Addr: tc.proxyAddr},
		}
		if err := c.checkPublicURLApart(); (err == nil) != tc.ok {
			t.Errorf("public %q, proxy origin %q, proxy addr %q: err = %v, want ok=%v", tc.public, tc.origin, tc.proxyAddr, err, tc.ok)
		}
	}
}
