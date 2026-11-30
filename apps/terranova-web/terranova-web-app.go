package main

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"

	octopus "github.com/OctopusDeploy/openfeature-provider-go"
	"github.com/open-feature/go-sdk/openfeature"
)

// Feature flag slugs, as created in Octopus (Project > Feature Flags).
const (
	flagNewCheckout   = "new-checkout-flow"
	flagHolidayBanner = "holiday-banner"
)

var flagSlugs = []string{flagNewCheckout, flagHolidayBanner}

var (
	client  *openfeature.Client
	logger  = slog.New(slog.NewTextHandler(os.Stdout, nil))
	tenant  = envOrDefault("TERRANOVA_TENANT", "unknown")
	envName = envOrDefault("TERRANOVA_ENVIRONMENT", "unknown")
	version = envOrDefault("TERRANOVA_VERSION", "dev")

	lastMu    sync.Mutex
	lastState = map[string]bool{}
)

func envOrDefault(key, fallback string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return fallback
}

func initFeatureFlags() {
	clientID := strings.TrimSpace(os.Getenv("OCTOPUS_FEATURE_FLAGS_CLIENT_IDENTIFIER"))
	if clientID == "" {
		logger.Warn("no feature flags client identifier set, all flags use their defaults")
		client = openfeature.NewDefaultClient()
		return
	}

	metadata, err := octopus.NewProductMetadataWithVersion("terranova-web", version)
	if err != nil {
		logger.Error("invalid product metadata", "error", err)
		os.Exit(1)
	}

	config := octopus.NewFeatureConfiguration(clientID, metadata)
	config.CacheDuration = 30 * time.Second
	config.Logger = logger.With("component", "octopus-feature-flags")

	provider, err := octopus.NewFeatureProvider(config)
	if err != nil {
		logger.Error("could not create feature flag provider", "error", err)
		os.Exit(1)
	}
	if err := openfeature.SetProviderAndWait(provider); err != nil {
		logger.Error("feature flag provider failed to start", "error", err)
	}
	client = openfeature.NewDefaultClient()
}

func flagEnabled(ctx context.Context, slug string) bool {
	enabled, _ := client.BooleanValue(ctx, slug, false, openfeature.EvaluationContext{})
	return enabled
}

// logFlagStates logs every flag on startup, then only flags that changed.
// Flags change in Octopus without a redeploy, so this shows the switch in the pod logs.
func logFlagStates(ctx context.Context, startup bool) {
	lastMu.Lock()
	defer lastMu.Unlock()
	for _, slug := range flagSlugs {
		enabled := flagEnabled(ctx, slug)
		previous, seen := lastState[slug]
		if startup || !seen {
			logger.Info("feature flag evaluated", "flag", slug, "enabled", enabled, "tenant", tenant, "environment", envName)
		} else if previous != enabled {
			logger.Info("feature flag changed", "flag", slug, "from", previous, "to", enabled, "tenant", tenant, "environment", envName)
		}
		lastState[slug] = enabled
	}
}

func checkoutHandler(w http.ResponseWriter, r *http.Request) {
	if flagEnabled(r.Context(), flagNewCheckout) {
		logger.Info("checkout served", "flow", "v2-one-page", "tenant", tenant)
		fmt.Fprintf(w, "Terranova checkout v2 (one page) for %s.\n", tenant)
		return
	}
	logger.Info("checkout served", "flow", "v1-classic", "tenant", tenant)
	fmt.Fprintf(w, "Terranova checkout v1 (classic, 3 steps) for %s.\n", tenant)
}

func indexHandler(w http.ResponseWriter, r *http.Request) {
	if flagEnabled(r.Context(), flagHolidayBanner) {
		fmt.Fprintf(w, "*** Holiday sale on now! ***\n")
	}
	fmt.Fprintf(w, "I am an application running in Kubernetes for tenant %s (%s).\n", tenant, envName)
}

func healthHandler(w http.ResponseWriter, r *http.Request) {
	w.WriteHeader(http.StatusOK)
	fmt.Fprint(w, "ok")
}

func main() {
	logger.Info("terranova-web starting", "port", 8080, "tenant", tenant, "environment", envName, "version", version)

	initFeatureFlags()
	defer openfeature.Shutdown()

	ctx := context.Background()
	logFlagStates(ctx, true)
	go func() {
		for range time.Tick(30 * time.Second) {
			logFlagStates(ctx, false)
		}
	}()

	http.HandleFunc("/", indexHandler)
	http.HandleFunc("/checkout", checkoutHandler)
	http.HandleFunc("/healthz", healthHandler)
	if err := http.ListenAndServe(":8080", nil); err != nil {
		logger.Error("server stopped", "error", err)
		os.Exit(1)
	}
}
