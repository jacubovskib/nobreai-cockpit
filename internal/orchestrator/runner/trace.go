package runner

import (
	"context"
	"database/sql"
	"time"

	"go.opentelemetry.io/otel/exporters/otlp/otlptrace/otlptracehttp"
	sdk "go.opentelemetry.io/otel/sdk/trace"
)

type localExporter struct{ db *sql.DB }

func (l localExporter) Shutdown(context.Context) error { return nil }
func (l localExporter) ExportSpans(ctx context.Context, spans []sdk.ReadOnlySpan) error {
	for _, s := range spans {
		// Somente identificadores, nomes fixos e tempos. Não serializar prompts nem erros do provedor.
		_, e := l.db.ExecContext(ctx, `INSERT OR IGNORE INTO orch_spans(trace_id,span_id,parent,name,start_ns,end_ns) VALUES(?,?,?,?,?,?)`, s.SpanContext().TraceID().String(), s.SpanContext().SpanID().String(), s.Parent().SpanID().String(), s.Name(), s.StartTime().UnixNano(), s.EndTime().UnixNano())
		if e != nil {
			return e
		}
	}
	return nil
}

func Tracing(ctx context.Context, db *sql.DB, endpoint string) (*sdk.TracerProvider, error) {
	opts := []sdk.TracerProviderOption{sdk.WithSyncer(localExporter{db})}
	if endpoint != "" {
		exp, e := otlptracehttp.New(ctx, otlptracehttp.WithEndpointURL(endpoint), otlptracehttp.WithTimeout(time.Second), otlptracehttp.WithRetry(otlptracehttp.RetryConfig{Enabled: false}))
		if e != nil {
			return nil, e
		}
		opts = append(opts, sdk.WithBatcher(exp))
	}
	return sdk.NewTracerProvider(opts...), nil
}
