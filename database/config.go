package database

import (
	"github.com/XSAM/otelsql"
	"go.opentelemetry.io/otel/metric"
	"go.opentelemetry.io/otel/trace"
	"goyave.dev/goyave/v6/config"
	v "goyave.dev/goyave/v6/validation"
)

type DSNConfig struct {
	Host         string
	DatabaseName string
	Username     string
	Password     string

	// Options additional options passed to the DSN when creating the connection.
	Options string

	Port int
}

// ORMConfig config adapter to wire the goyave configuration system with any generic ORM.
type ORMConfig[Self ORMConfig[Self]] interface {
	config.Section
	config.DefaultValuer[Self]
}

// Config configuration for a single database connection, supporting generic ORMs.
type Config[ORMCfg ORMConfig[ORMCfg]] struct {
	// Driver the name of the SQL driver (e.g.: "postgres")
	Driver string

	ORM ORMCfg

	DSNConfig

	// MaxOpenConnections the maximum number of open connections to the database.
	// If equal to 0, there is no limit on the number of connections.
	// Recommended default value is 20.
	MaxOpenConnections int
	// MaxIdleConnections the maximum number of connections in the idle connection pool.
	// If equal to 0, no idle connections are retained.
	// Recommended default value is 20.
	//
	// In tests using the database (mocked or not), it is recommended to set this value
	// to at least one; otherwise the test connection would be closed.
	MaxIdleConnections int
	// MaxLifetime the maximum time (in seconds) a connection may be reused.
	// Expired connections may be closed lazily before reuse.
	// If equal to 0, connections are not closed due to a connection's age.
	// Recommended default value is 300s.
	MaxLifetime int
	// MaxIdleTime the maximum time (in seconds) a connection may be idle.
	// Expired connections may be closed lazily before reuse.
	// If equal to 0, connections are not closed due to a connection's idle time.
	// Recommended default value is 0.
	MaxIdleTime int
	// DefaultReadQueryTimeoutMs the maximum execution time for read queries (in milliseconds).
	// A value of 0 disables the timeout mechanism.
	// Recommended default value is 20000ms.
	DefaultReadQueryTimeoutMs int
	// DefaultWriteQueryTimeoutMs the maximum execution time for write queries (in milliseconds).
	// A value of 0 disables the timeout mechanism.
	// Recommended default value is 40000ms.
	DefaultWriteQueryTimeoutMs int

	// Debug true to log all queries. Defaults to `true`.
	Debug bool
}

func (s Config[_]) RuleSet() v.RuleSet {
	return v.RuleSet{
		{Path: v.CurrentElement, Rules: v.List{v.Object()}},
		{Path: "Driver", Rules: v.List{v.Required(), v.String()}},
		{Path: "Host", Rules: v.List{v.Required(), v.String()}},
		{Path: "Port", Rules: v.List{v.Required(), v.Int(), v.Between(0, 65535)}},
		{Path: "DatabaseName", Rules: v.List{v.Required(), v.String()}},
		{Path: "Username", Rules: v.List{v.String()}}, // Username and password not required because some drivers don't need it (e.g.: sqlite)
		{Path: "Password", Rules: v.List{v.String()}},
		{Path: "Options", Rules: v.List{v.String()}},
		{Path: "MaxOpenConnections", Rules: v.List{v.Required(), v.Int(), v.Min(0)}},
		{Path: "MaxIdleConnections", Rules: v.List{v.Required(), v.Int(), v.Min(0)}},
		{Path: "MaxLifetime", Rules: v.List{v.Required(), v.Int(), v.Min(0)}},
		{Path: "MaxIdleTime", Rules: v.List{v.Required(), v.Int(), v.Min(0)}},
		{Path: "DefaultReadQueryTimeoutMs", Rules: v.List{v.Required(), v.Int(), v.Min(0)}},
		{Path: "DefaultWriteQueryTimeoutMs", Rules: v.List{v.Required(), v.Int(), v.Min(0)}},
		{Path: "Debug", Rules: v.List{v.Required(), v.Bool()}},
		{Path: "ORM", Rules: s.ORM.RuleSet()},
	}
}

func (s Config[ORMCfg]) Default() Config[ORMCfg] {
	return Config[ORMCfg]{
		Driver:                     "",
		Host:                       "",
		DatabaseName:               "",
		Username:                   "",
		Password:                   "",
		Options:                    "",
		Port:                       0,
		MaxOpenConnections:         20,
		MaxIdleConnections:         20,
		MaxLifetime:                300,
		MaxIdleTime:                0,
		DefaultReadQueryTimeoutMs:  20000, // 20s
		DefaultWriteQueryTimeoutMs: 40000, // 40s
		Debug:                      true,
		ORM:                        s.ORM.Default(),
	}
}

type options struct {
	otelMeterProvider metric.MeterProvider
	otelTraceProvider trace.TracerProvider
	otelOptions       []otelsql.Option
}

func (o options) getOTelOptions(driver Driver) []otelsql.Option {
	if driver == nil {
		return []otelsql.Option{}
	}
	opts := make([]otelsql.Option, 0, 3+len(o.otelOptions))
	opts = append(opts, otelsql.WithAttributes(driver.Attributes()...))
	if o.otelMeterProvider != nil {
		opts = append(opts, otelsql.WithMeterProvider(o.otelMeterProvider))
	}
	if o.otelTraceProvider != nil {
		opts = append(opts, otelsql.WithTracerProvider(o.otelTraceProvider))
	}
	return append(opts, o.otelOptions...)
}

// Option defines a dynamic DB setting that cannot be set through
// serializable configuration ([Config]).
type Option func(o *options)

// WithMeterProvider enables DB stats metrics reporting with OpenTelemetry.
func WithMeterProvider(p metric.MeterProvider) Option {
	return func(o *options) {
		o.otelMeterProvider = p
	}
}

// WithTraceProvider enables SQL tracing with OpenTelemetry.
func WithTraceProvider(p trace.TracerProvider) Option {
	return func(o *options) {
		o.otelTraceProvider = p
	}
}

// WithOpenTelemetryOptions sets additional options for the OpenTelemetry SQL instrumentation.
func WithOpenTelemetryOptions(opts ...otelsql.Option) Option {
	return func(o *options) {
		o.otelOptions = opts
	}
}
