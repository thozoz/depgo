package conf

import "testing"

func TestIsTrustedProxy(t *testing.T) {
	old := Conf
	t.Cleanup(func() { Conf = old })
	Conf = DefaultConfig()

	// Default configuration trusts nobody, so forwarding headers can never
	// change the perceived client.
	if IsTrustedProxy("127.0.0.1:1234") {
		t.Fatal("default config must not trust any proxy")
	}

	Conf.Scheme.TrustedProxies = []string{"127.0.0.1", "10.0.0.0/8", "::1"}
	for _, trusted := range []string{"127.0.0.1:1234", "10.2.3.4:80", "[::1]:443"} {
		if !IsTrustedProxy(trusted) {
			t.Errorf("expected %q to be trusted", trusted)
		}
	}
	for _, untrusted := range []string{"203.0.113.5:1234", "192.168.1.10:80", "", "not-an-ip"} {
		if IsTrustedProxy(untrusted) {
			t.Errorf("expected %q not to be trusted", untrusted)
		}
	}
}
