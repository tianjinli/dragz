package member

import "testing"

func TestNormalizeMobile(t *testing.T) {
	cases := []struct {
		in   string
		want string
	}{
		{"13800001111", "13800001111"},
		{" 138 0000 1111 ", "13800001111"},
		{"+86 138-0000-1111", "13800001111"},
		{"+8613800001111", "13800001111"},
		{"008613800001111", "13800001111"},
		{"8613800001111", "13800001111"},
		{"(138) 0000.1111", "13800001111"},
		{"", ""},
		{"   ", ""},
		// Non-mainland numbers keep their country code and are not stripped.
		{"+14155550100", "+14155550100"},
		{"+86 12345", "+8612345"},
		// 86-prefixed value whose remainder is not a mainland mobile stays intact.
		{"861234567890", "861234567890"},
		{"86123456789012", "86123456789012"},
	}
	for _, tc := range cases {
		if got := normalizeMobile(tc.in); got != tc.want {
			t.Errorf("normalizeMobile(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestMemberKeyword(t *testing.T) {
	pattern, id := memberKeyword("  ")
	if pattern.Valid || id.Valid {
		t.Fatalf("empty keyword should yield null params, got %+v %+v", pattern, id)
	}

	pattern, id = memberKeyword("alice")
	if !pattern.Valid || pattern.String != "%alice%" || id.Valid {
		t.Fatalf("text keyword: got %+v %+v", pattern, id)
	}

	pattern, id = memberKeyword("2")
	if !pattern.Valid || pattern.String != "%2%" || !id.Valid || id.Int64 != 2 {
		t.Fatalf("numeric keyword: got %+v %+v", pattern, id)
	}

	// The UI renders member numbers zero-padded to 12 digits; searching that
	// displayed form must resolve to the raw primary key.
	pattern, id = memberKeyword("000000000002")
	if !id.Valid || id.Int64 != 2 {
		t.Fatalf("zero-padded member number: got %+v %+v", pattern, id)
	}

	pattern, id = memberKeyword("99999999999999999999999")
	if !pattern.Valid || id.Valid {
		t.Fatalf("overflowing digits should only produce a LIKE pattern: got %+v %+v", pattern, id)
	}
}
