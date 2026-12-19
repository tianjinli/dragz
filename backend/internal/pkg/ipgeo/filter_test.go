package ipgeo

import "testing"

func TestMatchKinds(t *testing.T) {
	labels := map[string]string{
		LabelPrivate:  "局域网",
		LabelLoopback: "本机回环",
	}
	if got := MatchKinds("", labels); got != nil {
		t.Fatalf("empty filter: got %#v, want nil", got)
	}
	got := MatchKinds("局域网", labels)
	if len(got) != 1 || got[0] != KindPrivate {
		t.Fatalf("局域网: got %#v", got)
	}
	got = MatchKinds("公网", labels)
	if len(got) != 1 || got[0] != KindPublic {
		t.Fatalf("公网: got %#v", got)
	}
	got = MatchKinds("no-such-place", labels)
	if got == nil || len(got) != 0 {
		t.Fatalf("unknown: got %#v, want empty non-nil", got)
	}
}
