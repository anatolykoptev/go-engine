//nolint:goconst
package imagesearch

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"net/http"
	"net/url"
	"regexp"
	"strings"
)

const yandexImagesURL = "https://yandex.ru/images/search"

var dataStateRe = regexp.MustCompile(`data-state="([^"]+)"`)

// YandexImages searches Yandex Images via plain HTTP + data-state JSON parsing.
// Falls back to PageRenderer (Chrome) if doer returns empty results.
type YandexImages struct {
	Renderer PageRenderer // optional Chrome fallback
}

func (y *YandexImages) Name() string { return "yandex" }

func (y *YandexImages) Search(ctx context.Context, doer BrowserDoer, query string, max int) ([]ImageResult, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	u := yandexImagesURL + "?text=" + url.QueryEscape(query)

	// Try plain HTTP first (works without Chrome).
	headers := searchHeadersFor(doer)
	headers["accept-language"] = "ru-RU,ru;q=0.9,en-US;q=0.8,en;q=0.7"

	data, respHeaders, status, err := doer.Do(http.MethodGet, u, headers, nil)
	if err == nil && status == http.StatusOK { //nolint:nestif // relocated verbatim from go-stealth/imagesearch
		if respHeaders["x-yandex-captcha"] != "" {
			if y.Renderer == nil {
				return nil, errors.New("yandex: captcha detected, renderer not configured")
			}
			// Fall through to Chrome renderer below.
		} else if results := parseYandexDataState(string(data)); len(results) > 0 {
			if len(results) > max {
				results = results[:max]
			}
			return results, nil
		}
	}

	// Fallback to Chrome render if available.
	if y.Renderer == nil {
		return nil, errors.New("yandex: no results from HTTP, renderer not configured")
	}
	renderedHTML, err := y.Renderer.Render(ctx, u)
	if err != nil {
		return nil, fmt.Errorf("yandex render: %w", err)
	}
	results := parseYandexDataState(renderedHTML)
	if len(results) > max {
		results = results[:max]
	}
	return results, nil
}

type yandexState struct {
	InitialState struct {
		SerpList struct {
			Items struct {
				Entities map[string]yandexEntity `json:"entities"`
			} `json:"items"`
		} `json:"serpList"`
	} `json:"initialState"`
}

type yandexEntity struct {
	OrigURL    string        `json:"origUrl"`
	Image      string        `json:"image"`
	OrigWidth  int           `json:"origWidth"`
	OrigHeight int           `json:"origHeight"`
	Snippet    yandexSnippet `json:"snippet"`
	URL        string        `json:"url"` // relative URL with img_url param
}

type yandexSnippet struct {
	Title  string `json:"title"`
	Domain string `json:"domain"`
}

type yandexViewerState struct {
	ViewerData struct {
		Dups []yandexDup `json:"dups"`
	} `json:"viewerData"`
}

type yandexDup struct {
	URL        string      `json:"url"`
	W          int         `json:"w"`
	H          int         `json:"h"`
	Title      string      `json:"title"`
	SourceName string      `json:"sourceName"`
	SourceURL  string      `json:"sourceUrl"`
	Thumb      yandexThumb `json:"thumb"`
}

type yandexThumb struct {
	URL string `json:"url"`
}

// parseYandexDataState finds the data-state block containing initialState.serpList
// and extracts image results from entities.
func parseYandexDataState(pageHTML string) []ImageResult {
	matches := dataStateRe.FindAllStringSubmatch(pageHTML, -1)

	for _, m := range matches {
		decoded, state, ok := decodeYandexDataState(m[1])
		if !ok {
			continue
		}

		entities := state.InitialState.SerpList.Items.Entities
		if len(entities) > 0 {
			return yandexResultsFromEntities(entities)
		}

		if results := yandexResultsFromDups(decoded); len(results) > 0 {
			return results
		}
	}

	return nil
}

// decodeYandexDataState decodes one HTML-escaped data-state value.
func decodeYandexDataState(match string) (string, yandexState, bool) {
	decoded := html.UnescapeString(match)

	var state yandexState
	if err := json.Unmarshal([]byte(decoded), &state); err != nil {
		return "", yandexState{}, false
	}
	return decoded, state, true
}

// yandexResultsFromEntities maps serpList entities to image results.
func yandexResultsFromEntities(entities map[string]yandexEntity) []ImageResult {
	var results []ImageResult
	for _, e := range entities {
		if e.OrigURL == "" {
			continue
		}

		source := extractImgURL(e.URL)
		if source == "" {
			source = "https://" + e.Snippet.Domain
		}

		results = append(results, ImageResult{
			URL:       e.OrigURL,
			Thumbnail: normalizeYandexThumb(e.Image),
			Source:    source,
			Title:     e.Snippet.Title,
			Width:     e.OrigWidth,
			Height:    e.OrigHeight,
			Engine:    "yandex",
		})
	}
	return results
}

// yandexResultsFromDups maps viewerData.dups to image results.
func yandexResultsFromDups(decoded string) []ImageResult {
	var viewerState yandexViewerState
	if err := json.Unmarshal([]byte(decoded), &viewerState); err != nil {
		return nil
	}

	var results []ImageResult
	for _, d := range viewerState.ViewerData.Dups {
		if d.URL == "" {
			continue
		}
		results = append(results, ImageResult{
			URL:       d.URL,
			Thumbnail: normalizeYandexThumb(d.Thumb.URL),
			Source:    d.SourceURL,
			Title:     d.Title,
			Width:     d.W,
			Height:    d.H,
			Engine:    "yandex",
		})
	}
	return results
}

// normalizeYandexThumb converts protocol-relative thumbnail URLs to HTTPS.
func normalizeYandexThumb(thumb string) string {
	if thumb != "" && strings.HasPrefix(thumb, "//") {
		return "https:" + thumb
	}
	return thumb
}

// extractImgURL extracts the img_url parameter from a Yandex relative URL.
func extractImgURL(rawURL string) string {
	if rawURL == "" {
		return ""
	}
	// rawURL looks like: /images/search?pos=3&img_url=https%3A%2F%2Fexample.com%2Fphoto.jpg&...
	u, err := url.Parse(rawURL)
	if err != nil {
		return ""
	}
	return u.Query().Get("img_url")
}
