package main

import (
	"context"
	"flag"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"cloud.google.com/go/profiler"
	adminserver "github.com/interuss/dss/pkg/admin/server"
	"github.com/interuss/dss/pkg/api"
	apiauxv1 "github.com/interuss/dss/pkg/api/auxv1"
	apiridv1 "github.com/interuss/dss/pkg/api/ridv1"
	apiridv2 "github.com/interuss/dss/pkg/api/ridv2"
	apiscdv1 "github.com/interuss/dss/pkg/api/scdv1"
	apiversioningv1 "github.com/interuss/dss/pkg/api/versioningv1"
	"github.com/interuss/dss/pkg/auth"
	aux "github.com/interuss/dss/pkg/aux_"
	auxrepos "github.com/interuss/dss/pkg/aux_/repos"
	auxs "github.com/interuss/dss/pkg/aux_/store"
	"github.com/interuss/dss/pkg/build"
	dsserr "github.com/interuss/dss/pkg/errors"
	"github.com/interuss/dss/pkg/logging"
	"github.com/interuss/dss/pkg/raftstore"
	"github.com/interuss/dss/pkg/raftstore/consensus"
	ridrepos "github.com/interuss/dss/pkg/rid/repos"
	rid_v1 "github.com/interuss/dss/pkg/rid/server/v1"
	rid_v2 "github.com/interuss/dss/pkg/rid/server/v2"
	rids "github.com/interuss/dss/pkg/rid/store"
	"github.com/interuss/dss/pkg/scd"
	scdrepos "github.com/interuss/dss/pkg/scd/repos"
	scds "github.com/interuss/dss/pkg/scd/store"
	"github.com/interuss/dss/pkg/store/params"
	storerepos "github.com/interuss/dss/pkg/store/repos"
	"github.com/interuss/dss/pkg/timestamp"
	"github.com/interuss/dss/pkg/version"
	"github.com/interuss/dss/pkg/versioning"
	"github.com/interuss/stacktrace"
	"go.opentelemetry.io/contrib/instrumentation/net/http/otelhttp"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/metric"
	"go.uber.org/zap"
)

var (
	address           = flag.String("addr", ":8080", "Address and port that the service binds to and listens on for incoming connections")
	enableRID         = flag.Bool("enable_rid", true, "Enables the Remote ID API")
	enableSCD         = flag.Bool("enable_scd", false, "Enables the Strategic Conflict Detection API")
	allowHTTPBaseUrls = flag.Bool("allow_http_base_urls", false, "Enables http scheme for Strategic Conflict Detection API")
	enableHTTP        = flag.Bool("enable_http", false, "DEPRECATED (replaced by allow_http_base_urls): Enables http scheme for Strategic Conflict Detection API")
	legacyTimeout     = flag.Duration("server timeout", 10*time.Second, "DEPRECATED (replaced by server_timeout) Default timeout for server calls")
	timeout           = flag.Duration("server_timeout", 10*time.Second, "Default timeout for server calls")
	idleTimeout       = flag.Duration("idle_timeout", 90*time.Second, "Maximum amount of time to wait for the next request on an idle keep-alive connection. Should be greater than the idle timeout of the load balancer in front of the service")
	locality          = flag.String("locality", "", "self-identification string of this DSS instance")
	publicEndpoint    = flag.String("public_endpoint", "", "Public endpoint to access this DSS instance. Must be an absolute URI")

	logFormat               = flag.String("log_format", logging.DefaultFormat, "The log format in {json, console}")
	logLevel                = flag.String("log_level", logging.DefaultLevel.String(), "The log level")
	dumpRequests            = flag.Bool("dump_requests", false, "Log full HTTP request and response (note: will dump sensitive information to logs; intended only for debugging and/or development)")
	profServiceName         = flag.String("gcp_prof_service_name", "", "Service name for the Go profiler")
	enableOpenTelemetry     = flag.Bool("enable_opentelemetry", false, "DEPRECATED (replaced by enable_tracing) Enable tracing")
	enableMetrics           = flag.Bool("enable_metrics", false, "Enable metric endpoint")
	enableTracing           = flag.Bool("enable_tracing", false, "Enable tracing")
	metricsListeningAddress = flag.String("metrics_addr", ":8079", "Address and port that the for the prometheus-compatible metric service binds to and listens on for incoming connections")
	adminSocket             = flag.String("admin_socket", "/run/dss/admin.sock", "Path of the Unix socket on which the admin API (used by dssctl) is served, when the core-service uses the raft store. Its directory is created if needed.")
	adminHandlerTimeout     = flag.Duration("admin_handler_timeout", 7*time.Second, "Timeout of the handlers of the admin API, shorter than server_timeout so that they can respond with the cause of the timeout")

	pkFile                  = flag.String("public_key_files", "", "Path to public Keys to use for JWT decoding, separated by commas.")
	jwksEndpoint            = flag.String("jwks_endpoint", "", "URL pointing to an endpoint serving JWKS")
	jwksKeyIDs              = flag.String("jwks_key_ids", "", "IDs of a set of key in a JWKS, separated by commas")
	legacyKeyRefreshTimeout = flag.Duration("key_refresh_timeout", 1*time.Minute, "DEPRECATED (replaced by jwks_refresh_interval) Cadence at which the keys used for JWT verification are refreshed")
	jwksRefreshInterval     = flag.Duration("jwks_refresh_interval", 1*time.Minute, "Cadence at which the keys used for JWT verification are refreshed")
	jwksKeyTTL              = flag.Duration("jwks_key_ttl", 1*time.Hour, "Maximum duration during which keys that could not be refreshed are still used before shutting down the service")
	jwtAudiences            = flag.String("accepted_jwt_audiences", "", "comma-separated acceptable JWT `aud` claims")
)

func createKeyResolver() (auth.KeyResolver, error) {
	switch {
	case *pkFile != "":
		return &auth.FromFileKeyResolver{
			KeyFiles: strings.Split(*pkFile, ","),
		}, nil
	case *jwksEndpoint != "" && *jwksKeyIDs != "":
		u, err := url.Parse(*jwksEndpoint)
		if err != nil {
			return nil, stacktrace.Propagate(err, "Error parsing JWKS URL")
		}

		return &auth.JWKSResolver{
			Endpoint: u,
			KeyIDs:   strings.Split(*jwksKeyIDs, ","),
		}, nil
	default:
		return nil, stacktrace.NewError("One of --public_key_files, or --jwks_endpoint together with --jwks_key_ids, must be set")
	}
}

func saveOwnMetadata(ctx context.Context, auxStore auxs.Store, locality string, publicEndpoint string) error {
	repo, err := auxStore.Interact(ctx)
	if err != nil {
		return stacktrace.Propagate(err, "Unable to interact with store")
	}

	ctx = timestamp.NewContext(ctx, time.Now())

	err = repo.SaveOwnMetadata(ctx, locality, publicEndpoint)

	if err != nil {
		return stacktrace.Propagate(err, "Unable to store current metadata")
	}

	return nil
}

func createRIDServers(ctx context.Context, ridStore rids.Store, locality string) (*rid_v1.Server, *rid_v2.Server, error) {

	_, err := ridStore.Interact(ctx)
	if err != nil {
		return nil, nil, stacktrace.Propagate(err, "Unable to interact with store")
	}

	if *enableMetrics {
		err = registerRIDMetrics(ridStore)

		if err != nil {
			return nil, nil, stacktrace.Propagate(err, "Unable to setup metrics")
		}
	}

	return &rid_v1.Server{
		Store:             ridStore,
		Locality:          locality,
		AllowHTTPBaseUrls: *allowHTTPBaseUrls,
	}, &rid_v2.Server{
		Store:             ridStore,
		Locality:          locality,
		AllowHTTPBaseUrls: *allowHTTPBaseUrls,
	}, nil
}

func createSCDServer(scdStore scds.Store, logger *zap.Logger) (*scd.Server, error) {

	if *enableMetrics {
		err := registerSCDMetrics(scdStore)

		if err != nil {
			return nil, stacktrace.Propagate(err, "Unable to setup metrics")
		}
	}

	return &scd.Server{
		Store:             scdStore,
		DSSReportHandler:  &scd.JSONLoggingReceivedReportHandler{ReportLogger: logger},
		AllowHTTPBaseUrls: *allowHTTPBaseUrls,
	}, nil
}

func registerRIDMetrics(store rids.Store) error {

	meter := otel.Meter("rid")

	_, err := meter.Int64ObservableUpDownCounter(
		"rid_subscriptions_total",
		metric.WithDescription("Number of rid subscriptions"),
		metric.WithInt64Callback(newCachedObservation(func(ctx context.Context) (int64, error) {
			repo, err := store.Interact(ctx)
			if err != nil {
				return 0, stacktrace.Propagate(err, "Unable to interact with store")
			}
			count, err := repo.CountSubscriptions(ctx)
			return count, err
		})),
	)
	if err != nil {
		return err
	}

	_, err = meter.Int64ObservableUpDownCounter(
		"rid_identification_service_areas_total",
		metric.WithDescription("Number of rid ISAs"),
		metric.WithInt64Callback(newCachedObservation(func(ctx context.Context) (int64, error) {
			repo, err := store.Interact(ctx)
			if err != nil {
				return 0, stacktrace.Propagate(err, "Unable to interact with store")
			}
			count, err := repo.CountISAs(ctx)
			return count, err
		})),
	)

	return err
}

func registerSCDMetrics(store scds.Store) error {

	meter := otel.Meter("scd")

	_, err := meter.Int64ObservableUpDownCounter(
		"scd_subscriptions_total",
		metric.WithDescription("Number of scd subscriptions"),
		metric.WithInt64Callback(newCachedObservation(func(ctx context.Context) (int64, error) {
			repo, err := store.Interact(ctx)
			if err != nil {
				return 0, stacktrace.Propagate(err, "Unable to interact with store")
			}
			count, err := repo.CountSubscriptions(ctx)
			return count, err
		})),
	)
	if err != nil {
		return err
	}
	_, err = meter.Int64ObservableUpDownCounter(
		"scd_operational_intents_total",
		metric.WithDescription("Number of scd operational intents"),
		metric.WithInt64Callback(newCachedObservation(func(ctx context.Context) (int64, error) {
			repo, err := store.Interact(ctx)
			if err != nil {
				return 0, stacktrace.Propagate(err, "Unable to interact with store")
			}
			count, err := repo.CountOperationalIntents(ctx)
			return count, err
		})),
	)
	if err != nil {
		return err
	}
	_, err = meter.Int64ObservableUpDownCounter(
		"scd_constraints_total",
		metric.WithDescription("Number of scd constraints"),
		metric.WithInt64Callback(newCachedObservation(func(ctx context.Context) (int64, error) {
			repo, err := store.Interact(ctx)
			if err != nil {
				return 0, stacktrace.Propagate(err, "Unable to interact with store")
			}
			count, err := repo.CountConstraints(ctx)
			return count, err
		})),
	)

	return err
}

// RunHTTPServer starts the DSS HTTP server.
func RunHTTPServer(ctx context.Context, ctxCanceler func(), address, locality string) error {
	logger := logging.WithValuesFromContext(ctx, logging.Logger).With(zap.String("address", address))
	logger.Info("version", zap.Any("version", version.Current()))
	logger.Info("build", zap.Any("description", build.Describe()))
	logger.Info("config", zap.Bool("rid", *enableRID))
	logger.Info("config", zap.Bool("scd", *enableSCD))
	storeOptions := params.GetStoreOptions()
	logger.Info("config", zap.Bool("scdGlobalLock", storeOptions.GlobalLock))
	logger.Info("config", zap.Bool("scdHashLock", storeOptions.HashLock))
	logger.Info("config", zap.Bool("timeBasedNotificationIndex", storeOptions.TimeBasedNotificationIndex))

	enabledOptions := 0
	for _, enabled := range []bool{storeOptions.GlobalLock, storeOptions.HashLock, storeOptions.TimeBasedNotificationIndex} {
		if enabled {
			enabledOptions++
		}
	}
	if enabledOptions > 1 {
		return stacktrace.NewError("At most one of --enable_scd_global_lock, --enable_scd_hash_lock and --enable_time_based_notification_index may be enabled")
	}

	// params.StoreParameters should not be used directly in this file but this log warning is temporarily helpful and will be removed in the future.
	if params.GetStoreParameters().StoreType == params.RaftStoreType {
		logger.Warn("The raft datastore is experimental and its implementation is in progress. See issue for more details: https://github.com/interuss/dss/issues/1463")
	}

	if len(*jwtAudiences) == 0 {
		// TODO: Make this flag required once all parties can set audiences
		// correctly.
		logger.Warn("missing required --accepted_jwt_audiences")
	}

	var (
		err                error
		ridV1Server        *rid_v1.Server
		ridV2Server        *rid_v2.Server
		scdV1Server        *scd.Server
		auxV1Server        *aux.Server
		versioningV1Server = &versioning.Server{}
	)

	ctx, ctxCancel := context.WithCancel(ctx)
	defer ctxCancel()

	if locality == "" {
		return stacktrace.NewError("Locality not set")
	}

	if *publicEndpoint == "" {
		return stacktrace.NewError("Public endpoint not set")
	}

	// the stores keep running after a signal, so that the requests in progress complete before they are shut down below
	storesCtx, storesCancel := context.WithCancel(context.WithoutCancel(ctx))
	defer storesCancel()

	// Initialize the stores
	auxStore, err := auxs.Init(storesCtx, logger, true)
	if err != nil {
		return stacktrace.Propagate(err, "Failed to initialize aux store")
	}
	var ridStore rids.Store
	if *enableRID {
		ridStore, err = rids.Init(storesCtx, logger, true)
		if err != nil {
			return stacktrace.Propagate(err, "Failed to initialize rid store")
		}
	}
	var scdStore scds.Store
	if *enableSCD {
		scdStore, err = scds.Init(storesCtx, logger, true)
		if err != nil {
			return stacktrace.Propagate(err, "Failed to initialize scd store")
		}
	}

	readiness := map[string]interface{ Ready() bool }{"aux": auxStore}
	if *enableRID {
		readiness["rid"] = ridStore
	}
	if *enableSCD {
		readiness["scd"] = scdStore
	}

	// The stores are shut down when this function returns, so that a new attempt after a dsserr.Unavailable error starts them again.
	defer func() {
		stores := []interface{ Shutdown(context.Context) error }{auxStore}
		if *enableRID {
			stores = append(stores, ridStore)
		}
		if *enableSCD {
			stores = append(stores, scdStore)
		}
		for _, store := range stores {
			if err := store.Shutdown(context.Background()); err != nil {
				logger.Warn("Failed to shut down the store", zap.Error(err))
			}
		}
	}()

	// Initialize aux
	auxV1Server = &aux.Server{Store: auxStore, Locality: locality, Options: storeOptions}

	// The metadata is written through the aux store, which may not be ready yet (e.g. while its Raft group starts).
	go func() {
		for {
			if auxStore.Ready() {
				err := saveOwnMetadata(ctx, auxStore, locality, *publicEndpoint)
				if err == nil {
					return
				}
				logger.Error("Failed to store current metadata, retrying", zap.Error(err))
			}
			select {
			case <-ctx.Done():
				return
			case <-time.After(2 * time.Second):
				logger.Info("Trying to store current metadata again")
			}
		}
	}()

	// Initialize access token validation
	keyResolver, err := createKeyResolver()
	if err != nil {
		return stacktrace.Propagate(err, "Error creating RSA authorizer")
	}

	authorizer, err := auth.NewRSAAuthorizer(
		ctx, auth.Configuration{
			KeyResolver:        keyResolver,
			KeyRefreshInterval: *jwksRefreshInterval,
			KeyTTL:             *jwksKeyTTL,
			AcceptedAudiences:  strings.Split(*jwtAudiences, ","),
		},
	)
	if err != nil {
		return stacktrace.Propagate(err, "Error creating RSA authorizer")
	}

	multiRouter := api.MultiRouter{}
	multiRouter.SetRouter("aux", apiauxv1.MakeAPIRouter(auxV1Server, authorizer))
	multiRouter.SetRouter("versioning", apiversioningv1.MakeAPIRouter(versioningV1Server, authorizer))

	// Initialize remote ID
	if *enableRID {
		ridV1Server, ridV2Server, err = createRIDServers(ctx, ridStore, locality)
		if err != nil {
			return stacktrace.Propagate(err, "Failed to create remote ID server")
		}

		multiRouter.SetRouter("rid_v1", apiridv1.MakeAPIRouter(ridV1Server, authorizer))
		multiRouter.SetRouter("rid_v2", apiridv2.MakeAPIRouter(ridV2Server, authorizer))
	}

	// Initialize strategic conflict detection
	if *enableSCD {
		scdV1Server, err = createSCDServer(scdStore, logger)
		if err != nil {
			return stacktrace.Propagate(err, "Failed to create strategic conflict detection server")
		}

		multiRouter.SetRouter("scd_v1", apiscdv1.MakeAPIRouter(scdV1Server, authorizer))
	}

	if params.GetStoreParameters().StoreType == params.RaftStoreType {
		raftGroups := map[string]*consensus.Consensus{
			"aux": auxStore.(*raftstore.Store[auxrepos.Repository]).Consensus,
		}
		evictions := map[string]storerepos.Eviction{}
		if *enableRID {
			store := ridStore.(*raftstore.Store[ridrepos.Repository])
			raftGroups["rid"] = store.Consensus
			repo, err := store.Interact(ctx)
			if err != nil {
				return stacktrace.Propagate(err, "Failed to get the rid repository")
			}
			evictions["rid"] = repo
		}
		if *enableSCD {
			store := scdStore.(*raftstore.Store[scdrepos.Repository])
			raftGroups["scd"] = store.Consensus
			repo, err := store.Interact(ctx)
			if err != nil {
				return stacktrace.Propagate(err, "Failed to get the scd repository")
			}
			evictions["scd"] = repo
		}
		adminServer, err := adminserver.Start(ctx, logger.With(zap.String("component", "admin"), zap.String("socket", *adminSocket)), *adminSocket, *timeout, *adminHandlerTimeout, *dumpRequests, raftGroups, evictions)
		if err != nil {
			return stacktrace.Propagate(err, "Failed to start the admin server")
		}
		defer func() {
			if err := adminServer.Shutdown(context.Background()); err != nil {
				logger.Warn("failed to shut down admin server", zap.Error(err))
			}
		}()
	}

	// the middlewares are wrapped and, therefore, executed in the opposite order
	handler := healthyEndpointMiddleware(logger, readiness, &multiRouter)
	handler = authorizer.TokenMiddleware(handler)
	handler = http.TimeoutHandler(handler, *timeout, "request timeout")
	handler = logging.HTTPMiddleware(logger, *dumpRequests, handler)
	handler = timestamp.Middleware(handler)

	if *enableMetrics || *enableTracing {
		// We use the default settings; the Route handler will override the span value accordingly, as it has more information.
		handler = otelhttp.NewHandler(handler, "http")
	}

	// Keep this middleware in first position: no processing shall be done before the body size is checked.
	handler = maxBodySizeMiddleware(1<<22, handler) // 4 MB

	httpServer := &http.Server{
		Addr:              address,
		Handler:           handler,
		ReadHeaderTimeout: 15 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      *timeout + 5*time.Second,
		IdleTimeout:       *idleTimeout,
	}

	signals := make(chan os.Signal, 1)
	signal.Notify(signals, syscall.SIGINT, syscall.SIGTERM)
	defer signal.Stop(signals)

	shutdownDone := make(chan struct{})
	go func() {
		defer close(shutdownDone)
		defer func() {
			if err := httpServer.Shutdown(context.Background()); err != nil {
				logger.Warn("failed to shut down http server", zap.Error(err))
			}
		}()

		for {
			select {
			case <-ctx.Done():
				logger.Info("stopping server due to context having been canceled")
				return
			case s := <-signals:
				logger.Info("received OS signal", zap.Stringer("signal", s))
				ctxCanceler()
			}
		}
	}()

	logger.Info("Starting DSS HTTP server")
	err = httpServer.ListenAndServe()
	ctxCancel()
	<-shutdownDone
	return err
}

// healthyEndpointMiddleware intercepts a request and responds with an "ok" message at the endpoint "/healthy".
func healthyEndpointMiddleware(logger *zap.Logger, stores map[string]interface{ Ready() bool }, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/healthy" {
			for name, store := range stores {
				if !store.Ready() {
					http.Error(w, fmt.Sprintf("the %s store is not ready", name), http.StatusServiceUnavailable)
					return
				}
			}
			if _, err := w.Write([]byte("ok")); err != nil {
				logger.Error("Error writing to /healthy")
			}
		} else {
			next.ServeHTTP(w, r)
		}
	})
}

func maxBodySizeMiddleware(limit int64, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {

		if r.ContentLength > limit {
			http.Error(w, "request body too large", http.StatusRequestEntityTooLarge)
			return
		}

		// The client may lie in the Header, limit reading
		r.Body = http.MaxBytesReader(w, r.Body, limit)
		next.ServeHTTP(w, r)
	})
}

func SetDeprecatingHttpFlag(logger *zap.Logger, newFlag **bool, deprecatedFlag **bool) {
	if **deprecatedFlag {
		logger.Warn("DEPRECATED: enable_http has been renamed to allow_http_base_urls.")
		if !**newFlag {
			*newFlag = *deprecatedFlag
		}
	}
}

func main() {
	flag.Parse()

	if err := logging.Configure(*logLevel, *logFormat); err != nil {
		panic(fmt.Sprintf("Failed to configure logging: %s", err.Error()))
	}

	var (
		ctx, cancel = context.WithCancel(context.Background())
		logger      = logging.WithValuesFromContext(ctx, logging.Logger)
	)
	defer cancel()

	flag.Visit(func(f *flag.Flag) {
		if f.Name == "server timeout" {
			*timeout = *legacyTimeout
			logger.Warn("'server timeout' has been renamed to 'server_timeout'")
		}
		if f.Name == "key_refresh_timeout" {
			*jwksRefreshInterval = *legacyKeyRefreshTimeout
			logger.Warn("'key_refresh_timeout' has been renamed to 'jwks_refresh_interval'")
		}
	})

	SetDeprecatingHttpFlag(logger, &allowHTTPBaseUrls, &enableHTTP)

	if *enableOpenTelemetry {
		logger.Warn("'enable_opentelemetry' has been renamed to 'enable_tracing")
		*enableTracing = true
	}

	if *profServiceName != "" {
		if err := profiler.Start(profiler.Config{Service: *profServiceName}); err != nil {
			logger.Panic("Failed to start the profiler ", zap.Error(err))
		}
	}

	// Set up OpenTelemetry.
	if *enableMetrics || *enableTracing {
		otelShutdown, err := setupOTelSDK(ctx, *enableMetrics, *enableTracing, *metricsListeningAddress)
		if err != nil {
			logger.Panic("Failed to initialize OpenTelemetry", zap.Error(err))
		}
		// Handle shutdown properly so nothing leaks.
		defer func() { _ = otelShutdown(context.Background()) }()
	}

	if params.GetStoreParameters().StoreType == params.RaftStoreType {
		if err := raftstore.StartListener(ctx, logger, func(error) { cancel() }); err != nil {
			logger.Panic("Failed to start the Raft listener", zap.Error(err))
		}
		defer func() {
			if err := raftstore.StopListener(context.Background()); err != nil {
				logger.Warn("Failed to stop the Raft listener", zap.Error(err))
			}
		}()
	}

	backoffs := []time.Duration{
		5 * time.Second, 15 * time.Second, 1 * time.Minute, 1 * time.Minute,
		1 * time.Minute, 5 * time.Minute}
	backoff := 0
	for {
		if err := RunHTTPServer(ctx, cancel, *address, *locality); err != nil {
			if stacktrace.GetCode(err) == dsserr.Unavailable {
				logger.Info(fmt.Sprintf("Prerequisites not yet satisfied; waiting %.fs to retry...", backoffs[backoff].Seconds()), zap.Error(err))
				time.Sleep(backoffs[backoff])
				if backoff < len(backoffs)-1 {
					backoff++
				}
				continue
			}

			rootCause := stacktrace.RootCause(err)
			if rootCause == nil || rootCause == context.Canceled || rootCause == http.ErrServerClosed {
				logger.Info("Shutting down gracefully")
				break
			}
			logger.Panic("Failed to execute service", zap.Error(err))
		}
		break
	}
}
