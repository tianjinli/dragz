package httpapi

import "testing"

func TestParseEnabledFilter(t *testing.T) {
	trueVal := true
	falseVal := false
	tests := []struct {
		name string
		raw  string
		want *bool
	}{
		{name: "disabled", raw: "false", want: &falseVal},
		{name: "enabled", raw: "true", want: &trueVal},
		{name: "disabled with whitespace", raw: " false ", want: &falseVal},
		{name: "empty", raw: "", want: nil},
		{name: "not a boolean", raw: "1", want: nil},
		{name: "not a boolean abc", raw: "abc", want: nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := parseEnabledFilter(tt.raw)
			if tt.want == nil {
				if got != nil {
					t.Fatalf("parseEnabledFilter(%q) = %v, want nil", tt.raw, *got)
				}
				return
			}
			if got == nil || *got != *tt.want {
				t.Fatalf("parseEnabledFilter(%q) = %v, want %v", tt.raw, got, *tt.want)
			}
		})
	}
}
