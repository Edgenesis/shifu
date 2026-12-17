package iotdb

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestParseTimestampPrecision(t *testing.T) {
	tests := []struct {
		text    string
		want    int
		wantErr bool
	}{
		{text: "2026-12-17T03:34:52.941Z", want: 3},
		{text: "2026-12-17T03:34:52.941476Z", want: 6},
		{text: "2026-12-17T03:34:52.941476123Z", want: 9},
		{text: "2026-12-17T03:34:52Z", wantErr: true},
		{text: "2026-12-17T03:34:52.94Z", wantErr: true},
		{text: "2026-12-17T03:34:52.1234Z", wantErr: true},
		{text: "", wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.text, func(t *testing.T) {
			got, err := parseTimestampPrecision(tt.text)
			if tt.wantErr {
				if err == nil {
					t.Fatalf("parseTimestampPrecision(%q) succeeded, want error", tt.text)
				}
				return
			}
			if err != nil {
				t.Fatalf("parseTimestampPrecision(%q) returned error: %v", tt.text, err)
			}
			if got != tt.want {
				t.Fatalf("parseTimestampPrecision(%q) = %d, want %d", tt.text, got, tt.want)
			}
		})
	}
}

func TestTimestampForPrecision(t *testing.T) {
	at := time.Date(2026, 12, 17, 3, 4, 5, 123456789, time.UTC)
	tests := []struct {
		name      string
		precision int
		want      int64
		wantErr   bool
	}{
		{name: "milliseconds", precision: 3, want: at.UnixMilli()},
		{name: "microseconds", precision: 6, want: at.UnixMicro()},
		{name: "nanoseconds", precision: 9, want: at.UnixNano()},
		{name: "unsupported", precision: 2, wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := timestampForPrecision(at, tt.precision)
			if tt.wantErr {
				if err == nil {
					t.Fatal("timestampForPrecision() succeeded, want error")
				}
				return
			}
			if err != nil {
				t.Fatalf("timestampForPrecision() returned error: %v", err)
			}
			if got != tt.want {
				t.Fatalf("timestampForPrecision() = %d, want %d", got, tt.want)
			}
		})
	}
}

type fakeQueryResult struct {
	columns   []string
	values    map[string]string
	rows      int
	nextErr   error
	stringErr error
	closed    bool
}

func (r *fakeQueryResult) Next() (bool, error) {
	if r.nextErr != nil {
		return false, r.nextErr
	}
	if r.rows <= 0 {
		return false, nil
	}
	r.rows--
	return true, nil
}

func (r *fakeQueryResult) GetColumnNames() []string {
	return r.columns
}

func (r *fakeQueryResult) GetString(columnName string) (string, error) {
	if r.stringErr != nil {
		return "", r.stringErr
	}
	return r.values[columnName], nil
}

func (r *fakeQueryResult) Close() error {
	r.closed = true
	return nil
}

type fakeQueryer struct {
	sql       string
	timeout   time.Duration
	result    queryResult
	err       error
	callCount int
}

func (q *fakeQueryer) Query(sql string, timeout time.Duration) (queryResult, error) {
	q.callCount++
	q.sql = sql
	q.timeout = timeout
	if q.err != nil {
		return nil, q.err
	}
	return q.result, nil
}

func TestCurrentTimestampPrecision(t *testing.T) {
	result := &fakeQueryResult{
		columns: []string{"CurrentTimestamp"},
		values:  map[string]string{"CurrentTimestamp": "2026-12-17T03:34:52.941Z"},
		rows:    1,
	}
	q := &fakeQueryer{result: result}
	precision, err := currentTimestampPrecision(context.Background(), q)
	if err != nil {
		t.Fatalf("currentTimestampPrecision() returned error: %v", err)
	}
	if precision != 3 {
		t.Fatalf("currentTimestampPrecision() = %d, want 3", precision)
	}
	if q.sql != "SHOW CURRENT_TIMESTAMP" {
		t.Fatalf("query SQL = %q, want SHOW CURRENT_TIMESTAMP", q.sql)
	}
	if q.timeout != defaultQueryTimeout {
		t.Fatalf("query timeout = %v, want %v", q.timeout, defaultQueryTimeout)
	}
	if !result.closed {
		t.Fatal("query result was not closed")
	}
}

func TestCurrentTimestampPrecisionUsesFirstColumnFallback(t *testing.T) {
	result := &fakeQueryResult{
		columns: []string{"TS"},
		values:  map[string]string{"TS": "2026-12-17T03:34:52.941476Z"},
		rows:    1,
	}
	precision, err := currentTimestampPrecision(context.Background(), &fakeQueryer{result: result})
	if err != nil {
		t.Fatalf("currentTimestampPrecision() returned error: %v", err)
	}
	if precision != 6 {
		t.Fatalf("currentTimestampPrecision() = %d, want 6", precision)
	}
}

func TestCurrentTimestampPrecisionNoRows(t *testing.T) {
	result := &fakeQueryResult{
		columns: []string{"CurrentTimestamp"},
		values:  map[string]string{},
		rows:    0,
	}
	if _, err := currentTimestampPrecision(context.Background(), &fakeQueryer{result: result}); err == nil {
		t.Fatal("currentTimestampPrecision() succeeded with no rows")
	}
}

func TestCurrentTimestampPrecisionQueryError(t *testing.T) {
	q := &fakeQueryer{err: errors.New("boom")}
	if _, err := currentTimestampPrecision(context.Background(), q); err == nil {
		t.Fatal("currentTimestampPrecision() succeeded on query error")
	}
}

func TestCurrentTimestampPrecisionHonorsCanceledContext(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	q := &fakeQueryer{result: &fakeQueryResult{}}
	if _, err := currentTimestampPrecision(ctx, q); err == nil {
		t.Fatal("currentTimestampPrecision() succeeded with a canceled context")
	}
	if q.callCount != 0 {
		t.Fatalf("query was called %d times, want 0", q.callCount)
	}
}
