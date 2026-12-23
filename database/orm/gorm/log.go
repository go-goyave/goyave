package gorm

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"time"

	"log/slog"

	"github.com/samber/lo"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
	"goyave.dev/goyave/v6/slogx"
)

var regexGormPath = regexp.MustCompile(`gorm.io/(.*?)@`)

// Logger adapter between [*slogx.Logger] and GORM's logger.
type Logger struct {
	// SlowThreshold defines the minimum query execution time to be considered "slow".
	// If a query takes more time than `SlowThreshold`, the query will be logged at the WARN level.
	// If 0, disables query execution time checking.
	//
	// Defaults to 200ms.
	SlowThreshold time.Duration
}

// NewLogger create a new [Logger] adapter between GORM and [*slogx.Logger].
// The logger is retrieved automatically from the context.
func NewLogger() *Logger {
	return &Logger{
		SlowThreshold: 200 * time.Millisecond,
	}
}

// LogMode returns a copy of this logger. The level argument actually has
// no effect as it is handled by the underlying [*slogx.Logger].
func (l *Logger) LogMode(_ logger.LogLevel) logger.Interface {
	newlogger := *l
	return &newlogger
}

// Info logs at [slog.LevelInfo].
func (l Logger) Info(ctx context.Context, msg string, data ...any) {
	slogx.FromContext(ctx).InfoWithSource(ctx, getSourceCaller(), fmt.Sprintf(msg, data...))
}

// Warn logs at [slog.LevelWarn].
func (l Logger) Warn(ctx context.Context, msg string, data ...any) {
	slogx.FromContext(ctx).WarnWithSource(ctx, getSourceCaller(), fmt.Sprintf(msg, data...))
}

// Error logs at [slog.LevelError].
func (l Logger) Error(ctx context.Context, msg string, data ...any) {
	slogx.FromContext(ctx).ErrorWithSource(ctx, getSourceCaller(), fmt.Errorf(msg, data...))
}

// Trace SQL logs at
//   - [slog.LevelDebug] for normal queries
//   - [slog.LevelInfo]
//   - [slog.LevelWarn] if the query is slow
//   - [slog.LevelError] if the given error is not nil. Not found errors are not logged as errors.
func (l Logger) Trace(ctx context.Context, begin time.Time, fc func() (sql string, rowsAffected int64), err error) {
	elapsed := time.Since(begin)

	logger := slogx.FromContext(ctx)

	switch {
	case err != nil && logger.Enabled(ctx, slog.LevelError) && !errors.Is(err, gorm.ErrRecordNotFound):
		sql, rows := fc()
		logger.ErrorWithSource(ctx, getSourceCaller(), fmt.Errorf("%s\n"+slogx.Reset+slogx.Yellow+"[%.3fms] "+slogx.Blue+"[rows:%s]"+slogx.Reset+" %s", err.Error(), float64(elapsed.Nanoseconds())/1e6, lo.Ternary(rows == -1, "-", strconv.FormatInt(rows, 10)), sql))
	case elapsed > l.SlowThreshold && l.SlowThreshold != 0 && logger.Enabled(ctx, slog.LevelWarn):
		sql, rows := fc()
		slowLog := fmt.Sprintf("SLOW SQL >= %v", l.SlowThreshold)
		logger.WarnWithSource(ctx, getSourceCaller(), fmt.Sprintf("%s\n"+slogx.Reset+slogx.Red+"[%.3fms] "+slogx.Blue+"[rows:%s]"+slogx.Reset+" %s", slowLog, float64(elapsed.Nanoseconds())/1e6, lo.Ternary(rows == -1, "-", strconv.FormatInt(rows, 10)), sql))
	case logger.Enabled(ctx, slog.LevelDebug):
		sql, rows := fc()
		logger.DebugWithSource(ctx, getSourceCaller(), fmt.Sprintf(slogx.Yellow+"[%.3fms] "+slogx.Blue+"[rows:%s]"+slogx.Reset+" %s", float64(elapsed.Nanoseconds())/1e6, lo.Ternary(rows == -1, "-", strconv.FormatInt(rows, 10)), sql))
	}
}

func getSourceCaller() uintptr {
	// function copied from gorm/utils/utils.go
	// the second caller usually from gorm internal, so set i start from 2
	for i := 2; i < 15; i++ {
		pc, file, _, ok := runtime.Caller(i)
		if ok && (!regexGormPath.MatchString(file) || strings.HasSuffix(file, "_test.go")) {
			return pc
		}
	}

	return 0
}

// DiscardLogger no-op logger.
type DiscardLogger struct{}

// NewDiscardLogger return a new no-op SQL logger.
// This is used in production where you don't want to log SQL queries.
func NewDiscardLogger() *DiscardLogger {
	return &DiscardLogger{}
}

func (d *DiscardLogger) Error(context.Context, string, ...any) {}

func (d *DiscardLogger) Info(context.Context, string, ...any) {}

func (d *DiscardLogger) LogMode(logger.LogLevel) logger.Interface {
	return d
}

func (d *DiscardLogger) Trace(context.Context, time.Time, func() (string, int64), error) {
}

func (d *DiscardLogger) Warn(context.Context, string, ...any) {}
