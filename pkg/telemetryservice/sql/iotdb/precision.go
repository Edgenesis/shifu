package iotdb

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
)

const (
	defaultConnectTimeout = 10 * time.Second
	defaultQueryTimeout   = 10 * time.Second
)

// queryResult is the subset of client.SessionDataSet used by the sink. It is an
// interface so unit tests can exercise timestamp-precision detection without a
// live server.
type queryResult interface {
	Next() (bool, error)
	GetColumnNames() []string
	GetString(columnName string) (string, error)
	Close() error
}

// queryer is implemented by both the Tree and Table session wrappers.
type queryer interface {
	Query(sql string, timeout time.Duration) (queryResult, error)
}

func currentTimestampPrecision(ctx context.Context, q queryer) (int, error) {
	timeout, err := operationTimeout(ctx, defaultQueryTimeout)
	if err != nil {
		return 0, err
	}
	result, err := q.Query("SHOW CURRENT_TIMESTAMP", timeout)
	if err != nil {
		return 0, err
	}
	defer func() { _ = result.Close() }()

	columns := result.GetColumnNames()
	if len(columns) == 0 {
		return 0, errors.New("SHOW CURRENT_TIMESTAMP returned no columns")
	}
	column := columns[0]
	for _, name := range columns {
		if strings.EqualFold(name, "CurrentTimestamp") {
			column = name
			break
		}
	}
	ok, err := result.Next()
	if err != nil {
		return 0, fmt.Errorf("read CurrentTimestamp: %w", err)
	}
	if !ok {
		return 0, errors.New("SHOW CURRENT_TIMESTAMP returned no rows")
	}
	text, err := result.GetString(column)
	if err != nil {
		return 0, fmt.Errorf("read CurrentTimestamp as string: %w", err)
	}
	precision, err := parseTimestampPrecision(text)
	if err != nil {
		return 0, err
	}
	return precision, nil
}

// parseTimestampPrecision counts the fractional-second digits returned by
// SHOW CURRENT_TIMESTAMP. The official clients format 3, 6, or 9 digits for
// millisecond, microsecond, and nanosecond server precision respectively.
func parseTimestampPrecision(text string) (int, error) {
	text = strings.TrimSpace(text)
	dot := strings.IndexByte(text, '.')
	if dot < 0 {
		return 0, fmt.Errorf("cannot determine IoTDB timestamp precision: %q has no fractional seconds", text)
	}
	end := dot + 1
	for end < len(text) && text[end] >= '0' && text[end] <= '9' {
		end++
	}
	digits := end - dot - 1
	switch digits {
	case 3, 6, 9:
		return digits, nil
	default:
		return 0, fmt.Errorf("unsupported IoTDB timestamp precision: %q has %d fractional-second digits (want 3, 6, or 9)", text, digits)
	}
}

// timestampForPrecision converts an instant to the tick unit of an IoTDB server
// with the given timestamp_precision. The official Go client sends raw int64
// timestamps; it does not rescale them for writes.
func timestampForPrecision(at time.Time, precision int) (int64, error) {
	switch precision {
	case 3:
		return at.UnixMilli(), nil
	case 6:
		return at.UnixMicro(), nil
	case 9:
		return at.UnixNano(), nil
	default:
		return 0, fmt.Errorf("unsupported IoTDB timestamp precision %d", precision)
	}
}

func operationTimeout(ctx context.Context, fallback time.Duration) (time.Duration, error) {
	if err := ctx.Err(); err != nil {
		return 0, err
	}
	if deadline, ok := ctx.Deadline(); ok {
		remaining := time.Until(deadline)
		if remaining <= 0 {
			return 0, context.DeadlineExceeded
		}
		if remaining < fallback {
			fallback = remaining
		}
	}
	if fallback < time.Millisecond {
		return time.Millisecond, nil
	}
	return fallback, nil
}

func timeoutMilliseconds(timeout time.Duration) int64 {
	ms := timeout.Milliseconds()
	if ms < 1 {
		return 1
	}
	return ms
}
