package main

import (
	"bytes"
	"context"
	"embed"
	"errors"
	"fmt"
	"html"
	"io"
	"log"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/controller"
	"github.com/QuantumNous/new-api/i18n"
	"github.com/QuantumNous/new-api/logger"
	"github.com/QuantumNous/new-api/middleware"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/oauth"
	"github.com/QuantumNous/new-api/pkg/jsplugin"
	perfmetrics "github.com/QuantumNous/new-api/pkg/perf_metrics"
	"github.com/QuantumNous/new-api/pkg/wsmanager"
	"github.com/QuantumNous/new-api/relay"
	kitutil "github.com/QuantumNous/new-api/relaykit/relayconvert/kitutil"
	"github.com/QuantumNous/new-api/router"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/service/authz"
	_ "github.com/QuantumNous/new-api/setting/performance_setting"
	"github.com/QuantumNous/new-api/setting/ratio_setting"

	"github.com/bytedance/gopkg/util/gopool"
	"github.com/gin-gonic/gin"
	"github.com/joho/godotenv"
	htmltokenizer "golang.org/x/net/html"

	_ "net/http/pprof"
)

//go:embed web/dist
var buildFS embed.FS

//go:embed web/dist/index.html
var indexPage []byte

func main() {
	if len(os.Args) > 1 && os.Args[1] == "plugin" {
		os.Exit(jsplugin.RunCLI(os.Args[2:], os.Stdout, os.Stderr))
	}
	startTime := time.Now()
	kitutil.SetLogging(common.SysLog, func(message string) {
		logger.LogError(nil, message)
	})
	kitutil.SetSystemErrorLogging(common.SysError)

	err := InitResources()
	if err != nil {
		common.FatalLog("failed to initialize resources: " + err.Error())
		return
	}

	common.SysLog("New API " + common.Version + " started")
	if os.Getenv("GIN_MODE") != "debug" {
		gin.SetMode(gin.ReleaseMode)
	}
	if common.DebugEnabled {
		common.SysLog("running in debug mode")
	}

	kitutil.Debug.Store(common.DebugEnabled)

	model.InitAsyncConsumeLogger()
	defer func() {
		logCtx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		if err := model.StopAsyncConsumeLogger(logCtx); err != nil {
			common.SysError(err.Error() + "; pending consume logs may be lost on exit")
			// Do not close a connection while the log worker is still using it.
			return
		}
		err := model.CloseDB()
		if err != nil {
			common.FatalLog("failed to close database: " + err.Error())
		}
	}()

	if common.RedisEnabled {
		// for compatibility with old versions
		common.MemoryCacheEnabled = true
	}
	if common.MemoryCacheEnabled {
		common.SysLog("memory cache enabled")
		common.SysLog(fmt.Sprintf("sync frequency: %d seconds", common.SyncFrequency))

		// Add panic recovery and retry for InitChannelCache
		func() {
			defer func() {
				if r := recover(); r != nil {
					common.SysLog(fmt.Sprintf("InitChannelCache panic: %v, retrying once", r))
					// Retry once
					_, _, fixErr := model.FixAbility()
					if fixErr != nil {
						common.FatalLog(fmt.Sprintf("InitChannelCache failed: %s", fixErr.Error()))
					}
				}
			}()
			model.InitChannelCache()
		}()

		go model.SyncChannelCache(common.SyncFrequency)
	}
	wsmanager.StartSubscriber(context.Background())

	// Warm pricing after channel cache initialization so Advanced Custom
	// endpoint inference can read cached route settings on first request.
	model.GetPricing()

	// 热更新配置
	go model.SyncOptions(common.SyncFrequency)
	go controller.SyncTaskPlugins()

	// 周期性重载授权策略，保证多节点/多 master 部署下权限变更能传播到每个实例
	go authz.StartPolicySync(common.SyncFrequency)

	// 数据看板
	go model.UpdateQuotaData()

	if os.Getenv("CHANNEL_UPDATE_FREQUENCY") != "" {
		frequency, err := strconv.Atoi(os.Getenv("CHANNEL_UPDATE_FREQUENCY"))
		if err != nil {
			common.FatalLog("failed to parse CHANNEL_UPDATE_FREQUENCY: " + err.Error())
		}
		go controller.AutomaticallyUpdateChannels(frequency)
	}

	// Codex credential auto-refresh check every 10 minutes, refresh when expires within 1 day
	service.StartCodexCredentialAutoRefreshTask()

	// Subscription quota reset task (daily/weekly/monthly/custom)
	service.StartSubscriptionQuotaResetTask()

	// Report this process as a system instance so the System Info page can show
	// all currently alive nodes in multi-instance deployments.
	service.StartSystemInstanceReporter()

	// Wire task polling adaptor factory (breaks service -> relay import cycle).
	// Must run before the system task runner starts: the async_task_poll handler
	// calls service.RunTaskPollingOnce, which needs this factory set.
	service.GetTaskAdaptorFunc = func(platform constant.TaskPlatform) service.TaskPollingAdaptor {
		a := relay.GetTaskAdaptor(platform)
		if a == nil {
			return nil
		}
		return a
	}

	// Register the periodic channel test, upstream model update, and async task
	// polling (Midjourney / Suno / video) jobs as scheduled system tasks
	// (DB-lease dedup across masters + run history), then start the runner that
	// schedules and executes them. Master-only execution and the UpdateTask
	// switch are enforced inside the runner and each handler's Enabled().
	controller.RegisterScheduledSystemTasks()

	if os.Getenv("BATCH_UPDATE_ENABLED") == "true" {
		common.BatchUpdateEnabled = true
		common.SysLog("batch update enabled with interval " + strconv.Itoa(common.BatchUpdateInterval) + "s")
		model.InitBatchUpdater()
	}

	if os.Getenv("ENABLE_PPROF") == "true" {
		gopool.Go(func() {
			log.Println(http.ListenAndServe("0.0.0.0:8005", nil))
		})
		go common.Monitor()
		common.SysLog("pprof enabled")
	}

	err = common.StartPyroScope()
	if err != nil {
		common.SysError(fmt.Sprintf("start pyroscope error : %v", err))
	}

	// Initialize HTTP server
	server := gin.New()
	if err := middleware.ConfigureTrustedProxies(server); err != nil {
		common.FatalLog("failed to configure trusted proxies: " + err.Error())
		return
	}
	server.Use(gin.CustomRecovery(func(c *gin.Context, err any) {
		common.SysLog(fmt.Sprintf("panic detected: %v", err))
		c.JSON(http.StatusInternalServerError, gin.H{
			"error": gin.H{
				"message": fmt.Sprintf("Panic detected, error: %v. Please submit a issue here: https://github.com/Calcium-Ion/new-api", err),
				"type":    "new_api_panic",
			},
		})
	}))
	// This will cause SSE not to work!!!
	//server.Use(gzip.Gzip(gzip.DefaultCompression))
	server.Use(middleware.RequestId())
	server.Use(middleware.Version())
	server.Use(middleware.I18n())
	middleware.SetUpLogger(server)
	InjectUmamiAnalytics()
	InjectGoogleAnalytics()
	indexPage = renderIndexPage(indexPage)

	// 设置路由
	router.SetRouter(server, router.WebAssets{
		BuildFS:   buildFS,
		IndexPage: indexPage,
	})
	controller.RegisterQualityTests(server)
	// Start scheduled jobs after all handlers, including quality tests, are registered.
	service.StartSystemTaskRunner()
	var port = os.Getenv("PORT")
	if port == "" {
		port = strconv.Itoa(*common.Port)
	}

	srv := &http.Server{
		Addr:        ":" + port,
		Handler:     server,
		ConnContext: common.ConnectionDiagnosticsContext,
	}
	listener, err := net.Listen("tcp", srv.Addr)
	if err != nil {
		common.FatalLog("failed to listen for HTTP requests: " + err.Error())
		return
	}

	go func() {
		if err := srv.Serve(common.WithConnectionDiagnostics(listener)); err != nil && !errors.Is(err, http.ErrServerClosed) {
			common.FatalLog("failed to start HTTP server: " + err.Error())
		}
	}()

	time.Sleep(100 * time.Millisecond)

	common.LogStartupSuccess(startTime, port)

	quit := make(chan os.Signal, 1)
	signal.Notify(quit, syscall.SIGINT, syscall.SIGTERM)
	sig := <-quit
	common.SysLog(fmt.Sprintf("received signal: %v, shutting down...", sig))

	// SSE streams may run for minutes; give them time to finish before forced exit
	shutdownTimeout := time.Duration(common.GetEnvOrDefault("SHUTDOWN_TIMEOUT_SECONDS", 120)) * time.Second
	ctx, cancel := context.WithTimeout(context.Background(), shutdownTimeout)
	defer cancel()
	if err := srv.Shutdown(ctx); err != nil {
		common.SysError(fmt.Sprintf("server forced to shutdown: %v", err))
	}
	// 内存中的看板数据保存入库，避免重启丢失未落库数据 (issue #5679)
	if common.DataExportEnabled {
		model.SaveQuotaDataCache()
	}
	common.SysLog("server exited")
}

const defaultBrandDescription = "Unified AI API gateway supporting OpenAI, Anthropic Claude, Google Gemini, DeepSeek, and Grok with zero data retention and pay-as-you-go billing."

const defaultBrandKeywords = "AI API Gateway, OpenAI API, Anthropic Claude API, Gemini API, DeepSeek API, LLM Gateway, Unified AI API, Prompt Cache"

var legacyBrandMetadataNames = map[string]struct{}{
	"title":               {},
	"description":         {},
	"keywords":            {},
	"robots":              {},
	"og:type":             {},
	"og:site_name":        {},
	"og:title":            {},
	"og:description":      {},
	"og:url":              {},
	"og:image":            {},
	"twitter:card":        {},
	"twitter:title":       {},
	"twitter:description": {},
	"twitter:image":       {},
}

func isValidPreviewURL(parsed *url.URL) bool {
	return parsed != nil && parsed.Hostname() != "" && parsed.User == nil &&
		(strings.EqualFold(parsed.Scheme, "http") || strings.EqualFold(parsed.Scheme, "https"))
}

// buildBrandJSONLD 生成用于搜索引擎与 AI 检索的 Schema.org 结构化数据。
func buildBrandJSONLD(name, siteURL, logoURL string) string {
	app := map[string]any{
		"@type":               "SoftwareApplication",
		"name":                name,
		"description":         defaultBrandDescription,
		"applicationCategory": "DeveloperApplication",
		"operatingSystem":     "Any",
		"offers": map[string]any{
			"@type":         "Offer",
			"price":         "0",
			"priceCurrency": "USD",
		},
	}
	website := map[string]any{
		"@type":       "WebSite",
		"name":        name,
		"description": defaultBrandDescription,
	}
	if siteURL != "" {
		app["url"] = siteURL + "/"
		website["url"] = siteURL + "/"
	}
	if logoURL != "" {
		app["image"] = logoURL
	}
	payload := map[string]any{
		"@context": "https://schema.org",
		"@graph":   []any{website, app},
	}
	raw, err := common.Marshal(payload)
	if err != nil {
		return ""
	}
	// 防止 JSON 内容中出现 </script> 闭合标签导致 HTML 注入
	safe := strings.ReplaceAll(string(raw), "<", `\u003c`)
	return strings.ReplaceAll(safe, ">", `\u003e`)
}

// renderIndexPage renders the shell with the configured brand at startup. A
// renamed site takes effect after the next restart, which preserves the
// existing /index.html one-week cache policy.
func renderIndexPage(page []byte) []byte {
	common.OptionMapRWMutex.RLock()
	name := strings.TrimSpace(common.SystemName)
	logo := strings.TrimSpace(common.Logo)
	// Read the configured option instead of the package default, which is a
	// localhost placeholder on a fresh install and must not become og:url.
	serverAddress := strings.TrimRight(strings.TrimSpace(common.OptionMap["ServerAddress"]), "/")
	common.OptionMapRWMutex.RUnlock()

	if name == "" {
		name = "New API"
	}
	pageName := html.EscapeString(name)
	brandDescription := html.EscapeString(defaultBrandDescription)

	// Preview metadata needs an absolute site URL; an admin may also enter a
	// bare host for other features, which must not become a broken og:url.
	var siteURL string
	if parsed, err := url.Parse(serverAddress); err == nil && isValidPreviewURL(parsed) {
		parsed.RawQuery, parsed.Fragment = "", ""
		siteURL = strings.TrimRight(parsed.String(), "/")
	}

	// Chat clients only fetch absolute image URLs, so resolve the configured
	// logo against the site address. Data URIs are not usable as previews.
	var pageLogo string
	if parsed, err := url.Parse(logo); err == nil && isValidPreviewURL(parsed) {
		pageLogo = parsed.String()
	} else if logo != "" && siteURL != "" {
		if base, err := url.Parse(siteURL + "/"); err == nil {
			if ref, err := url.Parse(logo); err == nil {
				if ref.Scheme == "" && ref.Host == "" {
					if resolved := base.ResolveReference(ref); isValidPreviewURL(resolved) {
						pageLogo = resolved.String()
					}
				}
			}
		}
	}
	rawLogo := pageLogo
	pageLogo = html.EscapeString(pageLogo)

	var meta strings.Builder
	meta.WriteString("<!--brand-meta-->\n")
	meta.WriteString("<title>" + pageName + "</title>\n")
	meta.WriteString(`<meta name="title" content="` + pageName + `" />` + "\n")
	meta.WriteString(`<meta name="description" content="` + brandDescription + `" />` + "\n")
	meta.WriteString(`<meta name="keywords" content="` + defaultBrandKeywords + `" />` + "\n")
	meta.WriteString(`<meta name="robots" content="index, follow" />` + "\n")
	meta.WriteString(`<link rel="alternate" type="text/plain" href="/llms.txt" title="LLMs.txt" />` + "\n")
	if siteURL != "" {
		meta.WriteString(`<link rel="canonical" href="` + html.EscapeString(siteURL) + `/" />` + "\n")
	}
	meta.WriteString(`<meta property="og:type" content="website" />` + "\n")
	meta.WriteString(`<meta property="og:site_name" content="` + pageName + `" />` + "\n")
	meta.WriteString(`<meta property="og:title" content="` + pageName + `" />` + "\n")
	meta.WriteString(`<meta property="og:description" content="` + brandDescription + `" />` + "\n")
	if siteURL != "" {
		meta.WriteString(`<meta property="og:url" content="` + html.EscapeString(siteURL) + `/" />` + "\n")
	}
	if pageLogo != "" {
		meta.WriteString(`<meta property="og:image" content="` + pageLogo + `" />` + "\n")
		meta.WriteString(`<meta name="twitter:image" content="` + pageLogo + `" />` + "\n")
	}
	meta.WriteString(`<meta name="twitter:card" content="summary" />` + "\n")
	meta.WriteString(`<meta name="twitter:title" content="` + pageName + `" />` + "\n")
	meta.WriteString(`<meta name="twitter:description" content="` + brandDescription + `" />` + "\n")
	if jsonLD := buildBrandJSONLD(name, siteURL, rawLogo); jsonLD != "" {
		meta.WriteString(`<script type="application/ld+json" data-seo-managed="server">` + jsonLD + `</script>` + "\n")
	}
	meta.WriteString("<!--/brand-meta-->")

	const startMarker = "<!--brand-meta-->"
	const endMarker = "<!--/brand-meta-->"
	rendered := string(page)
	before, rest, found := strings.Cut(rendered, startMarker)
	if found {
		if _, after, closed := strings.Cut(rest, endMarker); closed {
			return []byte(before + meta.String() + after)
		}
	}

	// Fallback for shells built before the brand marker existed. Remove the
	// legacy metadata before inserting the complete block so preview clients do
	// not see duplicate title or description tags.
	legacy := strings.ReplaceAll(rendered, startMarker, "")
	legacy = strings.ReplaceAll(legacy, endMarker, "")
	if strings.Contains(strings.ToLower(legacy), "</head>") {
		legacy = stripLegacyBrandMetadata(legacy)
		headEnd := strings.Index(strings.ToLower(legacy), "</head>")
		return []byte(legacy[:headEnd] + meta.String() + "\n" + legacy[headEnd:])
	}

	// Keep the fallback useful for minimal test shells and partially generated
	// pages that do not contain a head element.
	legacy = strings.ReplaceAll(legacy, "<title>New API</title>", "<title>"+pageName+"</title>")
	legacy = strings.ReplaceAll(legacy, `<meta name="title" content="New API" />`, `<meta name="title" content="`+pageName+`" />`)
	return []byte(legacy)
}

func stripLegacyBrandMetadata(page string) string {
	tokenizer := htmltokenizer.NewTokenizer(strings.NewReader(page))
	var stripped strings.Builder
	stripped.Grow(len(page))

	inHead := false
	skipTitle := false
	for {
		tokenType := tokenizer.Next()
		if tokenType == htmltokenizer.ErrorToken {
			if tokenizer.Err() == io.EOF {
				break
			}
			stripped.Write(tokenizer.Raw())
			break
		}

		// Raw must be copied before inspecting the token because TagName and
		// TagAttr may reuse the tokenizer's internal buffer.
		raw := append([]byte(nil), tokenizer.Raw()...)

		if skipTitle {
			if tokenType == htmltokenizer.EndTagToken {
				name, _ := tokenizer.TagName()
				if string(name) == "title" {
					skipTitle = false
				}
			}
			continue
		}

		switch tokenType {
		case htmltokenizer.StartTagToken, htmltokenizer.SelfClosingTagToken:
			name, hasAttr := tokenizer.TagName()
			switch string(name) {
			case "head":
				inHead = tokenType == htmltokenizer.StartTagToken
			case "title":
				if inHead && tokenType == htmltokenizer.StartTagToken {
					skipTitle = true
					continue
				}
			case "meta":
				if inHead && hasAttr && isLegacyBrandMeta(tokenizer) {
					continue
				}
			}
		case htmltokenizer.EndTagToken:
			name, _ := tokenizer.TagName()
			if string(name) == "head" {
				inHead = false
			}
		}

		stripped.Write(raw)
	}

	return stripped.String()
}

func isLegacyBrandMeta(tokenizer *htmltokenizer.Tokenizer) bool {
	for {
		key, value, moreAttr := tokenizer.TagAttr()
		if string(key) == "name" || string(key) == "property" {
			if _, ok := legacyBrandMetadataNames[strings.ToLower(string(value))]; ok {
				return true
			}
		}
		if !moreAttr {
			return false
		}
	}
}

func InjectUmamiAnalytics() {
	analyticsInjectBuilder := &strings.Builder{}
	if os.Getenv("UMAMI_WEBSITE_ID") != "" {
		umamiSiteID := os.Getenv("UMAMI_WEBSITE_ID")
		umamiScriptURL := os.Getenv("UMAMI_SCRIPT_URL")
		if umamiScriptURL == "" {
			umamiScriptURL = "https://analytics.umami.is/script.js"
		}
		analyticsInjectBuilder.WriteString("<script defer src=\"")
		analyticsInjectBuilder.WriteString(umamiScriptURL)
		analyticsInjectBuilder.WriteString("\" data-website-id=\"")
		analyticsInjectBuilder.WriteString(umamiSiteID)
		analyticsInjectBuilder.WriteString("\"></script>")
	}
	analyticsInjectBuilder.WriteString("<!--Umami QuantumNous-->\n")
	analyticsInject := []byte(analyticsInjectBuilder.String())
	placeholder := []byte("<!--umami-->\n")
	indexPage = bytes.ReplaceAll(indexPage, placeholder, analyticsInject)
}

func InjectGoogleAnalytics() {
	analyticsInjectBuilder := &strings.Builder{}
	if os.Getenv("GOOGLE_ANALYTICS_ID") != "" {
		gaID := os.Getenv("GOOGLE_ANALYTICS_ID")
		// Google Analytics 4 (gtag.js)
		analyticsInjectBuilder.WriteString("<script async src=\"https://www.googletagmanager.com/gtag/js?id=")
		analyticsInjectBuilder.WriteString(gaID)
		analyticsInjectBuilder.WriteString("\"></script>")
		analyticsInjectBuilder.WriteString("<script>")
		analyticsInjectBuilder.WriteString("window.dataLayer = window.dataLayer || [];")
		analyticsInjectBuilder.WriteString("function gtag(){dataLayer.push(arguments);}")
		analyticsInjectBuilder.WriteString("gtag('js', new Date());")
		analyticsInjectBuilder.WriteString("gtag('config', '")
		analyticsInjectBuilder.WriteString(gaID)
		analyticsInjectBuilder.WriteString("');")
		analyticsInjectBuilder.WriteString("</script>")
	}
	analyticsInjectBuilder.WriteString("<!--Google Analytics QuantumNous-->\n")
	analyticsInject := []byte(analyticsInjectBuilder.String())
	placeholder := []byte("<!--Google Analytics-->\n")
	indexPage = bytes.ReplaceAll(indexPage, placeholder, analyticsInject)
}

func InitResources() error {
	// Initialize resources here if needed
	// This is a placeholder function for future resource initialization
	err := godotenv.Load(".env")
	if err != nil {
		if common.DebugEnabled {
			common.SysLog("No .env file found, using default environment variables. If needed, please create a .env file and set the relevant variables.")
		}
	}

	// 加载环境变量
	common.InitEnv()

	logger.SetupLogger()

	// Initialize model settings
	ratio_setting.InitRatioSettings()

	service.InitHttpClient()

	service.InitTokenEncoders()

	// Initialize SQL Database
	err = model.InitDB()
	if err != nil {
		common.FatalLog("failed to initialize database: " + err.Error())
		return err
	}
	if err = authz.Init(model.DB); err != nil {
		common.FatalLog("failed to initialize authorization: " + err.Error())
		return err
	}
	if common.PasswordLoginEncryptionEnabled {
		if err = model.InitPasswordEncryption(); err != nil {
			common.FatalLog("failed to initialize password encryption: " + err.Error())
			return err
		}
	}

	model.CheckSetup()

	// Initialize options, should after model.InitDB()
	if common.IsMasterNode {
		if err := model.MigrateRetiredFrontendOptions(); err != nil {
			common.SysError("failed to migrate retired frontend options: " + err.Error())
		}
	}
	model.InitOptionMap()

	// 清理旧的磁盘缓存文件
	common.CleanupOldCacheFiles()

	// Initialize SQL Database
	err = model.InitLogDB()
	if err != nil {
		return err
	}

	// Initialize Redis
	err = common.InitRedisClient()
	if err != nil {
		return err
	}

	perfmetrics.Init()

	// 启动系统监控
	common.StartSystemMonitor()

	// Initialize i18n
	err = i18n.Init()
	if err != nil {
		common.SysError("failed to initialize i18n: " + err.Error())
		// Don't return error, i18n is not critical
	} else {
		common.SysLog("i18n initialized with languages: " + strings.Join(i18n.SupportedLanguages(), ", "))
	}
	// Register user language loader for lazy loading
	i18n.SetUserLangLoader(model.GetUserLanguage)

	// Load custom OAuth providers from database
	err = oauth.LoadCustomProviders()
	if err != nil {
		common.SysError("failed to load custom OAuth providers: " + err.Error())
		// Don't return error, custom OAuth is not critical
	}

	service.StartAuthArtifactCleanup()

	return nil
}
