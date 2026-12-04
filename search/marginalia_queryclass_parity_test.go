package search

import (
	"bufio"
	"context"
	"net/http"
	"os"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/anatolykoptev/go-engine/metrics"
	"github.com/anatolykoptev/go-engine/queryclass"
)

// marginaliaBehaviourCorpus is #138's own query lists (the old
// TestMarginaliaSkipReason and TestSearchDirect_RoutesMarginaliaByIntent cases,
// including the must-call queries), the queryclass golden set, and underscore
// queries that pin the tokenizer difference.
func marginaliaBehaviourCorpus(t *testing.T) []string {
	t.Helper()
	qs := []string{
		"rust async runtime internals", "indieweb blog about zettelkasten", "свежие новости", "weather paris", "news",
		"latest ai news today", "latest rust features", "async rust today", "hacker news algorithm",
		"weather station arduino", "buy vs build", "sale of goods act", "deals with errors in go", "oauth login flow",
		"socket.io", "vite.dev", "cheap flights deals", "купить ноутбук", "restaurants nearby", "кафе рядом",
		"https://example.com/a", "youtube login", "news.ycombinator.com", "sqlite3.h header",
		"sqlite wal checkpoint internals", "design in rust", "main.go build tags", "buy mechanical keyboard cheap",
		"coffee near me", "github.com", "latest_news", "buy_cheap_laptop", "wp_query login",
	}
	f, err := os.Open("../queryclass/testdata/golden.tsv")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := sc.Text()
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		q, _, _ := strings.Cut(line, "\t")
		qs = append(qs, q)
	}
	if err := sc.Err(); err != nil {
		t.Fatal(err)
	}
	return qs
}

// marginaliaUpstreamCallsBefore is the pre-queryclass SearchDirect behaviour,
// recorded from origin/main before the routing change: the number of upstream
// Marginalia HTTP requests one SearchDirect call made for each corpus query.
// The oracle is these literals, not the routing code under test.
var marginaliaUpstreamCallsBefore = map[string]int32{
	"rust async runtime internals":             1,
	"indieweb blog about zettelkasten":         1,
	"свежие новости":                           0,
	"weather paris":                            0,
	"news":                                     0,
	"latest ai news today":                     0,
	"latest rust features":                     1,
	"async rust today":                         1,
	"hacker news algorithm":                    1,
	"weather station arduino":                  1,
	"buy vs build":                             1,
	"sale of goods act":                        1,
	"deals with errors in go":                  1,
	"oauth login flow":                         1,
	"socket.io":                                1,
	"vite.dev":                                 1,
	"cheap flights deals":                      0,
	"купить ноутбук":                           0,
	"restaurants nearby":                       0,
	"кафе рядом":                               0,
	"https://example.com/a":                    0,
	"youtube login":                            0,
	"news.ycombinator.com":                     0,
	"sqlite3.h header":                         1,
	"sqlite wal checkpoint internals":          1,
	"design in rust":                           1,
	"main.go build tags":                       1,
	"buy mechanical keyboard cheap":            0,
	"coffee near me":                           0,
	"github.com":                               0,
	"latest_news":                              0,
	"buy_cheap_laptop":                         0,
	"wp_query login":                           1,
	"wordpress custom post type tutorial":      1,
	"how to use wp_query with meta_query":      1,
	"add_action init hook not firing":          1,
	"gutenberg block registration api":         1,
	"woocommerce checkout field customization": 1,
	"register_post_type supports thumbnail":    1,
	"wp-cli search-replace multisite":          1,
	"wp rest api authentication nonce":         1,
	"the_content filter priority":              1,
	"shortcode attributes default values":      1,
	"get_post_meta returns empty array":        1,
	"wp_enqueue_script in footer":              1,
	"как добавить shortcode в wordpress":       1,
	"woocommerce product variations api":       1,
	"have_posts loop pagination":               1,
	"claude code hooks configuration":          1,
	"claude code plugin marketplace":           1,
	"pretooluse hook exit code":                1,
	"posttooluse hook matcher":                 1,
	"claude md memory file best practices":     1,
	"anthropic plugins directory":              1,
	"claude skills folder structure":           1,
	"claude commands slash custom":             1,
	"knowledge-work-plugins repository":        1,
	"как настроить claude code hooks":          1,
	"library for parsing rss feeds in go":      1,
	"package for rate limiting python":         1,
	"github repo for pdf text extraction":      1,
	"find repo that converts markdown to docx": 1,
	"recommend library for websocket client":   1,
	"best library for date handling":           1,
	"suggest package for retry logic":          1,
	"npm package for qr codes":                 1,
	"go module for sqlite migrations":          1,
	"crate for async channels":                 1,
	"alternatives to postman":                  1,
	"найди репо с примерами grpc":              1,
	"альтернативы docker compose":              1,
	"huggingface speech recognition model":     1,
	"hugging face datasets for ner":            1,
	"hf model for summarization":               1,
	"best model for code completion":           1,
	"gguf model for 16gb ram":                  1,
	"quantized model for raspberry pi":         1,
	"local llm for coding offline":             1,
	"open source model for ocr":                1,
	"vision model for chart reading":           1,
	"найди модель для распознавания речи":            1,
	"лучшую модель для эмбеддингов":                  1,
	"hub model downloads trending":                   1,
	"model for text classification small":            1,
	"react useeffect cleanup function":               1,
	"next.js app router caching":                     1,
	"tailwind dark mode config":                      1,
	"svelte stores subscribe":                        1,
	"prisma migrate deploy":                          1,
	"vitest mock timers":                             1,
	"docker compose healthcheck":                     1,
	"kubernetes ingress tls":                         1,
	"redis stream consumer groups":                   1,
	"fastapi dependency injection":                   1,
	"django orm select_related":                      1,
	"pytorch dataloader num_workers":                 1,
	"tokio spawn blocking":                           1,
	"gin middleware go example":                      1,
	"echo framework go cors":                         1,
	"stripe webhook signature verification":          1,
	"graphql subscriptions apollo":                   1,
	"как настроить redis sentinel":                   1,
	"terraform backend s3 locking":                   1,
	"zod schema refine async":                        1,
	"nasdaq futures premarket":                       1,
	"dividend aristocrats list":                      1,
	"etf expense ratio comparison":                   1,
	"bitcoin halving price impact":                   1,
	"stock price of apple":                           1,
	"exchange rate usd eur":                          1,
	"курс доллара к рублю":                           1,
	"акции газпрома дивиденды":                       1,
	"облигации офз доходность":                       1,
	"ключевая ставка цб прогноз":                     1,
	"forex trading strategies beginners":             1,
	"s&p 500 index composition":                      1,
	"interest rates mortgage forecast":               1,
	"как купить акции через брокера":                 0,
	"курс валют на завтра":                           1,
	"куда сходить в петербурге":                      1,
	"санкт-петербург афиша выходные":                 1,
	"spb coworking spaces":                           1,
	"st petersburg white nights guide":               1,
	"питер кафе с завтраками":                        1,
	"разводка мостов петербург расписание":           1,
	"музеи спб бесплатные дни":                       1,
	"петербургское метро схема":                      1,
	"best restaurants in saint petersburg russia":    1,
	"афиша питера на неделю":                         1,
	"arxiv transformers attention survey":            1,
	"pubmed meta analysis vitamin d":                 1,
	"doi lookup crossref":                            1,
	"preprint server biology":                        1,
	"google scholar citation export":                 1,
	"peer reviewed sources on remote work":           1,
	"systematic review sleep deprivation":            1,
	"literature review methodology":                  1,
	"диссертация по экономике скачать":               1,
	"thesis defense preparation tips research paper": 1,
	"papers on diffusion models journal":             1,
	"reddit best budget headphones":                  1,
	"subreddit for woodworking":                      1,
	"twitter thread on rust":                         1,
	"tweet about openai":                             1,
	"instagram reels ideas":                          1,
	"tiktok algorithm explained":                     1,
	"youtube channel growth tips":                    1,
	"ютуб монтаж для начинающих":                     1,
	"что пишут в твиттере про биткоин":               1,
	"инстаграм алгоритм ленты":                       1,
	"новости сегодня":                                0,
	"погода в москве":                                0,
	"breaking news election":                         0,
	"today weather tokyo":                            0,
	"новости технологий":                             0,
	"погода":                                         0,
	"скидки на электронику":                          0,
	"промокод озон":                                  0,
	"where to buy espresso machine":                  0,
	"buy cheap headphones":                           0,
	"coupon discount":                                0,
	"iphone for sale":                                0,
	"промокод на пиццу":                              0,
	"shop deals":                                     0,
	"www.python.org":                                 0,
	"wikipedia.org":                                  0,
	"official site of spotify":                       0,
	"sign in to gmail":                               0,
	"mail.ru":                                        0,
	"login facebook":                                 0,
	"directions to airport":                          0,
	"pharmacy opening hours":                         0,
	"аптека рядом":                                   0,
	"gym opening hours downtown":                     0,
	"gas station near me":                            0,
	"rust ownership site:doc.rust-lang.org":          1,
	"site:reddit.com best keyboard":                  1,
	"crdt site:arxiv.org":                            1,
	"reaction time test":                             1,
	"payment methods in europe":                      1,
	"astronomy photos":                               1,
	"bunny cake recipe":                              1,
	"fast fiber internet price":                      1,
	"history of the roman empire":                    1,
	"how photosynthesis works":                       1,
	"переговоры о сделке":                            1,
	"рецепт борща":                                   1,
	"как варить кофе":                                1,
	"эхо в горах":                                    1,
	"compound interest formula explained":            1,
	"sleep hygiene tips":                             1,
	"best way to learn piano":                        1,
	"quantum entanglement explained simply":          1,
	"origin of the word salary":                      1,
	"что такое энтропия":                             1,
	"bread dough hydration ratio":                    1,
	"marathon training plan 12 weeks":                1,
	"wine pairing with salmon":                       1,
	"экзамен по физике подготовка":                   1,
	"beach volleyball rules":                         1,
	"ent family tree meaning":                        1,
	"bun in the oven idiom":                          1,
	"express yourself lyrics":                        1,
	"remix culture essay":                            1,
	"apollo 11 moon landing timeline":                1,
	"cobra snake habitat":                            1,
	"radix sort complexity explained":                1,
	"flask of chemistry lab glass":                   1,
	"viper snake venom":                              1,
	"koa tree hawaii":                                1,
	"питер пэн":                                      1,
	"питер паркер фильм":                             1,
	"акции магазина":                                 1,
	"биржа труда":                                    1,
	"биржа фриланса":                                 1,
	"курс python":                                    1,
	"курс английского языка":                         1,
	"новостройка":                                    0,
	"новостройка в москве":                           0,
	"celery soup recipe":                             1,
	"gatsby summary":                                 1,
	"pandas at the zoo":                              1,
	"playwright shakespeare":                         1,
	"how to react to criticism":                      1,
	"angular momentum":                               1,
	"stripe pattern shirt":                           1,
	"jest meaning":                                   1,
	"cypress hill":                                   1,
	"mongoose snake":                                 1,
	"amazon echo api":                                1,
	"express delivery docs":                          1,
	"fiber optic cable install":                      1,
	"vitamin d3 dosage":                              1,
	"chocolate drizzle recipe":                       1,
	"gin binding validation":                         1,
	"cobra subcommands":                              1,
	"viper config":                                   1,
	"gin vs echo":                                    1,
	"pandas dataframe merge":                         1,
	"celery worker retry":                            1,
	"stripe checkout session":                        1,
	"jest mock modules":                              1,
	"d3 scales axis":                                 1,
	"playwright locator timeout":                     1,
	"angular component input":                        1,
	"куда сходить в питере":                          1,
	"в питере выходные":                              1,
	"акции сбербанка котировки":                      1,
	"фондовая биржа торги":                           1,
	"курс usd на завтра":                             1,
}

type marginaliaCallDiff struct {
	want int32
	why  string
}

// documentedMarginaliaCallDiffs are the intentional behaviour changes caused
// by moving the routing decision onto queryclass. want is the post-change
// upstream-call count; every other corpus query must keep its pre-change count.
var documentedMarginaliaCallDiffs = map[string]marginaliaCallDiff{
	// tokenizer: #138 split on '_', queryclass keeps it so code identifiers stay whole
	"latest_news":      {1, "underscore joins tokens in queryclass"},
	"buy_cheap_laptop": {1, "underscore joins tokens in queryclass"},
	"wp_query login":   {0, "underscore joins tokens in queryclass (wp_query)"},
	// "новост" was a bare prefix in #138
	"новостройка":          {1, "prefix 'новост' matched новостройка (new-build flat) in #138"},
	"новостройка в москве": {1, "prefix 'новост' matched новостройка (new-build flat) in #138"},
}

// RED-ON-REVERT: remove the queryclass decision from the Marginalia job's
// enable condition -> every zero-count query reaches the test server and the
// corpus assertions fail.
func TestSearchDirect_MarginaliaBehaviourCorpus(t *testing.T) {
	var hits atomic.Int32
	marginaliaServer(t, &hits)
	seen := map[string]bool{}
	for _, q := range marginaliaBehaviourCorpus(t) {
		if seen[q] {
			continue
		}
		seen[q] = true
		baseline, ok := marginaliaUpstreamCallsBefore[q]
		if !ok {
			t.Errorf("corpus query %q has no recorded pre-queryclass call count", q)
			continue
		}
		want := baseline
		diff, documented := documentedMarginaliaCallDiffs[q]
		if documented {
			want = diff.want
		}

		prior := hits.Load()
		cfg := DirectConfig{
			Browser:          &stubDoer{status: 200},
			Marginalia:       true,
			MarginaliaDoer:   &HTTPDoer{Client: http.DefaultClient},
			MarginaliaBudget: &countingBudget{},
			Metrics:          metrics.New(),
		}
		SearchDirect(context.Background(), cfg, q, "en")
		if got := hits.Load() - prior; got != want {
			if documented {
				t.Errorf("upstream requests for %q = %d, want %d (documented queryclass diff from %d: %s)", q, got, want, baseline, diff.why)
			} else {
				t.Errorf("upstream requests for %q = %d, want pre-queryclass count %d", q, got, baseline)
			}
		}
	}
	for q := range marginaliaUpstreamCallsBefore {
		if !seen[q] {
			t.Errorf("recorded pre-queryclass call count for %q is not in the corpus", q)
		}
	}
	for q := range documentedMarginaliaCallDiffs {
		if !seen[q] {
			t.Errorf("documented diff %q is not in the corpus", q)
		}
	}
}

func TestSearchDirect_MarginaliaUsesQueryclassResultFromContext(t *testing.T) {
	cases := []struct {
		name   string
		query  string
		result queryclass.Result
		want   int32
	}{
		{
			name:  "stored empty result allows a query the rules would skip",
			query: "news",
			want:  1,
		},
		{
			name:  "stored news result skips a query the rules would allow",
			query: "rust async runtime internals",
			result: queryclass.Result{Tags: []queryclass.TagScore{
				{Tag: queryclass.TagNews, Score: 1, Method: queryclass.MethodAsserted},
			}},
			want: 0,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var hits atomic.Int32
			marginaliaServer(t, &hits)
			cfg := DirectConfig{
				Browser:          &stubDoer{status: 200},
				Marginalia:       true,
				MarginaliaDoer:   &HTTPDoer{Client: http.DefaultClient},
				MarginaliaBudget: &countingBudget{},
				Metrics:          metrics.New(),
			}
			ctx := queryclass.WithResult(context.Background(), tc.result)
			SearchDirect(ctx, cfg, tc.query, "en")
			if got := hits.Load(); got != tc.want {
				t.Errorf("upstream requests for %q = %d, want %d", tc.query, got, tc.want)
			}
		})
	}
}

func TestSearchDirect_MarginaliaTimeRangeSkip(t *testing.T) {
	var hits atomic.Int32
	marginaliaServer(t, &hits)
	cfg := DirectConfig{
		Browser:          &stubDoer{status: 200},
		Marginalia:       true,
		MarginaliaDoer:   &HTTPDoer{Client: http.DefaultClient},
		MarginaliaBudget: &countingBudget{},
		Metrics:          metrics.New(),
		TimeRange:        "day",
	}
	SearchDirect(context.Background(), cfg, "rust async runtime internals", "en")
	if got := hits.Load(); got != 0 {
		t.Errorf("upstream requests with TimeRange = %d, want 0", got)
	}
}

func TestSearchDirect_MarginaliaSkipMetricReasons(t *testing.T) {
	cases := []struct {
		query     string
		metricKey string
	}{
		{"news", "marginalia_routed_skip{reason=news}"},
		{"cheap flights deals", "marginalia_routed_skip{reason=shopping}"},
		{"coffee near me", "marginalia_routed_skip{reason=local}"},
		{"github.com", "marginalia_routed_skip{reason=navigational}"},
	}
	for _, tc := range cases {
		t.Run(tc.query, func(t *testing.T) {
			var hits atomic.Int32
			marginaliaServer(t, &hits)
			m := metrics.New()
			cfg := DirectConfig{
				Browser:          &stubDoer{status: 200},
				Marginalia:       true,
				MarginaliaDoer:   &HTTPDoer{Client: http.DefaultClient},
				MarginaliaBudget: &countingBudget{},
				Metrics:          m,
			}
			SearchDirect(context.Background(), cfg, tc.query, "en")
			if got := hits.Load(); got != 0 {
				t.Errorf("upstream requests for %q = %d, want 0", tc.query, got)
			}
			if got := m.Value(tc.metricKey); got != 1 {
				t.Errorf("%s = %d, want 1", tc.metricKey, got)
			}
		})
	}
}

func TestDirectSourceDescriptorsValidate(t *testing.T) {
	if err := queryclass.Validate(directSourceDescriptors); err != nil {
		t.Fatalf("queryclass.Validate(directSourceDescriptors): %v", err)
	}
}
