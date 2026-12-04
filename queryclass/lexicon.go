package queryclass

// Thresholds and scores. Rules score 0.9 for a strong signal and 0.6 for a
// weak one; tau keeps both. They are provisional: PR 2 fits them against
// testdata/golden.tsv and the shadow metrics, and the golden test pins them.
const (
	scoreStrong = 0.9
	scoreWeak   = 0.6
	scoreAssert = 1.0

	// tau is the minimum score a tag needs to be emitted.
	tau = 0.5
	// maxTags caps Result.Tags.
	maxTags = 3

	// weakMaxTokens is the longest query one weak word can tag on its own;
	// weakMinHits is the number of distinct weak words that tag any length.
	weakMaxTokens = 2
	weakMinHits   = 2
)

// Rule order is the tie-break order of equal scores. The first five domain
// rules replay text.DetectQueryDomain's priority (wordpress, claude, repo,
// model, libdocs) so the legacy single label is always the top tag.
// Lexicon entries are tuning that ships with a release (plan D8); every
// change must keep the golden set green.
var rules = []rule{
	{
		tag:      TagCodeWordPress,
		tokens:   []string{"wordpress", "gutenberg", "woocommerce", "add_action", "add_filter", "do_action", "apply_filters", "the_content", "the_title", "have_posts", "the_loop", "register_post_type", "register_taxonomy"},
		prefixes: []string{"wp_", "get_post", "shortcode"},
		phrases:  compilePhrases([]string{"wp cli", "wp rest api", "wp json"}),
	},
	{
		tag:    TagCodeClaude,
		tokens: []string{"pretooluse", "posttooluse"},
		phrases: compilePhrases([]string{
			"claude code", "anthropic plugin*", "claude md", "claude hook*", "claude skill*", "claude command*",
			"knowledge work plugins",
		}),
	},
	{
		tag:    TagCodeRepo,
		tokens: []string{"альтернативы"},
		phrases: compilePhrases([]string{
			"library for", "package for", "github repo*", "find repo*", "recommend library", "best library",
			"suggest package", "npm package for", "go module for", "pip package for", "crate for", "найди репо*",
			"alternatives to",
		}),
	},
	{
		tag:    TagCodeModel,
		tokens: []string{"huggingface"},
		phrases: compilePhrases([]string{
			"hugging face", "hf model*", "hf dataset*", "найди модель", "найти модель", "модель для", "лучшую модель",
			"model for", "best model for", "find model*", "речевая модель", "speech model*", "vision model*",
			"language model for", "gguf model*", "quantized model*", "локальная llm", "local llm*", "hf hub",
			"hub model*", "open source model*",
		}),
	},
	// TagCodeLibDocs is decided by the library list (libs.go), not a rule here.
	{
		tag:    TagFinance,
		tokens: []string{"nasdaq", "nyse", "etf", "etfs", "forex", "bitcoin", "ethereum", "биткоин", "форекс", "акции", "акций", "дивиденды", "dividend", "dividends", "облигации", "биржа", "биржи", "ipo"},
		phrases: compilePhrases([]string{
			"stock price*", "stock market", "exchange rate*", "курс доллара", "курс евро", "курс валют", "курс рубля",
			"s&p 500", "sp 500", "interest rate*", "ключевая ставка",
		}),
		weak: []string{"stock", "stocks", "invest", "investing", "investment", "курс", "рынок", "инвестиции", "market", "earnings"},
	},
	{
		tag:      TagSPB,
		tokens:   []string{"спб", "питер", "питере", "питера", "spb", "petersburg"},
		prefixes: []string{"петербург", "санкт"},
	},
	{
		tag:    TagAcademic,
		tokens: []string{"arxiv", "pubmed", "doi", "preprint", "preprints", "диссертация", "диссертации"},
		phrases: compilePhrases([]string{
			"google scholar", "peer reviewed", "literature review", "systematic review", "meta analysis",
		}),
		weak: []string{"paper", "papers", "journal", "thesis", "study", "research", "исследование", "исследования"},
	},
	{
		tag:      TagSocial,
		tokens:   []string{"reddit", "subreddit", "twitter", "tweet", "tweets", "instagram", "tiktok", "youtube", "ютуб", "твиттер", "инстаграм"},
		prefixes: []string{"твит"},
	},
	{
		tag:      TagNews,
		tokens:   []string{"сегодня", "погода"},
		prefixes: []string{"новост"},
		weak:     []string{"news", "breaking", "latest", "today", "weather"},
	},
	{
		tag:     TagShopping,
		tokens:  []string{"купить", "скидки", "промокод"},
		phrases: compilePhrases([]string{"where to buy", "for sale"}),
		weak:    []string{"buy", "cheap", "deals", "discount", "coupon", "sale", "shop"},
	},
	{
		tag:     TagNavigational,
		phrases: compilePhrases([]string{"official site", "sign in"}),
		weak:    []string{"login"},
	},
	{
		tag:     TagLocal,
		tokens:  []string{"nearby", "directions", "рядом"},
		phrases: compilePhrases([]string{"near me", "opening hours"}),
	},
}

// lib is one library the docs lookup can resolve. Order is the legacy
// text.ExtractLibraryName order: the first matching entry names the library.
type lib struct {
	name string
	term phrase
	// ambiguous names are also ordinary words (gin, echo, fiber, ent, bun,
	// express, ...) and only count with a context token from libContext.
	ambiguous bool
}

// libContext are tokens that make an ambiguous library name unambiguous.
var libContext = []string{
	"go", "golang", "js", "javascript", "typescript", "ts", "node", "nodejs", "npm", "python", "pip", "rust", "cargo",
	"crate", "framework", "library", "package", "module", "middleware", "router", "handler", "docs", "documentation",
	"api", "install", "orm", "cli",
}

// libEntries lists term -> canonical name in legacy order. A multi-word term
// ("express js") is never ambiguous.
//
//nolint:goconst // lexicon data table: canonical names repeat by design
var libEntries = []struct {
	term, name string
	ambiguous  bool // a bare word that is also ordinary English: needs libContext
}{
	{"next js", "next.js", false}, {"nextjs", "next.js", false},
	{"react native", "react-native", false},
	{"react", "react", false}, {"reactjs", "react", false}, {"vue js", "vue", false}, {"vuejs", "vue", false}, {"vue", "vue", false},
	{"angular", "angular", false}, {"svelte", "svelte", false}, {"solid js", "solid", false},
	{"express js", "express", false}, {"express", "express", true},
	{"nestjs", "nestjs", false}, {"nuxt", "nuxt", false}, {"remix", "remix", true},
	{"tailwindcss", "tailwindcss", false}, {"tailwind", "tailwindcss", false},
	{"prisma", "prisma", false}, {"drizzle", "drizzle-orm", false},
	{"zod", "zod", false}, {"trpc", "trpc", false},
	{"playwright", "playwright", false}, {"puppeteer", "puppeteer", false},
	{"jest", "jest", false}, {"vitest", "vitest", false}, {"cypress", "cypress", false},
	{"webpack", "webpack", false}, {"vite", "vite", false}, {"esbuild", "esbuild", false},
	{"three js", "three.js", false}, {"threejs", "three.js", false}, {"d3 js", "d3", false}, {"d3", "d3", false},
	{"socket io", "socket.io", false}, {"axios", "axios", false},
	{"tanstack", "tanstack-query", false}, {"react query", "tanstack-query", false},
	{"zustand", "zustand", false}, {"jotai", "jotai", false}, {"redux", "redux", false},
	{"shadcn", "shadcn-ui", false}, {"radix", "radix-ui", true},
	{"astro", "astro", true}, {"gatsby", "gatsby", false},
	{"deno", "deno", false}, {"bun", "bun", true},
	{"hono", "hono", false}, {"fastify", "fastify", false}, {"koa", "koa", true},
	{"fastapi", "fastapi", false}, {"django", "django", false}, {"flask", "flask", true},
	{"sqlalchemy", "sqlalchemy", false}, {"pydantic", "pydantic", false},
	{"celery", "celery", false}, {"pytest", "pytest", false},
	{"langchain", "langchain", false}, {"llamaindex", "llama-index", false},
	{"pandas", "pandas", false}, {"numpy", "numpy", false}, {"scipy", "scipy", false},
	{"pytorch", "pytorch", false}, {"tensorflow", "tensorflow", false},
	{"scikit learn", "scikit-learn", false}, {"sklearn", "scikit-learn", false},
	{"matplotlib", "matplotlib", false}, {"streamlit", "streamlit", false},
	{"httpx", "httpx", false}, {"aiohttp", "aiohttp", false},
	{"beautifulsoup", "beautifulsoup4", false}, {"scrapy", "scrapy", false},
	{"gin", "gin-gonic", true}, {"gin gonic", "gin-gonic", false},
	{"echo", "echo", true}, {"fiber", "fiber", true},
	{"gorm", "gorm", false}, {"ent", "ent", true},
	{"cobra", "cobra", true}, {"viper", "viper", true},
	{"tokio", "tokio", false}, {"actix", "actix-web", false}, {"axum", "axum", false},
	{"serde", "serde", false}, {"reqwest", "reqwest", false},
	{"supabase", "supabase", false}, {"firebase", "firebase", false},
	{"mongodb", "mongodb", false}, {"mongoose", "mongoose", false},
	{"redis", "redis", false}, {"elasticsearch", "elasticsearch", false},
	{"docker", "docker", false}, {"kubernetes", "kubernetes", false}, {"k8s", "kubernetes", false},
	{"terraform", "terraform", false}, {"pulumi", "pulumi", false},
	{"htmx", "htmx", false}, {"alpine js", "alpinejs", false}, {"alpinejs", "alpinejs", false},
	{"graphql", "graphql", false}, {"apollo", "apollo-client", true},
	{"stripe", "stripe", false}, {"auth0", "auth0", false},
}

var libs = buildLibs()

func buildLibs() []lib {
	out := make([]lib, len(libEntries))
	for i, e := range libEntries {
		term := compilePhrase(e.term)
		out[i] = lib{name: e.name, term: term, ambiguous: e.ambiguous && len(term.words) == 1}
	}
	return out
}

// libraryName returns the canonical library named in v, or "".
func libraryName(v view) string {
	ctx := -1 // lazily computed: 0 no context token, 1 present
	for _, l := range libs {
		if !v.hasPhrase(l.term) {
			continue
		}
		if l.ambiguous {
			if ctx < 0 {
				ctx = 0
				if v.anyToken(libContext) {
					ctx = 1
				}
			}
			if ctx == 0 {
				continue
			}
		}
		return l.name
	}
	return ""
}
