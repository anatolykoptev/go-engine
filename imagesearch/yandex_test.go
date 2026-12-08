package imagesearch

import (
	"context"
	"io"
	"strings"
	"testing"
)

func TestParseYandexDataState_extracts(t *testing.T) {
	// Multiple data-state blocks — parser must find the one with initialState.serpList
	html := `<div data-state="{&quot;form&quot;:{}}"></div>` +
		`<div data-state="{&quot;initialState&quot;:{&quot;serpList&quot;:{&quot;items&quot;:{&quot;entities&quot;:{&quot;abc123&quot;:{&quot;origUrl&quot;:&quot;https://img.com/photo.jpg&quot;,&quot;image&quot;:&quot;//avatars.mds.yandex.net/i?id=abc&quot;,&quot;origWidth&quot;:1200,&quot;origHeight&quot;:800,&quot;snippet&quot;:{&quot;title&quot;:&quot;Nice Photo&quot;,&quot;domain&quot;:&quot;example.com&quot;},&quot;url&quot;:&quot;/images/search?pos=0&amp;img_url=https%3A%2F%2Fexample.com%2Fpage&quot;},&quot;def456&quot;:{&quot;origUrl&quot;:&quot;https://img.com/cat.jpg&quot;,&quot;image&quot;:&quot;//avatars.mds.yandex.net/i?id=def&quot;,&quot;origWidth&quot;:800,&quot;origHeight&quot;:600,&quot;snippet&quot;:{&quot;title&quot;:&quot;Cat&quot;,&quot;domain&quot;:&quot;cats.com&quot;},&quot;url&quot;:&quot;/images/search?pos=1&amp;img_url=https%3A%2F%2Fcats.com%2Fpage&quot;}}}}}}" ></div>`
	results := parseYandexDataState(html)
	if len(results) != 2 {
		t.Fatalf("got %d, want 2", len(results))
	}

	found := false
	for _, r := range results {
		if r.URL == "https://img.com/photo.jpg" { //nolint:nestif // test stub relocated verbatim
			found = true
			if r.Engine != "yandex" {
				t.Errorf("engine = %q", r.Engine)
			}
			if r.Thumbnail != "https://avatars.mds.yandex.net/i?id=abc" {
				t.Errorf("thumb = %q", r.Thumbnail)
			}
			if r.Title != "Nice Photo" {
				t.Errorf("title = %q", r.Title)
			}
			if r.Width != 1200 || r.Height != 800 {
				t.Errorf("dims = %dx%d", r.Width, r.Height)
			}
			if r.Source != "https://example.com/page" {
				t.Errorf("source = %q", r.Source)
			}
		}
	}
	if !found {
		t.Error("expected to find https://img.com/photo.jpg")
	}
}

func TestParseYandexDataState_empty(t *testing.T) {
	if got := parseYandexDataState(""); len(got) != 0 {
		t.Errorf("empty: got %d", len(got))
	}
	if got := parseYandexDataState("<html>no data-state</html>"); len(got) != 0 {
		t.Errorf("no state: got %d", len(got))
	}
}

func TestParseYandexDataState_skipsFormBlock(t *testing.T) {
	html := `<div data-state="{&quot;form&quot;:{&quot;action&quot;:&quot;/images/search&quot;}}"></div>`
	if got := parseYandexDataState(html); len(got) != 0 {
		t.Errorf("form only: got %d", len(got))
	}
}

func TestExtractImgURL(t *testing.T) {
	raw := "/images/search?pos=3&img_url=https%3A%2F%2Fexample.com%2Fphoto.jpg&rpt=simage"
	got := extractImgURL(raw)
	if got != "https://example.com/photo.jpg" {
		t.Errorf("extractImgURL = %q", got)
	}
	if extractImgURL("") != "" {
		t.Error("empty should return empty")
	}
}

type yandexStubDoer struct{ status int }

func (s *yandexStubDoer) Do(_, _ string, _ map[string]string, _ io.Reader) ([]byte, map[string]string, int, error) {
	return nil, nil, s.status, nil
}

func TestYandexImages_httpFallbackToRenderer(t *testing.T) {
	y := &YandexImages{Renderer: nil}
	// HTTP returns 500, no renderer → error
	_, err := y.Search(context.Background(), &yandexStubDoer{status: 500}, "test", 10)
	if err == nil {
		t.Error("expected error when HTTP fails and renderer is nil")
	}
}

type yandexCaptchaDoer struct{}

func (d *yandexCaptchaDoer) Do(_, _ string, _ map[string]string, _ io.Reader) ([]byte, map[string]string, int, error) {
	return []byte("<html></html>"), map[string]string{
		"x-yandex-captcha": "1",
	}, 200, nil
}

func TestYandexImages_detectsCaptcha(t *testing.T) {
	y := &YandexImages{}
	_, err := y.Search(context.Background(), &yandexCaptchaDoer{}, "test", 10)
	if err == nil {
		t.Fatal("expected captcha error")
	}
	if !strings.Contains(err.Error(), "captcha") {
		t.Errorf("error should mention captcha: %v", err)
	}
}

func TestParseYandexDataState_viewerData(t *testing.T) {
	html := `<div data-state="{&quot;form&quot;:{}}"></div>` +
		`<div data-state="{&quot;viewerData&quot;:{&quot;dups&quot;:[{&quot;url&quot;:&quot;https://img.com/a.jpg&quot;,&quot;fileSizeInBytes&quot;:12345,&quot;w&quot;:1024,&quot;h&quot;:768,&quot;title&quot;:&quot;Photo A&quot;,&quot;sourceName&quot;:&quot;example.com&quot;,&quot;sourceUrl&quot;:&quot;https://example.com/page&quot;,&quot;thumb&quot;:{&quot;url&quot;:&quot;//avatars.mds.yandex.net/i?id=aaa&quot;}}]}}"></div>`
	results := parseYandexDataState(html)
	if len(results) != 1 {
		t.Fatalf("got %d, want 1", len(results))
	}
	r := results[0]
	if r.URL != "https://img.com/a.jpg" {
		t.Errorf("url = %q", r.URL)
	}
	if r.Width != 1024 || r.Height != 768 {
		t.Errorf("dims = %dx%d", r.Width, r.Height)
	}
	if r.Source != "https://example.com/page" {
		t.Errorf("source = %q", r.Source)
	}
	if r.Thumbnail != "https://avatars.mds.yandex.net/i?id=aaa" {
		t.Errorf("thumb = %q", r.Thumbnail)
	}
}

func TestNormalizeYandexThumb(t *testing.T) {
	tests := []struct {
		name  string
		thumb string
		want  string
	}{
		{name: "protocol relative", thumb: "//cdn/x.jpg", want: "https://cdn/x.jpg"},
		{name: "https unchanged", thumb: "https://a/b", want: "https://a/b"},
		{name: "empty", thumb: "", want: ""},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := normalizeYandexThumb(tt.thumb); got != tt.want {
				t.Errorf("got %q, want %q", got, tt.want)
			}
		})
	}
}

func TestYandexResultsFromEntities(t *testing.T) {
	entities := map[string]yandexEntity{
		"empty": {OrigURL: ""},
		"full": {
			OrigURL:    "https://img.example/photo.jpg",
			Image:      "//cdn.example/thumb.jpg",
			OrigWidth:  640,
			OrigHeight: 480,
			Snippet: yandexSnippet{
				Title:  "Photo",
				Domain: "source.example",
			},
			URL: "/images/search?pos=0",
		},
	}

	results := yandexResultsFromEntities(entities)
	if len(results) != 1 {
		t.Fatalf("got %d, want 1", len(results))
	}
	r := results[0]
	if r.URL != "https://img.example/photo.jpg" {
		t.Errorf("url = %q", r.URL)
	}
	if r.Thumbnail != "https://cdn.example/thumb.jpg" {
		t.Errorf("thumb = %q", r.Thumbnail)
	}
	if r.Source != "https://source.example" {
		t.Errorf("source = %q", r.Source)
	}
	if r.Title != "Photo" {
		t.Errorf("title = %q", r.Title)
	}
	if r.Width != 640 || r.Height != 480 {
		t.Errorf("dims = %dx%d", r.Width, r.Height)
	}
}

func TestYandexResultsFromDups(t *testing.T) {
	decoded := `{"viewerData":{"dups":[` +
		`{"url":"","thumb":{"url":"//cdn.example/skipped.jpg"}},` +
		`{"url":"https://img.example/a.jpg","w":300,"h":200,"title":"A","sourceUrl":"https://source.example/a","thumb":{"url":"//cdn.example/a.jpg"}}` +
		`]}}`

	results := yandexResultsFromDups(decoded)
	if len(results) != 1 {
		t.Fatalf("got %d, want 1", len(results))
	}
	r := results[0]
	if r.URL != "https://img.example/a.jpg" {
		t.Errorf("url = %q", r.URL)
	}
	if r.Thumbnail != "https://cdn.example/a.jpg" {
		t.Errorf("thumb = %q", r.Thumbnail)
	}
	if r.Source != "https://source.example/a" {
		t.Errorf("source = %q", r.Source)
	}
}

func TestParseYandexDataState_continuesAfterEmptyState(t *testing.T) {
	html := `<div data-state="{&quot;form&quot;:{}}"></div>` +
		`<div data-state="{&quot;initialState&quot;:{&quot;serpList&quot;:{&quot;items&quot;:{&quot;entities&quot;:{&quot;one&quot;:{&quot;origUrl&quot;:&quot;https://img.example/second.jpg&quot;,&quot;image&quot;:&quot;//cdn.example/second.jpg&quot;,&quot;origWidth&quot;:100,&quot;origHeight&quot;:50,&quot;snippet&quot;:{&quot;title&quot;:&quot;Second&quot;,&quot;domain&quot;:&quot;source.example&quot;},&quot;url&quot;:&quot;/images/search?pos=0&quot;}}}}}}"></div>`

	results := parseYandexDataState(html)
	if len(results) != 1 {
		t.Fatalf("got %d, want 1", len(results))
	}
	if results[0].URL != "https://img.example/second.jpg" {
		t.Errorf("url = %q", results[0].URL)
	}
	if results[0].Title != "Second" {
		t.Errorf("title = %q", results[0].Title)
	}
}
