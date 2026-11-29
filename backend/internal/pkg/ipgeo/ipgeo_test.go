package ipgeo

import "testing"

func TestLookup(t *testing.T) {
	cases := []struct {
		ip   string
		want string
	}{
		{"", ""},
		{"not-an-ip", ""},
		{"127.0.0.1", LabelLoopback},
		{"::1", LabelLoopback},
		{"0.0.0.0", LabelUnspecified},
		{"10.0.0.8", LabelPrivate},
		{"192.168.1.1", LabelPrivate},
		{"172.16.5.5", LabelPrivate},
		{"169.254.1.1", LabelLinkLocal},
		{"8.8.8.8", ""},
		{"2001:4860:4860::8888", ""},
	}
	for _, tc := range cases {
		if got := Lookup(tc.ip); got != tc.want {
			t.Fatalf("Lookup(%q) = %q, want %q", tc.ip, got, tc.want)
		}
	}
}
