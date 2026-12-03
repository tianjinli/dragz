package httpapi

import "testing"

func TestParseStatusFilter(t *testing.T) {
	tests := []struct {
		name string
		raw  string
		want *int16
	}{
		{name: "disabled", raw: "0", want: int16Ptr(0)},
		{name: "enabled", raw: "1", want: int16Ptr(1)},
		{name: "disabled with whitespace", raw: " 0 ", want: int16Ptr(0)},
		{name: "empty", raw: "", want: nil},
		{name: "out of range", raw: "2", want: nil},
		{name: "negative", raw: "-1", want: nil},
		{name: "not a number", raw: "abc", want: nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := parseStatusFilter(tt.raw)
			if tt.want == nil {
				if got != nil {
					t.Fatalf("parseStatusFilter(%q) = %d, want nil", tt.raw, *got)
				}
				return
			}
			if got == nil || *got != *tt.want {
				t.Fatalf("parseStatusFilter(%q) = %v, want %d", tt.raw, got, *tt.want)
			}
		})
	}
}

func int16Ptr(v int16) *int16 { return &v }
