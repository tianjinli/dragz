package httpapi

import "testing"

func TestSameIDSet(t *testing.T) {
	tests := []struct {
		name  string
		left  []uint64
		right []uint64
		want  bool
	}{
		{name: "identical", left: []uint64{3, 5}, right: []uint64{3, 5}, want: true},
		{name: "order ignored", left: []uint64{5, 3}, right: []uint64{3, 5}, want: true},
		{name: "duplicates ignored", left: []uint64{3, 3, 5}, right: []uint64{3, 5}, want: true},
		{name: "nil vs empty", left: nil, right: []uint64{}, want: true},
		{name: "added role", left: []uint64{3, 5}, right: []uint64{3}, want: false},
		{name: "different role", left: []uint64{3}, right: []uint64{7}, want: false},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := sameIDSet(test.left, test.right); got != test.want {
				t.Fatalf("sameIDSet(%v, %v) = %v, want %v", test.left, test.right, got, test.want)
			}
		})
	}
}
