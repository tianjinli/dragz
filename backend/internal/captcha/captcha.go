// Package captcha wraps GoCaptcha (github.com/wenlng/go-captcha/v2) behind a
// small facade so the HTTP layer only deals with our own kinds and JSON answers.
package captcha

import (
	"encoding/json"
	"errors"
	"sort"
	"strconv"
	"strings"
	"sync"

	"github.com/golang/freetype/truetype"
	"github.com/wenlng/go-captcha-assets/bindata/chars"
	"github.com/wenlng/go-captcha-assets/resources/fonts/fzshengsksjw"
	"github.com/wenlng/go-captcha-assets/resources/imagesv2"
	"github.com/wenlng/go-captcha-assets/resources/tiles"
	"github.com/wenlng/go-captcha/v2/base/option"
	"github.com/wenlng/go-captcha/v2/click"
	"github.com/wenlng/go-captcha/v2/rotate"
	"github.com/wenlng/go-captcha/v2/slide"
)

// Kind is the captcha style selected by security.captcha.type.
type Kind string

const (
	KindSlide  Kind = "slide"
	KindClick  Kind = "click"
	KindRotate Kind = "rotate"
)

const (
	slideImageWidth  = 300
	slideImageHeight = 150
	slideGraphSize   = 56
	rotateImageSize  = 220
	clickCharCount   = 4

	slidePadding  = 8
	clickPadding  = 8
	rotatePadding = 8

	// legacySlideTolerance matches the pre-library slider answer tolerance.
	legacySlideTolerance = 10
)

// Challenge is one issued captcha. ImageBase64/PieceBase64 already carry their
// data URL prefix, so the frontend can use them as <img src> directly.
type Challenge struct {
	Kind         Kind
	ImageBase64  string
	PieceBase64  string
	Width        int
	Height       int
	PieceSize    int
	PieceTop     int
	ChallengeLen int
	Answer       []byte
}

type slideAnswer struct {
	Kind string `json:"k"`
	X    int    `json:"x"`
	Y    int    `json:"y"`
}

type clickDotAnswer struct {
	X      int `json:"x"`
	Y      int `json:"y"`
	Width  int `json:"w"`
	Height int `json:"h"`
}

type clickAnswer struct {
	Kind string           `json:"k"`
	Dots []clickDotAnswer `json:"dots"`
}

type rotateAnswer struct {
	Kind  string `json:"k"`
	Angle int    `json:"angle"`
}

type slideInput struct {
	X int `json:"x"`
	Y int `json:"y"`
}

type clickInput struct {
	Points [][2]int `json:"points"`
}

type rotateInput struct {
	Angle int `json:"angle"`
}

type instances struct {
	slide  slide.Captcha
	click  click.Captcha
	rotate rotate.Captcha
}

var (
	once    sync.Once
	shared  *instances
	buildEr error
)

// ValidKind reports whether value is one of the supported captcha styles.
func ValidKind(value string) bool {
	switch Kind(strings.TrimSpace(value)) {
	case KindSlide, KindClick, KindRotate:
		return true
	default:
		return false
	}
}

// NormalizeKind maps a config value to a supported kind, defaulting to slide.
func NormalizeKind(value string) Kind {
	kind := Kind(strings.TrimSpace(value))
	if ValidKind(string(kind)) {
		return kind
	}
	return KindSlide
}

// Issue generates a captcha of the requested kind.
func Issue(kind string) (Challenge, error) {
	inst, err := load()
	if err != nil {
		return Challenge{}, err
	}
	switch NormalizeKind(kind) {
	case KindClick:
		return issueClick(inst.click)
	case KindRotate:
		return issueRotate(inst.rotate)
	default:
		return issueSlide(inst.slide)
	}
}

func load() (*instances, error) {
	once.Do(func() {
		shared, buildEr = build()
	})
	return shared, buildEr
}

func build() (*instances, error) {
	backgrounds, err := imagesv2.GetImages()
	if err != nil {
		return nil, err
	}
	graphs, err := tiles.GetTiles()
	if err != nil {
		return nil, err
	}
	font, err := fzshengsksjw.GetFont()
	if err != nil {
		return nil, err
	}

	slideGraphs := make([]*slide.GraphImage, 0, len(graphs))
	for _, graph := range graphs {
		slideGraphs = append(slideGraphs, &slide.GraphImage{
			OverlayImage: graph.OverlayImage,
			MaskImage:    graph.MaskImage,
			ShadowImage:  graph.ShadowImage,
		})
	}
	slideBuilder := slide.NewBuilder(
		slide.WithImageSize(option.Size{Width: slideImageWidth, Height: slideImageHeight}),
		slide.WithRangeGraphSize(option.RangeVal{Min: slideGraphSize, Max: slideGraphSize}),
	)
	slideBuilder.SetResources(
		slide.WithBackgrounds(backgrounds),
		slide.WithGraphImages(slideGraphs),
	)

	clickBuilder := click.NewBuilder(
		click.WithImageSize(option.Size{Width: slideImageWidth, Height: slideImageHeight}),
		click.WithRangeLen(option.RangeVal{Min: clickCharCount, Max: clickCharCount}),
		click.WithRangeVerifyLen(option.RangeVal{Min: clickCharCount, Max: clickCharCount}),
	)
	clickBuilder.SetResources(
		click.WithChars(chars.GetChineseChars()),
		click.WithFonts([]*truetype.Font{font}),
		click.WithBackgrounds(backgrounds),
	)

	rotateBuilder := rotate.NewBuilder(rotate.WithImageSquareSize(rotateImageSize))
	rotateBuilder.SetResources(rotate.WithImages(backgrounds))

	return &instances{
		slide:  slideBuilder.Make(),
		click:  clickBuilder.Make(),
		rotate: rotateBuilder.Make(),
	}, nil
}

func issueSlide(capt slide.Captcha) (Challenge, error) {
	data, err := capt.Generate()
	if err != nil {
		return Challenge{}, err
	}
	block := data.GetData()
	if block == nil {
		return Challenge{}, errors.New("empty slide captcha data")
	}
	image, err := data.GetMasterImage().ToBase64()
	if err != nil {
		return Challenge{}, err
	}
	piece, err := data.GetTileImage().ToBase64()
	if err != nil {
		return Challenge{}, err
	}
	answer, err := json.Marshal(slideAnswer{Kind: string(KindSlide), X: block.X, Y: block.Y})
	if err != nil {
		return Challenge{}, err
	}
	return Challenge{
		Kind:        KindSlide,
		ImageBase64: image,
		PieceBase64: piece,
		Width:       slideImageWidth,
		Height:      slideImageHeight,
		PieceSize:   block.Width,
		PieceTop:    block.Y,
		Answer:      answer,
	}, nil
}

func issueClick(capt click.Captcha) (Challenge, error) {
	data, err := capt.Generate()
	if err != nil {
		return Challenge{}, err
	}
	dots := data.GetData()
	if len(dots) == 0 {
		return Challenge{}, errors.New("empty click captcha data")
	}
	ordered := make([]*click.Dot, 0, len(dots))
	for _, dot := range dots {
		if dot != nil {
			ordered = append(ordered, dot)
		}
	}
	sort.Slice(ordered, func(i, j int) bool { return ordered[i].Index < ordered[j].Index })
	answer := clickAnswer{Kind: string(KindClick), Dots: make([]clickDotAnswer, 0, len(ordered))}
	for _, dot := range ordered {
		answer.Dots = append(answer.Dots, clickDotAnswer{
			X: dot.X, Y: dot.Y, Width: dot.Width, Height: dot.Height,
		})
	}
	encoded, err := json.Marshal(answer)
	if err != nil {
		return Challenge{}, err
	}
	image, err := data.GetMasterImage().ToBase64()
	if err != nil {
		return Challenge{}, err
	}
	thumb, err := data.GetThumbImage().ToBase64()
	if err != nil {
		return Challenge{}, err
	}
	return Challenge{
		Kind:         KindClick,
		ImageBase64:  image,
		PieceBase64:  thumb,
		Width:        slideImageWidth,
		Height:       slideImageHeight,
		ChallengeLen: len(ordered),
		Answer:       encoded,
	}, nil
}

func issueRotate(capt rotate.Captcha) (Challenge, error) {
	data, err := capt.Generate()
	if err != nil {
		return Challenge{}, err
	}
	block := data.GetData()
	if block == nil {
		return Challenge{}, errors.New("empty rotate captcha data")
	}
	answer, err := json.Marshal(rotateAnswer{Kind: string(KindRotate), Angle: block.Angle})
	if err != nil {
		return Challenge{}, err
	}
	image, err := data.GetMasterImage().ToBase64()
	if err != nil {
		return Challenge{}, err
	}
	thumb, err := data.GetThumbImage().ToBase64()
	if err != nil {
		return Challenge{}, err
	}
	return Challenge{
		Kind:        KindRotate,
		ImageBase64: image,
		PieceBase64: thumb,
		Width:       block.Width,
		Height:      block.Height,
		Answer:      answer,
	}, nil
}

// Verify checks the user supplied captchaCode against the stored answer.
// A plain integer stored answer is a pre-library slider value; it is accepted
// with the old pixel tolerance for the duration of its 5 minute TTL.
func Verify(storedAnswer []byte, code string) bool {
	stored := strings.TrimSpace(string(storedAnswer))
	provided := strings.TrimSpace(code)
	if stored == "" || provided == "" {
		return false
	}
	if want, err := strconv.Atoi(stored); err == nil {
		got, err := strconv.Atoi(provided)
		if err != nil {
			return false
		}
		diff := want - got
		if diff < 0 {
			diff = -diff
		}
		return diff <= legacySlideTolerance
	}

	var head struct {
		Kind string `json:"k"`
	}
	if err := json.Unmarshal([]byte(stored), &head); err != nil {
		return false
	}
	switch Kind(head.Kind) {
	case KindSlide:
		var want slideAnswer
		var got slideInput
		if json.Unmarshal([]byte(stored), &want) != nil || json.Unmarshal([]byte(provided), &got) != nil {
			return false
		}
		return slide.Validate(got.X, got.Y, want.X, want.Y, slidePadding)
	case KindClick:
		var want clickAnswer
		var got clickInput
		if json.Unmarshal([]byte(stored), &want) != nil || json.Unmarshal([]byte(provided), &got) != nil {
			return false
		}
		if len(want.Dots) == 0 || len(got.Points) != len(want.Dots) {
			return false
		}
		for i, dot := range want.Dots {
			point := got.Points[i]
			if !click.Validate(point[0], point[1], dot.X, dot.Y, dot.Width, dot.Height, clickPadding) {
				return false
			}
		}
		return true
	case KindRotate:
		var want rotateAnswer
		var got rotateInput
		if json.Unmarshal([]byte(stored), &want) != nil || json.Unmarshal([]byte(provided), &got) != nil {
			return false
		}
		return rotate.Validate(got.Angle, want.Angle, rotatePadding)
	default:
		return false
	}
}
