package captcha

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestValidKindAndNormalize(t *testing.T) {
	for _, kind := range []string{"slide", "click", "rotate"} {
		if !ValidKind(kind) {
			t.Fatalf("ValidKind(%q) = false", kind)
		}
		if NormalizeKind(kind) != Kind(kind) {
			t.Fatalf("NormalizeKind(%q) changed the value", kind)
		}
	}
	for _, kind := range []string{"", "image", "math", "SLIDE"} {
		if ValidKind(kind) {
			t.Fatalf("ValidKind(%q) = true", kind)
		}
		if NormalizeKind(kind) != KindSlide {
			t.Fatalf("NormalizeKind(%q) must fall back to slide", kind)
		}
	}
}

func TestIssueSlide(t *testing.T) {
	challenge, err := Issue("slide")
	if err != nil {
		t.Fatalf("issue slide: %v", err)
	}
	if challenge.Kind != KindSlide || challenge.PieceSize <= 0 {
		t.Fatalf("unexpected slide challenge: %+v", challenge)
	}
	if !strings.HasPrefix(challenge.ImageBase64, "data:image/jpeg;base64,") {
		t.Fatalf("slide master image prefix = %q", prefixOf(challenge.ImageBase64))
	}
	if !strings.HasPrefix(challenge.PieceBase64, "data:image/png;base64,") {
		t.Fatalf("slide tile prefix = %q", prefixOf(challenge.PieceBase64))
	}

	var answer slideAnswer
	if err := json.Unmarshal(challenge.Answer, &answer); err != nil {
		t.Fatalf("decode slide answer: %v", err)
	}
	ok, _ := json.Marshal(slideInput{X: answer.X, Y: answer.Y})
	if !Verify(challenge.Answer, string(ok)) {
		t.Fatal("exact slide offset must verify")
	}
	bad, _ := json.Marshal(slideInput{X: answer.X + 50, Y: answer.Y})
	if Verify(challenge.Answer, string(bad)) {
		t.Fatal("offset outside tolerance must not verify")
	}
}

func TestIssueClick(t *testing.T) {
	challenge, err := Issue("click")
	if err != nil {
		t.Fatalf("issue click: %v", err)
	}
	if challenge.Kind != KindClick || challenge.ChallengeLen != clickCharCount {
		t.Fatalf("unexpected click challenge: %+v", challenge)
	}
	if !strings.HasPrefix(challenge.PieceBase64, "data:image/png;base64,") {
		t.Fatalf("click thumb prefix = %q", prefixOf(challenge.PieceBase64))
	}

	var answer clickAnswer
	if err := json.Unmarshal(challenge.Answer, &answer); err != nil {
		t.Fatalf("decode click answer: %v", err)
	}
	if len(answer.Dots) != clickCharCount {
		t.Fatalf("click dots = %d, want %d", len(answer.Dots), clickCharCount)
	}
	points := make([][2]int, 0, len(answer.Dots))
	for _, dot := range answer.Dots {
		points = append(points, [2]int{dot.X + dot.Width/2, dot.Y + dot.Height/2})
	}
	ok, _ := json.Marshal(clickInput{Points: points})
	if !Verify(challenge.Answer, string(ok)) {
		t.Fatal("clicking every target center must verify")
	}

	missing, _ := json.Marshal(clickInput{Points: points[:len(points)-1]})
	if Verify(challenge.Answer, string(missing)) {
		t.Fatal("missing clicks must not verify")
	}

	reordered := append([][2]int(nil), points...)
	reordered[0], reordered[1] = reordered[1], reordered[0]
	shuffled, _ := json.Marshal(clickInput{Points: reordered})
	if Verify(challenge.Answer, string(shuffled)) {
		t.Fatal("clicks in the wrong order must not verify")
	}
}

func TestIssueRotate(t *testing.T) {
	challenge, err := Issue("rotate")
	if err != nil {
		t.Fatalf("issue rotate: %v", err)
	}
	if challenge.Kind != KindRotate || challenge.Width <= 0 || challenge.Height <= 0 {
		t.Fatalf("unexpected rotate challenge: %+v", challenge)
	}
	if !strings.HasPrefix(challenge.ImageBase64, "data:image/png;base64,") {
		t.Fatalf("rotate master prefix = %q", prefixOf(challenge.ImageBase64))
	}

	var answer rotateAnswer
	if err := json.Unmarshal(challenge.Answer, &answer); err != nil {
		t.Fatalf("decode rotate answer: %v", err)
	}
	aligned, _ := json.Marshal(rotateInput{Angle: 360 - answer.Angle})
	if !Verify(challenge.Answer, string(aligned)) {
		t.Fatalf("aligned rotate angle %d must verify (target %d)", 360-answer.Angle, answer.Angle)
	}
	off, _ := json.Marshal(rotateInput{Angle: (360 - answer.Angle + 90) % 360})
	if Verify(challenge.Answer, string(off)) {
		t.Fatal("rotate angle outside tolerance must not verify")
	}
}

func TestVerifyLegacySliderAnswer(t *testing.T) {
	if !Verify([]byte("88"), "88") {
		t.Fatal("exact legacy offset must verify")
	}
	if !Verify([]byte("88"), "96") {
		t.Fatal("legacy offset within tolerance must verify")
	}
	if Verify([]byte("88"), "99") {
		t.Fatal("legacy offset outside tolerance must not verify")
	}
	if Verify([]byte("88"), "abc") || Verify([]byte("abc"), "88") {
		t.Fatal("non-numeric legacy answers must not verify")
	}
}

func TestVerifyRejectsUnknownKindAndGarbage(t *testing.T) {
	if Verify([]byte(`{"k":"image","answer":"A"}`), `{"x":1,"y":1}`) {
		t.Fatal("unknown kind must not verify")
	}
	if Verify([]byte(""), "1") || Verify([]byte("1"), "") {
		t.Fatal("empty answers must not verify")
	}
	if Verify([]byte(`{"k":"slide"`), `{"x":1,"y":1}`) {
		t.Fatal("malformed stored answer must not verify")
	}
}

func prefixOf(dataURL string) string {
	if index := strings.Index(dataURL, ","); index >= 0 {
		return dataURL[:min(index+1, 32)]
	}
	return dataURL
}
