package server

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"os"
	"time"

	"charm.land/log/v2"
	"go.opentelemetry.io/contrib/bridges/otelslog"
	"go.opentelemetry.io/contrib/exporters/autoexport"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	sdklog "go.opentelemetry.io/otel/sdk/log"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
	"go.opentelemetry.io/otel/sdk/resource"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/trace"
)

// scope names what the telemetry is from.
const scope = "joelw.dev/planner/internal/server"

// SetupTelemetry returns a logger that writes to w, and sets up OpenTelemetry.
// Traces, metrics and logs are each exported if the standard OTEL_* environment
// variables have an endpoint or exporter for them.
//
// The returned function exports what's left, and must be called before exiting.
func SetupTelemetry(ctx context.Context, w io.Writer) (*slog.Logger, func(context.Context) error, error) {
	stderr := traceHandler{log.NewWithOptions(w, log.Options{ReportTimestamp: true, TimeFormat: time.RFC3339})}
	logger := slog.New(stderr)
	otel.SetErrorHandler(otel.ErrorHandlerFunc(func(err error) {
		logger.Error("telemetry failed", "error", err)
	}))

	var shutdowns []func(context.Context) error
	shutdown := func(ctx context.Context) error {
		var errs []error
		for _, f := range shutdowns {
			errs = append(errs, f(ctx))
		}
		return errors.Join(errs...)
	}
	fail := func(err error) (*slog.Logger, func(context.Context) error, error) {
		return nil, nil, errors.Join(err, shutdown(ctx))
	}

	// The environment comes last so that it can change the name.
	res, err := resource.New(ctx,
		resource.WithTelemetrySDK(),
		resource.WithAttributes(attribute.String("service.name", "plannerd")),
		resource.WithFromEnv(),
	)
	if err != nil {
		return fail(err)
	}
	if exports("TRACES") {
		exporter, err := autoexport.NewSpanExporter(ctx)
		if err != nil {
			return fail(err)
		}
		provider := sdktrace.NewTracerProvider(sdktrace.WithBatcher(exporter), sdktrace.WithResource(res))
		shutdowns = append(shutdowns, provider.Shutdown)
		otel.SetTracerProvider(provider)
	}
	if exports("METRICS") {
		reader, err := autoexport.NewMetricReader(ctx)
		if err != nil {
			return fail(err)
		}
		provider := sdkmetric.NewMeterProvider(sdkmetric.WithReader(reader), sdkmetric.WithResource(res))
		shutdowns = append(shutdowns, provider.Shutdown)
		otel.SetMeterProvider(provider)
	}
	if exports("LOGS") {
		exporter, err := autoexport.NewLogExporter(ctx)
		if err != nil {
			return fail(err)
		}
		provider := sdklog.NewLoggerProvider(sdklog.WithProcessor(sdklog.NewBatchProcessor(exporter)), sdklog.WithResource(res))
		shutdowns = append(shutdowns, provider.Shutdown)
		logger = slog.New(slog.NewMultiHandler(stderr, otelslog.NewHandler(scope, otelslog.WithLoggerProvider(provider))))
	}
	return logger, shutdown, nil
}

// exports reports whether the environment says where to export a signal to.
func exports(signal string) bool {
	if os.Getenv("OTEL_SDK_DISABLED") == "true" {
		return false
	}
	for _, name := range []string{
		"OTEL_EXPORTER_OTLP_ENDPOINT",
		"OTEL_EXPORTER_OTLP_" + signal + "_ENDPOINT",
		"OTEL_" + signal + "_EXPORTER",
	} {
		if os.Getenv(name) != "" {
			return true
		}
	}
	return false
}

// traceHandler adds the trace that a message belongs to. The OpenTelemetry
// handler does so itself.
type traceHandler struct{ slog.Handler }

func (h traceHandler) Handle(ctx context.Context, r slog.Record) error {
	if sc := trace.SpanContextFromContext(ctx); sc.IsValid() {
		r = r.Clone()
		r.AddAttrs(slog.String("trace_id", sc.TraceID().String()))
	}
	return h.Handler.Handle(ctx, r)
}

func (h traceHandler) WithAttrs(attrs []slog.Attr) slog.Handler {
	return traceHandler{h.Handler.WithAttrs(attrs)}
}

func (h traceHandler) WithGroup(name string) slog.Handler {
	return traceHandler{h.Handler.WithGroup(name)}
}
